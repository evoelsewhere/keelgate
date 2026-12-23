package compatible

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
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
