package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

// Every service accepts a personal access token as it was issued. A prefix in
// front of anything else opens nothing, and a revoked token stays refused.
func TestAuthMiddleware_PersonalAccessToken(t *testing.T) {
	s := tokentest.NewSigner(t)
	issued := s.PAT(t, "pat-1", "acme")
	revoked := s.PAT(t, "pat-revoked", "acme")

	for _, tc := range []struct {
		name, bearer string
		want         int
	}{
		{"as issued", issued, http.StatusOK},
		{"without the prefix", strings.TrimPrefix(issued, token.PATPrefix), http.StatusOK},
		{"revoked", revoked, http.StatusUnauthorized},
		{"prefix alone", token.PATPrefix, http.StatusUnauthorized},
		{"prefix twice", token.PATPrefix + issued, http.StatusUnauthorized},
		{"prefix before a token of another key", token.PATPrefix + tokentest.NewSigner(t).Person(t, "jti-1", "acme"), http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got *token.PlatformClaims
			next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got, _ = token.ClaimsFromContext(r.Context()) })
			h := MiddlewareChain(AuthMiddlewareWithRevocation(s.Verifier, tokentest.Blocklist{"jti-pat-revoked": true}, logging.NewLoggerWithOutput(io.Discard)))(next)

			w := httptest.NewRecorder()
			h.ServeHTTP(w, tokentest.Request(http.MethodGet, "/", tc.bearer, ""))
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d (body: %s)", w.Code, tc.want, w.Body)
			}
			if tc.want == http.StatusOK && (got == nil || got.Keelgate.PrincipalType != token.PrincipalTypePAT || got.Keelgate.PatID != "pat-1") {
				t.Errorf("claims = %+v, want the token pat-1", got)
			}
		})
	}
}
