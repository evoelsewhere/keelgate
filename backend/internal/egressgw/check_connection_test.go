package egressgw

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	platformtoken "github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// checkConnector answers a check with a revoked key, or fails with err.
type checkConnector struct {
	rcConnector
	err error
}

func (c checkConnector) Check(ctx context.Context) (connections.CheckResult, error) {
	if _, bounded := ctx.Deadline(); !bounded {
		return connections.CheckResult{}, errors.New("the check has no time limit")
	}
	return connections.CheckResult{Parts: map[connections.CheckPart]*connections.CheckFault{
		connections.CheckApp: {Code: connections.FaultKeyRefused}, connections.CheckClock: nil,
	}}, c.err
}

type checkAdapter struct {
	rcAdapter
	err error
}

func (a checkAdapter) Open(credentials.Connection) (credentials.Connector, error) {
	return checkConnector{err: a.err}, nil
}

func TestCheckEndpoint(t *testing.T) {
	conns := tenantLister{
		{TenantID: "example", Name: "github", Adapter: credentials.AdapterGitHubApp, Integration: "github"},
		{TenantID: "example", Name: "standalone", Adapter: credentials.AdapterGitHubApp},
		{TenantID: "example", Name: "npm", Adapter: credentials.AdapterAPIKey, Integration: "npm"},
	}
	agent := &platformtoken.PlatformClaims{}
	agent.Keelgate.PrincipalType, agent.Keelgate.DisplayName, agent.Keelgate.TenantID = "AGENT", "keelgate-agents", "example"

	for _, tc := range []struct {
		name, connection, body string
		claims                 *platformtoken.PlatformClaims
		err                    error
		want                   int
		answer                 string
	}{
		{"keelgate-agents", "github", `{"tenant_id":"example"}`, systemClaims("keelgate-agents"), nil, http.StatusOK, `{"parts":{"app":{"code":"key_refused"},"clock":null}}`},
		{"an agent named like it", "github", `{"tenant_id":"example"}`, agent, nil, http.StatusForbidden, ""},
		{"the tool gateway", "github", `{"tenant_id":"example"}`, systemClaims("tool-gateway"), nil, http.StatusForbidden, ""},
		{"no tenant", "github", `{}`, systemClaims("keelgate-agents"), nil, http.StatusBadRequest, ""},
		{"another tenant", "github", `{"tenant_id":"other"}`, systemClaims("keelgate-agents"), nil, http.StatusNotFound, ""},
		{"a standalone connection", "standalone", `{"tenant_id":"example"}`, systemClaims("keelgate-agents"), nil, http.StatusForbidden, ""},
		{"a connection without a check", "npm", `{"tenant_id":"example"}`, systemClaims("keelgate-agents"), nil, http.StatusConflict, ""},
		{"a fault of the gateway", "github", `{"tenant_id":"example"}`, systemClaims("keelgate-agents"), errors.New("read /secrets/example/key: permission denied"), http.StatusInternalServerError, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg := NewAdapterRegistry()
			reg.Register(checkAdapter{rcAdapter: rcAdapter{typ: credentials.AdapterGitHubApp}, err: tc.err})
			reg.Register(mintAdapter{rcAdapter: rcAdapter{typ: credentials.AdapterAPIKey}, mints: new(int)})
			c := NewMintController(conns, reg, nil, logging.NewLoggerWithOutput(&bytes.Buffer{}))
			req := httptest.NewRequest(http.MethodPost, "/internal/connections/"+tc.connection+"/check", strings.NewReader(tc.body))
			req.SetPathValue("name", tc.connection)
			req = req.WithContext(platformtoken.WithClaims(req.Context(), tc.claims))
			rec := httptest.NewRecorder()
			mw.MiddlewareChain(mw.RequireSystemCaller(c.logger, mintCallers...))(http.HandlerFunc(c.handleCheck)).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.want, rec.Body)
			}
			if tc.answer != "" && strings.TrimSpace(rec.Body.String()) != tc.answer {
				t.Errorf("answer = %s, want %s", rec.Body, tc.answer)
			}
			if strings.Contains(rec.Body.String(), "/secrets") {
				t.Errorf("the answer tells about the gateway: %s", rec.Body)
			}
		})
	}
}
