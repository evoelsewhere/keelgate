package convert

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	anthropicopt "github.com/anthropics/anthropic-sdk-go/option"
	openai "github.com/openai/openai-go/v3"
	openaiopt "github.com/openai/openai-go/v3/option"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
)

// The mappers serve every provider type: a 401 loses its body whatever the
// transport, and a 403 keeps the message that names the missing permission.
func TestOnlyARefusedCredentialLosesItsBody(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"echoed-made-up-part"}}`)
		}))
		defer server.Close()
		oc := openai.NewClient(openaiopt.WithBaseURL(server.URL), openaiopt.WithAPIKey("made-up"))
		ac := anthropic.NewClient(anthropicopt.WithBaseURL(server.URL), anthropicopt.WithAPIKey("made-up"))
		_, openaiErr := oc.Models.List(context.Background())
		_, anthropicErr := ac.Models.List(context.Background(), anthropic.ModelListParams{})
		for name, pair := range map[string]struct{ raw, mapped error }{
			"openai":    {openaiErr, MapOpenAIError("compatible:x", openaiErr)},
			"anthropic": {anthropicErr, MapAnthropicError("compatible:x", anthropicErr)},
		} {
			var ce *inferencegw.ConnectorError
			refused := status == http.StatusUnauthorized
			message := "echoed-made-up-part"
			if refused {
				message = credentialRefused
			}
			if !errors.As(pair.mapped, &ce) || ce.Code != "AUTH_FAILED" || ce.HTTPStatus != status || ce.ProviderMessage != message {
				t.Errorf("%s %d: mapped = %+v", name, status, pair.mapped)
			}
			for where, text := range map[string]string{"mapped": pair.mapped.Error(), "logged": LogMessage(pair.raw)} {
				if refused && strings.Contains(text, "echoed") {
					t.Errorf("%s %d: %s = %s", name, status, where, text)
				}
			}
		}
	}
}
