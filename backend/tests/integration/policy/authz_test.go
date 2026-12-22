//go:build integration

// Package policy_test runs end-to-end authorisation tests against the running
// Compose stack.
//
// The Layer 3 tests make real HTTP requests through the ingress with a real user
// token. The Layer 2 test fetches bundles from the running policy-service.
//
// Prerequisites:
//
//	make up     (the stack is running)
//	make auth   (fresh user token at /tmp/keelgate_credentials.json)
//
// Run:
//
//	make test-integration
package policy_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

const (
	defaultPolicyServiceURL = "http://localhost:8083"
	defaultIngressAPIURL    = "https://api.local.keelgate.evoelsewhere.asia"
	defaultFrontendURL      = "https://local.keelgate.evoelsewhere.asia"
	defaultTenantID         = "example"

	// testAgentID is the agent principal the evaluator tests check.
	testAgentID = "agent:example/example"

	// skipAgentGrantSeeding explains why the tests that seed an AGENT or SERVICE
	// grant are skipped. Only a SYSTEM caller may write those grants, and
	// ensureGrant sends the user's token, so the write returns 403 until the
	// suite has a way to seed one. Tracked in evoelsewhere/keelgate#713.
	skipAgentGrantSeeding = "AGENT and SERVICE grants are written by SYSTEM callers only; the user token ensureGrant sends is refused with 403. See evoelsewhere/keelgate#713"
)

func policyServiceURL(t *testing.T) string {
	t.Helper()
	if v := os.Getenv("POLICY_SERVICE_URL"); v != "" {
		return v
	}
	return defaultPolicyServiceURL
}

func agentClaims(principalID string) *token.PlatformClaims {
	return &token.PlatformClaims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: principalID},
		Keelgate: token.KeelgateClaims{
			PrincipalType: token.PrincipalTypeAgent,
			TenantID:      defaultTenantID,
		},
	}
}

// ═══════════════════════════════════════════════════════════════════════════
// Layer 2: policy.Evaluator against real bundle endpoint
// ═══════════════════════════════════════════════════════════════════════════

func TestStack_Layer2_EvaluatorAgainstRealBundle(t *testing.T) {
	url := policyServiceURL(t)
	evaluator := policy.NewEvaluator(url+"/api/v1/policy/bundles", 30*time.Second, logging.NewLogger())
	ctx := context.Background()

	t.Skip(skipAgentGrantSeeding)
	ensureGrant(t, "AGENT", testAgentID, []string{"inference:invoke"})
	waitForBundleRefresh(t)

	// Allow
	result, err := evaluator.Check(ctx, policy.CheckInput{
		Claims:       agentClaims(testAgentID),
		ResourceType: "inference",
		Action:       "invoke",
	})
	if err != nil {
		t.Fatalf("evaluator.Check: %v", err)
	}
	if !result.Allow {
		t.Errorf("expected allow, got deny (reason: %s)", result.Reason)
	}

	// Deny
	result, err = evaluator.Check(ctx, policy.CheckInput{
		Claims:       agentClaims(testAgentID),
		ResourceType: "platform",
		PathSegments: []string{"tenants"},
		Action:       "manage",
	})
	if err != nil {
		t.Fatalf("evaluator.Check: %v", err)
	}
	if result.Allow {
		t.Error("expected deny for scope not in grant")
	}
}

// ═══════════════════════════════════════════════════════════════════════════
// Helpers
// ═══════════════════════════════════════════════════════════════════════════

func ensureGrant(t *testing.T, principalType, principalID string, scopes []string) {
	t.Helper()

	url := policyServiceURL(t)
	userToken := loadUserToken(t)

	body := map[string]any{
		"principal_type": principalType,
		"principal_id":   principalID,
		"scopes":         scopes,
	}
	jsonBody, _ := json.Marshal(body)

	req, err := http.NewRequest("POST", url+"/api/v1/policy/grants", bytes.NewReader(jsonBody))
	if err != nil {
		t.Fatalf("create grant request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+userToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create grant: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 201 && resp.StatusCode != 200 && resp.StatusCode != 409 {
		t.Fatalf("create grant: unexpected status %d", resp.StatusCode)
	}

	// Clean up the grant when the test finishes so subsequent runs are hermetic.
	t.Cleanup(func() {
		revokeGrants(t, principalType, principalID)
	})
}

// revokeGrants deletes all grants for the given principal. Best-effort — logs
// failures but does not fail the test, since cleanup runs after assertions.
func revokeGrants(t *testing.T, principalType, principalID string) {
	t.Helper()

	base := policyServiceURL(t)
	userToken := loadUserToken(t)

	listURL := fmt.Sprintf("%s/api/v1/policy/grants?principal_type=%s&principal_id=%s&tenant_id=%s",
		base, principalType, principalID, defaultTenantID)

	req, err := http.NewRequest("GET", listURL, nil)
	if err != nil {
		t.Logf("cleanup: create list request: %v", err)
		return
	}
	req.Header.Set("Authorization", "Bearer "+userToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Logf("cleanup: list grants: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Logf("cleanup: list grants returned %d", resp.StatusCode)
		return
	}

	var body struct {
		Grants []struct {
			ID string `json:"id"`
		} `json:"grants"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Logf("cleanup: decode grant list: %v", err)
		return
	}

	for _, g := range body.Grants {
		delReq, err := http.NewRequest("DELETE", fmt.Sprintf("%s/api/v1/policy/grants/%s", base, g.ID), nil)
		if err != nil {
			t.Logf("cleanup: create delete request: %v", err)
			continue
		}
		delReq.Header.Set("Authorization", "Bearer "+userToken)
		delResp, err := http.DefaultClient.Do(delReq)
		if err != nil {
			t.Logf("cleanup: delete grant %s: %v", g.ID, err)
			continue
		}
		delResp.Body.Close()
	}
}

func loadUserToken(t *testing.T) string {
	t.Helper()

	data, err := os.ReadFile("/tmp/keelgate_credentials.json")
	if err != nil {
		t.Fatal("no credentials file at /tmp/keelgate_credentials.json — run: make auth")
	}

	var creds struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(data, &creds); err != nil {
		t.Fatalf("parse credentials: %v", err)
	}
	if creds.AccessToken == "" {
		t.Fatal("empty access_token in credentials file")
	}
	return creds.AccessToken
}

// waitForBundleRefresh waits long enough for a service's evaluator to poll the
// tenant bundle again after a grant is written.
func waitForBundleRefresh(t *testing.T) {
	t.Helper()
	t.Log("waiting 65s for the bundle refresh...")
	time.Sleep(65 * time.Second)
}

func ingressAPIURL(t *testing.T) string {
	t.Helper()
	if v := os.Getenv("GATEWAY_API_URL"); v != "" {
		return v
	}
	return defaultIngressAPIURL
}

func frontendURL(t *testing.T) string {
	t.Helper()
	if v := os.Getenv("FRONTEND_URL"); v != "" {
		return v
	}
	return defaultFrontendURL
}

// ingressClient returns an HTTP client suitable for talking to the local dev
// ingress. TLS verification is skipped because the local cert is
// mkcert-issued and may not be trusted by the test runner's root store.
// Redirects are not followed so 3xx responses surface directly.
func ingressClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // local dev cert
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Timeout: 10 * time.Second,
	}
}

// jwtSub decodes a JWT without verifying the signature and returns its sub claim.
func jwtSub(t *testing.T, rawToken string) string {
	t.Helper()
	p := jwt.NewParser()
	claims := jwt.MapClaims{}
	_, _, err := p.ParseUnverified(rawToken, claims)
	if err != nil {
		t.Fatalf("parse token: %v", err)
	}
	sub, _ := claims["sub"].(string)
	if sub == "" {
		t.Fatal("token has no sub claim")
	}
	return sub
}

// ═══════════════════════════════════════════════════════════════════════════
// Layer 3: requests through the ingress
//
// These tests hit the stack through HAProxy at
// api.local.keelgate.evoelsewhere.asia. The ingress evaluates no policy: the
// inference gateway behind it authenticates the token and enforces the scope.
// ═══════════════════════════════════════════════════════════════════════════

func TestStack_Layer3_Ingress_NoToken(t *testing.T) {
	req, err := http.NewRequest("GET", ingressAPIURL(t)+"/v1/models", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	resp, err := ingressClient().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401 without token, got %d", resp.StatusCode)
	}
}

func TestStack_Layer3_Ingress_InvalidToken(t *testing.T) {
	req, err := http.NewRequest("GET", ingressAPIURL(t)+"/v1/models", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer not.a.real.jwt")
	resp, err := ingressClient().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401 with invalid token, got %d", resp.StatusCode)
	}
}

func TestStack_Layer3_Ingress_HealthNeedsNoToken(t *testing.T) {
	// /health needs no token.
	req, err := http.NewRequest("GET", ingressAPIURL(t)+"/health", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	resp, err := ingressClient().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		t.Errorf("expected /health to answer without a token, got %d", resp.StatusCode)
	}
}

func TestStack_Layer3_Ingress_FrontendNeedsNoToken(t *testing.T) {
	// The frontend host needs no bearer token — the BFF uses iron-session cookies.
	req, err := http.NewRequest("GET", frontendURL(t), nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	resp, err := ingressClient().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		t.Errorf("expected the frontend to answer without a token, got %d", resp.StatusCode)
	}
}

func TestStack_Layer3_Ingress_AllowWithGrant(t *testing.T) {
	userToken := loadUserToken(t)
	userSub := jwtSub(t, userToken)

	ensureGrant(t, "HUMAN", userSub, []string{"inference:invoke", "inference:list"})
	waitForBundleRefresh(t)

	req, err := http.NewRequest("GET", ingressAPIURL(t)+"/v1/models", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+userToken)
	resp, err := ingressClient().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	// 503 is acceptable — the policy allowed the request but the gateway has no
	// providers configured. 401 and 403 mean the request was refused.
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		t.Errorf("expected the request to be allowed with the grant, got %d", resp.StatusCode)
	}
}
