package identity

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

// deviceOIDCServer is an OIDC provider whose token endpoint answers a device
// poll with the ID token last set.
func deviceOIDCServer(t *testing.T) (issuer string, key *rsa.PrivateKey, setIDToken func(string)) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	jwks, err := buildJWKS(&key.PublicKey)
	if err != nil {
		t.Fatalf("build JWKS: %v", err)
	}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	idToken := ""
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": srv.URL, "authorization_endpoint": srv.URL + "/authorize", "token_endpoint": srv.URL + "/token",
			"jwks_uri": srv.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(jwks) })
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": idToken})
	})
	return srv.URL, key, func(s string) { idToken = s }
}

// adminRegistry renders one tenant per entry of admins, a YAML flow mapping or
// "" for none. Every tenant shares the issuer, client and email domain and is
// bound to the group of its own name.
func adminRegistry(issuer string, admins map[string]string) string {
	var b strings.Builder
	b.WriteString("version: \"v1\"\ntenants:\n")
	for id, list := range admins {
		fmt.Fprintf(&b, "  - id: %q\n    state: active\n    oidc:\n      issuerURL: %q\n      clientID: test-client\n      emailDomains: [acme.com]\n      claimBinding: {claim: groups, values: [%q]}\n", id, issuer, id)
		if list != "" {
			fmt.Fprintf(&b, "    admins: %s\n", list)
		}
	}
	return b.String()
}

// tokenRoles returns the roles of the access token of resp.
func tokenRoles(t *testing.T, resp *SessionResponse) string {
	t.Helper()
	tok, _, err := jwt.NewParser(jwt.WithoutClaimsValidation()).ParseUnverified(resp.AccessToken, jwt.MapClaims{})
	if err != nil {
		t.Fatalf("parse access token: %v", err)
	}
	k := tok.Claims.(jwt.MapClaims)["keelgate"].(map[string]any)
	claims, _ := k["claims"].(map[string]any)
	roles, _ := claims["roles"].(string)
	return roles
}

func TestAdmins_Matching(t *testing.T) {
	issuer, key, setIDToken := deviceOIDCServer(t)
	const list = `{groups: [leads], emails: ["Ana@Acme.com", "kim@acme.com"], subjects: [Sub-9]}`
	tests := []struct {
		name   string
		admins string
		claims jwt.MapClaims
		want   string
	}{
		{"group of the groups claim", list, jwt.MapClaims{"groups": []string{"eng", "leads"}}, "eng,leads,platform-admin"},
		{"group of the roles claim", list, jwt.MapClaims{"roles": []string{"leads"}}, "leads,eng,platform-admin"},
		{"group of another case", list, jwt.MapClaims{"groups": []string{"eng", "Leads"}}, "eng,Leads"},
		{"verified email of another case", list, jwt.MapClaims{"email": "ana@acme.COM", "email_verified": true}, "eng,platform-admin"},
		{"unverified email", list, jwt.MapClaims{"email": "ana@acme.com", "email_verified": false}, "eng"},
		{"email without email_verified", list, jwt.MapClaims{"email": "ana@acme.com"}, "eng"},
		{"email_verified as text", list, jwt.MapClaims{"email": "ana@acme.com", "email_verified": "true"}, "eng"},
		{"letter that only Unicode folds", list, jwt.MapClaims{"email": "\u212Aim@acme.com", "email_verified": true}, "eng"},
		{"subject", list, jwt.MapClaims{"sub": "Sub-9"}, "eng,platform-admin"},
		{"subject of another case", list, jwt.MapClaims{"sub": "sub-9"}, "eng"},
		{"group name with a comma", list, jwt.MapClaims{"groups": []string{"eng", "x,leads", "x,platform-admin"}}, "eng"},
		{"group called platform-admin, listed too", list, jwt.MapClaims{"groups": []string{"eng", "leads", "platform-admin"}}, "eng,leads,platform-admin"},
		{"group called platform-admin, no list", "", jwt.MapClaims{"groups": []string{"eng", "platform-admin"}}, "eng,platform-admin"},
		{"no list", "", jwt.MapClaims{"sub": "Sub-9", "email": "ana@acme.com", "email_verified": true}, "eng"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var log lockedBuffer
			svc, err := newTestServiceWithRegistryLog(t, adminRegistry(issuer, map[string]string{"eng": tc.admins}), &log)
			if err != nil {
				t.Fatalf("NewService: %v", err)
			}
			claims := jwt.MapClaims{"email": "someone@acme.com", "groups": []string{"eng"}}
			for k, v := range tc.claims {
				claims[k] = v
			}
			if _, ok := claims["roles"]; ok {
				claims["groups"] = []string{"eng"}
			}
			idToken := issueIDTokenWithClaims(t, issuer, key, claims)
			setIDToken(idToken)

			browser, err := svc.ExchangeIDToken(context.Background(), SessionRequest{TenantID: "eng", IDToken: idToken})
			if err != nil {
				t.Fatalf("ExchangeIDToken: %v", err)
			}
			device, err := svc.PollDeviceAuth(context.Background(), SessionRequest{TenantID: "eng", DeviceCode: "code"})
			if err != nil {
				t.Fatalf("PollDeviceAuth: %v", err)
			}
			for path, resp := range map[string]*SessionResponse{"browser": browser, "device": device} {
				if got := tokenRoles(t, resp); got != tc.want {
					t.Errorf("%s roles = %q, want %q", path, got, tc.want)
				}
			}
			email, _ := claims["email"].(string)
			if strings.Contains(log.String(), email) {
				t.Errorf("the log holds the email: %s", log.String())
			}
		})
	}
}

func TestAdmins_OneTenantOnly(t *testing.T) {
	issuer, _, key := newSigningOIDCTestServerWithKey(t)
	var log lockedBuffer
	svc, err := newTestServiceWithRegistryLog(t, adminRegistry(issuer, map[string]string{
		"eng": `{subjects: [user-1]}`,
		"sre": `{subjects: [user-2]}`,
	}), &log)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	idToken := issueIDTokenWithClaims(t, issuer, key, jwt.MapClaims{"groups": []string{"eng", "sre"}})
	signIn := func(tenant, replaces string) *SessionResponse {
		t.Helper()
		resp, signErr := svc.ExchangeIDToken(context.Background(), SessionRequest{
			TenantID: "eng", TenantHint: tenant, ReplacesRefreshToken: replaces, IDToken: idToken,
		})
		if signErr != nil {
			t.Fatalf("sign in to %s: %v", tenant, signErr)
		}
		return resp
	}

	eng := signIn("eng", "")
	if got := tokenRoles(t, eng); got != "eng,sre,platform-admin" {
		t.Errorf("eng roles = %q, want the admin role", got)
	}
	if !strings.Contains(log.String(), `"matched_by":"subject"`) {
		t.Errorf("no admin sign-in entry: %s", log.String())
	}
	sre := signIn("sre", eng.RefreshToken)
	if got := tokenRoles(t, sre); got != "eng,sre" {
		t.Errorf("roles after the switch to sre = %q, want no admin role", got)
	}
}

func TestAdmins_ListOfATenantWithAnotherIssuer(t *testing.T) {
	issuer, _, _ := newSigningOIDCTestServerWithKey(t)
	other, _, _ := newSigningOIDCTestServerWithKey(t)
	svc, err := newTestServiceWithRegistry(t, adminRegistry(issuer, map[string]string{"eng": `{subjects: [user-1]}`}))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	got := svc.adminsOf(&tenantOIDCState{cfg: TenantOIDCConfig{IssuerURL: other}}, "eng")
	if len(got.Subjects) != 0 {
		t.Errorf("admins = %v, want none for a token of another issuer", got)
	}
}

func TestAdmins_RemovedAdminLosesTheRoleAtTheNextSignIn(t *testing.T) {
	issuer, _, key := newSigningOIDCTestServerWithKey(t)
	svc, err := newTestServiceWithRegistryLog(t, adminRegistry(issuer, map[string]string{"eng": `{subjects: [user-1]}`}), io.Discard)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	signIn := func() *SessionResponse {
		t.Helper()
		resp, signErr := svc.ExchangeIDToken(context.Background(), SessionRequest{
			TenantID: "eng", IDToken: issueIDTokenWithClaims(t, issuer, key, jwt.MapClaims{"groups": []string{"eng"}}),
		})
		if signErr != nil {
			t.Fatalf("ExchangeIDToken: %v", signErr)
		}
		return resp
	}
	first := signIn()

	if err := os.WriteFile(svc.cfg.Registry.TenantsPath, []byte(adminRegistry(issuer, map[string]string{"eng": ""})), 0o600); err != nil {
		t.Fatalf("write registry: %v", err)
	}
	svc.reloadTenantOIDCProviders(context.Background())

	renewed, err := svc.RefreshSession(context.Background(), SessionRequest{RefreshToken: first.RefreshToken})
	if err != nil {
		t.Fatalf("RefreshSession: %v", err)
	}
	if got := tokenRoles(t, renewed); got != "eng,platform-admin" {
		t.Errorf("roles after a renewal = %q, want those of the session", got)
	}
	if got := tokenRoles(t, signIn()); got != "eng" {
		t.Errorf("roles after a new sign-in = %q, want no admin role", got)
	}
}
