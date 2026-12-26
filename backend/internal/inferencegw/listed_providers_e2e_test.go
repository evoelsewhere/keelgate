package inferencegw_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/compatible"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

// toStub sends every request to stub and keeps the address it was meant for.
type toStub struct {
	stub *url.URL
	seen []upstreamCall
}

type upstreamCall struct {
	url    string
	header http.Header
	body   string
}

func (s *toStub) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
	}
	s.seen = append(s.seen, upstreamCall{r.URL.String(), r.Header.Clone(), string(body)})
	out := r.Clone(r.Context())
	out.URL.Scheme, out.URL.Host, out.Host = s.stub.Scheme, s.stub.Host, s.stub.Host
	out.Body = io.NopCloser(strings.NewReader(string(body)))
	return http.DefaultTransport.RoundTrip(out)
}

const (
	stubChat = `data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"hmm","content":"pong"},"finish_reason":"stop"}]}` + "\n\n" +
		`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}` + "\n\ndata: [DONE]\n\n"
	stubResponses = "event: response.output_text.delta\n" +
		`data: {"type":"response.output_text.delta","sequence_number":1,"item_id":"m1","output_index":0,"content_index":0,"delta":"pong"}` + "\n\n" +
		"event: response.completed\n" +
		`data: {"type":"response.completed","sequence_number":2,"response":{"id":"r1","object":"response","created_at":1,"model":"m","status":"completed","output":[],"usage":{"input_tokens":3,"output_tokens":1,"total_tokens":4}}}` + "\n\n"
	stubMessages = "event: message_start\n" +
		`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":3,"output_tokens":0}}}` + "\n\n" +
		"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
		"event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pong"}}` + "\n\n" +
		"event: content_block_stop\n" + `data: {"type":"content_block_stop","index":0}` + "\n\n" +
		"event: message_delta\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":1}}` + "\n\n" +
		"event: message_stop\n" + `data: {"type":"message_stop"}` + "\n\n"
)

// callListed sends body to path of the gateway, whose one provider is at address and
// serves served, and returns the answer and the call the provider got.
func callListed(t *testing.T, address string, served ip.API, path, body string) (string, upstreamCall) {
	t.Helper()
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m-1","object":"model","created":1,"owned_by":"o"}]}`)
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			_, _ = io.WriteString(w, stubChat)
		case strings.HasSuffix(r.URL.Path, "/responses"):
			_, _ = io.WriteString(w, stubResponses)
		case strings.HasSuffix(r.URL.Path, "/messages"):
			_, _ = io.WriteString(w, stubMessages)
		case strings.HasSuffix(r.URL.Path, ":streamGenerateContent"):
			_, _ = io.WriteString(w, `data: {"candidates":[{"content":{"parts":[{"text":"pong"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1}}`+"\n\n")
		}
	}))
	t.Cleanup(stub.Close)
	target, err := url.Parse(stub.URL)
	if err != nil {
		t.Fatal(err)
	}
	wire := &toStub{stub: target}
	logger := logging.NewLoggerWithOutput(io.Discard)
	const provider = "compatible:listed"
	conn, err := compatible.New(compatible.Config{
		BaseURL: address, APIKey: "k-made-up", APIs: []ip.API{served}, Transport: wire, HideErrorBodies: true,
	}, provider, logger)
	if err != nil {
		t.Fatal(err)
	}
	router := inferencegw.NewRoutingEngine(map[inferencegw.ProviderName]inferencegw.ProviderConnector{provider: conn}, nil, nil)
	inferencegw.LoadTestCatalog(router, []inferencegw.VirtualModel{{
		Family: "listed", Name: "m", Enabled: true, Strategy: inferencegw.VirtualStrategyPriority,
		Routes: []inferencegw.VirtualModelRoute{{Provider: provider, ModelID: "m-1", Priority: 1, Enabled: true}},
	}})
	usage := &usageSink{}
	svc := inferencegw.NewService(allowAll{}, router, inferencegw.NewStaticPricingCache(nil), usage, nil, logger)
	mux := api.NewMux(context.Background(), logger)
	mux.SetBasePath("/v1")
	inferencegw.NewController(context.Background(), svc, nil, nil, "/v1", tokentest.Blocklist{}, nil, logger).Boot(mux)

	method := http.MethodPost
	if body == "" {
		method = http.MethodGet
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer platform-token")
	req = req.WithContext(token.WithClaims(req.Context(), &token.PlatformClaims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
		Keelgate:         token.KeelgateClaims{TenantID: "tenant-1", PrincipalType: token.PrincipalTypeHuman},
	}))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(wire.seen) != 1 {
		t.Fatalf("status = %d, %d upstream calls: %s", rec.Code, len(wire.seen), rec.Body)
	}
	return rec.Body.String(), wire.seen[0]
}

// TestListedProvidersAnswer calls one provider of each API that Add provider
// lists, at its listed address, through the gateway's own routes.
func TestListedProvidersAnswer(t *testing.T) {
	const chat = `{"model":"listed/m","stream":true,"messages":[{"role":"user","content":"ping"}]}`
	for name, tc := range map[string]struct {
		address, path, body, want string
		served                    ip.API
	}{
		"deepseek":    {"https://api.deepseek.com", "/v1/chat/completions", chat, "https://api.deepseek.com/chat/completions", ip.APIChatCompletions},
		"concentrate": {"https://api.concentrate.ai/v1", "/v1/responses", `{"model":"listed/m","stream":true,"input":"ping"}`, "https://api.concentrate.ai/v1/responses", ip.APIResponses},
		"minimax":     {"https://api.minimax.io/anthropic/v1", "/v1/messages", `{"model":"listed/m","stream":true,"max_tokens":9,"messages":[{"role":"user","content":"ping"}]}`, "https://api.minimax.io/anthropic/v1/messages", ip.APIMessages},
		"vertexai":    {"https://aiplatform.googleapis.com/v1/publishers/google", "/v1/chat/completions", chat, "https://aiplatform.googleapis.com/v1/publishers/google/models/m-1:streamGenerateContent?alt=sse", ip.APIGenerateContent},
		"googlegenai": {"https://generativelanguage.googleapis.com/v1beta", "/v1/responses", `{"model":"listed/m","stream":true,"input":"ping"}`, "https://generativelanguage.googleapis.com/v1beta/models/m-1:streamGenerateContent?alt=sse", ip.APIGenerateContent},
	} {
		t.Run(name, func(t *testing.T) {
			answer, got := callListed(t, tc.address, tc.served, tc.path, tc.body)
			if !strings.Contains(answer, "pong") {
				t.Errorf("answer = %s", answer)
			}
			if got.url != tc.want {
				t.Errorf("called %s, want %s", got.url, tc.want)
			}
			key, bearer := got.header.Get("X-Api-Key"), got.header.Get("Authorization")
			switch tc.served {
			case ip.APIMessages:
				key, bearer = bearer, "Bearer "+key
			case ip.APIGenerateContent:
				key, bearer = bearer, "Bearer "+got.header.Get("X-Goog-Api-Key")
			}
			if bearer != "Bearer k-made-up" || key != "" {
				t.Errorf("credentials = %v", got.header)
			}
			if !strings.Contains(got.body, `"model":"m-1"`) && tc.served != ip.APIGenerateContent {
				t.Errorf("body = %s", got.body)
			}
		})
	}
}

// A harness has to know which models want their reasoning back: it sends none of its own accord.
func TestModelsSayThatTheyWantTheirReasoning(t *testing.T) {
	for address, want := range map[string]bool{
		"https://api.xiaomimimo.com/v1": true, "https://token-plan-cn.xiaomimimo.com/v1": true, "https://api.groq.com/openai/v1": false,
	} {
		answer, _ := callListed(t, address, ip.APIChatCompletions, "/v1/models", "")
		if !strings.Contains(answer, `"id":"listed/m"`) || strings.Contains(answer, `"wants_reasoning":true`) != want {
			t.Errorf("%s: wants_reasoning = %v, want %v: %s", address, !want, want, answer)
		}
	}
}

// TestReasoningGoesBackToProvidersThatWantIt covers a tool call after thinking.
// Some providers refuse the next request without the reasoning, others refuse
// the field.
func TestReasoningGoesBackToProvidersThatWantIt(t *testing.T) {
	const body = `{"model":"listed/m","stream":true,"messages":[
		{"role":"user","content":"ping","reasoning_content":"not the assistant's"},
		{"role":"assistant","content":null,"reasoning_content":"I need the tool","tool_calls":[{"id":"t1","type":"function","function":{"name":"f","arguments":"{}"}}]},
		{"role":"tool","tool_call_id":"t1","content":"ok"},
		{"role":"assistant","content":"done","reasoning_content":""},
		{"role":"user","content":"again"}]}`
	for address, want := range map[string][]any{
		"https://api.deepseek.com":                               {nil, "I need the tool", nil, "", nil},
		"https://DASHSCOPE-intl.aliyuncs.com/compatible-mode/v1": {nil, "I need the tool", nil, "", nil},
		"https://api.groq.com/openai/v1":                         {nil, nil, nil, nil, nil},
		"https://api.deepseek.com.evil.example/v1":               {nil, nil, nil, nil, nil},
	} {
		answer, got := callListed(t, address, ip.APIChatCompletions, "/v1/chat/completions", body)
		if !strings.Contains(answer, `"reasoning_content":"hmm"`) {
			t.Errorf("%s: the caller lost the reasoning: %s", address, answer)
		}
		var sent struct {
			Messages []map[string]any `json:"messages"`
		}
		if err := json.Unmarshal([]byte(got.body), &sent); err != nil || len(sent.Messages) != len(want) {
			t.Fatalf("%s: sent %s, %v", address, got.body, err)
		}
		for i, m := range sent.Messages {
			if m["reasoning_content"] != want[i] {
				t.Errorf("%s: message %d has reasoning %v, want %v", address, i, m["reasoning_content"], want[i])
			}
		}
	}
}
