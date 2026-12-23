package toolgateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	platformtoken "github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/bundle"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/grants"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/routes"
)

// An agent's first tools/list comes right after its grants are written, when the
// gateway may still hold the bundle it loaded before them.
func TestToolsList_SeesAGrantWrittenAMomentAgo(t *testing.T) {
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
	current.Store(compile("inference:use"))
	policyService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		cached := current.Load()
		w.Header().Set("ETag", fmt.Sprintf("%q", cached.Revision))
		_, _ = w.Write(cached.Data)
	}))
	t.Cleanup(policyService.Close)
	c := testController(
		policy.NewEvaluator(policyService.URL, time.Hour, logging.NewLogger()),
		&memCatalog{tools: []CatalogTool{{ServerSlug: "keelgate", ToolName: "agents.list", Scope: "mcp:keelgate:agents:list:use"}}},
	)

	list := func() int {
		t.Helper()
		claims := &platformtoken.PlatformClaims{Keelgate: platformtoken.KeelgateClaims{TenantID: "acme", PrincipalType: platformtoken.PrincipalTypeAgent}}
		claims.Subject = "agent-1"
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
		req := httptest.NewRequestWithContext(platformtoken.WithClaims(context.Background(), claims), http.MethodPost, "/v1/mcp/keelgate", strings.NewReader(body))
		req.SetPathValue("server", "keelgate")
		rec := httptest.NewRecorder()
		c.handleMCP(rec, req)
		var resp jsonRPCResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("tools/list answered %d %s: %v", rec.Code, rec.Body, err)
		}
		if resp.Error != nil {
			t.Fatalf("tools/list: %+v", resp.Error)
		}
		raw, err := json.Marshal(resp.Result)
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Tools []mcpTool `json:"tools"`
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		return len(result.Tools)
	}
	if got := list(); got != 0 {
		t.Fatalf("tools before the grant = %d, want none", got)
	}

	current.Store(compile("inference:use", "mcp:keelgate:use"))
	time.Sleep(1100 * time.Millisecond)

	if got := list(); got != 1 {
		t.Errorf("tools after the grant = %d, want agents.list", got)
	}
}
