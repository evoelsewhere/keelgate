package registry

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	"github.com/google/uuid"
	openai "github.com/openai/openai-go/v3"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
)

// Marker credentials of the cloud presets. All are made up.
const (
	markerKeyID        = "TESTKEYIDQm7Xw2Vn9Rp4"
	markerSecretKey    = "sk-Hy6Tg3Ld8Kq1Zs5Wn0Bv"
	markerPrivateKeyID = "keyid-Vx3Nc8Md2Fh7Jq"
	markerAccessToken  = "tok-Ue5Rt9Yb1Po6Ia"
	markerAzureKey     = "Zk4Ws7Qa2Xe9CrMn3Bv"
	testClientEmail    = "robot@made-up-project.iam.gserviceaccount.com"
)

// testServiceAccount makes a service account key with a fresh private key.
func testServiceAccount(t *testing.T, edit func(map[string]any)) (keyJSON, pemBody string) {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	encoded := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	fields := map[string]any{
		"type": "service_account", "client_email": testClientEmail, "private_key_id": markerPrivateKeyID,
		"private_key": encoded, "project_id": "made-up-project", "token_uri": googleTokenURI,
	}
	if edit != nil {
		edit(fields)
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(encoded), "\n")
	return string(raw), strings.Join(lines[1:len(lines)-1], "")
}

// roundTrip is a fake of the clouds, by host.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}
}

// fakeClouds answers as AWS and Google do. refuse makes the credential wrong:
// the answers then quote it, as an upstream can.
type fakeClouds struct {
	mu     sync.Mutex
	refuse bool
	quoted string
	hosts  []string
	auth   []string
}

func (f *fakeClouds) set(refuse bool) { f.mu.Lock(); f.refuse = refuse; f.mu.Unlock() }

func (f *fakeClouds) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	host := r.URL.Host
	f.hosts = append(f.hosts, host)
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	echo := strings.NewReplacer(`"`, "'", "\n", " ").Replace(f.quoted + " " + r.Header.Get("Authorization") + " " + r.Header.Get("Api-Key"))
	refused := func(status int) (*http.Response, error) {
		return reply(status, `{"message":"refused `+echo+`","error":{"message":"refused `+echo+`"}}`), nil
	}
	switch {
	case host == "oauth2.googleapis.com":
		if f.refuse {
			return reply(http.StatusBadRequest, `{"error":"invalid_grant","error_description":"`+echo+`"}`), nil
		}
		return reply(http.StatusOK, `{"access_token":"`+markerAccessToken+`","token_type":"Bearer","expires_in":3600}`), nil
	case f.refuse:
		return refused(http.StatusForbidden)
	case r.Method == http.MethodPost:
		return refused(http.StatusBadRequest)
	case strings.HasPrefix(host, "bedrock.") && r.URL.Path == "/foundation-models":
		return reply(http.StatusOK, `{"modelSummaries":[{"modelId":"amazon.nova-pro-v1:0","modelName":"Nova",`+
			`"inferenceTypesSupported":["ON_DEMAND"],"inputModalities":["TEXT"],"outputModalities":["TEXT"]}]}`), nil
	case strings.HasPrefix(host, "bedrock."):
		return reply(http.StatusOK, `{"inferenceProfileSummaries":[]}`), nil
	case host == "aiplatform.googleapis.com" && strings.Contains(r.URL.Path, "/google/"):
		return reply(http.StatusOK, `{"publisherModels":[{"name":"publishers/google/models/gemini-2.5-pro"}]}`), nil
	case host == "aiplatform.googleapis.com":
		return reply(http.StatusOK, `{}`), nil
	}
	return refused(http.StatusNotFound)
}

// cloudCase is one preset of the flow.
type cloudCase struct {
	preset, block, credential, rotated, model, claude string
	secrets                                           []string
	fake                                              http.RoundTripper
	refuse                                            func(bool)
}

func cloudCases(t *testing.T, azureURL string, azureFake *fakeClouds, azureTransport http.RoundTripper) []cloudCase {
	t.Helper()
	aws := &fakeClouds{quoted: markerKeyID + " " + markerSecretKey}
	account, pemBody := testServiceAccount(t, nil)
	google := &fakeClouds{quoted: markerPrivateKeyID + " " + pemBody[100:200] + " " + markerAccessToken}
	awsKey := `"aws_key":{"access_key_id":"` + markerKeyID + `","secret_access_key":"` + markerSecretKey + `"}`
	accountJSON, _ := json.Marshal(account)
	accountKey := `"service_account_key":` + string(accountJSON)
	azureKey := `"api_key":"` + markerAzureKey + `"`
	return []cloudCase{
		{preset: "bedrock", block: `"bedrock":{"region":"us-east-1"}`, credential: awsKey, rotated: awsKey,
			model: "amazon.nova-pro-v1:0", claude: "anthropic.claude-sonnet-v1:0",
			secrets: []string{markerKeyID, markerSecretKey}, fake: aws, refuse: aws.set},
		{preset: "vertexai", block: `"vertexai":{"location":"us-central1"}`, credential: accountKey, rotated: accountKey,
			model: "google/gemini-2.5-pro", claude: "claude-sonnet",
			secrets: []string{markerPrivateKeyID, pemBody, markerAccessToken}, fake: google, refuse: google.set},
		{preset: "azure", block: `"azure":{"endpoint":"` + azureURL + `"}`, credential: azureKey, rotated: azureKey,
			model: "gpt-4o", claude: "claude-sonnet",
			secrets: []string{markerAzureKey}, fake: azureTransport, refuse: azureFake.set},
	}
}

// fakeAzure is an Azure endpoint behind the guarded transport. The SDK sends a
// key over https only, so the fake's transport takes the request to the local
// server over http.
func fakeAzure(t *testing.T, guard *httpclient.EndpointGuard) (string, *fakeClouds, http.RoundTripper) {
	t.Helper()
	fake := &fakeClouds{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		refuse := fake.refuse
		fake.mu.Unlock()
		key := r.Header.Get("Api-Key") + " " + r.Header.Get("X-Api-Key")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case refuse:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"wrong key `+key+`"}}`)
		case strings.HasSuffix(r.URL.Path, "/models"):
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"gpt-4o"}]}`)
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"rejected, key `+key+`"}}`)
		}
	}))
	t.Cleanup(server.Close)
	local, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	guarded := guard.Transport()
	return "https://" + local.Host, fake, roundTrip(func(r *http.Request) (*http.Response, error) {
		plain := r.Clone(r.Context())
		plain.URL.Scheme = "http"
		return guarded.RoundTrip(plain)
	})
}

func localGuard() *httpclient.EndpointGuard {
	return &httpclient.EndpointGuard{AllowPrivate: true, Check: func(netip.Addr) error { return nil }}
}

// runCloudFlow drives a cloud provider through its life and returns everything
// that was answered, logged or traced, and the errors the inference path gave.
func runCloudFlow(t *testing.T, store flowStore, name string, tc cloudCase, guard *httpclient.EndpointGuard) string {
	t.Helper()
	spans := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	a := newConsoleAPI(t, store, guard, true)
	a.registry.cloudTransport, a.console.cloudTransport = tc.fake, tc.fake
	var inference strings.Builder
	ctx, span := otel.Tracer("flow").Start(t.Context(), "inference")
	defer span.End()
	full := tc.preset + ":" + name
	call := func() {
		connector, ok := a.router.Connector(inferencegw.ProviderName(full))
		if !ok {
			t.Fatalf("no connector %s", full)
		}
		record := func(err error) {
			if err == nil {
				t.Error("the call did not fail")
				return
			}
			if ce, ok := err.(*inferencegw.ConnectorError); ok {
				fmt.Fprint(&inference, ce.ProviderMessage)
			}
			fmt.Fprint(&inference, err)
			span.RecordError(err)
		}
		_, err := connector.ChatCompletion(ctx, openai.ChatCompletionNewParams{Model: tc.model,
			Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")}})
		record(err)
		_, err = connector.AnthropicMessages(ctx, anthropic.MessageNewParams{Model: anthropic.Model(tc.claude), MaxTokens: 8,
			Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("hi"))}})
		record(err)
	}
	endpoint := `"preset":"` + tc.preset + `",` + tc.block
	path := "/providers/" + name
	tested := func(path, body, result string) {
		t.Helper()
		got := a.want(a.call("POST", path, body), 200, "")
		if got.data["result"] != result {
			t.Errorf("%s: test = %v, want %s", tc.preset, got.data, result)
		}
	}
	listed := func(status string) {
		t.Helper()
		got := a.want(a.call("GET", "/providers", ""), 200, "")
		if !listedAs(got, name, status) {
			t.Errorf("%s: list = %v, want %s", tc.preset, got.list, status)
		}
		for _, row := range got.list {
			if row["name"] != full || row["type"] != tc.preset || row[tc.preset] == nil {
				t.Errorf("%s: row = %v", tc.preset, row)
			}
		}
	}

	tc.refuse(true)
	tested("/providers/test", `{`+endpoint+`,`+tc.credential+`}`, "key_refused")
	tc.refuse(false)
	tested("/providers/test", `{`+endpoint+`,`+tc.credential+`}`, "ok")
	a.want(a.call("POST", "/providers", `{"name":"`+name+`",`+endpoint+`,`+tc.credential+`}`), 201, "")
	a.reload()
	listed("ready")
	call()
	tc.refuse(true)
	a.reload()
	listed("error")
	call()
	tested(path+"/test", "", "key_refused")
	tc.refuse(false)
	tested(path+"/test", "", "ok")
	a.want(a.call("PUT", path+"/credential", `{`+tc.rotated+`}`), 200, "")
	a.reload()
	call()
	a.want(a.call("PUT", path, `{"version":2,"display_name":"Mine","enabled":false}`), 200, "")
	a.want(a.call("DELETE", path, ""), 204, "")

	seen := a.responses.String() + a.log.String() + inference.String()
	for _, s := range spans.Ended() {
		seen += fmt.Sprint(s.Name(), s.Status().Description, s.Attributes())
		for _, e := range s.Events() {
			seen += fmt.Sprint(e.Name, e.Attributes)
		}
	}
	if len(spans.Ended()) == 0 || inference.Len() == 0 {
		t.Error("the flow recorded no span or no error")
	}
	return seen
}

// assertNoSecret fails for any part of 12 characters of a secret in text. A
// shorter part of a private key is common to every key.
func assertNoSecret(t *testing.T, where, text string, secrets []string) {
	t.Helper()
	for _, secret := range secrets {
		// The head of a key is the same in every RSA key.
		if len(secret) > 100 {
			secret = secret[100:]
		}
		size := 8
		for i := 0; i+size <= len(secret); i++ {
			if at := strings.Index(text, secret[i:i+size]); at >= 0 {
				t.Errorf("%s holds a part of a credential: ...%s...", where, text[max(0, at-200):min(len(text), at+40)])
				break
			}
		}
	}
}

func TestConsoleCloudFlowNeverShowsACredential(t *testing.T) {
	guard := localGuard()
	azureURL, azureFake, azureTransport := fakeAzure(t, guard)
	for _, tc := range cloudCases(t, azureURL, azureFake, azureTransport) {
		t.Run(tc.preset, func(t *testing.T) {
			store := newMemConsole()
			seen := runCloudFlow(t, store, "flow", tc, guard)
			assertNoSecret(t, "a response, log, span or error", seen, tc.secrets)
			if len(store.events) != 4 {
				t.Errorf("events = %v", store.events)
			}
			assertNoSecret(t, "an event", strings.Join(store.events, "\n"), tc.secrets)
		})
	}
}

func TestPostgres_ConsoleCloudFlowNeverShowsACredential(t *testing.T) {
	store, pool := testStore(t)
	guard := localGuard()
	azureURL, azureFake, azureTransport := fakeAzure(t, guard)
	for _, tc := range cloudCases(t, azureURL, azureFake, azureTransport) {
		t.Run(tc.preset, func(t *testing.T) {
			name := "cloud-" + uuid.NewString()[:8]
			t.Cleanup(func() {
				ctx := context.Background()
				_, _ = pool.Exec(ctx, `DELETE FROM inference_providers WHERE name = $1`, name)
				_, _ = pool.Exec(ctx, `DELETE FROM event_outbox WHERE envelope->>'subject' = $1`, "providers/"+name)
			})
			seen := runCloudFlow(t, store, name, tc, guard)
			assertNoSecret(t, "a response, log, span or error", seen, tc.secrets)
			types, envelopes := outbox(t, pool, name)
			if len(types) != 4 {
				t.Errorf("events = %v", types)
			}
			assertNoSecret(t, "an event", envelopes, tc.secrets)
			var rows string
			if err := pool.QueryRow(context.Background(),
				`SELECT COALESCE(string_agg(p::text, ''), '') FROM inference_providers p`).Scan(&rows); err != nil {
				t.Fatal(err)
			}
			assertNoSecret(t, "a row", rows, tc.secrets)
		})
	}
}

// callBoth sends one chat and one messages request and drops the answers.
func callBoth(ctx context.Context, conn inferencegw.ProviderConnector, model, claude string) {
	_, _ = conn.ChatCompletion(ctx, openai.ChatCompletionNewParams{Model: model,
		Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")}})
	_, _ = conn.AnthropicMessages(ctx, anthropic.MessageNewParams{Model: anthropic.Model(claude), MaxTokens: 8,
		Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("hi"))}})
}
