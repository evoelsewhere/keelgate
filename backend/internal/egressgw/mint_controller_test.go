package egressgw

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	platformtoken "github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

const mintedToken = "ghs_minted-token-value"

// mintConnector mints a fixed standalone token, or fails with err.
type mintConnector struct {
	rcConnector
	err   error
	mints *int
	asked *map[string]string
}

func (c mintConnector) MintStandalone(_ context.Context, permissions map[string]string) (credentials.Credential, error) {
	*c.mints++
	if c.asked != nil {
		*c.asked = permissions
	}
	return credentials.Credential{Token: mintedToken, ExpiresAt: time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC)}, c.err
}

// mintAdapter opens a connector with a standalone mint.
type mintAdapter struct {
	rcAdapter
	err   error
	mints *int
	asked *map[string]string
}

func (a mintAdapter) Open(credentials.Connection) (credentials.Connector, error) {
	return mintConnector{err: a.err, mints: a.mints, asked: a.asked}, nil
}

// tenantLister returns the connections of the tenant asked for.
type tenantLister []*credentials.Connection

func (l tenantLister) ListByTenant(_ context.Context, tenantID string) ([]*credentials.Connection, error) {
	var out []*credentials.Connection
	for _, c := range l {
		if c.TenantID == tenantID {
			out = append(out, c)
		}
	}
	return out, nil
}

func mintRequestAs(c *MintController, name, body string, claims *platformtoken.PlatformClaims) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/internal/connections/"+name+"/token", strings.NewReader(body))
	req.SetPathValue("name", name)
	if claims != nil {
		req = req.WithContext(platformtoken.WithClaims(req.Context(), claims))
	}
	rec := httptest.NewRecorder()
	// The caller check of Middleware, without the token verification before it.
	mw.MiddlewareChain(mw.RequireSystemCaller(c.logger, mintCallers...))(http.HandlerFunc(c.handleMint)).ServeHTTP(rec, req)
	return rec
}

func systemClaims(component string) *platformtoken.PlatformClaims {
	claims := &platformtoken.PlatformClaims{}
	claims.Keelgate.PrincipalType, claims.Keelgate.DisplayName = platformtoken.PrincipalTypeSystem, component
	return claims
}

func TestMintEndpoint(t *testing.T) {
	conns := tenantLister{
		{TenantID: "example", Name: "github-example-org", Adapter: credentials.AdapterGitHubApp, Integration: "github-example-org"},
		{TenantID: "example", Name: "standalone", Adapter: credentials.AdapterGitHubApp},
	}
	agent := &platformtoken.PlatformClaims{}
	agent.Keelgate.PrincipalType, agent.Keelgate.DisplayName, agent.Keelgate.TenantID = "AGENT", "tool-gateway", "example"

	cases := []struct {
		name, connection, body string
		claims                 *platformtoken.PlatformClaims
		mintErr                error
		want                   int
		minted                 bool
	}{
		{"the tool gateway", "github-example-org", `{"tenant_id":"example"}`, systemClaims("tool-gateway"), nil, http.StatusOK, true},
		{"keelgate-triggers", "github-example-org", `{"tenant_id":"example","permissions":{"statuses":"write"}}`, systemClaims("keelgate-triggers"), nil, http.StatusOK, true},
		{"an agent named like the tool gateway", "github-example-org", `{"tenant_id":"example"}`, agent, nil, http.StatusForbidden, false},
		{"no tenant", "github-example-org", `{}`, systemClaims("tool-gateway"), nil, http.StatusBadRequest, false},
		{"a standalone connection", "standalone", `{"tenant_id":"example"}`, systemClaims("tool-gateway"), nil, http.StatusForbidden, false},
		{"the upstream refuses the permissions", "github-example-org", `{"tenant_id":"example"}`, systemClaims("tool-gateway"), credentials.ErrCredentialScopeRejected, http.StatusConflict, true},
		{"a permission above the ceiling", "github-example-org", `{"tenant_id":"example","permissions":{"contents":"write"}}`, systemClaims("tool-gateway"), credentials.ErrPermissionAboveCeiling, http.StatusConflict, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			mints := 0
			reg := NewAdapterRegistry()
			reg.Register(mintAdapter{rcAdapter: rcAdapter{typ: credentials.AdapterGitHubApp}, err: tc.mintErr, mints: &mints})
			c := NewMintController(conns, reg, nil, logging.NewLoggerWithOutput(&logs))

			rec := mintRequestAs(c, tc.connection, tc.body, tc.claims)
			if rec.Code != tc.want || (mints == 1) != tc.minted {
				t.Fatalf("status = %d, mints = %d, want %d and minted %v: %s", rec.Code, mints, tc.want, tc.minted, rec.Body)
			}
			if strings.Contains(logs.String(), mintedToken) {
				t.Errorf("the token is in the logs: %s", logs.String())
			}
			if tc.want != http.StatusOK {
				if strings.Contains(rec.Body.String(), mintedToken) {
					t.Errorf("a refusal carries the token: %s", rec.Body)
				}
				return
			}
			var got mintResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Token != mintedToken || got.ExpiresAt.IsZero() {
				t.Errorf("response = %s (%v)", rec.Body, err)
			}
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
			}
		})
	}
}

// A refused App reaches skills-service as a 403, which stops it serving cached
// content. The other callers keep the 500.
func TestMintEndpointRefusedCredential(t *testing.T) {
	conns := tenantLister{{TenantID: "example", Name: "github", Adapter: credentials.AdapterGitHubApp, Integration: "github"}}
	const body = `{"tenant_id":"example","permissions":{"metadata":"read"}}`
	for caller, want := range map[string]int{
		"skills-service": http.StatusForbidden,
		"tool-gateway":   http.StatusInternalServerError,
	} {
		mints := 0
		reg := NewAdapterRegistry()
		reg.Register(mintAdapter{rcAdapter: rcAdapter{typ: credentials.AdapterGitHubApp}, err: credentials.ErrCredentialRefused, mints: &mints})
		c := NewMintController(conns, reg, nil, logging.NewLoggerWithOutput(&bytes.Buffer{}))
		if rec := mintRequestAs(c, "github", body, systemClaims(caller)); rec.Code != want {
			t.Errorf("%s: status = %d, want %d: %s", caller, rec.Code, want, rec.Body)
		}
	}
}

// The controller's own middleware admits the platform tokens of the tool
// gateway and keelgate-triggers, and refuses every other caller before the handler runs.
func TestMintController_MiddlewareAdmitsOnlyMintCallers(t *testing.T) {
	signer := tokentest.NewSigner(t)
	system := func(component string) string {
		return signer.Sign(t, jwt.MapClaims{"sub": component, "jti": "jti-" + component, "keelgate": map[string]any{"principal_type": "SYSTEM", "display_name": component}})
	}
	for name, tc := range map[string]struct {
		bearer string
		want   int
	}{
		"the tool gateway":         {system("tool-gateway"), http.StatusOK},
		"keelgate-triggers":        {system("keelgate-triggers"), http.StatusOK},
		"another system component": {system("keelgate-agents"), http.StatusForbidden},
		"an agent":                 {signer.Agent(t, "agent-1", "example"), http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			mints := 0
			reg := NewAdapterRegistry()
			reg.Register(mintAdapter{rcAdapter: rcAdapter{typ: credentials.AdapterGitHubApp}, mints: &mints})
			conns := tenantLister{{TenantID: "example", Name: "github-example-org", Adapter: credentials.AdapterGitHubApp, Integration: "github-example-org"}}
			c := NewMintController(conns, reg, signer.Verifier, logging.NewLoggerWithOutput(&bytes.Buffer{}))

			req := tokentest.Request(http.MethodPost, "/internal/connections/github-example-org/token", tc.bearer, "")
			req.Body = io.NopCloser(strings.NewReader(`{"tenant_id":"example","permissions":{"statuses":"write"}}`))
			req.SetPathValue("name", "github-example-org")
			rec := httptest.NewRecorder()
			c.Middleware()(http.HandlerFunc(c.handleMint)).ServeHTTP(rec, req)

			if rec.Code != tc.want || (mints == 1) != (tc.want == http.StatusOK) {
				t.Errorf("status = %d, mints = %d, want %d: %s", rec.Code, mints, tc.want, rec.Body)
			}
		})
	}
}

// The requested permissions reach the adapter unchanged.
func TestMintEndpointPassesPermissions(t *testing.T) {
	mints, asked := 0, map[string]string(nil)
	reg := NewAdapterRegistry()
	reg.Register(mintAdapter{rcAdapter: rcAdapter{typ: credentials.AdapterGitHubApp}, mints: &mints, asked: &asked})
	conns := tenantLister{{TenantID: "example", Name: "github-example-org", Adapter: credentials.AdapterGitHubApp, Integration: "github-example-org"}}
	c := NewMintController(conns, reg, nil, logging.NewLoggerWithOutput(&bytes.Buffer{}))

	rec := mintRequestAs(c, "github-example-org", `{"tenant_id":"example","permissions":{"statuses":"write","issues":"write"}}`, systemClaims("keelgate-triggers"))
	if rec.Code != http.StatusOK || len(asked) != 2 || asked["statuses"] != "write" || asked["issues"] != "write" {
		t.Errorf("status = %d, permissions = %v", rec.Code, asked)
	}
}

// Each caller mints only its adapters and permissions: keelgate-triggers never the
// whole GitHub ceiling, the tool gateway never a Slack bot token.
func TestMintEndpointBindsEachCaller(t *testing.T) {
	conns := tenantLister{
		{TenantID: "example", Name: "github", Adapter: credentials.AdapterGitHubApp, Integration: "github"},
		{TenantID: "example", Name: "slack", Adapter: credentials.AdapterSlackBot, Integration: "slack"},
		{TenantID: "example", Name: "plane", Adapter: credentials.AdapterAPIKey, Integration: "plane"},
	}
	triggers, tools := systemClaims("keelgate-triggers"), systemClaims("tool-gateway")
	for _, tc := range []struct {
		name, connection, body string
		claims                 *platformtoken.PlatformClaims
		want                   int
	}{
		{"keelgate-triggers with the feedback permissions", "github", `{"tenant_id":"example","permissions":{"statuses":"write","issues":"write","pull_requests":"write"}}`, triggers, http.StatusOK},
		{"keelgate-triggers with the whole ceiling", "github", `{"tenant_id":"example"}`, triggers, http.StatusForbidden},
		{"keelgate-triggers with an empty permissions map", "github", `{"tenant_id":"example","permissions":{}}`, triggers, http.StatusForbidden},
		{"keelgate-triggers with another permission", "github", `{"tenant_id":"example","permissions":{"statuses":"write","contents":"write"}}`, triggers, http.StatusForbidden},
		{"keelgate-triggers at another level", "github", `{"tenant_id":"example","permissions":{"statuses":"read"}}`, triggers, http.StatusForbidden},
		{"keelgate-triggers with a bot token", "slack", `{"tenant_id":"example"}`, triggers, http.StatusOK},
		{"keelgate-triggers narrowing a bot token", "slack", `{"tenant_id":"example","permissions":{"statuses":"write"}}`, triggers, http.StatusForbidden},
		{"keelgate-triggers with an API key", "plane", `{"tenant_id":"example"}`, triggers, http.StatusForbidden},
		{"the tool gateway with the whole ceiling", "github", `{"tenant_id":"example"}`, tools, http.StatusOK},
		{"the tool gateway with a bot token", "slack", `{"tenant_id":"example"}`, tools, http.StatusForbidden},
		{"the tool gateway with an API key", "plane", `{"tenant_id":"example"}`, tools, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mints := 0
			reg := NewAdapterRegistry()
			for _, typ := range []credentials.AdapterType{credentials.AdapterGitHubApp, credentials.AdapterSlackBot, credentials.AdapterAPIKey} {
				reg.Register(mintAdapter{rcAdapter: rcAdapter{typ: typ}, mints: &mints})
			}
			c := NewMintController(conns, reg, nil, logging.NewLoggerWithOutput(&bytes.Buffer{}))

			rec := mintRequestAs(c, tc.connection, tc.body, tc.claims)
			if rec.Code != tc.want || (mints == 1) != (tc.want == http.StatusOK) {
				t.Errorf("status = %d, mints = %d, want %d: %s", rec.Code, mints, tc.want, rec.Body)
			}
		})
	}
}

// keelgate-triggers may mint each of the GitHub integration's feedback permissions.
func TestKeelgateTriggersMintsTheFeedbackPermissions(t *testing.T) {
	grant := mintGrants[keelgateTriggersCaller]
	if !grant.allows(credentials.AdapterGitHubApp, github.FeedbackPermissions) {
		t.Errorf("keelgate-triggers is refused the feedback permissions %v", github.FeedbackPermissions)
	}
	for key, level := range github.FeedbackPermissions {
		if !grant.allows(credentials.AdapterGitHubApp, map[string]string{key: level}) {
			t.Errorf("keelgate-triggers is refused %s:%s", key, level)
		}
	}
}

// MintRepository mints like MintStandalone, for the repository asked for.
func (c mintConnector) MintRepository(ctx context.Context, _, _ string, permissions map[string]string) (credentials.Credential, error) {
	return c.MintStandalone(ctx, permissions)
}

// skills-service reads one repository, or public ones with metadata alone, and
// no other caller names a repository.
func TestMintEndpointSkillsService(t *testing.T) {
	conns := tenantLister{{TenantID: "example", Name: "github", Adapter: credentials.AdapterGitHubApp, Integration: "github"}}
	const repo = `"repository":{"owner":"example-org","name":"skills"}`
	skills, tools := systemClaims("skills-service"), systemClaims("tool-gateway")
	for _, tc := range []struct {
		name, body string
		claims     *platformtoken.PlatformClaims
		want       int
	}{
		{"one repository", `{"tenant_id":"example","permissions":{"contents":"read"},` + repo + `}`, skills, http.StatusOK},
		{"metadata alone", `{"tenant_id":"example","permissions":{"metadata":"read"}}`, skills, http.StatusOK},
		{"contents of every repository", `{"tenant_id":"example","permissions":{"contents":"read"}}`, skills, http.StatusForbidden},
		{"the whole ceiling", `{"tenant_id":"example"}`, skills, http.StatusForbidden},
		{"write access", `{"tenant_id":"example","permissions":{"contents":"write"},` + repo + `}`, skills, http.StatusForbidden},
		{"an unnamed repository", `{"tenant_id":"example","permissions":{"contents":"read"},"repository":{}}`, skills, http.StatusForbidden},
		{"another tenant", `{"tenant_id":"other","permissions":{"contents":"read"},` + repo + `}`, skills, http.StatusNotFound},
		{"another caller naming a repository", `{"tenant_id":"example",` + repo + `}`, tools, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mints := 0
			reg := NewAdapterRegistry()
			reg.Register(mintAdapter{rcAdapter: rcAdapter{typ: credentials.AdapterGitHubApp}, mints: &mints})
			c := NewMintController(conns, reg, nil, logging.NewLoggerWithOutput(&bytes.Buffer{}))
			rec := mintRequestAs(c, "github", tc.body, tc.claims)
			if rec.Code != tc.want || (mints == 1) != (tc.want == http.StatusOK) {
				t.Errorf("status = %d, mints = %d, want %d: %s", rec.Code, mints, tc.want, rec.Body)
			}
		})
	}
}
