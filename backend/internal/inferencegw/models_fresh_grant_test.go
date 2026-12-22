package inferencegw

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/bundle"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/grants"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/routes"
)

// An agent's first model list comes right after its grants are written, when
// the gateway may still hold the bundle it loaded before them.
func TestListModels_SeesAGrantWrittenAMomentAgo(t *testing.T) {
	compile := func(scopes ...string) *bundle.CachedBundle {
		t.Helper()
		compiler := bundle.NewCompiler(bundle.Config{JWKSURL: "http://identity/jwks", Issuer: "keelgate", Audience: "keelgate-platform"}, routes.NewStore())
		compiled, err := compiler.Compile("acme", []*grants.Grant{
			{TenantID: "acme", PrincipalType: grants.PrincipalTypeAgent, PrincipalID: "agent-1", Scopes: scopes},
		}, nil, nil, nil, nil)
		if err != nil {
			t.Fatalf("compile bundle: %v", err)
		}
		return compiled
	}
	var current atomic.Pointer[bundle.CachedBundle]
	current.Store(compile("mcp:use"))
	policyService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		cached := current.Load()
		w.Header().Set("ETag", fmt.Sprintf("%q", cached.Revision))
		_, _ = w.Write(cached.Data)
	}))
	t.Cleanup(policyService.Close)

	router := NewRoutingEngine(map[ProviderName]ProviderConnector{ProviderBedrock: &stubConnector{name: ProviderBedrock}}, nil, nil)
	router.LoadVirtualCatalog(newTestSnap([]VirtualModel{{
		Family: "acme", Name: "chat", Strategy: VirtualStrategyPriority, Enabled: true,
		Routes: []VirtualModelRoute{{ID: "chat-1", Provider: ProviderBedrock, ModelID: "chat-1", Priority: 1, Enabled: true}},
	}}, nil))
	logger := logging.NewLoggerWithOutput(io.Discard)
	svc := NewService(policy.NewEvaluator(policyService.URL, time.Hour, logger), router, NewNopPricingCache(), nil, nil, logger)

	claims := &token.PlatformClaims{Keelgate: token.KeelgateClaims{TenantID: "acme", PrincipalType: token.PrincipalTypeAgent}}
	claims.Subject = "agent-1"
	list := func() int {
		t.Helper()
		models, err := svc.ListModels(token.WithClaims(context.Background(), claims))
		if err != nil {
			t.Fatalf("ListModels: %v", err)
		}
		return len(models)
	}
	if got := list(); got != 0 {
		t.Fatalf("models before the grant = %d, want none", got)
	}

	current.Store(compile("mcp:use", "inference:use"))
	time.Sleep(1100 * time.Millisecond)

	if got := list(); got != 1 {
		t.Errorf("models after the grant = %d, want 1", got)
	}
}
