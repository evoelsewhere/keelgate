package inferencegw

import (
	"net/http"
	"net/http/httptest"
	"testing"

	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/golang-jwt/jwt/v5"
)

func agentClaims(tenantID string) *token.PlatformClaims {
	return &token.PlatformClaims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "agent:t1/coder"},
		Keelgate: token.KeelgateClaims{
			TenantID:      tenantID,
			PrincipalType: token.PrincipalTypeAgent,
		},
	}
}

// TestRunIDFromContext_ShimBehaviour proves the gateway's internal shim reads
// the run identity that the platform StripRunPrefix middleware stored, with
// the AGENT-principal-only guard intact. The mechanism itself is tested in
// internal/platform/middleware/run_context_test.go.
func TestRunIDFromContext_ShimBehaviour(t *testing.T) {
	t.Parallel()
	var agentRunID, humanRunID string

	hAgent := mw.StripRunPrefix(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		agentRunID = runIDFromContext(r.Context())
	}))
	reqAgent := httptest.NewRequest(http.MethodPost, "/run/run-42/v1/messages", nil)
	reqAgent = reqAgent.WithContext(token.WithClaims(reqAgent.Context(), agentClaims("t1")))
	hAgent.ServeHTTP(httptest.NewRecorder(), reqAgent)
	if agentRunID != "run-42" {
		t.Errorf("agent run id = %q, want run-42", agentRunID)
	}

	// A sandbox's own identity names its run, whatever address it calls.
	sandbox := agentClaims("t1")
	sandbox.Keelgate.Claims = map[string]string{token.ClaimRunID: "run-7"}
	for _, path := range []string{"/v1/messages", "/run/run-42/v1/messages"} {
		var got string
		h := mw.StripRunPrefix(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = runIDFromContext(r.Context())
		}))
		req := httptest.NewRequest(http.MethodPost, path, nil)
		h.ServeHTTP(httptest.NewRecorder(), req.WithContext(token.WithClaims(req.Context(), sandbox)))
		if got != "run-7" {
			t.Errorf("sandbox run id at %s = %q, want run-7", path, got)
		}
	}

	hHuman := mw.StripRunPrefix(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		humanRunID = runIDFromContext(r.Context())
	}))
	reqHuman := httptest.NewRequest(http.MethodPost, "/run/run-42/v1/messages", nil)
	reqHuman = reqHuman.WithContext(token.WithClaims(reqHuman.Context(), testClaims("t1")))
	hHuman.ServeHTTP(httptest.NewRecorder(), reqHuman)
	if humanRunID != "" {
		t.Errorf("human run id = %q, want empty (prefix ignored for non-agents)", humanRunID)
	}
}
