package identity

import (
	"context"
	"testing"
)

// signInAndRenew signs a person in and renews once, as a second tab does in the
// last minutes of the access token.
func signInAndRenew(t *testing.T, svc *Service) (old, renewed *SessionResponse) {
	t.Helper()
	ctx := context.Background()
	principal := &Principal{ID: "user-1", Type: PrincipalTypeHuman, TenantID: "t1", IdentitySource: IdentitySourceFederated}
	old, err := svc.createSession(ctx, principal, nil, true)
	if err != nil {
		t.Fatalf("sign in: %v", err)
	}
	used, _, err := svc.liveRefreshSession(ctx, old.RefreshToken)
	if err != nil {
		t.Fatalf("read the refresh token: %v", err)
	}
	copied := *used
	renewed, err = svc.createSession(ctx, principal, &copied, false)
	if err != nil {
		t.Fatalf("renew: %v", err)
	}
	return old, renewed
}

// A sign-out sends the tokens of the cookie it has, which may be the ones a
// renewal just replaced. Either one has to end the renewed session.
func TestRevokeToken_SigningOutEndsTheRenewedSession(t *testing.T) {
	for _, tokenType := range []string{"access_token", "refresh_token"} {
		t.Run(tokenType, func(t *testing.T) {
			blocklist := newMockBlocklistRepo()
			svc := newTestService(t, newMockSessionRepo(), newMockRefreshTokenRepo(), blocklist, newMockPATRepo())
			old, renewed := signInAndRenew(t, svc)
			sent := old.AccessToken
			if tokenType == "refresh_token" {
				sent = old.RefreshToken
			}

			if err := svc.RevokeToken(context.Background(), RevokeRequest{Token: sent, TokenType: tokenType}); err != nil {
				t.Fatalf("RevokeToken: %v", err)
			}

			if _, _, err := svc.liveRefreshSession(context.Background(), renewed.RefreshToken); err == nil {
				t.Error("the renewed refresh token still renews")
			}
			claims, err := svc.parseToken(renewed.AccessToken)
			if err != nil {
				t.Fatalf("parse the renewed token: %v", err)
			}
			if !blocklist.blocked[claims.ID] {
				t.Error("the renewed access token is not blocked")
			}
		})
	}
}

// Another sign-in of the same person is another family.
func TestRevokeToken_SigningOutKeepsOtherSessions(t *testing.T) {
	svc := newTestService(t, newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(), newMockPATRepo())
	old, _ := signInAndRenew(t, svc)
	_, other := signInAndRenew(t, svc)

	if err := svc.RevokeToken(context.Background(), RevokeRequest{Token: old.AccessToken, TokenType: "access_token"}); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}
	if _, _, err := svc.liveRefreshSession(context.Background(), other.RefreshToken); err != nil {
		t.Errorf("the other session ended: %v", err)
	}
}

// token_type_hint is only a hint (RFC 7009 section 2.1): a wrong one still revokes.
func TestRevokeToken_AWrongHintStillRevokes(t *testing.T) {
	t.Run("access token hinted as a refresh token", func(t *testing.T) {
		blocklist := newMockBlocklistRepo()
		svc := newTestService(t, newMockSessionRepo(), newMockRefreshTokenRepo(), blocklist, newMockPATRepo())
		old, _ := signInAndRenew(t, svc)

		if err := svc.RevokeToken(context.Background(), RevokeRequest{Token: old.AccessToken, TokenType: "refresh_token"}); err != nil {
			t.Fatalf("RevokeToken: %v", err)
		}
		claims, err := svc.parseToken(old.AccessToken)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if !blocklist.blocked[claims.ID] {
			t.Error("the access token is not blocked")
		}
	})
	t.Run("refresh token hinted as an access token", func(t *testing.T) {
		svc := newTestService(t, newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(), newMockPATRepo())
		_, renewed := signInAndRenew(t, svc)

		if err := svc.RevokeToken(context.Background(), RevokeRequest{Token: renewed.RefreshToken, TokenType: "access_token"}); err != nil {
			t.Fatalf("RevokeToken: %v", err)
		}
		if _, _, err := svc.liveRefreshSession(context.Background(), renewed.RefreshToken); err == nil {
			t.Error("the refresh token still renews")
		}
	})
}
