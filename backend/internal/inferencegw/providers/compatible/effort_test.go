package compatible

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"

	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// A request that stays in its own API keeps its effort on the way to the endpoint.
func TestPassThroughKeepsEffort(t *testing.T) {
	t.Parallel()
	bodies := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies[r.URL.Path] = string(b)
		// The answer is not the point: the request is recorded.
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	c, err := New(Config{BaseURL: srv.URL + "/v1", APIKey: "k", APIs: []ip.API{ip.APIMessages, ip.APIChatCompletions, ip.APIResponses}},
		"compatible:x", logging.NewLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()

	var message anthropic.MessageNewParams
	var chat openai.ChatCompletionNewParams
	var response responses.ResponseNewParams
	for _, err := range []error{
		message.UnmarshalJSON([]byte(`{"model":"claude-opus-4-7","max_tokens":10,"output_config":{"effort":"max"},"thinking":{"type":"adaptive","display":"summarized"},"messages":[{"role":"user","content":"hi"}]}`)),
		chat.UnmarshalJSON([]byte(`{"model":"gpt-5","reasoning_effort":"minimal","messages":[{"role":"user","content":"hi"}]}`)),
		response.UnmarshalJSON([]byte(`{"model":"gpt-5","reasoning":{"effort":"xhigh"},"input":"hi"}`)),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	_, _ = c.AnthropicMessages(ctx, message)
	_, _ = c.ChatCompletion(ctx, chat)
	_, _ = c.Responses(ctx, response)

	for path, wants := range map[string][]string{
		"/v1/messages":         {`"effort":"max"`, `"type":"adaptive"`, `"display":"summarized"`},
		"/v1/chat/completions": {`"reasoning_effort":"minimal"`},
		"/v1/responses":        {`"reasoning":{"effort":"xhigh"}`},
	} {
		for _, want := range wants {
			if !strings.Contains(bodies[path], want) {
				t.Errorf("%s body %q lacks %s", path, bodies[path], want)
			}
		}
	}
}

// The beta of a display value is added to the betas configured for the
// endpoint, and a request that needs none carries only those.
func TestMessagesNameTheirBeta(t *testing.T) {
	t.Parallel()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Values("anthropic-beta")
		// The answer is not the point: the request is recorded.
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	c, err := New(Config{
		BaseURL: srv.URL + "/v1", APIKey: "k", APIs: []ip.API{ip.APIMessages}, Headers: map[string]string{"anthropic-beta": "tools-1"},
	}, "compatible:x", logging.NewLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for display, want := range map[string][]string{
		"updates": {"tools-1", "thinking-display-updates-2026-08-18"},
		"omitted": {"tools-1"},
	} {
		var params anthropic.MessageNewParams
		if err := params.UnmarshalJSON([]byte(`{"model":"claude-sonnet-5-6","max_tokens":10,"thinking":{"type":"adaptive","display":"` + display + `"},"messages":[{"role":"user","content":"hi"}]}`)); err != nil {
			t.Fatal(err)
		}
		got = nil
		_, _ = c.AnthropicMessages(context.Background(), params)
		if !slices.Equal(got, want) {
			t.Errorf("%s: anthropic-beta = %v, want %v", display, got, want)
		}
		got = nil
		events, _ := c.AnthropicMessagesStream(context.Background(), params)
		for range events { //nolint:revive // the request is what counts
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s, stream: anthropic-beta = %v, want %v", display, got, want)
		}
	}
}
