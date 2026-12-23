package toolgateway

import (
	"net/http"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

// Both chains of the tool gateway refuse a revoked token.
func TestPublicRoutes_RefuseARevokedToken(t *testing.T) {
	s := tokentest.NewSigner(t)
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})

	t.Run("mcp", func(t *testing.T) {
		s.CheckRevocation(t, http.MethodPost, "/mcp/github", func(list tokentest.RevocationList) http.Handler {
			return NewMCPController(s.Verifier, nil, nil, nil, nil, list, "/v1", testLogger()).Middleware()(ok)
		})
	})
	t.Run("catalog", func(t *testing.T) {
		s.CheckRevocation(t, http.MethodGet, "/servers", func(list tokentest.RevocationList) http.Handler {
			return NewCatalogController(nil, nil, s.Verifier, list, testLogger()).Middleware()(ok)
		})
	})
}
