package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// discoveryServer serves an OIDC discovery document while up answers true. up
// receives the number of the request, from 1.
func discoveryServer(t *testing.T, up func(request int) bool) string {
	t.Helper()
	var requests atomic.Int64
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !up(int(requests.Add(1))) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"jwks_uri":%q}`,
			srv.URL, srv.URL+"/authorize", srv.URL+"/token", srv.URL+"/keys")
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func always(int) bool { return true }
func never(int) bool  { return false }

// issuerRegistry renders a registry of active tenants from tenant ID and issuer pairs.
func issuerRegistry(pairs ...string) string {
	var b strings.Builder
	b.WriteString("version: \"v1\"\ntenants:\n")
	for i := 0; i < len(pairs); i += 2 {
		fmt.Fprintf(&b, "  - id: %q\n    state: active\n    oidc:\n      issuerURL: %q\n      clientID: test-client\n      emailDomains: [%s.example]\n",
			pairs[i], pairs[i+1], pairs[i])
	}
	return b.String()
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// reloadingService is a service whose files the test rewrites and reloads itself.
func reloadingService(t *testing.T) (svc *Service, tenants, secrets string) {
	t.Helper()
	svc = newTestService(t, newMockSessionRepo(), newMockRefreshTokenRepo(), newMockBlocklistRepo(), newMockPATRepo())
	dir := t.TempDir()
	tenants, secrets = filepath.Join(dir, "tenants.yaml"), filepath.Join(dir, "secrets.yaml")
	svc.cfg.Registry.TenantsPath, svc.cfg.Registry.ClientSecretsPath = tenants, secrets
	return svc, tenants, secrets
}

func TestNewService_StartsWhileOneProviderIsDown(t *testing.T) {
	svc, err := newTestServiceWithRegistry(t, issuerRegistry("acme", discoveryServer(t, always), "globex", discoveryServer(t, never)))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if _, err := svc.tenantOIDC("acme"); err != nil {
		t.Errorf("acme: %v", err)
	}

	ctrl := &Controller{svc: svc, logger: logging.NewLogger()}
	calls := map[string]struct {
		handler http.HandlerFunc
		body    string
	}{
		"device authorization": {ctrl.handleInitiateDeviceAuth, `{"tenant_id":"globex"}`},
		"id_token exchange":    {ctrl.handleSession, `{"grant_type":"oidc_id_token","tenant_id":"globex","id_token":"x"}`},
	}
	for name, call := range calls {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(call.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		call.handler(w, req)

		if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), `"oidc_provider_unavailable"`) {
			t.Errorf("%s for a tenant whose provider is down = %d %s, want 503 oidc_provider_unavailable", name, w.Code, w.Body)
		}
	}
	if _, err := svc.tenantOIDC("nobody"); !errors.Is(err, ErrOIDCNotConfigured) {
		t.Errorf("unknown tenant = %v, want ErrOIDCNotConfigured", err)
	}
}

func TestRetryUnavailableProviders_RecoversWithoutAFileChange(t *testing.T) {
	var up atomic.Bool
	svc, tenants, _ := reloadingService(t)
	writeFile(t, tenants, issuerRegistry("acme", discoveryServer(t, func(int) bool { return up.Load() })))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.reloadTenantOIDCProviders(ctx)
	go svc.retryUnavailableProviders(ctx, 20*time.Millisecond)

	up.Store(true)

	deadline := time.Now().Add(5 * time.Second)
	for {
		_, err := svc.tenantOIDC("acme")
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the provider answers again, but the tenant stays off: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestReload_AChangedIssuerThatIsDownReplacesTheOldOne(t *testing.T) {
	svc, tenants, _ := reloadingService(t)
	writeFile(t, tenants, issuerRegistry("acme", discoveryServer(t, always)))
	svc.reloadTenantOIDCProviders(context.Background())
	if _, err := svc.tenantOIDC("acme"); err != nil {
		t.Fatalf("acme: %v", err)
	}

	writeFile(t, tenants, issuerRegistry("acme", discoveryServer(t, never)))
	svc.reloadTenantOIDCProviders(context.Background())

	if _, err := svc.tenantOIDC("acme"); !errors.Is(err, ErrOIDCProviderUnavailable) {
		t.Errorf("acme = %v, want ErrOIDCProviderUnavailable", err)
	}
}

func TestReload_TheNewestSecretWinsWhenTwoReloadsOverlap(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	svc, tenants, secrets := reloadingService(t)
	writeFile(t, tenants, issuerRegistry("acme", discoveryServer(t, func(request int) bool {
		if request == 1 {
			close(entered)
			<-release
		}
		return true
	})))

	var reloads sync.WaitGroup
	reloads.Go(func() { svc.reloadTenantOIDCProviders(context.Background()) })
	<-entered
	writeFile(t, secrets, "acme: new-secret\n")
	reloads.Go(func() { svc.reloadTenantOIDCProviders(context.Background()) })
	// Give the second reload time to overtake the first, if nothing holds it.
	time.Sleep(300 * time.Millisecond)
	close(release)
	reloads.Wait()

	state, err := svc.tenantOIDC("acme")
	if err != nil {
		t.Fatalf("acme: %v", err)
	}
	if state.cfg.ClientSecret != "new-secret" {
		t.Errorf("client secret = %q, want the newest", state.cfg.ClientSecret)
	}
}

func TestExchangeIDToken_LeavesOutNamesWithAComma(t *testing.T) {
	issuer, _, key := newSigningOIDCTestServerWithKey(t)
	var log strings.Builder
	svc, err := newTestServiceWithRegistryLog(t, sharedRegistry(issuer, map[string]string{"plain": ""}), &log)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	idToken := issueIDTokenWithClaims(t, issuer, key, jwt.MapClaims{
		"roles":  []string{"viewer", "ops,root"},
		"groups": []string{"book club,platform-admin", "engineers"},
	})

	resp, err := svc.ExchangeIDToken(context.Background(), SessionRequest{TenantID: "plain", IDToken: idToken})
	if err != nil {
		t.Fatalf("ExchangeIDToken: %v", err)
	}

	token, _, err := jwt.NewParser(jwt.WithoutClaimsValidation()).ParseUnverified(resp.AccessToken, jwt.MapClaims{})
	if err != nil {
		t.Fatalf("parse access token: %v", err)
	}
	claims, err := json.Marshal(token.Claims)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(claims), `"roles":"viewer,engineers"`) {
		t.Errorf("token claims = %s, want the roles viewer and engineers only", claims)
	}
	if !strings.Contains(log.String(), "comma") {
		t.Error("no warning about the names left out")
	}
	for _, line := range strings.Split(log.String(), "\n") {
		if strings.Contains(line, "comma") && strings.Contains(line, "alice") {
			t.Errorf("the warning names the person: %s", line)
		}
	}
}
