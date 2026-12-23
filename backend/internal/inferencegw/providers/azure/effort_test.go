package azure

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	anthropicopt "github.com/anthropics/anthropic-sdk-go/option"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// A native messages request keeps its effort and thinking on the way to Azure.
func TestAnthropicMessages_KeepsEffort(t *testing.T) {
	t.Parallel()
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"m","type":"message","role":"assistant","model":"c","content":[],"usage":{}}`))
	}))
	defer srv.Close()

	c, err := New(&Config{Endpoint: srv.URL, APIKey: "k", AnthropicEndpoint: srv.URL}, "azure", logging.NewLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	// The SDK refuses a client that carries only the api-key header.
	client := *c.anthropicClient
	client.Messages = anthropic.NewMessageService(append(client.Options, anthropicopt.WithAPIKey("k"))...)
	c.anthropicClient = &client

	var params anthropic.MessageNewParams
	if err := params.UnmarshalJSON([]byte(`{"model":"claude-opus-4-7","max_tokens":100,
		"output_config":{"effort":"max"},"thinking":{"type":"adaptive","display":"summarized"},
		"messages":[{"role":"user","content":"hi"}]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AnthropicMessages(context.Background(), params); err != nil {
		t.Fatalf("AnthropicMessages: %v", err)
	}
	for _, want := range []string{`"effort":"max"`, `"type":"adaptive"`, `"display":"summarized"`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("upstream body %s lacks %s", body, want)
		}
	}
}
