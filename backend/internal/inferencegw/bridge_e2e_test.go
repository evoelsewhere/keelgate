package inferencegw_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/compatible"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

const (
	halfChat = `data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"half an answer to the question"}}]}` + "\n\n"
	halfCall = `data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"t1","type":"function","function":{"name":"sh","arguments":""}}]}}]}` + "\n\n" +
		`data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"command\":\"cat a long name"}}]}}]}` + "\n\n"
	messagesHead = "event: message_start\n" +
		`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":3,"output_tokens":0}}}` + "\n\n"
	halfMessages = messagesHead +
		"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
		"event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"half an answer to the question"}}` + "\n\n"
	halfToolUse = messagesHead +
		"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"t1","name":"sh","input":{}}}` + "\n\n" +
		"event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"command\":\"cat a long name"}}` + "\n\n"
)

// gatewayTo is a gateway whose one model listed/m goes to an endpoint at address
// that has one API and answers with handler, and the usage rows it writes.
func gatewayTo(t *testing.T, address string, served ip.API, handler http.HandlerFunc) (http.Handler, *usageSink) {
	t.Helper()
	return gatewayOver(t, address, served, inferencegw.DefaultMaxSilence, handler)
}

// gatewayOver is gatewayTo with one route for each handler, in this order.
func gatewayOver(t *testing.T, address string, served ip.API, maxSilence time.Duration, handlers ...http.HandlerFunc) (http.Handler, *usageSink) {
	t.Helper()
	logger := logging.NewLoggerWithOutput(io.Discard)
	connectors := map[inferencegw.ProviderName]inferencegw.ProviderConnector{}
	var routes []inferencegw.VirtualModelRoute
	for i, handler := range handlers {
		stub := httptest.NewServer(handler)
		t.Cleanup(stub.Close)
		target, err := url.Parse(stub.URL)
		if err != nil {
			t.Fatal(err)
		}
		provider := inferencegw.ProviderName(fmt.Sprintf("compatible:listed-%d", i+1))
		conn, err := compatible.New(compatible.Config{BaseURL: address, APIKey: "k-made-up", APIs: []ip.API{served}, Transport: &toStub{stub: target}}, provider, logger)
		if err != nil {
			t.Fatal(err)
		}
		connectors[provider] = conn
		routes = append(routes, inferencegw.VirtualModelRoute{Provider: provider, ModelID: "m-1", Priority: i + 1, Enabled: true})
	}
	router := inferencegw.NewRoutingEngine(connectors, nil, nil)
	inferencegw.LoadTestCatalog(router, []inferencegw.VirtualModel{{
		Family: "listed", Name: "m", Enabled: true, Strategy: inferencegw.VirtualStrategyPriority, Routes: routes,
	}})
	usage := &usageSink{}
	svc := inferencegw.NewService(allowAll{}, router, inferencegw.NewStaticPricingCache(nil), usage, nil, logger).WithMaxSilence(maxSilence)
	mux := api.NewMux(context.Background(), logger)
	mux.SetBasePath("/v1")
	inferencegw.NewController(context.Background(), svc, nil, nil, "/v1", tokentest.Blocklist{}, nil, logger).Boot(mux)
	return mux, usage
}

// only is the one row of a call. A stream that fails is recorded after its
// client has the error.
func (u *usageSink) only(t *testing.T) inferencegw.InferenceUsageRecord {
	t.Helper()
	for until := time.Now().Add(10 * time.Second); time.Now().Before(until); time.Sleep(time.Millisecond) {
		u.mu.Lock()
		rows := slices.Clone(u.rows)
		u.mu.Unlock()
		if len(rows) > 0 {
			return rows[0]
		}
	}
	t.Fatal("the call left no usage row")
	return inferencegw.InferenceUsageRecord{}
}

// onWrite calls then after a write that holds text.
type onWrite struct {
	*httptest.ResponseRecorder
	text string
	then func()
}

func (w onWrite) Write(b []byte) (int, error) {
	n, err := w.ResponseRecorder.Write(b)
	if strings.Contains(string(b), w.text) {
		w.then()
	}
	return n, err
}

// post sends body to path as a signed-in person and returns the answer. The
// person leaves when the answer shows leaveAt, unless that is empty.
func post(t *testing.T, gateway http.Handler, path, body, leaveAt string) string {
	t.Helper()
	ctx, leave := context.WithTimeout(token.WithClaims(t.Context(), &token.PlatformClaims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "user-1"},
		Keelgate:         token.KeelgateClaims{TenantID: "tenant-1", PrincipalType: token.PrincipalTypeHuman},
	}), 20*time.Second)
	defer leave()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer platform-token")
	rec := httptest.NewRecorder()
	if leaveAt == "" {
		gateway.ServeHTTP(rec, req)
	} else {
		gateway.ServeHTTP(onWrite{rec, leaveAt, leave}, req)
	}
	return rec.Body.String()
}

// deltas are the pieces of the events of one type, as the client reads them.
func deltas(t *testing.T, stream, event string) string {
	t.Helper()
	var sb strings.Builder
	for line := range strings.Lines(stream) {
		data, ok := strings.CutPrefix(strings.TrimSpace(line), "data: ")
		if !ok || data == "[DONE]" {
			continue
		}
		var ev struct{ Type, Delta string }
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			t.Fatalf("%s: %v", data, err)
		}
		if ev.Type == event {
			sb.WriteString(ev.Delta)
		}
	}
	return sb.String()
}

// A call that showed output and did not finish is charged an estimate, whatever
// API the client and the provider speak.
func TestAnUnfinishedCallIsCharged(t *testing.T) {
	const (
		text = "half an answer"
		args = "cat a long name"
	)
	const chat = `{"model":"listed/m","stream":true,"messages":[{"role":"user","content":"a short question"}]}`
	const responses = `{"model":"listed/m","stream":true,"input":"a short question"}`
	for name, tc := range map[string]struct {
		served           ip.API
		path, body       string
		half, shows      string
		event, delivered string
	}{
		"chat":                             {ip.APIChatCompletions, "/v1/chat/completions", chat, halfChat, text, "", ""},
		"responses over chat":              {ip.APIChatCompletions, "/v1/responses", responses, halfChat, text, "response.output_text.delta", "half an answer to the question"},
		"a tool call over chat":            {ip.APIChatCompletions, "/v1/responses", responses, halfCall, args, "response.function_call_arguments.delta", `{"command":"cat a long name`},
		"responses over messages":          {ip.APIMessages, "/v1/responses", responses, halfMessages, text, "response.output_text.delta", "half an answer to the question"},
		"a tool call over messages":        {ip.APIMessages, "/v1/responses", responses, halfToolUse, args, "response.function_call_arguments.delta", `{"command":"cat a long name`},
		"chat completions over messages":   {ip.APIMessages, "/v1/chat/completions", chat, halfMessages, text, "", ""},
		"tool call in chat over messages":  {ip.APIMessages, "/v1/chat/completions", chat, halfToolUse, args, "", ""},
		"tool call in chat over chat only": {ip.APIChatCompletions, "/v1/chat/completions", chat, halfCall, args, "", ""},
	} {
		for ending, end := range map[string]struct {
			leaveAt string
			serve   func(*http.Request)
			status  inferencegw.UsageStatus
		}{
			"the provider cuts it": {"", func(*http.Request) { panic(http.ErrAbortHandler) }, inferencegw.UsageStatusProviderError},
			"the client leaves":    {tc.shows, func(r *http.Request) { <-r.Context().Done() }, inferencegw.UsageStatusCanceled},
			"the provider ends it": {"", func(*http.Request) {}, inferencegw.UsageStatusProviderError},
		} {
			t.Run(name+"/"+ending, func(t *testing.T) {
				gateway, usage := gatewayTo(t, "https://api.example.com/v1", tc.served, func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.ReadAll(r.Body)
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, tc.half)
					_ = http.NewResponseController(w).Flush()
					end.serve(r)
				})

				answer := post(t, gateway, tc.path, tc.body, end.leaveAt)

				row := usage.only(t)
				if row.CompletionTokens < 6 || row.PromptTokens < 3 {
					t.Errorf("recorded %d in and %d out, want an estimate of both", row.PromptTokens, row.CompletionTokens)
				}
				if tc.path == "/v1/responses" {
					if row.Status != end.status {
						t.Errorf("status = %s, want %s", row.Status, end.status)
					}
					if got := deltas(t, answer, tc.event); got != tc.delivered {
						t.Errorf("the client read %q, want %q", got, tc.delivered)
					}
					if failed := strings.Contains(answer, `"response.failed"`); end.leaveAt == "" && !failed {
						t.Errorf("the client is not told that the answer broke off: %s", answer)
					}
				}
			})
		}
	}
}

// A turn as a client of the Responses API makes it: it keeps the items that are
// done and gives them back with the result of the call.
func TestResponsesOverChat_GivesReasoningBack(t *testing.T) {
	const reasoned = `data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":null,"reasoning_content":"I should "}}]}` + "\n\n" +
		`data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{"reasoning_content":"list the files."}}]}` + "\n\n" +
		`data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"t1","type":"function","function":{"name":"sh","arguments":"{}"}}]}}]}` + "\n\n" +
		`data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}` + "\n\n" +
		`data: {"id":"c1","model":"m","choices":[],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}` + "\n\ndata: [DONE]\n\n"
	first, _ := gatewayTo(t, "https://api.deepseek.com", ip.APIChatCompletions, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, reasoned)
	})
	answer := post(t, first, "/v1/responses", `{"model":"listed/m","stream":true,"input":"what is here?"}`, "")

	if got := deltas(t, answer, "response.reasoning_text.delta"); got != "I should list the files." {
		t.Errorf("the client read the reasoning %q", got)
	}
	history := []json.RawMessage{json.RawMessage(`{"type":"message","role":"user","content":"what is here?"}`)}
	for line := range strings.Lines(answer) {
		var ev struct {
			Type string
			Item json.RawMessage
		}
		if data, ok := strings.CutPrefix(line, "data: {"); ok && json.Unmarshal([]byte("{"+data), &ev) == nil && ev.Type == "response.output_item.done" {
			history = append(history, ev.Item)
		}
	}
	if len(history) != 4 {
		t.Fatalf("the client has %d items, want the question, the reasoning, the empty message and the call: %s", len(history), answer)
	}
	history = append(history, json.RawMessage(`{"type":"function_call_output","call_id":"t1","output":"a.txt"}`))
	next, err := json.Marshal(map[string]any{"model": "listed/m", "stream": true, "input": history})
	if err != nil {
		t.Fatal(err)
	}

	type message struct {
		Role      string            `json:"role"`
		Content   any               `json:"content"`
		Reasoning string            `json:"reasoning_content"`
		ToolCalls []json.RawMessage `json:"tool_calls"`
	}
	for name, tc := range map[string]struct {
		address string
		served  ip.API
		stream  string
		want    []message
	}{
		"an endpoint that wants it": {"https://api.deepseek.com", ip.APIChatCompletions, stubChat, []message{
			{Role: "user", Content: "what is here?"},
			{Role: "assistant", Content: "", Reasoning: "I should list the files.", ToolCalls: make([]json.RawMessage, 1)},
			{Role: "tool", Content: "a.txt"},
		}},
		"an endpoint that refuses it": {"https://api.example.com/v1", ip.APIChatCompletions, stubChat, []message{
			{Role: "user", Content: "what is here?"}, {Role: "assistant", Content: ""},
			{Role: "assistant", ToolCalls: make([]json.RawMessage, 1)}, {Role: "tool", Content: "a.txt"},
		}},
		"an endpoint with a Responses API": {"https://api.example.com/v1", ip.APIResponses, stubResponses, nil},
	} {
		t.Run(name, func(t *testing.T) {
			var sent string
			gateway, _ := gatewayTo(t, tc.address, tc.served, func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				sent = string(body)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.stream)
			})
			if got := post(t, gateway, "/v1/responses", string(next), ""); !strings.Contains(got, "response.completed") {
				t.Fatalf("the second request of the turn failed: %s", got)
			}
			if tc.want == nil {
				if strings.Contains(sent, `"reasoning"`) || !strings.Contains(sent, `"function_call_output"`) {
					t.Errorf("sent %s, want the history without the reasoning item", sent)
				}
				return
			}
			var req struct{ Messages []message }
			if err := json.Unmarshal([]byte(sent), &req); err != nil {
				t.Fatal(err)
			}
			if len(req.Messages) != len(tc.want) {
				t.Fatalf("sent %s", sent)
			}
			for i, want := range tc.want {
				got := req.Messages[i]
				if got.Role != want.Role || got.Content != want.Content || got.Reasoning != want.Reasoning || len(got.ToolCalls) != len(want.ToolCalls) {
					t.Errorf("message %d = %+v, want %+v", i, got, want)
				}
			}
		})
	}
}
