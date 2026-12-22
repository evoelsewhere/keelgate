package bundle

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/routes"
	jwt "github.com/golang-jwt/jwt/v5"
)

const authRegistry = `version: v1
tenants:
  - {id: a, state: active, namespace: keelgate-tenant-a}
  - {id: b, state: active}
  - {id: acme, state: active, namespace: acme-prod}
`

// fakeVerifier maps a bearer to the claims it verifies as.
type fakeVerifier map[string]*token.PlatformClaims

func (f fakeVerifier) Verify(_ context.Context, raw string) (*token.PlatformClaims, error) {
	claims, ok := f[raw]
	if !ok {
		return nil, errors.New("not a platform token")
	}
	return claims, nil
}

func principal(kind token.PrincipalType, tenant, subject string) *token.PlatformClaims {
	return &token.PlatformClaims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: subject},
		Keelgate:         token.KeelgateClaims{PrincipalType: kind, TenantID: tenant},
	}
}

func newAuthServer(t *testing.T, registryBody string) *Server {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tenants.yaml")
	if registryBody != "" {
		if err := os.WriteFile(path, []byte(registryBody), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	compiler := NewCompiler(Config{JWKSURL: "http://127.0.0.1:1/jwks", Issuer: "keelgate", Audience: "keelgate-platform"}, routes.NewStore())
	for _, tid := range []string{"a", "acme"} {
		if _, err := compiler.Compile(tid, nil, nil, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{
		compiler: compiler,
		tenants:  declarative.NewRegistry(path),
		logger:   logging.NewLoggerWithOutput(io.Discard),
	}
	s.SetVerifier(fakeVerifier{
		"agent-a":    principal(token.PrincipalTypeAgent, "a", "agent:a/x"),
		"agent-acme": principal(token.PrincipalTypeAgent, "acme", "agent:acme/x"),
		"service-a":  principal(token.PrincipalTypeService, "a", "trigger:t1"),
		"human-a":    principal(token.PrincipalTypeHuman, "a", "user-1"),
		"pat-a":      principal(token.PrincipalTypePAT, "a", "user-1"),
		"identity":   principal(token.PrincipalTypeSystem, "", "system:identity"),
		"egress-gw":  principal(token.PrincipalTypeSystem, "", "system:egress-gateway"),
		"agents-svc": principal(token.PrincipalTypeSystem, "", "system:keelgate-agents"),
	})
	return s
}

func fetch(s *Server, tenant, bearer string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/bundles/"+tenant, nil)
	req.SetPathValue("tenant_id", tenant)
	req.RemoteAddr = "10.0.0.5:4000"
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestServeHTTPBindsTokenCallersToTheirTenant(t *testing.T) {
	s := newAuthServer(t, authRegistry)
	tests := []struct {
		name, tenant, bearer string
		want                 int
	}{
		{"agent reads its own tenant", "a", "agent-a", 200},
		{"agent reads another tenant", "acme", "agent-a", 403},
		{"service principal reads its own tenant", "a", "service-a", 200},
		{"service principal reads another tenant", "acme", "service-a", 403},
		{"human token is not a bundle reader", "a", "human-a", 403},
		{"PAT is not a bundle reader", "a", "pat-a", 403},
		{"token that does not verify", "a", "garbage", 403},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := fetch(s, tc.tenant, tc.bearer)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tc.want, rec.Body.String())
			}
			if tc.want == 403 && rec.Header().Get("Content-Type") == "application/vnd.openpolicyagent.bundle" {
				t.Error("403 response carried bundle content type")
			}
		})
	}
}

func TestServeHTTPAllowsSystemComponentsForAnyTenant(t *testing.T) {
	s := newAuthServer(t, authRegistry)
	for _, bearer := range []string{"identity", "egress-gw", "agents-svc"} {
		t.Run(bearer, func(t *testing.T) {
			for _, tenant := range []string{"a", "acme"} {
				if rec := fetch(s, tenant, bearer); rec.Code != 200 {
					t.Errorf("%s reading %s: status %d", bearer, tenant, rec.Code)
				}
			}
		})
	}
}

// A request with no token is refused, from the control network as from anywhere.
func TestServeHTTPWithoutATokenIsRefused(t *testing.T) {
	s := newAuthServer(t, authRegistry)
	for _, tenant := range []string{"a", "acme"} {
		if rec := fetch(s, tenant, ""); rec.Code != 403 {
			t.Errorf("tokenless read of %s: status %d, want 403", tenant, rec.Code)
		}
	}
}

// The policy service's own evaluator polls over its loopback address and holds no token.
func TestServeHTTPLoopbackWithoutATokenIsTheServicesOwnEvaluator(t *testing.T) {
	s := newAuthServer(t, authRegistry)
	tests := map[string]int{
		"127.0.0.1:1234": 200,
		"[::1]:1234":     200,
		"127.0.0.6:1234": 403,
		"10.0.0.5:1234":  403,
		"nonsense":       403,
	}
	for remote, want := range tests {
		req := httptest.NewRequest(http.MethodGet, "/bundles/a", nil)
		req.SetPathValue("tenant_id", "a")
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("remote %s: status %d, want %d", remote, rec.Code, want)
		}
	}
	// A loopback caller that presents a token that does not verify is refused, not waved through.
	req := httptest.NewRequest(http.MethodGet, "/bundles/a", nil)
	req.SetPathValue("tenant_id", "a")
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("Authorization", "Bearer garbage")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("loopback with a bad token: status %d, want 403", rec.Code)
	}
}

// Only a SYSTEM component reads the gateway bundle, which holds every tenant's grants.
func TestServeGatewayHTTPRequiresASystemToken(t *testing.T) {
	s := newAuthServer(t, authRegistry)
	tests := []struct {
		name, bearer string
		want         int
	}{
		{"no token", "", 403},
		{"agent token", "agent-a", 403},
		{"service token", "service-a", 403},
		{"garbage", "garbage", 403},
		{"system component", "identity", 404}, // authorized; no gateway bundle compiled in this fixture
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/bundles/gateway", nil)
			req.RemoteAddr = "127.0.0.1:1"
			if tc.bearer != "" {
				req.Header.Set("Authorization", "Bearer "+tc.bearer)
			}
			s.built.Store(true)
			rec := httptest.NewRecorder()
			s.ServeGatewayHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("status %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

// With no verifier a token cannot be checked, so a caller that presents one is refused.
func TestServeHTTPWithoutAVerifierRefusesTokens(t *testing.T) {
	s := newAuthServer(t, authRegistry)
	s.SetVerifier(nil)
	if rec := fetch(s, "a", "identity"); rec.Code != 403 {
		t.Errorf("status %d, want 403", rec.Code)
	}
}

func TestServeHTTPForbiddenBodyDoesNotRevealBundle(t *testing.T) {
	s := newAuthServer(t, authRegistry)
	withBundle := fetch(s, "a", "garbage")      // bundle exists
	withoutBundle := fetch(s, "zzz", "garbage") // none compiled
	if withBundle.Code != 403 || withoutBundle.Code != 403 {
		t.Fatalf("statuses %d, %d, want 403", withBundle.Code, withoutBundle.Code)
	}
	if withBundle.Body.String() != withoutBundle.Body.String() {
		t.Errorf("403 bodies differ: %q vs %q", withBundle.Body, withoutBundle.Body)
	}
}

// TestServeHTTP_MissDoesNotKick covers a registered tenant with no bundle. The
// request gets 404 and does not ask the loop for a rebuild. A kick per request
// would turn one failing tenant into back-to-back rebuilds of every tenant.
func TestServeHTTP_MissDoesNotKick(t *testing.T) {
	s := newAuthServer(t, authRegistry)
	s.kick = make(chan struct{}, 1)
	s.built.Store(true)

	rec := fetch(s, "b", "identity")

	if rec.Code != http.StatusNotFound || len(s.kick) != 0 {
		t.Errorf("status = %d, kicks = %d, want 404 and no kick", rec.Code, len(s.kick))
	}
}
