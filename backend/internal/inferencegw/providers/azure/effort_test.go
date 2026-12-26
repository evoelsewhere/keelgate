package azure

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// A native messages request reaches Azure with the key of the provider, and keeps its effort and
// thinking, with the beta its display value needs. A key in the environment of the gateway is not used.
func TestAnthropicMessages_SendsKeyAndEffort(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "from-the-environment")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "from-the-environment")
	var body []byte
	var header http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		header = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"m","type":"message","role":"assistant","model":"c","content":[],"usage":{}}`))
	}))
	defer srv.Close()

	c, err := New(&Config{Endpoint: srv.URL, APIKey: "k", AnthropicEndpoint: srv.URL}, "azure", logging.NewLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var params anthropic.MessageNewParams
	if err := params.UnmarshalJSON([]byte(`{"model":"claude-opus-4-7","max_tokens":100,
		"output_config":{"effort":"max"},"thinking":{"type":"adaptive","display":"updates"},
		"messages":[{"role":"user","content":"hi"}]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AnthropicMessages(context.Background(), params); err != nil {
		t.Fatalf("AnthropicMessages: %v", err)
	}
	for name, want := range map[string]string{"X-Api-Key": "k", "Api-Key": "k", "Authorization": "", "Anthropic-Beta": "thinking-display-updates-2026-08-18"} {
		if got := header.Get(name); got != want {
			t.Errorf("header %s = %q, want %q", name, got, want)
		}
	}
	header = nil
	events, err := c.AnthropicMessagesStream(context.Background(), params)
	if err != nil {
		t.Fatalf("AnthropicMessagesStream: %v", err)
	}
	for range events { //nolint:revive // the request is what counts
	}
	if got := header.Get("Anthropic-Beta"); got != "thinking-display-updates-2026-08-18" {
		t.Errorf("stream: anthropic-beta = %q", got)
	}
	for _, want := range []string{`"effort":"max"`, `"type":"adaptive"`, `"display":"updates"`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("upstream body %s lacks %s", body, want)
		}
	}
}
