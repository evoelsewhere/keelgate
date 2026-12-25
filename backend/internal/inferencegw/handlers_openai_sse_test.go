package inferencegw

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	openai "github.com/openai/openai-go/v3"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The SSE serializer builds its own usage shape, so a field the converter
// populates only reaches the client if it is listed here. Clients such as
// ccusage read cached_tokens off the wire; without it they cannot see cache reads at all.
func TestMarshalStreamChunk_CarriesCachedTokens(t *testing.T) {
	data, err := marshalStreamChunk(&openai.ChatCompletionChunk{
		ID:    "chunk-1",
		Model: "claude-sonnet-4-6",
		Usage: openai.CompletionUsage{
			PromptTokens:     11248,
			CompletionTokens: 4,
			TotalTokens:      11252,
			PromptTokensDetails: openai.CompletionUsagePromptTokensDetails{
				CachedTokens: 11246,
			},
		},
	})
	if err != nil {
		t.Fatalf("marshalStreamChunk: %v", err)
	}

	var got struct {
		Usage struct {
			PromptTokens        int64 `json:"prompt_tokens"`
			PromptTokensDetails struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal chunk: %v", err)
	}

	if got.Usage.PromptTokens != 11248 {
		t.Errorf("prompt_tokens = %d, want 11248", got.Usage.PromptTokens)
	}
	if got.Usage.PromptTokensDetails.CachedTokens != 11246 {
		t.Errorf("prompt_tokens_details.cached_tokens = %d, want 11246: %s", got.Usage.PromptTokensDetails.CachedTokens, data)
	}
}

// A turn with no caching must not grow a details object full of zeroes.
func TestMarshalStreamChunk_OmitsEmptyDetails(t *testing.T) {
	data, err := marshalStreamChunk(&openai.ChatCompletionChunk{
		ID:    "chunk-1",
		Model: "gpt-5",
		Usage: openai.CompletionUsage{PromptTokens: 10, CompletionTokens: 2, TotalTokens: 12},
	})
	if err != nil {
		t.Fatalf("marshalStreamChunk: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal chunk: %v", err)
	}
	usage, _ := got["usage"].(map[string]any)
	if _, present := usage["prompt_tokens_details"]; present {
		t.Errorf("expected no prompt_tokens_details without cache reads: %s", data)
	}
}

// streamedChat posts a streaming chat request to the handler over a provider
// that sends chunks, and returns the data of each event.
func streamedChat(t *testing.T, request string, chunks ...string) []string {
	t.Helper()
	connector := &scriptedConnector{}
	for _, raw := range chunks {
		connector.chat = append(connector.chat, chatChunk(t, raw))
	}
	c := &Controller{svc: newAccountingFixture(connector).svc, logger: logging.NewLoggerWithOutput(io.Discard)}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/chat/completions", strings.NewReader(request)).WithContext(ctxWithClaims(t))

	c.handleChatCompletions(w, req)

	var events []string
	for line := range strings.SplitSeq(w.Body.String(), "\n") {
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			events = append(events, data)
		}
	}
	return events
}

const (
	answerChunk = `{"id":"1","choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`
	usageChunk  = `{"id":"1","choices":[],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`
)

func TestChatStream_UsageOnlyWhenTheClientAskedForIt(t *testing.T) {
	events := streamedChat(t, `{"model":"a/m","stream":true,"messages":[]}`, answerChunk, usageChunk)

	if len(events) != 2 || events[1] != "[DONE]" {
		t.Fatalf("events = %v, want the answer and [DONE]", events)
	}
	if strings.Contains(events[0], "usage") || strings.Contains(events[0], `"choices":[]`) {
		t.Errorf("chunk = %s, want choices and no usage", events[0])
	}

	events = streamedChat(t, `{"model":"a/m","stream":true,"stream_options":{"include_usage":true},"messages":[]}`, answerChunk, usageChunk)

	if len(events) != 3 || !strings.Contains(events[1], `"total_tokens":7`) || events[2] != "[DONE]" {
		t.Errorf("events = %v, want the usage chunk before [DONE]", events)
	}
}

func TestChatStream_PassesOnRefusalReasoningAndLogprobs(t *testing.T) {
	events := streamedChat(t, `{"model":"a/m","stream":true,"messages":[]}`,
		`{"id":"1","choices":[{"index":0,"delta":{"reasoning_content":"because"}}]}`,
		`{"id":"1","choices":[{"index":0,"delta":{"reasoning":"so"}}]}`,
		`{"id":"1","choices":[{"index":0,"delta":{"refusal":"I cannot help."},"logprobs":{"content":[{"token":"I","logprob":-0.5,"bytes":[73],"top_logprobs":[]}],"refusal":null},"finish_reason":"stop"}]}`,
	)

	all := strings.Join(events, "\n")
	for _, want := range []string{`"reasoning_content":"because"`, `"reasoning":"so"`, `"refusal":"I cannot help."`, `"logprob":-0.5`} {
		if !strings.Contains(all, want) {
			t.Errorf("the stream lacks %s:\n%s", want, all)
		}
	}
	if strings.Contains(events[0], "logprobs") || strings.Contains(events[0], "refusal") {
		t.Errorf("chunk = %s, want no empty fields", events[0])
	}
}

func TestChatStream_AsksForUsageAndKeepsTheClientsStreamOptions(t *testing.T) {
	connector := &scriptedConnector{chat: []OpenAIStreamResult{chatChunk(t, answerChunk)}}

	chunks, err := newAccountingFixture(connector).svc.ChatCompletionStream(ctxWithClaims(t), openai.ChatCompletionNewParams{
		Model:         "a/m",
		StreamOptions: openai.ChatCompletionStreamOptionsParam{IncludeObfuscation: openai.Bool(false)},
	})
	if err != nil {
		t.Fatal(err)
	}
	for range chunks {
	}

	got := connector.sentChat.StreamOptions
	if !got.IncludeUsage.Value || !got.IncludeObfuscation.Valid() || got.IncludeObfuscation.Value {
		t.Errorf("stream_options sent = %+v, want include_usage with the client's include_obfuscation", got)
	}
}
