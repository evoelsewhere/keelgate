package inferencegw

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

type allowEvery struct{ policy.Evaluator }

func (allowEvery) Check(context.Context, policy.CheckInput) (policy.Result, error) {
	return policy.Result{Allow: true}, nil
}

// Both chains of the model gateway refuse a revoked token.
func TestPublicRoutes_RefuseARevokedToken(t *testing.T) {
	s := tokentest.NewSigner(t)
	log := logging.NewLoggerWithOutput(io.Discard)
	routes := []routescopes.RouteScope{
		{PathPrefix: "/v1/models", Method: http.MethodGet, RequiredScope: "inference:invoke"},
		{PathPrefix: "/v1/catalog", Method: http.MethodGet, RequiredScope: "inference:invoke"},
	}
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})

	t.Run("models", func(t *testing.T) {
		s.CheckRevocation(t, http.MethodGet, "/models", func(list tokentest.RevocationList) http.Handler {
			c := &Controller{verifier: s.Verifier, blocklist: list, eval: allowEvery{}, routes: routes, basePath: "/v1", logger: log}
			return c.Middleware()(ok)
		})
	})
	t.Run("catalog", func(t *testing.T) {
		s.CheckRevocation(t, http.MethodGet, "/catalog/providers", func(list tokentest.RevocationList) http.Handler {
			return NewCatalogController(nil, nil, nil, nil, s.Verifier, list, allowEvery{}, routes, "/v1", false, log).Middleware()(ok)
		})
	})
}
