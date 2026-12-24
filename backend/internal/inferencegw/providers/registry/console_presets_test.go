package registry

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

const awsKeyBody = `"aws_key":{"access_key_id":"` + markerKeyID + `","secret_access_key":"` + markerSecretKey + `"}`

func accountBody(t *testing.T, edit func(map[string]any)) string {
	t.Helper()
	account, _ := testServiceAccount(t, edit)
	quoted, _ := json.Marshal(account)
	return `"service_account_key":` + string(quoted)
}

func TestCloudProviderValidation(t *testing.T) {
	a := newConsoleAPI(t, newMemConsole(), localGuard(), true)
	account := accountBody(t, nil)
	set := func(field string, value any) string {
		return accountBody(t, func(m map[string]any) { m[field] = value })
	}
	bedrock := func(block string) string { return `"preset":"bedrock","bedrock":{` + block + `},` + awsKeyBody }
	vertex := func(block, credential string) string {
		return `"preset":"vertexai","vertexai":{` + block + `},` + credential
	}
	azure := func(block string) string {
		return `"preset":"azure","azure":{` + block + `},"api_key":"` + markerAzureKey + `"`
	}
	region := `"region":"us-east-1"`
	location := `"location":"us-central1"`
	for name, body := range map[string]string{
		"region with a path":     bedrock(`"region":"example.com/x"`),
		"region with a host":     bedrock(`"region":"us-east-1.example.com"`),
		"region with a port":     bedrock(`"region":"us-east-1:8080"`),
		"region empty":           bedrock(`"region":""`),
		"region with an at":      bedrock(`"region":"a@evil-1"`),
		"role not an ARN":        bedrock(region + `,"assume_role_arn":"https://example.com"`),
		"external id with space": bedrock(region + `,"external_id":"a b"`),
		"no bedrock block":       `"preset":"bedrock",` + awsKeyBody,
		"no aws key":             `"preset":"bedrock","bedrock":{` + region + `}`,
		"half an aws key":        `"preset":"bedrock","bedrock":{` + region + `},"aws_key":{"access_key_id":"` + markerKeyID + `"}`,
		"api key for bedrock":    bedrock(region) + `,"api_key":"abc"`,
		"aws key for azure":      azure(`"endpoint":"https://a.test"`) + "," + awsKeyBody,
		"a block of another":     bedrock(region) + `,"azure":{"endpoint":"https://a.test"}`,
		"base_url for bedrock":   bedrock(region) + `,"base_url":"https://a.test/v1"`,
		"headers for bedrock":    bedrock(region) + `,"headers":[{"name":"x-a","value":"b"}]`,
		"a block for openai":     `"preset":"openai","api_key":"sk-abc","bedrock":{` + region + `}`,
		"location with a slash":  vertex(`"location":"a/b"`, account),
		"location with a dot":    vertex(`"location":"example.com"`, account),
		"location too long":      vertex(`"location":"`+strings.Repeat("a", 33)+`"`, account),
		"claude location":        vertex(location+`,"anthropic_location":"a.b"`, account),
		"project with a slash":   vertex(location+`,"project_id":"a/../b"`, account),
		"project in capitals":    vertex(location+`,"project_id":"My-Project"`, account),
		"no service account":     `"preset":"vertexai","vertexai":{` + location + `}`,
		"not JSON":               vertex(location, `"service_account_key":"hello there"`),
		"a user credential":      vertex(location, set("type", "authorized_user")),
		"external account":       vertex(location, set("type", "external_account")),
		"another token address":  vertex(location, set("token_uri", "https://example.com/token")),
		"another universe":       vertex(location, set("universe_domain", "example.com")),
		"no private key":         vertex(location, set("private_key", "")),
		"a broken private key":   vertex(location, set("private_key", "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n")),
		"no client email":        vertex(location, set("client_email", "")),
		"no project anywhere":    vertex(location, set("project_id", "")),
		"azure http":             azure(`"endpoint":"http://a.test"`),
		"azure with a user":      azure(`"endpoint":"https://u:p@a.test"`),
		"azure with a query":     azure(`"endpoint":"https://a.test?x=1"`),
		"azure with a fragment":  azure(`"endpoint":"https://a.test#x"`),
		"azure claude http":      azure(`"endpoint":"https://a.test","anthropic_endpoint":"http://b.test"`),
		"azure bad version":      azure(`"endpoint":"https://a.test","api_version":"a&b=c"`),
		"azure no key":           `"preset":"azure","azure":{"endpoint":"https://a.test"}`,
		"reserved header":        `"preset":"openai","api_key":"sk-abc","headers":[{"name":"Authorization","value":"x"}]`,
		"header twice":           `"preset":"openai","api_key":"sk-abc","headers":[{"name":"x-a","value":"1"},{"name":"X-A","value":"2"}]`,
		"header name":            `"preset":"openai","api_key":"sk-abc","headers":[{"name":"x a","value":"1"}]`,
		"header with a new line": `"preset":"openai","api_key":"sk-abc","headers":[{"name":"x-a","value":"1\r\nx-b: 2"}]`,
		"header too long":        `"preset":"openai","api_key":"sk-abc","headers":[{"name":"x-a","value":"` + strings.Repeat("v", 1025) + `"}]`,
		"too many headers":       `"preset":"openai","api_key":"sk-abc","headers":[` + strings.TrimSuffix(strings.Repeat(`{"name":"x-a","value":"1"},`, 21), ",") + `]`,
	} {
		for _, call := range []struct{ path, body string }{
			{"/providers", `{"name":"bad",` + body + `}`}, {"/providers/test", `{` + body + `}`},
		} {
			got := a.call("POST", call.path, call.body)
			if got.status != http.StatusBadRequest || got.code != "invalid_request" {
				t.Errorf("%s: POST %s = %d %v", name, call.path, got.status, got.body)
			}
		}
	}
	if seen := a.responses.String(); strings.Contains(seen, markerSecretKey) || strings.Contains(seen, "PRIVATE KEY") {
		t.Error("a refusal quotes a credential")
	}
}

func TestCloudProviderUpdates(t *testing.T) {
	store := newMemConsole()
	a := newConsoleAPI(t, store, localGuard(), true)
	create := func(body string) { t.Helper(); a.want(a.call("POST", "/providers", body), 201, "") }

	create(`{"name":"g","preset":"vertexai","vertexai":{"location":"us-central1"},` + accountBody(t, func(m map[string]any) {
		m["auth_uri"], m["token_uri"] = "https://example.com/auth", ""
		m["source_credentials"] = map[string]any{"token_url": "https://example.com"}
	}) + `}`)
	// Only the needed fields are sealed, with the fixed token address.
	row := store.rows["g"]
	sealed, err := testBox(t).Open(secretbox.ProviderAPIKeyPlace("g"), row.SealedAPIKey)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sealed), "example.com") || !strings.Contains(string(sealed), `"token_uri":"`+googleTokenURI+`"`) {
		t.Errorf("sealed = %s", sealed)
	}
	if v := row.Provider.Spec.VertexAI; v.ProjectID != "made-up-project" || row.Provider.ProviderName() != "vertexai:g" {
		t.Errorf("row = %+v", row.Provider.Spec)
	}
	// Disable keeps the block; a block without a project takes the key's.
	a.want(a.call("PUT", "/providers/g", `{"version":1,"display_name":"G","enabled":false}`), 200, "")
	a.want(a.call("PUT", "/providers/g", `{"version":2,"display_name":"G","enabled":true,"vertexai":{"location":"europe-west4"}}`), 200, "")
	if v := store.rows["g"].Provider.Spec.VertexAI; v.ProjectID != "made-up-project" || v.Location != "europe-west4" {
		t.Errorf("vertex = %+v", v)
	}
	a.want(a.call("PUT", "/providers/g", `{"version":3,"enabled":true,"vertexai":{"location":"bad.host"}}`), 400, "invalid_request")

	create(`{"name":"z","preset":"azure","azure":{"endpoint":"https://a.test/"},"api_key":"` + markerAzureKey + `"}`)
	if az := store.rows["z"].Provider.Spec.Azure; az.APIVersion != defaultAzureAPIVersion || az.Endpoint != "https://a.test" {
		t.Errorf("azure = %+v", az)
	}
	for _, block := range []string{
		`{"endpoint":"https://b.test"}`,
		`{"endpoint":"https://a.test","anthropic_endpoint":"https://b.test"}`,
	} {
		a.want(a.call("PUT", "/providers/z", `{"version":1,"enabled":true,"azure":`+block+`}`), 400, "credential_required")
	}
	a.want(a.call("PUT", "/providers/z", `{"version":1,"enabled":true,"azure":{"endpoint":"https://a.test","api_version":"2025-01-01-preview"}}`), 200, "")
	a.want(a.call("PUT", "/providers/z", `{"version":2,"enabled":true,"azure":{"endpoint":"https://b.test"},"api_key":"`+markerAzureKey+`"}`), 200, "")
	a.want(a.call("PUT", "/providers/z", `{"version":3,"enabled":true,"bedrock":{"region":"us-east-1"}}`), 400, "invalid_request")
	a.want(a.call("PUT", "/providers/z/credential", `{`+awsKeyBody+`}`), 400, "invalid_request")
	a.want(a.call("POST", "/providers/z/test", `{`+awsKeyBody+`}`), 400, "invalid_request")

	create(`{"name":"o","preset":"openai","api_key":"sk-made-up-1","headers":[{"name":"X-Team","value":"one"}]}`)
	before := len(store.events)
	// A new value alone is saved and recorded, by name only.
	a.want(a.call("PUT", "/providers/o", `{"version":1,"enabled":true,"headers":[{"name":"X-Team","value":"second-value"}]}`), 200, "")
	if len(store.events) != before+1 || !strings.Contains(store.events[before], `"header_names":["X-Team"]`) ||
		strings.Contains(store.events[before], "second-value") {
		t.Errorf("events = %v", store.events[before:])
	}
	// Absent keeps the list, an empty one clears it.
	got := a.want(a.call("PUT", "/providers/o", `{"version":2,"display_name":"O","enabled":true}`), 200, "")
	if h, _ := got.data["headers"].([]any); len(h) != 1 {
		t.Errorf("headers = %v", got.data["headers"])
	}
	got = a.want(a.call("PUT", "/providers/o", `{"version":3,"display_name":"O","enabled":true,"headers":[]}`), 200, "")
	if got.data["headers"] != nil {
		t.Errorf("headers = %v", got.data["headers"])
	}
}

func TestChangedFieldsNamesHeaderValueChange(t *testing.T) {
	row := func(value string) Stored {
		st := consoleRow("h", "")
		st.Provider.Spec.Compatible.Headers = []ip.Header{{Name: "x-a", Value: &value}}
		return st
	}
	if unchanged(row("1"), row("2")) || !unchanged(row("1"), row("1")) {
		t.Error("a header value does not count as a change")
	}
	if got := changedFields(row("1"), row("2")); !slices.Equal(got, []string{"header_names"}) {
		t.Errorf("changed = %v", got)
	}
}

// cloudRow is a cloud row as it could come from elsewhere than this API.
func cloudRow(t *testing.T, name, preset string, spec ip.Spec, credential string) Stored {
	t.Helper()
	sealed := ""
	if credential != "" {
		var err error
		if sealed, err = testBox(t).Seal(secretbox.ProviderAPIKeyPlace(name), []byte(credential)); err != nil {
			t.Fatal(err)
		}
	}
	spec.Type = ip.Type(preset)
	row := consoleRow(name, sealed)
	row.Preset, row.Provider.Spec, row.Generation = preset, spec, 1
	return row
}

func TestCloudRowsAreCheckedWhenBuilt(t *testing.T) {
	// The server has an identity of its own, which must not be used.
	t.Setenv("AWS_ACCESS_KEY_ID", "SERVERKEYIDMADEUP123")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "server-secret-made-up-000000")
	account, _ := testServiceAccount(t, nil)
	otherToken, _ := testServiceAccount(t, func(m map[string]any) { m["token_uri"] = "https://example.com/token" })
	bedrock := ip.Spec{Bedrock: &ip.Bedrock{Region: "us-east-1"}}
	vertex := ip.Spec{VertexAI: &ip.VertexAI{ProjectID: "made-up-project", Location: "us-central1"}}
	azure := ip.Spec{Azure: &ip.Azure{Endpoint: "https://a.test", APIVersion: "2024-10-21"}}
	rows := []Stored{
		cloudRow(t, "no-aws", "bedrock", bedrock, ""),
		cloudRow(t, "empty-aws", "bedrock", bedrock, `{"access_key_id":"","secret_access_key":""}`),
		cloudRow(t, "no-google", "vertexai", vertex, ""),
		cloudRow(t, "bad-google", "vertexai", vertex, "{}"),
		cloudRow(t, "other-token", "vertexai", vertex, otherToken),
		cloudRow(t, "no-azure", "azure", azure, ""),
		cloudRow(t, "bad-region", "bedrock", ip.Spec{Bedrock: &ip.Bedrock{Region: "example.com/x"}},
			`{"access_key_id":"`+markerKeyID+`","secret_access_key":"`+markerSecretKey+`"}`),
		cloudRow(t, "bad-location", "vertexai",
			ip.Spec{VertexAI: &ip.VertexAI{ProjectID: "made-up-project", Location: "example.com/"}}, account),
		cloudRow(t, "bad-endpoint", "azure", ip.Spec{Azure: &ip.Azure{Endpoint: "http://a.test", APIVersion: "v1"}}, markerAzureKey),
	}
	unreadable := cloudRow(t, "unreadable", "bedrock", bedrock, "x")
	unreadable.SealedAPIKey = "keelgate-sealed:v1:broken"
	rows = append(rows, unreadable)

	store := newMemConsole()
	for _, row := range rows {
		store.rows[row.Provider.Name] = row
	}
	a := newConsoleAPI(t, store, localGuard(), true)
	requests := 0
	a.registry.cloudTransport = roundTrip(func(*http.Request) (*http.Response, error) {
		requests++
		return reply(http.StatusOK, `{}`), nil
	})
	a.console.cloudTransport = a.registry.cloudTransport
	conns, infos, err := a.registry.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(conns) != 0 || len(infos) != len(rows) || requests != 0 {
		t.Errorf("connectors = %d, infos = %d, requests = %d", len(conns), len(infos), requests)
	}
	for _, info := range infos {
		if !strings.HasPrefix(info.Resource, "bad-") && info.BuildError != credentialUnreadable {
			t.Errorf("%s: %q", info.Resource, info.BuildError)
		}
		if info.BuildError == "" {
			t.Errorf("%s was built", info.Resource)
		}
	}
	// A test of the same rows refuses too.
	for _, row := range rows {
		got := a.call("POST", "/providers/"+row.Provider.Name+"/test", "")
		if got.status != http.StatusBadRequest {
			t.Errorf("%s: test = %d %v", row.Provider.Name, got.status, got.body)
		}
	}
	if requests != 0 {
		t.Errorf("requests = %d", requests)
	}
}

// A cloud provider of the console sends its own credential, whatever token the
// server's environment holds.
func TestCloudProvidersIgnoreTheServerEnvironment(t *testing.T) {
	const serverToken = "server-token-made-up"
	for _, name := range []string{"AWS_BEARER_TOKEN_BEDROCK", "OPENAI_API_KEY", "OPENAI_ORG_ID", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		t.Setenv(name, serverToken)
	}
	t.Setenv("OPENAI_CUSTOM_HEADERS", "X-Server: "+serverToken)
	t.Setenv("ANTHROPIC_CUSTOM_HEADERS", "X-Server: "+serverToken)
	a := newConsoleAPI(t, newMemConsole(), localGuard(), true)
	fake := &fakeClouds{}
	var mu sync.Mutex
	var sent []string
	record := roundTrip(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		for name, values := range r.Header {
			sent = append(sent, name+": "+strings.Join(values, ","))
		}
		mu.Unlock()
		return fake.RoundTrip(r)
	})
	a.registry.cloudTransport, a.console.cloudTransport = record, record
	a.want(a.call("POST", "/providers", `{"name":"b","preset":"bedrock","bedrock":{"region":"us-east-1"},`+awsKeyBody+`}`), 201, "")
	a.want(a.call("POST", "/providers", `{"name":"g","preset":"vertexai","vertexai":{"location":"global"},`+accountBody(t, nil)+`}`), 201, "")
	a.reload()
	for name, models := range map[string][2]string{"bedrock:b": {"amazon.nova-pro-v1:0", "anthropic.claude-v1:0"}, "vertexai:g": {"google/gemini", "claude-x"}} {
		conn, ok := a.router.Connector(inferencegw.ProviderName(name))
		if !ok {
			t.Fatalf("no connector %s", name)
		}
		callBoth(t.Context(), conn, models[0], models[1])
	}
	all := strings.Join(sent, "\n")
	if strings.Contains(all, serverToken) || !strings.Contains(all, "Credential="+markerKeyID+"/") {
		t.Errorf("headers sent:\n%s", all)
	}

	// The same for a compatible endpoint, whose address the admin chose.
	var compatibleSent strings.Builder
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		_ = r.Header.Write(&compatibleSent)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(server.Close)
	a.want(a.call("POST", "/providers", `{"name":"c","preset":"compatible","apis":["chatCompletions","messages"],"base_url":"`+
		server.URL+`/v1","headers":[{"name":"X-Team","value":"blue"}]}`), 201, "")
	a.reload()
	conn, ok := a.router.Connector("compatible:c")
	if !ok {
		t.Fatal("no connector")
	}
	callBoth(t.Context(), conn, "m", "claude-x")
	mu.Lock()
	defer mu.Unlock()
	if got := compatibleSent.String(); strings.Contains(got, serverToken) || !strings.Contains(got, "X-Team: blue") {
		t.Errorf("headers sent:\n%s", got)
	}
}

func TestExtraHeadersAreSentByTheTest(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("X-Team"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"m"}]}`)
	}))
	t.Cleanup(server.Close)
	a := newConsoleAPI(t, newMemConsole(), localGuard(), true)
	name := "h-" + uuid.NewString()[:8]
	endpoint := `"preset":"compatible","base_url":"` + server.URL + `/v1","headers":[{"name":"X-Team","value":"blue"}]`
	a.want(a.call("POST", "/providers/test", `{`+endpoint+`}`), 200, "")
	a.want(a.call("POST", "/providers", `{"name":"`+name+`","apis":["chatCompletions"],`+endpoint+`}`), 201, "")
	a.want(a.call("POST", "/providers/"+name+"/test", ""), 200, "")
	a.reload()
	mu.Lock()
	defer mu.Unlock()
	if len(seen) < 3 || slices.ContainsFunc(seen, func(s string) bool { return !strings.HasSuffix(s, " blue") }) {
		t.Errorf("requests = %v", seen)
	}
}

func TestCloudTestOfARefusedRole(t *testing.T) {
	a := newConsoleAPI(t, newMemConsole(), localGuard(), true)
	var hosts []string
	a.console.cloudTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		hosts = append(hosts, r.URL.Host)
		return reply(http.StatusForbidden, `<ErrorResponse><Error><Code>AccessDenied</Code><Message>`+markerKeyID+`</Message></Error></ErrorResponse>`), nil
	})
	got := a.want(a.call("POST", "/providers/test", `{"preset":"bedrock","bedrock":{"region":"eu-west-1",`+
		`"assume_role_arn":"arn:aws:iam::123456789012:role/made-up"},`+awsKeyBody+`}`), 200, "")
	if got.data["result"] != "key_refused" || !slices.Equal(hosts, []string{"sts.eu-west-1.amazonaws.com"}) {
		t.Errorf("test = %v, hosts = %v", got.data, hosts)
	}
}

func TestPostgres_ConsoleHeaderValueChange(t *testing.T) {
	store, pool := testStore(t)
	ctx := context.Background()
	name := "test-" + uuid.NewString()[:8]
	actor := Actor{ID: "user-1", TenantID: "tenant-" + uuid.NewString()[:8]}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM inference_providers WHERE name = $1`, name)
		_, _ = pool.Exec(ctx, `DELETE FROM event_outbox WHERE tenant_id = $1`, actor.TenantID)
	})
	value := "first-value"
	row := consoleRow(name, "")
	row.Provider.Spec.Compatible.Headers = []ip.Header{{Name: "x-team", Value: &value}}
	if _, err := store.Create(ctx, actor, row); err != nil {
		t.Fatal(err)
	}
	updated, err := store.Update(ctx, actor, name, 1, func(st Stored) (Change, error) {
		spec := st.Provider.Spec
		next := "second-value"
		spec.Compatible = &ip.Compatible{BaseURL: spec.Compatible.BaseURL, APIs: spec.Compatible.APIs,
			Headers: []ip.Header{{Name: "x-team", Value: &next}}}
		return Change{Spec: spec, Enabled: true}, nil
	})
	if err != nil || updated.Generation != 2 {
		t.Fatalf("update = %+v, %v", updated, err)
	}
	types, envelopes := outbox(t, pool, name)
	if !slices.Equal(types, []events.Type{events.ProviderCreated, events.ProviderUpdated}) ||
		!strings.Contains(envelopes, "x-team") || strings.Contains(envelopes, "-value") {
		t.Errorf("events = %v %s", types, envelopes)
	}
}

// The migration lets a row have each cloud preset.
func TestPostgres_ConsoleCloudRows(t *testing.T) {
	store, pool := testStore(t)
	ctx := context.Background()
	actor := Actor{ID: "user-1", TenantID: "tenant-" + uuid.NewString()[:8]}
	for preset, spec := range map[string]ip.Spec{
		inferencegw.PresetBedrock:  {Bedrock: &ip.Bedrock{Region: "us-east-1"}},
		inferencegw.PresetVertexAI: {VertexAI: &ip.VertexAI{ProjectID: "made-up-project", Location: "us-central1"}},
		inferencegw.PresetAzure:    {Azure: &ip.Azure{Endpoint: "https://a.test", APIVersion: "v1"}},
	} {
		name := "test-" + uuid.NewString()[:8]
		t.Cleanup(func() {
			_, _ = pool.Exec(ctx, `DELETE FROM inference_providers WHERE name = $1`, name)
			_, _ = pool.Exec(ctx, `DELETE FROM event_outbox WHERE tenant_id = $1`, actor.TenantID)
		})
		if _, err := store.Create(ctx, actor, cloudRow(t, name, preset, spec, "made-up")); err != nil {
			t.Fatalf("%s: %v", preset, err)
		}
		got, err := store.Get(ctx, name)
		if err != nil || got.Preset != preset || got.Provider.ProviderName() != preset+":"+name {
			t.Errorf("%s: %+v, %v", preset, got, err)
		}
		if err := store.Remove(ctx, actor, name); err != nil {
			t.Errorf("%s: %v", preset, err)
		}
	}
}
