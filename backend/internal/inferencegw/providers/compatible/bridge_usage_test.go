package compatible

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openai/openai-go/v3/responses"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// serving is a connector for an endpoint that has one API and gives body to
// every call.
func serving(t *testing.T, api ip.API, contentType, body string) *Connector {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	c, err := New(Config{BaseURL: srv.URL + "/v1", APIKey: "k", APIs: []ip.API{api}}, "p", logging.NewLoggerWithOutput(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// sse is a stream of data lines.
func sse(events ...string) string {
	return "data: " + strings.Join(append(events, "[DONE]"), "\n\ndata: ") + "\n\n"
}

// anthropicSSE is a stream of events that each name their type.
func anthropicSSE(events ...string) string {
	var sb strings.Builder
	for _, e := range events {
		_, rest, _ := strings.Cut(e, `"type":"`)
		kind, _, _ := strings.Cut(rest, `"`)
		sb.WriteString("event: " + kind + "\ndata: " + e + "\n\n")
	}
	return sb.String()
}

// readResponses reads a stream to its end.
func readResponses(t *testing.T, c *Connector) (events []inferencegw.ResponsesStreamResult) {
	t.Helper()
	stream, err := c.ResponsesStream(t.Context(), responsesParams())
	if err != nil {
		t.Fatal(err)
	}
	for e := range stream {
		events = append(events, e)
	}
	return events
}

// terminal is the response.completed event of a stream.
func terminal(t *testing.T, events []inferencegw.ResponsesStreamResult) inferencegw.ResponsesStreamResult {
	t.Helper()
	for _, e := range events {
		if e.Event.Type == "response.completed" {
			return e
		}
	}
	t.Fatalf("no response.completed in %d events", len(events))
	return inferencegw.ResponsesStreamResult{}
}

const chatUsageJSON = `"usage":{"prompt_tokens":100000,"completion_tokens":10,"total_tokens":100010,
"prompt_tokens_details":{"cached_tokens":99000,"cache_write_tokens":500},"completion_tokens_details":{"reasoning_tokens":7}}`

func oneLine(s string) string { return strings.ReplaceAll(s, "\n", "") }

func checkChatUsage(t *testing.T, u responses.ResponseUsage) {
	t.Helper()
	if u.InputTokens != 100000 || u.OutputTokens != 10 || u.TotalTokens != 100010 ||
		u.InputTokensDetails.CachedTokens != 99000 || u.InputTokensDetails.CacheWriteTokens != 500 || u.OutputTokensDetails.ReasoningTokens != 7 {
		t.Errorf("usage = %d in (%d cached, %d written), %d out (%d reasoning), %d in all, want that of the provider", u.InputTokens,
			u.InputTokensDetails.CachedTokens, u.InputTokensDetails.CacheWriteTokens, u.OutputTokens, u.OutputTokensDetails.ReasoningTokens, u.TotalTokens)
	}
}

func TestResponsesOverChat_KeepTheWholeUsage(t *testing.T) {
	const text = `{"id":"1","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"hello"}}]}`
	const end = `"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]`
	last := oneLine(chatUsageJSON)
	for name, stream := range map[string]string{
		"usage alone at the end":           sse(text, `{"id":"1","model":"m",`+end+`}`, `{"id":"1","model":"m","choices":[],`+last+`}`),
		"usage with the finish":            sse(text, `{"id":"1","model":"m",`+end+`,`+last+`}`),
		"usage so far with every chunk":    sse(text, `{"id":"1","model":"m",`+end+`,"usage":{"prompt_tokens":100000,"completion_tokens":9,"total_tokens":100009}}`, `{"id":"1","model":"m","choices":[{"index":0,"delta":{}}],`+last+`}`),
		"usage with an empty choice after": sse(text, `{"id":"1","model":"m",`+end+`}`, `{"id":"1","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":""}}],`+last+`}`),
	} {
		t.Run(name, func(t *testing.T) {
			c := serving(t, ip.APIChatCompletions, "text/event-stream", stream)
			checkChatUsage(t, terminal(t, readResponses(t, c)).Event.Response.Usage)
		})
	}
	t.Run("without a stream", func(t *testing.T) {
		c := serving(t, ip.APIChatCompletions, "application/json",
			`{"id":"1","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],`+last+`}`)
		got, err := c.Responses(t.Context(), responsesParams())
		if err != nil {
			t.Fatal(err)
		}
		checkChatUsage(t, got.Response.Usage)
	})
}

// Some providers of the Messages API know the counts of the prompt only at the
// end, and send them with message_delta. Every API then counts the same.
func TestBridgesOverMessages_TakeThePromptCountsOfTheEnd(t *testing.T) {
	c := serving(t, ip.APIMessages, "text/event-stream", anthropicSSE(
		`{"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":0,"output_tokens":0}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":100,"cache_read_input_tokens":2000,"cache_creation_input_tokens":300,"output_tokens":10}}`,
		`{"type":"message_stop"}`,
	))

	done := terminal(t, readResponses(t, c))
	if u := done.Event.Response.Usage; u.InputTokens != 2400 || u.InputTokensDetails.CachedTokens != 2000 || done.CacheCreationTokens != 300 {
		t.Errorf("responses: %d in, %d cached, %d written, want 2400, 2000 and 300", u.InputTokens, u.InputTokensDetails.CachedTokens, done.CacheCreationTokens)
	}

	stream, err := c.ChatCompletionStream(t.Context(), chatParams())
	if err != nil {
		t.Fatal(err)
	}
	var last inferencegw.OpenAIStreamResult
	for r := range stream {
		last = r
	}
	if last.Err != nil || last.Chunk == nil {
		t.Fatalf("the chat stream ended with %v", last.Err)
	}
	if u := last.Chunk.Usage; u.PromptTokens != 2400 || u.PromptTokensDetails.CachedTokens != 2000 || last.CacheCreationTokens != 300 {
		t.Errorf("chat: %d in, %d cached, %d written, want 2400, 2000 and 300", u.PromptTokens, u.PromptTokensDetails.CachedTokens, last.CacheCreationTokens)
	}
}
