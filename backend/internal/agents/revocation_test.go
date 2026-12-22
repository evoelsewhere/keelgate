package agents

import (
	"io"
	"net/http"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

// Every public chain of the agents service refuses a revoked token.
func TestPublicRoutes_RefuseARevokedToken(t *testing.T) {
	s := tokentest.NewSigner(t)
	log := logging.NewLoggerWithOutput(io.Discard)
	routes := func(prefix string) []routescopes.RouteScope {
		return []routescopes.RouteScope{{PathPrefix: prefix, Method: http.MethodGet, RequiredScope: "agents:runs:read"}}
	}
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})

	t.Run("runs and agent types", func(t *testing.T) {
		s.CheckRevocation(t, http.MethodGet, "/api/v1/runs", func(list tokentest.RevocationList) http.Handler {
			return NewController(nil, nil, nil, nil, nil, s.Verifier, list, &allowAllEvaluator{}, routes("/api/v1/runs"), "", log).Middleware()(ok)
		})
	})
	t.Run("connections", func(t *testing.T) {
		s.CheckRevocation(t, http.MethodGet, "/api/v1/connections", func(list tokentest.RevocationList) http.Handler {
			return NewConnectionCatalogController(nil, s.Verifier, list, &allowAllEvaluator{}, routes("/api/v1/connections"), "", log).Middleware()(ok)
		})
	})
	t.Run("integrations", func(t *testing.T) {
		s.CheckRevocation(t, http.MethodGet, "/api/v1/integrations", func(list tokentest.RevocationList) http.Handler {
			return NewIntegrationController(nil, s.Verifier, list, &allowAllEvaluator{}, routes("/api/v1/integrations"), "", log).Middleware()(ok)
		})
	})
}
