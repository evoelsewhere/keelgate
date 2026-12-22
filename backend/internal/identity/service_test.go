package identity

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// ── hashToken ─────────────────────────────────────────────────────────────────

func TestHashToken_Deterministic(t *testing.T) {
	h1 := hashToken("some-token")
	h2 := hashToken("some-token")
	if h1 != h2 {
		t.Errorf("hashToken is not deterministic: %q != %q", h1, h2)
	}
}

func TestHashToken_UniquePerInput(t *testing.T) {
	if hashToken("token-a") == hashToken("token-b") {
		t.Error("different inputs produced the same hash")
	}
}

func TestHashToken_HexLowercase(t *testing.T) {
	h := hashToken("anything")
	if h != strings.ToLower(h) {
		t.Errorf("hash is not lowercase hex: %q", h)
	}
	// SHA-256 encodes to 64 hex characters.
	if len(h) != 64 {
		t.Errorf("expected 64-character hex hash, got %d: %q", len(h), h)
	}
}

// ── generateOpaqueToken ───────────────────────────────────────────────────────

func TestGenerateOpaqueToken_Unique(t *testing.T) {
	a, err := generateOpaqueToken()
	if err != nil {
		t.Fatalf("generateOpaqueToken: %v", err)
	}
	b, err := generateOpaqueToken()
	if err != nil {
		t.Fatalf("generateOpaqueToken: %v", err)
	}
	if a == b {
		t.Error("two generated tokens are identical")
	}
}

func TestGenerateOpaqueToken_NotEmpty(t *testing.T) {
	tok, err := generateOpaqueToken()
	if err != nil {
		t.Fatalf("generateOpaqueToken: %v", err)
	}
	if tok == "" {
		t.Error("generated token is empty")
	}
}

// ── JWKSJSON ──────────────────────────────────────────────────────────────────

func TestJWKSJSON_NonEmpty(t *testing.T) {
	svc, _, _, _, _ := newFullTestService(t)
	raw := svc.JWKSJSON()
	if len(raw) == 0 {
		t.Fatal("JWKSJSON returned empty bytes")
	}
}

func TestJWKSJSON_ContainsKty(t *testing.T) {
	svc, _, _, _, _ := newFullTestService(t)
	raw := svc.JWKSJSON()
	if !strings.Contains(string(raw), `"kty"`) {
		t.Errorf("JWKS JSON does not contain kty field: %s", raw)
	}
}

func TestJWKSJSON_ContainsRSA(t *testing.T) {
	svc, _, _, _, _ := newFullTestService(t)
	raw := svc.JWKSJSON()
	if !strings.Contains(string(raw), `"RSA"`) {
		t.Errorf("JWKS JSON does not contain RSA key type: %s", raw)
	}
}

// ── ExchangeInstance ──────────────────────────────────────────────────────────

// instanceRequest is the request the egress gateway makes about the instance
// the stub extractor resolves to p.
func instanceRequest(p *Principal) *http.Request {
	return withInstancePrincipal(httptest.NewRequest(http.MethodPost, "/exchange/instance", nil), p)
}

func TestExchangeInstance_Success(t *testing.T) {
	svc, sessions, _, _, _ := newFullTestService(t)

	resp, err := svc.ExchangeInstance(context.Background(), instanceRequest(instancePrincipal("platform-team", "agent-1", "")))
	if err != nil {
		t.Fatalf("ExchangeInstance: %v", err)
	}
	if resp.AccessToken == "" {
		t.Error("expected non-empty access token")
	}
	if resp.RefreshToken != "" {
		t.Error("agent sessions must not include a refresh token")
	}
	if resp.TokenType != "Bearer" {
		t.Errorf("token type: got %q, want %q", resp.TokenType, "Bearer")
	}
	if resp.ExpiresIn <= 0 {
		t.Errorf("expires_in should be positive, got %d", resp.ExpiresIn)
	}
	if resp.IssuedAt <= 0 {
		t.Errorf("issued_at should be a positive Unix timestamp, got %d", resp.IssuedAt)
	}

	// Session must be persisted.
	sessions.mu.Lock()
	count, started := len(sessions.sessions), len(sessions.started)
	sessions.mu.Unlock()
	if count != 1 {
		t.Errorf("expected 1 persisted session, got %d", count)
	}
	if started != 0 {
		t.Errorf("an agent session records no session start, got %d", started)
	}
}

// An agent, a sandbox and the registry's claims reach the token unchanged.
func TestExchangeInstance_TokenClaims(t *testing.T) {
	tests := []struct {
		name    string
		p       *Principal
		wantRun string
		kind    string
	}{
		{"agent instance", instancePrincipal("platform-team", "agent-99", ""), "", "agent"},
		{"sandbox instance", instancePrincipal("platform-team", "agent-99", "run-7"), "run-7", "sandbox"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, _, _, _ := newFullTestService(t)
			resp, err := svc.ExchangeInstance(context.Background(), instanceRequest(tc.p))
			if err != nil {
				t.Fatalf("ExchangeInstance: %v", err)
			}
			claims, err := svc.parseToken(resp.AccessToken)
			if err != nil {
				t.Fatalf("parseToken: %v", err)
			}
			// The subject is the agent principal; a sandbox shares it with its agent.
			if claims.Subject != "agent:platform-team/agent-99" {
				t.Errorf("sub: got %q", claims.Subject)
			}
			if claims.Keelgate.TenantID != "platform-team" {
				t.Errorf("tenant_id: got %q, want %q", claims.Keelgate.TenantID, "platform-team")
			}
			if claims.Keelgate.PrincipalType != PrincipalTypeAgent {
				t.Errorf("principal_type: got %q, want %q", claims.Keelgate.PrincipalType, PrincipalTypeAgent)
			}
			if claims.Keelgate.IdentitySource != IdentitySourceAttested {
				t.Errorf("identity_source: got %q, want %q", claims.Keelgate.IdentitySource, IdentitySourceAttested)
			}
			if claims.Keelgate.DisplayName != "agent-99" || token.AgentSlug(claims) != "agent-99" {
				t.Errorf("display name %q, slug %q", claims.Keelgate.DisplayName, token.AgentSlug(claims))
			}
			if got := claims.Keelgate.Claims[token.ClaimRunID]; got != tc.wantRun {
				t.Errorf("run_id claim: got %q, want %q", got, tc.wantRun)
			}
			if got := claims.Keelgate.Claims[token.ClaimInstanceKind]; got != tc.kind {
				t.Errorf("instance_kind claim: got %q, want %q", got, tc.kind)
			}
		})
	}
}

func TestExchangeInstance_RefusedExtraction(t *testing.T) {
	// A request the extractor refuses (not from the gateway, or an unknown
	// instance) gets no token and persists nothing.
	sessions := newMockSessionRepo()
	svc := newTestService(t, sessions, newMockRefreshTokenRepo(), newMockBlocklistRepo(), newMockPATRepo())

	resp, err := svc.ExchangeInstance(context.Background(), httptest.NewRequest(http.MethodPost, "/exchange/instance", nil))
	if !errors.Is(err, ErrNotEgressGateway) {
		t.Fatalf("err = %v, want ErrNotEgressGateway", err)
	}
	if resp != nil || len(sessions.sessions) != 0 {
		t.Errorf("refused exchange returned %v and persisted %d sessions", resp, len(sessions.sessions))
	}
}

func TestExchangeInstance_SessionPersistError(t *testing.T) {
	sessions := newMockSessionRepo()
	sessions.createErr = errors.New("db unavailable")
	svc := newTestService(t, sessions, newMockRefreshTokenRepo(), newMockBlocklistRepo(), newMockPATRepo())

	if _, err := svc.ExchangeInstance(context.Background(), instanceRequest(instancePrincipal("platform-team", "agent-1", ""))); err == nil {
		t.Fatal("expected error when session persistence fails")
	}
}

func TestExchangeInstance_AgentRecord(t *testing.T) {
	tests := []struct {
		name       string
		p          *Principal
		wantErr    error
		wantLookup []string
	}{
		{"existing agent", instancePrincipal("acme", "deploy-bot", ""), nil, []string{"acme/deploy-bot"}},
		{"sandbox of an existing agent", instancePrincipal("acme", "deploy-bot", "run-1"), nil, []string{"acme/deploy-bot"}},
		{"unknown slug", instancePrincipal("acme", "s2z-pooltest", ""), ErrAgentNotFound, []string{"acme/s2z-pooltest"}},
		{"sandbox of an unknown agent", instancePrincipal("acme", "s2z-pooltest", "run-1"), ErrAgentNotFound, []string{"acme/s2z-pooltest"}},
		{"slug live in another tenant", instancePrincipal("other", "deploy-bot", ""), ErrAgentNotFound, []string{"other/deploy-bot"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sessions := newMockSessionRepo()
			svc := newTestService(t, sessions, newMockRefreshTokenRepo(), newMockBlocklistRepo(), newMockPATRepo())
			agents := &mockAgentRegistry{live: map[string]bool{"acme/deploy-bot": true}}
			svc.agents = agents

			resp, err := svc.ExchangeInstance(context.Background(), instanceRequest(tc.p))
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ExchangeInstance err = %v, want %v", err, tc.wantErr)
			}
			if !slices.Equal(agents.lookups, tc.wantLookup) {
				t.Errorf("lookups = %v, want %v", agents.lookups, tc.wantLookup)
			}
			sessions.mu.Lock()
			count := len(sessions.sessions)
			sessions.mu.Unlock()
			if tc.wantErr != nil {
				if resp != nil || count != 0 {
					t.Errorf("refused exchange returned %v and persisted %d sessions", resp, count)
				}
				return
			}
			if resp == nil || resp.AccessToken == "" || count != 1 {
				t.Errorf("exchange returned %v and persisted %d sessions, want a token and 1 session", resp, count)
			}
		})
	}
}

func TestExchangeInstance_UnknownAgentSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() {
		otel.SetTracerProvider(previous)
		_ = provider.Shutdown(context.Background())
	})
	svc := newTestService(t, newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(), newMockPATRepo())
	svc.agents = &mockAgentRegistry{}

	if _, err := svc.ExchangeInstance(context.Background(), instanceRequest(instancePrincipal("acme", "s2z-pooltest", ""))); !errors.Is(err, ErrAgentNotFound) {
		t.Fatalf("ExchangeInstance err = %v, want ErrAgentNotFound", err)
	}
	spans := recorder.Ended()
	if len(spans) != 1 || spans[0].Status().Code != codes.Error || spans[0].Status().Description != errSpanAgentNotFound.Error() {
		t.Fatalf("want one span with status %q, got %d spans", errSpanAgentNotFound, len(spans))
	}
}

func TestExchangeInstance_AgentLookupError(t *testing.T) {
	sessions := newMockSessionRepo()
	svc := newTestService(t, sessions, newMockRefreshTokenRepo(), newMockBlocklistRepo(), newMockPATRepo())
	lookupErr := errors.New("db unavailable")
	svc.agents = &mockAgentRegistry{err: lookupErr}

	_, err := svc.ExchangeInstance(context.Background(), instanceRequest(instancePrincipal("acme", "deploy-bot", "")))
	if !errors.Is(err, lookupErr) {
		t.Fatalf("ExchangeInstance err = %v, want %v", err, lookupErr)
	}
	if len(sessions.sessions) != 0 {
		t.Errorf("persisted %d sessions, want 0", len(sessions.sessions))
	}
}

// ── ExchangeComponent ─────────────────────────────────────────────────────────

func TestExchangeComponent_PersistsASystemSession(t *testing.T) {
	sessions := newMockSessionRepo()
	svc := newTestService(t, sessions, newMockRefreshTokenRepo(), newMockBlocklistRepo(), newMockPATRepo())
	svc.SetComponentCredentials(fixedComponents{"tool-gateway", "s3cret"})

	resp, err := svc.ExchangeComponent(context.Background(), "tool-gateway", "s3cret")
	if err != nil {
		t.Fatalf("ExchangeComponent: %v", err)
	}
	claims, err := svc.parseToken(resp.AccessToken)
	if err != nil {
		t.Fatalf("parseToken: %v", err)
	}
	if claims.Keelgate.PrincipalType != PrincipalTypeSystem || claims.Keelgate.DisplayName != "tool-gateway" ||
		claims.Keelgate.IdentitySource != IdentitySourcePlatform || claims.Subject != "system:tool-gateway" {
		t.Errorf("claims = %+v sub %q", claims.Keelgate, claims.Subject)
	}
	if len(sessions.sessions) != 1 {
		t.Errorf("persisted %d sessions, want 1", len(sessions.sessions))
	}
}

func TestExchangeComponent_RefusesWithoutAMatchingCredential(t *testing.T) {
	sessions := newMockSessionRepo()
	svc := newTestService(t, sessions, newMockRefreshTokenRepo(), newMockBlocklistRepo(), newMockPATRepo())
	svc.SetComponentCredentials(fixedComponents{"tool-gateway", "s3cret"})

	for _, tc := range [][2]string{{"tool-gateway", "wrong"}, {"inference-gateway", "s3cret"}, {"tool-gateway", ""}} {
		resp, err := svc.ExchangeComponent(context.Background(), tc[0], tc[1])
		if !errors.Is(err, ErrComponentCredentialInvalid) || resp != nil {
			t.Errorf("ExchangeComponent(%q, %q) = %v, %v; want ErrComponentCredentialInvalid", tc[0], tc[1], resp, err)
		}
	}
	if len(sessions.sessions) != 0 {
		t.Errorf("persisted %d sessions, want 0", len(sessions.sessions))
	}
}

// ── RefreshSession ────────────────────────────────────────────────────────────

func TestRefreshSession_Success(t *testing.T) {
	svc, sessions, refreshTokens, _, _ := newFullTestService(t)

	rawRefresh := "original-refresh-token"
	seedSession(sessions, "session-1", "jti-1")
	seedRefreshToken(refreshTokens, "rt-1", "session-1", rawRefresh)

	resp, err := svc.RefreshSession(context.Background(), SessionRequest{
		TenantID:     "tenant-1",
		GrantType:    "refresh_token",
		RefreshToken: rawRefresh,
	})
	if err != nil {
		t.Fatalf("RefreshSession: %v", err)
	}
	if resp.AccessToken == "" {
		t.Error("expected non-empty access token")
	}
	if resp.RefreshToken == "" {
		t.Error("expected non-empty refresh token (rotation)")
	}
	if resp.RefreshToken == rawRefresh {
		t.Error("rotated refresh token must differ from the original")
	}
	if len(sessions.started) != 0 {
		t.Errorf("a refresh records no session start, got %d", len(sessions.started))
	}
}

func TestRefreshSession_OldTokenRevoked(t *testing.T) {
	// After a successful refresh, the original refresh token must be revoked.
	svc, sessions, refreshTokens, _, _ := newFullTestService(t)

	rawRefresh := "original-token"
	seedSession(sessions, "session-1", "jti-1")
	rt := seedRefreshToken(refreshTokens, "rt-1", "session-1", rawRefresh)

	_, err := svc.RefreshSession(context.Background(), SessionRequest{
		TenantID:     "tenant-1",
		GrantType:    "refresh_token",
		RefreshToken: rawRefresh,
	})
	if err != nil {
		t.Fatalf("RefreshSession: %v", err)
	}

	refreshTokens.mu.Lock()
	revoked := rt.RevokedAt
	refreshTokens.mu.Unlock()

	if revoked == nil {
		t.Error("original refresh token was not revoked after rotation")
	}
}

func TestRefreshSession_TokenNotFound(t *testing.T) {
	svc, _, _, _, _ := newFullTestService(t)
	_, err := svc.RefreshSession(context.Background(), SessionRequest{
		TenantID:     "tenant-1",
		GrantType:    "refresh_token",
		RefreshToken: "nonexistent-token",
	})
	if !errors.Is(err, ErrRefreshTokenNotFound) {
		t.Errorf("expected ErrRefreshTokenNotFound, got %v", err)
	}
}

func TestRefreshSession_TokenRevoked(t *testing.T) {
	svc, sessions, refreshTokens, _, _ := newFullTestService(t)

	rawRefresh := "revoked-token"
	seedSession(sessions, "session-1", "jti-1")
	rt := seedRefreshToken(refreshTokens, "rt-1", "session-1", rawRefresh)

	revokedAt := time.Now().Add(-time.Minute)
	refreshTokens.mu.Lock()
	rt.RevokedAt = &revokedAt
	refreshTokens.mu.Unlock()

	_, err := svc.RefreshSession(context.Background(), SessionRequest{
		TenantID:     "tenant-1",
		GrantType:    "refresh_token",
		RefreshToken: rawRefresh,
	})
	if !errors.Is(err, ErrRefreshTokenRevoked) {
		t.Errorf("expected ErrRefreshTokenRevoked, got %v", err)
	}
}

func TestRefreshSession_TokenExpired(t *testing.T) {
	svc, sessions, refreshTokens, _, _ := newFullTestService(t)

	rawRefresh := "expired-token"
	seedSession(sessions, "session-1", "jti-1")
	rt := seedRefreshToken(refreshTokens, "rt-1", "session-1", rawRefresh)

	refreshTokens.mu.Lock()
	rt.ExpiresAt = time.Now().Add(-time.Hour)
	refreshTokens.mu.Unlock()

	_, err := svc.RefreshSession(context.Background(), SessionRequest{
		TenantID:     "tenant-1",
		GrantType:    "refresh_token",
		RefreshToken: rawRefresh,
	})
	if !errors.Is(err, ErrRefreshTokenExpired) {
		t.Errorf("expected ErrRefreshTokenExpired, got %v", err)
	}
}

func TestRefreshSession_SessionRevoked(t *testing.T) {
	svc, sessions, refreshTokens, _, _ := newFullTestService(t)

	rawRefresh := "valid-token"
	s := seedSession(sessions, "session-1", "jti-1")
	seedRefreshToken(refreshTokens, "rt-1", "session-1", rawRefresh)

	revokedAt := time.Now().Add(-time.Minute)
	sessions.mu.Lock()
	s.RevokedAt = &revokedAt
	sessions.mu.Unlock()

	_, err := svc.RefreshSession(context.Background(), SessionRequest{
		TenantID:     "tenant-1",
		GrantType:    "refresh_token",
		RefreshToken: rawRefresh,
	})
	if !errors.Is(err, ErrTokenRevoked) {
		t.Errorf("expected ErrTokenRevoked, got %v", err)
	}
}

func TestRefreshSession_DBErrorNotMasked(t *testing.T) {
	// A real DB error from GetRefreshTokenByHash must not be masked as
	// ErrRefreshTokenNotFound.
	sessions := newMockSessionRepo()
	refreshTokens := newMockRefreshTokenRepo()
	refreshTokens.getByHashErr = errors.New("connection reset by peer")
	svc := newTestService(t, sessions, refreshTokens, newMockBlocklistRepo(), newMockPATRepo())

	_, err := svc.RefreshSession(context.Background(), SessionRequest{
		TenantID:     "tenant-1",
		GrantType:    "refresh_token",
		RefreshToken: "any-token",
	})
	if err == nil {
		t.Fatal("expected error from DB failure")
	}
	if errors.Is(err, ErrRefreshTokenNotFound) {
		t.Error("DB error must not be masked as ErrRefreshTokenNotFound")
	}
}

// ── RevokeToken — access_token path ──────────────────────────────────────────

func TestRevokeToken_AccessToken_Success(t *testing.T) {
	svc, sessions, _, blocklist, _ := newFullTestService(t)

	// Build a valid signed token using the service's own key.
	principal := &Principal{
		ID:             "user-1",
		Type:           PrincipalTypeHuman,
		TenantID:       "tenant-1",
		DisplayName:    "Test User",
		IdentitySource: IdentitySourceFederated,
	}
	jti := "test-jti-1"
	sessionID := "test-session-1"
	now := time.Now()
	ttl := time.Hour
	token, err := svc.signToken(principal, jti, sessionID, "", now, ttl)
	if err != nil {
		t.Fatalf("signToken: %v", err)
	}

	// Pre-seed the session so revocation can look it up.
	seedSession(sessions, sessionID, jti)

	err = svc.RevokeToken(context.Background(), RevokeRequest{
		Token:     token,
		TokenType: "access_token",
	})
	if err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}

	// JTI must be blocked.
	blocked, err := blocklist.IsBlocked(context.Background(), jti)
	if err != nil {
		t.Fatalf("IsBlocked: %v", err)
	}
	if !blocked {
		t.Error("JTI was not added to the blocklist after revocation")
	}
}

func TestRevokeToken_AccessToken_InvalidJWT(t *testing.T) {
	svc, _, _, _, _ := newFullTestService(t)
	err := svc.RevokeToken(context.Background(), RevokeRequest{
		Token:     "not.a.jwt",
		TokenType: "access_token",
	})
	if !errors.Is(err, ErrInvalidToken) {
		t.Errorf("expected ErrInvalidToken, got %v", err)
	}
}

// TestRevokeToken_AccessToken_AlreadyBlocked verifies that revoking an access
// token whose JTI is already in the blocklist is idempotent — BlockJTI on the
// mock simply overwrites the key, so the service returns nil (RFC 7009 §2.1).
func TestRevokeToken_AccessToken_AlreadyBlocked(t *testing.T) {
	svc, sessions, _, blocklist, _ := newFullTestService(t)

	principal := &Principal{
		ID:             "user-1",
		Type:           PrincipalTypeHuman,
		TenantID:       "tenant-1",
		IdentitySource: IdentitySourceFederated,
	}
	jti := "blocked-jti"
	token, err := svc.signToken(principal, jti, "sess-1", "", time.Now(), time.Hour)
	if err != nil {
		t.Fatalf("signToken: %v", err)
	}

	// Pre-seed the blocklist to simulate prior revocation.
	blocklist.mu.Lock()
	blocklist.blocked[jti] = true
	blocklist.mu.Unlock()
	// Session must exist so GetSessionByJTI returns it successfully.
	seedSession(sessions, "sess-1", jti)

	err = svc.RevokeToken(context.Background(), RevokeRequest{
		Token:     token,
		TokenType: "access_token",
	})
	// BlockJTI is idempotent — no error expected.
	if err != nil {
		t.Errorf("expected nil for idempotent revocation, got %v", err)
	}
}

func TestRevokeToken_AccessToken_SessionNotFoundIsOK(t *testing.T) {
	// revokeAccessToken tolerates ErrSessionNotFound from GetSessionByJTI —
	// the token may have been issued for a session that no longer exists.
	svc, _, _, _, _ := newFullTestService(t)

	principal := &Principal{
		ID:             "user-1",
		Type:           PrincipalTypeHuman,
		TenantID:       "tenant-1",
		IdentitySource: IdentitySourceFederated,
	}
	token, err := svc.signToken(principal, "jti-no-session", "sess-missing", "", time.Now(), time.Hour)
	if err != nil {
		t.Fatalf("signToken: %v", err)
	}

	// No session seeded — GetSessionByJTI will return ErrSessionNotFound.
	err = svc.RevokeToken(context.Background(), RevokeRequest{
		Token:     token,
		TokenType: "access_token",
	})
	if err != nil {
		t.Errorf("expected nil error when session is not found, got %v", err)
	}
}

// ── RevokeToken — refresh_token path ─────────────────────────────────────────

func TestRevokeToken_RefreshToken_Success(t *testing.T) {
	svc, _, refreshTokens, _, _ := newFullTestService(t)

	rawRefresh := "opaque-refresh-1"
	rt := seedRefreshToken(refreshTokens, "rt-1", "session-1", rawRefresh)

	err := svc.RevokeToken(context.Background(), RevokeRequest{
		Token:     rawRefresh,
		TokenType: "refresh_token",
	})
	if err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}

	refreshTokens.mu.Lock()
	revoked := rt.RevokedAt
	refreshTokens.mu.Unlock()

	if revoked == nil {
		t.Error("refresh token was not marked as revoked")
	}
}

func TestRevokeToken_RefreshToken_NotFound(t *testing.T) {
	// RFC 7009 §2.1: the server must respond with 200/204 even when the token
	// never existed or was already revoked. Returning ErrRefreshTokenNotFound
	// here would be a protocol violation.
	svc, _, _, _, _ := newFullTestService(t)
	err := svc.RevokeToken(context.Background(), RevokeRequest{
		Token:     "nonexistent-refresh-token",
		TokenType: "refresh_token",
	})
	if err != nil {
		t.Errorf("expected nil (idempotent revocation), got %v", err)
	}
}

func TestRevokeToken_RefreshToken_DBErrorNotMasked(t *testing.T) {
	sessions := newMockSessionRepo()
	refreshTokens := newMockRefreshTokenRepo()
	refreshTokens.getByHashErr = errors.New("db timeout")
	svc := newTestService(t, sessions, refreshTokens, newMockBlocklistRepo(), newMockPATRepo())

	err := svc.RevokeToken(context.Background(), RevokeRequest{
		Token:     "any-token",
		TokenType: "refresh_token",
	})
	if err == nil {
		t.Fatal("expected error from DB failure")
	}
	if errors.Is(err, ErrRefreshTokenNotFound) {
		t.Error("DB error must not be masked as ErrRefreshTokenNotFound")
	}
}

// ── RevokeToken — unsupported token type ─────────────────────────────────────

func TestRevokeToken_UnsupportedTokenType(t *testing.T) {
	svc, _, _, _, _ := newFullTestService(t)
	err := svc.RevokeToken(context.Background(), RevokeRequest{
		Token:     "any-token",
		TokenType: "id_token",
	})
	if !errors.Is(err, ErrUnsupportedTokenType) {
		t.Errorf("expected ErrUnsupportedTokenType, got %v", err)
	}
}

// ── InitiateDeviceAuth ────────────────────────────────────────────────────────

func TestInitiateDeviceAuth_NoOIDC(t *testing.T) {
	svc, _, _, _, _ := newFullTestService(t)
	_, err := svc.InitiateDeviceAuth(context.Background(), DeviceAuthRequest{
		TenantID: "tenant-1",
	})
	if !errors.Is(err, ErrOIDCNotConfigured) {
		t.Errorf("expected ErrOIDCNotConfigured, got %v", err)
	}
}

func TestInitiateDeviceAuth_WithOIDC_ReturnsDeviceCode(t *testing.T) {
	issuer, _ := newOIDCTestServer(t)
	svc := newTestServiceWithOIDC(t, issuer,
		newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(),
	)

	resp, err := svc.InitiateDeviceAuth(context.Background(), DeviceAuthRequest{
		TenantID: "tenant-1",
	})
	if err != nil {
		t.Fatalf("InitiateDeviceAuth: %v", err)
	}
	if resp.DeviceCode == "" {
		t.Error("expected non-empty device_code")
	}
	if resp.UserCode == "" {
		t.Error("expected non-empty user_code")
	}
	if resp.VerificationURI == "" {
		t.Error("expected non-empty verification_uri")
	}
}

// ── PollDeviceAuth — error sentinel mapping ───────────────────────────────────

func TestPollDeviceAuth_AuthorizationPending(t *testing.T) {
	issuer, setResp := newOIDCTestServer(t)
	setResp(http.StatusBadRequest, `{"error":"authorization_pending"}`)
	svc := newTestServiceWithOIDC(t, issuer,
		newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(),
	)

	_, err := svc.PollDeviceAuth(context.Background(), SessionRequest{
		TenantID:   "tenant-1",
		DeviceCode: "test-device-code",
	})
	if !errors.Is(err, ErrAuthorizationPending) {
		t.Errorf("expected ErrAuthorizationPending, got %v", err)
	}
}

func TestPollDeviceAuth_SlowDown(t *testing.T) {
	issuer, setResp := newOIDCTestServer(t)
	setResp(http.StatusBadRequest, `{"error":"slow_down"}`)
	svc := newTestServiceWithOIDC(t, issuer,
		newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(),
	)

	_, err := svc.PollDeviceAuth(context.Background(), SessionRequest{
		TenantID:   "tenant-1",
		DeviceCode: "test-device-code",
	})
	if !errors.Is(err, ErrSlowDown) {
		t.Errorf("expected ErrSlowDown, got %v", err)
	}
}

func TestPollDeviceAuth_AccessDenied(t *testing.T) {
	issuer, setResp := newOIDCTestServer(t)
	setResp(http.StatusBadRequest, `{"error":"access_denied"}`)
	svc := newTestServiceWithOIDC(t, issuer,
		newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(),
	)

	_, err := svc.PollDeviceAuth(context.Background(), SessionRequest{
		TenantID:   "tenant-1",
		DeviceCode: "test-device-code",
	})
	if !errors.Is(err, ErrAccessDenied) {
		t.Errorf("expected ErrAccessDenied, got %v", err)
	}
}

func TestPollDeviceAuth_ExpiredToken(t *testing.T) {
	issuer, setResp := newOIDCTestServer(t)
	setResp(http.StatusBadRequest, `{"error":"expired_token"}`)
	svc := newTestServiceWithOIDC(t, issuer,
		newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(),
	)

	_, err := svc.PollDeviceAuth(context.Background(), SessionRequest{
		TenantID:   "tenant-1",
		DeviceCode: "test-device-code",
	})
	if !errors.Is(err, ErrDeviceCodeExpired) {
		t.Errorf("expected ErrDeviceCodeExpired, got %v", err)
	}
}

func TestPollDeviceAuth_NoOIDC(t *testing.T) {
	svc, _, _, _, _ := newFullTestService(t)
	_, err := svc.PollDeviceAuth(context.Background(), SessionRequest{
		TenantID:   "tenant-1",
		DeviceCode: "any-code",
	})
	if !errors.Is(err, ErrOIDCNotConfigured) {
		t.Errorf("expected ErrOIDCNotConfigured, got %v", err)
	}
}

// ── ExchangeIDToken ───────────────────────────────────────────────────────────

func TestExchangeIDToken_Success(t *testing.T) {
	issuer, issueIDToken := newSigningOIDCTestServer(t)
	svc := newTestServiceWithOIDC(t, issuer,
		newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(),
	)

	idToken := issueIDToken("test-client", "user-sub-1", "alice@example.com", "Alice Example")

	resp, err := svc.ExchangeIDToken(context.Background(), SessionRequest{
		TenantID: "tenant-1",
		IDToken:  idToken,
	})
	if err != nil {
		t.Fatalf("ExchangeIDToken: %v", err)
	}
	if resp.AccessToken == "" {
		t.Error("expected non-empty access_token")
	}
	if resp.RefreshToken == "" {
		t.Error("expected non-empty refresh_token")
	}
}

func TestExchangeIDToken_InvalidToken(t *testing.T) {
	issuer, _ := newSigningOIDCTestServer(t)
	svc := newTestServiceWithOIDC(t, issuer,
		newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(),
	)

	_, err := svc.ExchangeIDToken(context.Background(), SessionRequest{
		TenantID: "tenant-1",
		IDToken:  "not.a.valid.jwt",
	})
	if !errors.Is(err, ErrIDTokenInvalid) {
		t.Errorf("expected ErrIDTokenInvalid, got %v", err)
	}
}

func TestExchangeIDToken_UnknownTenant(t *testing.T) {
	svc, _, _, _, _ := newFullTestService(t)

	_, err := svc.ExchangeIDToken(context.Background(), SessionRequest{
		TenantID: "nonexistent-tenant",
		IDToken:  "any.token.value",
	})
	if !errors.Is(err, ErrOIDCNotConfigured) {
		t.Errorf("expected ErrOIDCNotConfigured, got %v", err)
	}
}

func TestExchangeIDToken_PropagatesRoles(t *testing.T) {
	issuer, _, key := newSigningOIDCTestServerWithKey(t)
	svc := newTestServiceWithOIDC(t, issuer,
		newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(),
	)

	// Issue an ID token that includes a roles claim.
	idToken := issueIDTokenWithRoles(t, issuer, "test-client", "user-sub-1", "alice@example.com", "Alice", []string{"tenant-admin", "analyst"}, key)

	resp, err := svc.ExchangeIDToken(context.Background(), SessionRequest{
		TenantID: "tenant-1",
		IDToken:  idToken,
	})
	if err != nil {
		t.Fatalf("ExchangeIDToken: %v", err)
	}

	// Decode the access token (unverified — trusted from our own service)
	// and check that keelgate.claims.roles was populated.
	parts := strings.Split(resp.AccessToken, ".")
	if len(parts) != 3 {
		t.Fatalf("expected 3-part JWT, got %d parts", len(parts))
	}

	// jwt.MapClaims.ParseUnverified is fine here — we issued the token.
	parser := jwt.NewParser(jwt.WithoutClaimsValidation())
	tok, _, err := parser.ParseUnverified(resp.AccessToken, jwt.MapClaims{})
	if err != nil {
		t.Fatalf("parse access token: %v", err)
	}

	claims, ok := tok.Claims.(jwt.MapClaims)
	if !ok {
		t.Fatal("expected MapClaims")
	}

	keelgate, ok := claims["keelgate"].(map[string]any)
	if !ok {
		t.Fatal("expected keelgate claims object")
	}

	keelgateClaims, ok := keelgate["claims"].(map[string]any)
	if !ok {
		t.Fatal("expected keelgate.claims map")
	}

	rolesRaw, ok := keelgateClaims["roles"]
	if !ok {
		t.Fatal("expected keelgate.claims.roles to be set")
	}

	rolesStr, ok := rolesRaw.(string)
	if !ok {
		t.Fatalf("expected roles to be a string, got %T", rolesRaw)
	}

	if rolesStr != "tenant-admin,analyst" {
		t.Errorf("expected roles %q, got %q", "tenant-admin,analyst", rolesStr)
	}
}

func TestExchangeIDToken_PropagatesGroupsAsRoles(t *testing.T) {
	// OIDC providers like Dex (LDAP connector) use the "groups" claim instead
	// of "roles". The identity service should merge groups into roles.
	issuer, _, key := newSigningOIDCTestServerWithKey(t)
	svc := newTestServiceWithOIDC(t, issuer,
		newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(),
	)

	idToken := issueIDTokenWithGroups(t, issuer, "test-client", "user-sub-1", "alice@example.com", "Alice", []string{"platform-admin", "users"}, key)

	resp, err := svc.ExchangeIDToken(context.Background(), SessionRequest{
		TenantID: "tenant-1",
		IDToken:  idToken,
	})
	if err != nil {
		t.Fatalf("ExchangeIDToken: %v", err)
	}

	parser := jwt.NewParser(jwt.WithoutClaimsValidation())
	tok, _, err := parser.ParseUnverified(resp.AccessToken, jwt.MapClaims{})
	if err != nil {
		t.Fatalf("parse access token: %v", err)
	}

	claims := tok.Claims.(jwt.MapClaims)
	keelgate := claims["keelgate"].(map[string]any)
	keelgateClaims := keelgate["claims"].(map[string]any)

	rolesStr, ok := keelgateClaims["roles"].(string)
	if !ok {
		t.Fatal("expected keelgate.claims.roles to be set as a string")
	}

	if rolesStr != "platform-admin,users" {
		t.Errorf("expected roles %q, got %q", "platform-admin,users", rolesStr)
	}
}

func TestExchangeIDToken_NoRolesOmitsClaimField(t *testing.T) {
	// When the OIDC token has no roles claim, the platform token should NOT
	// have a roles field in keelgate.claims (avoids empty string pollution).
	issuer, issueIDToken := newSigningOIDCTestServer(t)
	svc := newTestServiceWithOIDC(t, issuer,
		newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(),
	)

	idToken := issueIDToken("test-client", "user-sub-1", "bob@example.com", "Bob")

	resp, err := svc.ExchangeIDToken(context.Background(), SessionRequest{
		TenantID: "tenant-1",
		IDToken:  idToken,
	})
	if err != nil {
		t.Fatalf("ExchangeIDToken: %v", err)
	}

	parser := jwt.NewParser(jwt.WithoutClaimsValidation())
	tok, _, err := parser.ParseUnverified(resp.AccessToken, jwt.MapClaims{})
	if err != nil {
		t.Fatalf("parse access token: %v", err)
	}

	claims := tok.Claims.(jwt.MapClaims)
	keelgate := claims["keelgate"].(map[string]any)
	keelgateClaims, ok := keelgate["claims"].(map[string]any)
	if !ok {
		t.Fatal("expected keelgate.claims map")
	}

	if _, hasRoles := keelgateClaims["roles"]; hasRoles {
		t.Error("expected no roles field when OIDC token has no roles claim")
	}
}

// ── DiscoverTenantByEmail ─────────────────────────────────────────────────────

func TestDiscoverTenantByEmail_Success(t *testing.T) {
	issuer, _ := newOIDCTestServer(t)
	svc := newTestServiceWithDomains(t, issuer, []string{"acme.com", "acme.io"})

	disc, err := svc.DiscoverTenantByEmail(context.Background(), "alice@acme.com")
	if err != nil {
		t.Fatalf("DiscoverTenantByEmail: %v", err)
	}
	if disc.TenantID != "tenant-1" {
		t.Errorf("TenantID = %q, want %q", disc.TenantID, "tenant-1")
	}
	if disc.ClientID != "test-client" {
		t.Errorf("ClientID = %q, want %q", disc.ClientID, "test-client")
	}
}

func TestDiscoverTenantByEmail_CaseInsensitive(t *testing.T) {
	issuer, _ := newOIDCTestServer(t)
	svc := newTestServiceWithDomains(t, issuer, []string{"acme.com"})

	_, err := svc.DiscoverTenantByEmail(context.Background(), "alice@ACME.COM")
	if err != nil {
		t.Errorf("expected case-insensitive match, got %v", err)
	}
}

func TestDiscoverTenantByEmail_UnknownDomain(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() {
		otel.SetTracerProvider(previous)
		_ = provider.Shutdown(context.Background())
	})

	issuer, _ := newOIDCTestServer(t)
	svc := newTestServiceWithDomains(t, issuer, []string{"acme.com"})

	_, err := svc.DiscoverTenantByEmail(context.Background(), "bob@other.com")
	if !errors.Is(err, ErrTenantNotFound) {
		t.Errorf("expected ErrTenantNotFound, got %v", err)
	}
	spans := recorder.Ended()
	if len(spans) != 1 || spans[0].Status().Code != codes.Unset {
		t.Fatalf("want one span with Unset status, got %d spans", len(spans))
	}
}

func TestDiscoverTenantByEmail_NoAtSign(t *testing.T) {
	issuer, _ := newOIDCTestServer(t)
	svc := newTestServiceWithDomains(t, issuer, []string{"acme.com"})

	_, err := svc.DiscoverTenantByEmail(context.Background(), "notanemail")
	if !errors.Is(err, ErrInvalidEmailFormat) {
		t.Errorf("expected ErrInvalidEmailFormat, got %v", err)
	}
}

func TestDiscoverTenantByEmail_EmptyDomain(t *testing.T) {
	issuer, _ := newOIDCTestServer(t)
	svc := newTestServiceWithDomains(t, issuer, []string{"acme.com"})

	_, err := svc.DiscoverTenantByEmail(context.Background(), "alice@")
	if !errors.Is(err, ErrInvalidEmailFormat) {
		t.Errorf("expected ErrInvalidEmailFormat, got %v", err)
	}
}

func TestRefreshSession_AFailedRenewalKeepsTheSession(t *testing.T) {
	sessions, refresh := newMockSessionRepo(), newMockRefreshTokenRepo()
	svc := newTestService(t, sessions, refresh, newMockBlocklistRepo(), newMockPATRepo())
	ctx := context.Background()
	first, err := svc.createSession(ctx, &Principal{ID: "u", Type: PrincipalTypeHuman, TenantID: "t"}, nil, true)
	if err != nil {
		t.Fatalf("createSession: %v", err)
	}

	sessions.createErr = errors.New("database restarting")
	if _, err := svc.RefreshSession(ctx, SessionRequest{RefreshToken: first.RefreshToken}); err == nil {
		t.Fatal("RefreshSession succeeded while the session could not be stored")
	}
	sessions.createErr = nil

	next, err := svc.RefreshSession(ctx, SessionRequest{RefreshToken: first.RefreshToken})
	if err != nil {
		t.Fatalf("the same refresh token no longer works: %v", err)
	}
	if _, err := svc.RefreshSession(ctx, SessionRequest{RefreshToken: first.RefreshToken}); !errors.Is(err, ErrRefreshTokenRevoked) {
		t.Errorf("a used refresh token = %v, want ErrRefreshTokenRevoked", err)
	}
	if next.RefreshToken == first.RefreshToken {
		t.Error("the refresh token was not rotated")
	}
	if len(sessions.started) != 1 {
		t.Errorf("sessions recorded as a sign-in = %d, want only the first", len(sessions.started))
	}
}
