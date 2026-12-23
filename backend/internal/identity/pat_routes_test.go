package identity

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// patRoutes serves the identity routes through their real chains and returns the
// status a personal access token of user-1 gets, sent as it was issued.
func patRoutes(t *testing.T, holdsUsersRead bool) func(method, path, body string) (int, string) {
	t.Helper()
	svc, _, _, _, _ := newFullTestService(t)
	logger := logging.NewLoggerWithOutput(io.Discard)
	routes := []routescopes.RouteScope{
		{PathPrefix: "/api/v1/identity", Method: "*", RequiredScope: ""},
		{PathPrefix: "/api/v1/identity/users", Method: "GET", RequiredScope: UsersReadScope},
		{PathPrefix: "/api/v1/identity/users/", Method: "GET", RequiredScope: ""},
		{PathPrefix: "/api/v1/identity/integrations/", Method: "GET", RequiredScope: UsersReadScope},
		{PathPrefix: "/api/v1/identity/integration-link-counts", Method: "GET", RequiredScope: UsersReadScope},
	}
	base := NewController(svc, &scopeGate{allow: holdsUsersRead}, routes, "/api/v1", logger)
	mux := api.NewMux(context.Background(), logger)
	mux.SetBasePath("/identity")
	base.Boot(mux)
	NewLinkController(base, newLinkHarness().svc, logger).Boot(mux)

	raw, err := svc.signToken(&Principal{ID: "user-1", Type: PrincipalTypePAT, TenantID: "t1"}, "jti-pat", "", "pat-1", time.Now(), time.Hour)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return func(method, path, body string) (int, string) {
		req := httptest.NewRequestWithContext(t.Context(), method, "/identity"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer keelgate_"+raw)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
}

// No scope limits these routes, so a personal access token is refused whatever
// it holds: a leaked token must not create its successor.
func TestPersonalAccessToken_CannotManageTheAccount(t *testing.T) {
	call := patRoutes(t, true)
	for _, route := range []string{
		"POST /tokens", "GET /tokens", "GET /tokens/attribution", "PATCH /tokens/pat-1/scopes", "DELETE /tokens/pat-1",
		"GET /delegation", "DELETE /delegation/jti-1",
		"GET /preferences", "PUT /preferences", "DELETE /preferences",
		"POST /oauth/code", "GET /oauth/clients/c1",
		"GET /integration-links", "POST /integration-links/callback", "POST /integration-links/slack-engineering/start", "DELETE /integration-links/slack-engineering",
	} {
		t.Run(route, func(t *testing.T) {
			method, path, _ := strings.Cut(route, " ")
			status, body := call(method, path, `{}`)
			if status != http.StatusForbidden || !strings.Contains(body, "personal access tokens are not permitted") {
				t.Errorf("status = %d, body = %s, want the 403 for personal access tokens", status, body)
			}
		})
	}
}

func TestPersonalAccessToken_ReadsTheDirectoryWithTheScope(t *testing.T) {
	with, without := patRoutes(t, true), patRoutes(t, false)
	for _, tc := range []struct {
		path        string
		wantWithout int
	}{
		{"/users", http.StatusForbidden},
		{"/users/user-1", http.StatusForbidden}, // its owner
		{"/users/user-2", http.StatusForbidden},
		{"/users/names?ids=user-1", http.StatusOK}, // open to every principal
		{"/integrations/slack-engineering/members", http.StatusForbidden},
		{"/integration-link-counts", http.StatusForbidden},
	} {
		t.Run(tc.path, func(t *testing.T) {
			// The mocks know no profile, so an allowed read of one may end in 404.
			if status, body := with(http.MethodGet, tc.path, ""); status != http.StatusOK && status != http.StatusNotFound {
				t.Errorf("with the scope: status = %d (body: %s)", status, body)
			}
			if status, body := without(http.MethodGet, tc.path, ""); status != tc.wantWithout {
				t.Errorf("without the scope: status = %d, want %d (body: %s)", status, tc.wantWithout, body)
			}
		})
	}
}

// keelgate-agents passes the token a run was started with on as it received it.
func TestMintDelegation_SubjectIsAPersonalAccessTokenAsIssued(t *testing.T) {
	_, svc, _, _ := newDelegationTestController(t)
	raw, err := svc.signToken(&Principal{ID: "user-1", Type: PrincipalTypePAT, TenantID: "t1"}, "jti-pat", "", "pat-1", time.Now(), time.Hour)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	caller := &PlatformClaims{Keelgate: KeelgateClaims{PrincipalType: PrincipalTypeSystem}}
	got, err := svc.MintDelegation(t.Context(), caller, CreateDelegationRequest{RunID: "run-1", AgentPrincipalID: "agent:t1/coder", SubjectToken: "keelgate_" + raw})
	if err != nil {
		t.Fatalf("MintDelegation: %v", err)
	}
	if got.DelegatorPrincipalID != "user-1" || got.DelegatorPATID == nil || *got.DelegatorPATID != "pat-1" {
		t.Errorf("delegation = %+v, want user-1 through pat-1", got)
	}
}
