package inferencegw

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

// A coding tool sends its personal access token as it was issued, as a bearer or
// in the header of the Anthropic SDK.
func TestMiddleware_PersonalAccessTokenAsIssued(t *testing.T) {
	s := tokentest.NewSigner(t)
	c := &Controller{
		verifier: s.Verifier, blocklist: tokentest.Blocklist{}, eval: allowEvery{}, basePath: "/v1", logger: logging.NewLoggerWithOutput(io.Discard),
		routes: []routescopes.RouteScope{{PathPrefix: "/v1/models", Method: http.MethodGet, RequiredScope: "inference:invoke"}},
	}
	h := c.Middleware()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	pat := s.PAT(t, "pat-1", "acme")

	for header, value := range map[string]string{"Authorization": "Bearer " + pat, "x-api-key": pat} {
		t.Run(header, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/models", nil)
			req.Header.Set(header, value)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Errorf("status = %d, want 200 (body: %s)", w.Code, w.Body)
			}
		})
	}
}
