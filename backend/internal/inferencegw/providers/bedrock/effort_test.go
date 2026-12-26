package bedrock

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	anthropicOption "github.com/anthropics/anthropic-sdk-go/option"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// A native messages request keeps its effort and thinking on the way to Bedrock,
// and names the beta its display value needs.
func TestAnthropicMessages_KeepsEffort(t *testing.T) {
	t.Parallel()
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(claudeSSE))
	}))
	defer srv.Close()

	real, err := New(&Config{Region: "us-east-1", AccessKeyID: "id", SecretAccessKey: "secret"}, "bedrock", logging.NewLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	client := *real.anthropicClient
	client.Messages = anthropic.NewMessageService(append(client.Options, anthropicOption.WithBaseURL(srv.URL), anthropicOption.WithMaxRetries(0))...)
	real.anthropicClient = &client

	var params anthropic.MessageNewParams
	if err := params.UnmarshalJSON([]byte(`{"model":"us.anthropic.claude-opus-4-7-v1:0","max_tokens":100,
		"output_config":{"effort":"xhigh"},"thinking":{"type":"adaptive","display":"updates"},
		"messages":[{"role":"user","content":"hi"}]}`)); err != nil {
		t.Fatal(err)
	}
	check := func(call string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", call, err)
		}
		for _, want := range []string{`"effort":"xhigh"`, `"type":"adaptive"`, `"display":"updates"`, `"anthropic_version":"bedrock-`, `"anthropic_beta":["thinking-display-updates-2026-08-18"]`} {
			if !strings.Contains(string(body), want) {
				t.Errorf("%s: upstream body %s lacks %s", call, body, want)
			}
		}
	}
	_, err = real.AnthropicMessages(context.Background(), params)
	check("AnthropicMessages", err)
	events, err := real.AnthropicMessagesStream(context.Background(), params)
	for range events { //nolint:revive // the request is what counts
	}
	check("AnthropicMessagesStream", err)
}
