package api

import (
	"io"
	"net/http"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

func TestPolicyRoutes_RefuseARevokedToken(t *testing.T) {
	s := tokentest.NewSigner(t)
	routes := []routescopes.RouteScope{{PathPrefix: "/api/v1/policy/grants", Method: http.MethodGet, RequiredScope: "platform:grants:read"}}
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})

	s.CheckRevocation(t, http.MethodGet, "/policy/grants", func(list tokentest.RevocationList) http.Handler {
		c := NewController(nil, logging.NewLoggerWithOutput(io.Discard), s.Verifier, list, &checkRecorder{}, routes, "/api/v1", nil)
		return c.Middleware()(ok)
	})
}
