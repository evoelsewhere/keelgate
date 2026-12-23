package vertexai

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	anthropicopt "github.com/anthropics/anthropic-sdk-go/option"
	anthropicvertex "github.com/anthropics/anthropic-sdk-go/vertex"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// A native messages request keeps its effort and thinking on the way to Vertex.
func TestAnthropicMessages_KeepsEffort(t *testing.T) {
	t.Parallel()
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"c\",\"content\":[],\"usage\":{}}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer srv.Close()

	creds := &google.Credentials{ProjectID: "p", TokenSource: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "t"})}
	client := anthropic.NewClient(
		anthropicvertex.WithCredentials(context.Background(), "us-east5", "p", creds),
		anthropicopt.WithBaseURL(srv.URL), anthropicopt.WithHTTPClient(srv.Client()), anthropicopt.WithMaxRetries(0),
	)
	c := &Connector{name: "vertexai", anthropicClient: &client, logger: logging.NewLogger()}

	var params anthropic.MessageNewParams
	if err := params.UnmarshalJSON([]byte(`{"model":"claude-opus-4-7","max_tokens":100,
		"output_config":{"effort":"max"},"thinking":{"type":"adaptive","display":"omitted"},
		"messages":[{"role":"user","content":"hi"}]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AnthropicMessages(context.Background(), params); err != nil {
		t.Fatalf("AnthropicMessages: %v", err)
	}
	for _, want := range []string{`"effort":"max"`, `"type":"adaptive"`, `"display":"omitted"`, `"anthropic_version":"vertex-`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("upstream body %s lacks %s", body, want)
		}
	}
}
