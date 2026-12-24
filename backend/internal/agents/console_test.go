package agents

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// The marker credentials of the flows. Their text appears nowhere else.
const (
	markerCode          = "Qm7codeZr4Kp9Xt2"
	markerClientSecret  = "Wd3clientNh8Lq5Vb"
	markerWebhookSecret = "Hs6hookTy2Pm9Gc4Jx"
	markerNewWebhook    = "Fz1rotateBk7Rn3Qd8"
	markerCommentToken  = "github_pat_Vx5commentLw2Rt9"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// switchFake is the tenants registry's authoring switch.
type switchFake struct{ off map[string]bool }

func (s switchFake) APIAuthoringEnabled(tenantID string) bool { return !s.off[tenantID] }

func testRSAKey(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key, string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

// githubFake stands in for GitHub. It accepts an App JWT only when a key it
// knows signed it.
type githubFake struct {
	mu            sync.Mutex
	url           string
	owner         string
	ownerType     string
	appID         int64
	keys          []*rsa.PrivateKey
	pem           string
	codes         map[string]bool
	installations []map[string]any
	// down answers every call with 503.
	down  bool
	calls []string
}

func newGitHubFake(t *testing.T) *githubFake {
	t.Helper()
	key, keyPEM := testRSAKey(t)
	f := &githubFake{owner: "Acme", ownerType: "Organization", appID: 4711, keys: []*rsa.PrivateKey{key}, pem: keyPEM, codes: map[string]bool{markerCode: true}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	f.url = server.URL
	return f
}

func (f *githubFake) install(account string, appID int64, suspended any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.installations = append(f.installations, map[string]any{
		"id": 990 + len(f.installations), "app_id": appID, "account": map[string]any{"login": account}, "suspended_at": suspended,
	})
}

func (f *githubFake) signed(r *http.Request) bool {
	raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	for _, key := range f.keys {
		if _, err := jwt.Parse(raw, func(*jwt.Token) (any, error) { return &key.PublicKey, nil }); err == nil {
			return true
		}
	}
	return false
}

func (f *githubFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	answer := func(status int, body any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	if f.down {
		answer(http.StatusServiceUnavailable, map[string]string{"message": markerClientSecret})
		return
	}
	if code, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/app-manifests/"), "/conversions"); ok && r.Method == http.MethodPost {
		if !f.codes[code] {
			answer(http.StatusNotFound, map[string]string{"message": "Not Found " + code})
			return
		}
		delete(f.codes, code)
		answer(http.StatusCreated, map[string]any{
			"id": f.appID, "slug": "keelgate-acme", "owner": map[string]string{"login": f.owner, "type": f.ownerType},
			"client_id": "Iv1.client", "client_secret": markerClientSecret, "webhook_secret": markerWebhookSecret, "pem": f.pem,
		})
		return
	}
	if r.URL.Path == "/user" && r.Header.Get("Authorization") == "Bearer "+markerCommentToken {
		answer(http.StatusOK, map[string]any{"id": 12, "login": "keelgate-bot"})
		return
	}
	if !f.signed(r) {
		answer(http.StatusUnauthorized, map[string]string{"message": "bad credentials " + r.Header.Get("Authorization")})
		return
	}
	switch r.URL.Path {
	case "/app":
		answer(http.StatusOK, map[string]any{"id": f.appID, "slug": "keelgate-acme"})
	case "/app/installations":
		answer(http.StatusOK, append([]map[string]any{}, f.installations...))
	default:
		answer(http.StatusNotFound, nil)
	}
}

// consoleHarness drives the integration routes over HTTP.
type consoleHarness struct {
	t          *testing.T
	github     *githubFake
	store      consoleIntegrationStore
	box        *secretbox.Box
	service    *IntegrationService
	authoring  *IntegrationAuthoring
	controller *IntegrationController
	tenants    switchFake
	dir        string
	tenant     string
	mux        *api.Mux
	log        *syncBuffer
	responses  *syncBuffer
}

func newConsoleHarness(t *testing.T, store consoleIntegrationStore, tenant string) *consoleHarness {
	t.Helper()
	h := &consoleHarness{t: t, github: newGitHubFake(t), store: store, tenants: switchFake{off: map[string]bool{}}, dir: t.TempDir(),
		tenant: tenant, log: &syncBuffer{}, responses: &syncBuffer{}}
	logger := logging.NewLoggerWithOutput(h.log)
	box, err := secretbox.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h.box = box
	h.service = NewIntegrationService(h.path("integrations.json"), &fakeIntegrationUsage{}, logger).
		WithConsole(store, h.tenants, DefaultGitHubWebURL)
	h.authoring = NewIntegrationAuthoring(store, ghclient.NewClient(h.github.url, logger), box, h.tenants, h.service,
		IntegrationAuthoringConfig{
			ConsoleURL: "https://keelgate.example.com", APIURL: "https://api.keelgate.example.com",
			GitHubWebURL: DefaultGitHubWebURL, GitHubAPIURL: ghclient.DefaultBaseURL, Product: brand.MustNew("Acme Platform"),
			IntegrationsPath: h.path("integrations.json"), ConnectionsPath: h.path("connections.json"), MCPServersPath: h.path("servers.json"),
		}, logger)
	h.controller = (&IntegrationController{integrations: h.service, logger: logger}).WithAuthoring(h.authoring)
	h.mux = api.NewMux(context.Background(), logger)
	h.controller.Boot(h.mux)
	return h
}

func (h *consoleHarness) path(name string) string { return filepath.Join(h.dir, name) }

func (h *consoleHarness) write(name, content string) {
	h.t.Helper()
	if err := os.WriteFile(h.path(name), []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
	// The registry re-reads on a changed time or size.
	later := time.Now().Add(time.Duration(len(h.log.String())+1) * time.Second)
	if err := os.Chtimes(h.path(name), later, later); err != nil {
		h.t.Fatal(err)
	}
}

type httpAnswer struct {
	status int
	body   map[string]any
	raw    string
}

func (a httpAnswer) str(key string) string { s, _ := a.body[key].(string); return s }

// callAs makes one request as a person of a tenant.
func (h *consoleHarness) callAs(tenant, person, method, path, body string) httpAnswer {
	h.t.Helper()
	claims := &token.PlatformClaims{}
	claims.Subject, claims.Keelgate.TenantID, claims.Keelgate.PrincipalType = person, tenant, token.PrincipalTypeHuman
	ctx, span := otel.Tracer("console-test").Start(token.WithClaims(h.t.Context(), claims), "request")
	defer span.End()
	w := httptest.NewRecorder()
	h.mux.ServeHTTP(w, httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body)))
	out := httpAnswer{status: w.Code, raw: w.Body.String()}
	_, _ = io.WriteString(h.responses, out.raw)
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out.body); err != nil {
			h.t.Fatalf("%s %s answered %q", method, path, out.raw)
		}
	}
	return out
}

func (h *consoleHarness) call(method, path, body string) httpAnswer {
	h.t.Helper()
	return h.callAs(h.tenant, "ann", method, path, body)
}

func (h *consoleHarness) want(a httpAnswer, status int, code string) httpAnswer {
	h.t.Helper()
	if a.status != status || (code != "" && a.str("code") != code) {
		h.t.Fatalf("answered %d %s, want %d %s", a.status, a.raw, status, code)
	}
	return a
}

const base = "/api/v1/integrations"

// start begins a setup and returns its id and state.
func (h *consoleHarness) start(name, organization string) (id, state string) {
	h.t.Helper()
	got := h.want(h.call("POST", base+"/github/setups", `{"name":"`+name+`","organization":"`+organization+`"}`), 201, "")
	return got.str("id"), got.str("state")
}

func (h *consoleHarness) exchange(state, code string) httpAnswer {
	h.t.Helper()
	return h.call("POST", base+"/github/setups/exchange", `{"state":"`+state+`","code":"`+code+`"}`)
}

func (h *consoleHarness) finish(id string) httpAnswer {
	h.t.Helper()
	return h.call("POST", base+"/github/setups/"+id+"/finish?installation_id=1&setup_action=install", "")
}

// connect takes a new integration through the whole flow.
func (h *consoleHarness) connect(name string) string {
	h.t.Helper()
	id, state := h.start(name, "acme")
	h.want(h.exchange(state, markerCode), 200, "")
	h.github.install("acme", h.github.appID, nil)
	if got := h.want(h.finish(id), 200, ""); got.str("status") != "connected" {
		h.t.Fatalf("finish = %s", got.raw)
	}
	return id
}

func TestSetupStart(t *testing.T) {
	h := newConsoleHarness(t, &memConsoleStore{}, "acme-tenant")
	got := h.want(h.call("POST", base+"/github/setups", `{"name":"github","organization":"acme"}`), 201, "")
	id, state := got.str("id"), got.str("state")
	if got.str("github_url") != "https://github.com/organizations/acme/settings/apps/new?state="+url.QueryEscape(state) {
		t.Errorf("github_url = %q", got.str("github_url"))
	}
	if len(state) != 43 {
		t.Errorf("state has %d characters, want 32 random bytes", len(state))
	}
	want := `{"name":"acme-platform-acme","url":"https://keelgate.example.com","public":false,` +
		`"redirect_url":"https://keelgate.example.com/integrations/github/created",` +
		`"setup_url":"https://keelgate.example.com/integrations/github/installed/` + id + `",` +
		`"callback_urls":["https://keelgate.example.com/api/integration-links/callback"],` +
		`"hook_attributes":{"url":"https://api.keelgate.example.com/api/v1/webhooks/` + id + `"},` +
		`"default_permissions":{"actions":"read","checks":"read","contents":"write","issues":"write","metadata":"read","pull_requests":"write","statuses":"write"},` +
		`"default_events":["push","issues","issue_comment","pull_request","pull_request_review","pull_request_review_comment","workflow_run"]}`
	if got.str("manifest") != want {
		t.Errorf("manifest =\n%s\nwant\n%s", got.str("manifest"), want)
	}
	if permissions, _ := got.body["permissions"].([]any); len(permissions) != 7 {
		t.Errorf("permissions = %v", got.body["permissions"])
	}
	store, _ := h.store.(*memConsoleStore)
	if strings.Contains(store.dump(), state) {
		t.Error("the state is stored, not only its hash")
	}

	own := h.want(h.call("POST", base+"/github/setups", `{"name":"own","organization":""}`), 201, "")
	if !strings.HasPrefix(own.str("github_url"), "https://github.com/settings/apps/new?state=") {
		t.Errorf("github_url = %q", own.str("github_url"))
	}
	long := h.authoring.appName(strings.Repeat("o", 39))
	if len(long) != maxAppName {
		t.Errorf("app name %q has %d characters", long, len(long))
	}
}

func TestSetupRefusals(t *testing.T) {
	h := newConsoleHarness(t, &memConsoleStore{}, "t1")
	h.write("integrations.json", `[{"tenant_id":"t1","name":"declared","provider":"github","connection":"declared","account_linking":{"external_account":"Linked"}},
		{"tenant_id":"t1","name":"unlinked","provider":"github","connection":"unlinked","account_linking":null},
		{"tenant_id":"t2","name":"other","provider":"github","connection":"other"}]`)
	h.write("connections.json", `[{"tenant_id":"t1","name":"conn"},{"tenant_id":"t1","name":"unlinked","config":{"owner":"Quiet"}},{"tenant_id":"t2","name":"theirs"}]`)
	h.write("servers.json", `[{"tenant_id":"","name":"keelgate"},{"tenant_id":"t1","name":"tools"}]`)
	start := func(name, org string) httpAnswer {
		return h.call("POST", base+"/github/setups", `{"name":"`+name+`","organization":"`+org+`"}`)
	}
	for _, name := range []string{"declared", "conn", "keelgate", "tools"} {
		h.want(start(name, ""), 409, "conflict")
	}
	for _, org := range []string{"linked", "QUIET"} {
		h.want(start("fresh", org), 409, "conflict")
	}
	for _, name := range []string{"", "Upper", "a_b", "-a", "setups", strings.Repeat("a", 53)} {
		h.want(start(name, ""), 400, "validation_failed")
	}
	h.want(start("ok", "bad org/.."), 400, "validation_failed")
	// Another tenant's names and owners are free.
	h.want(start("other", ""), 201, "")
	h.want(start("theirs", ""), 201, "")
	h.want(start("theirs", ""), 409, "conflict")

	// A registry that cannot be read refuses, rather than allowing the name.
	h.write("connections.json", `[{`)
	h.want(start("later", ""), 500, "internal_error")
}

func TestExchangeState(t *testing.T) {
	store := &memConsoleStore{}
	h := newConsoleHarness(t, store, "t1")
	_, state := h.start("github", "acme")
	body := `{"state":"` + state + `","code":"` + markerCode + `"}`
	exchange := base + "/github/setups/exchange"

	const unknown = "this setup is unknown, expired or already used; start again"
	for _, got := range []httpAnswer{
		h.callAs("t2", "ann", "POST", exchange, body),
		h.callAs("t1", "bob", "POST", exchange, body),
		h.exchange("guessed", markerCode),
	} {
		h.want(got, 404, "resource_not_found")
		if got.str("message") != unknown {
			t.Errorf("message = %q", got.str("message"))
		}
	}
	h.want(h.exchange(state, "a/b"), 400, "")
	h.want(h.exchange("", markerCode), 400, "")
	if len(h.github.calls) != 0 {
		t.Fatalf("GitHub was asked: %v", h.github.calls)
	}
	// The attempts above did not use the state.
	h.want(h.exchange(state, markerCode), 200, "")
	h.want(h.exchange(state, markerCode), 404, "resource_not_found")

	// An expired state, which a start or a list also deletes.
	_, expired := h.start("second", "")
	store.setups[len(store.setups)-1].ExpiresAt = time.Now().Add(-time.Second)
	h.want(h.exchange(expired, markerCode), 404, "resource_not_found")
	h.want(h.call("GET", base+"/setups", ""), 200, "")
	if len(store.setups) != 1 {
		t.Errorf("setups = %d, want the expired one deleted", len(store.setups))
	}
}

func TestExchangeFailures(t *testing.T) {
	store := &memConsoleStore{}
	h := newConsoleHarness(t, store, "t1")

	_, state := h.start("github", "acme")
	h.github.down = true
	h.want(h.exchange(state, markerCode), 502, "github_unreachable")
	h.github.down = false
	if len(store.setups) != 0 {
		t.Error("a failed conversion kept its setup")
	}
	h.want(h.exchange(state, markerCode), 404, "")

	_, state = h.start("github", "acme")
	h.want(h.exchange(state, "refused"), 404, "resource_not_found")
	if len(store.setups) != 0 {
		t.Error("a refused code kept its setup")
	}

	// The person's own account turns out to be connected already.
	h.write("integrations.json", `[{"tenant_id":"t1","name":"d","provider":"github","account_linking":{"external_account":"acme"}}]`)
	_, state = h.start("github", "")
	h.want(h.exchange(state, markerCode), 409, "conflict")
	if len(store.setups) != 0 {
		t.Error("a taken owner kept the setup and its credentials")
	}
}

func TestFinish(t *testing.T) {
	store := &memConsoleStore{}
	h := newConsoleHarness(t, store, "t1")
	id, state := h.start("github", "acme")
	// Not exchanged yet.
	h.want(h.finish(id), 404, "resource_not_found")
	h.want(h.exchange(state, markerCode), 200, "")
	h.want(h.finish("not-a-uuid"), 404, "")

	if got := h.want(h.finish(id), 200, ""); got.raw != `{"status":"waiting"}`+"\n" && got.str("status") != "waiting" {
		t.Fatalf("finish = %s", got.raw)
	}
	// An installation on another account or of another App is not this one.
	h.github.install("intruder", h.github.appID, nil)
	if got := h.want(h.finish(id), 200, ""); got.str("status") != "waiting" {
		t.Fatalf("finish = %s", got.raw)
	}
	h.github.installations = nil
	h.github.install("ACME", h.github.appID+1, nil)
	if got := h.want(h.finish(id), 200, ""); got.str("status") != "waiting" {
		t.Fatalf("finish = %s", got.raw)
	}
	h.github.installations = nil
	h.github.install("acme", h.github.appID, "2026-12-01T00:00:00Z")
	h.want(h.finish(id), 409, "conflict")
	h.github.install("acme", h.github.appID, nil)
	h.want(h.finish(id), 409, "conflict")
	h.github.installations = nil
	h.github.down = true
	h.want(h.finish(id), 502, "github_unreachable")
	h.github.down = false
	if len(store.resources) != 0 || len(store.setups) != 1 {
		t.Fatalf("resources = %d, setups = %d", len(store.resources), len(store.setups))
	}

	// Any admin of the tenant may finish, and two finishes make one row.
	h.github.install("acme", h.github.appID, nil)
	var wg sync.WaitGroup
	answers := make([]httpAnswer, 4)
	for i := range answers {
		wg.Go(func() { answers[i] = h.callAs("t1", "bob", "POST", base+"/github/setups/"+id+"/finish", "") })
	}
	wg.Wait()
	for _, a := range answers {
		if a.status != 200 || a.str("status") != "connected" {
			t.Errorf("finish = %d %s", a.status, a.raw)
		}
	}
	if len(store.resources) != 1 || len(store.setups) != 0 || len(store.events) != 1 {
		t.Fatalf("resources = %d, setups = %d, events = %d", len(store.resources), len(store.setups), len(store.events))
	}
	// Another tenant gets nothing from the id.
	h.want(h.callAs("t2", "eve", "POST", base+"/github/setups/"+id+"/finish", ""), 404, "resource_not_found")

	row := store.resources[0]
	var spec v1.IntegrationSpec
	if err := json.Unmarshal(row.Spec, &spec); err != nil {
		t.Fatal(err)
	}
	gh := spec.GitHub
	if row.ID != id || row.CreatedBy != "bob" || spec.Provider != "github" || spec.DisplayName != "Acme" || gh.AppID != "4711" ||
		gh.InstallationID != 990 || gh.Owner != "Acme" || gh.PrivateKeyRef != (v1.SecretKeyRef{Name: "console", Key: "private-key"}) ||
		gh.WebhookSecretRef.Key != "webhook-secret" || len(gh.Permissions) != 7 || spec.AccountLinking.ClientID != "Iv1.client" ||
		spec.AccountLinking.ClientSecretRef.Key != "client-secret" || spec.Endpoints != (v1.IntegrationEndpoints{}) {
		t.Errorf("row = %+v spec = %s", row, row.Spec)
	}
	for field, want := range map[string]string{"private-key": h.github.pem, "webhook-secret": markerWebhookSecret, "client-secret": markerClientSecret} {
		got, err := h.box.Open(secretbox.ConsoleCredentialPlace("Integration", "t1", "github", field), row.Sealed[field])
		if err != nil || string(got) != want {
			t.Errorf("%s does not open for its place: %v", field, err)
		}
	}
}

func TestSetupsListAndCancel(t *testing.T) {
	store := &memConsoleStore{}
	h := newConsoleHarness(t, store, "t1")
	mine, _ := h.start("mine", "acme")
	_, state := h.start("app", "")
	h.want(h.exchange(state, markerCode), 200, "")
	app := store.setups[1].ID

	setups := func(person string) []any {
		got := h.want(h.callAs("t1", person, "GET", base+"/setups", ""), 200, "")
		list, _ := got.body["setups"].([]any)
		if strings.Contains(got.raw, "state") {
			t.Errorf("a list holds a state: %s", got.raw)
		}
		return list
	}
	ann, bob := setups("ann"), setups("bob")
	if len(ann) != 2 || len(bob) != 1 {
		t.Fatalf("ann sees %v, bob sees %v", ann, bob)
	}
	item, _ := bob[0].(map[string]any)
	if item["stage"] != "app_created" || item["provider"] != "github" || item["install_url"] != "https://github.com/apps/keelgate-acme/installations/new" {
		t.Errorf("setup = %v", item)
	}
	if got, _ := h.callAs("t2", "ann", "GET", base+"/setups", "").body["setups"].([]any); len(got) != 0 {
		t.Errorf("another tenant sees %v", got)
	}
	h.want(h.callAs("t1", "bob", "DELETE", base+"/setups/"+mine, ""), 404, "resource_not_found")
	h.want(h.callAs("t2", "ann", "DELETE", base+"/setups/"+app, ""), 404, "resource_not_found")
	h.want(h.callAs("t1", "bob", "DELETE", base+"/setups/"+app, ""), 204, "")
	h.want(h.call("DELETE", base+"/setups/"+mine, ""), 204, "")
	h.want(h.call("DELETE", base+"/setups/nope", ""), 404, "")
	if len(store.setups) != 0 {
		t.Errorf("setups = %v", store.setups)
	}
}

func TestConsoleIntegrationRead(t *testing.T) {
	store := &memConsoleStore{}
	h := newConsoleHarness(t, store, "t1")
	id := h.connect("github")

	get := func() httpAnswer { return h.want(h.call("GET", base+"/github", ""), 200, "") }
	got := get()
	if got.str("source") != "console" || got.str("state") != "connecting" || got.str("webhook_path") != "/api/v1/webhooks/"+id ||
		got.str("trigger_source") != "github" || got.str("mcp_server") != "github" || got.body["fault"] != nil {
		t.Errorf("connecting = %s", got.raw)
	}
	console, _ := got.body["console"].(map[string]any)
	if console["version"] != 1.0 || console["created_by"] != "ann" || console["tools"] != true || console["feedback"] != true ||
		console["account_linking"] != true ||
		console["settings_url"] != "https://github.com/organizations/Acme/settings/apps/keelgate-acme" ||
		console["installation_url"] != "https://github.com/organizations/Acme/settings/installations/990" {
		t.Errorf("console = %v", console)
	}

	entry := `{"tenant_id":"t1","name":"github","uid":"console:` + id + `","origin":"console","provider":"github","display_name":"old",` +
		`"repository":"","trigger_source":"github","connection":"github","mcp_server":"github","webhook_path":"/api/v1/webhooks/` + id + `"}`
	// An entry with no row is being withdrawn.
	gone := `{"tenant_id":"t1","name":"gone","uid":"console:` + uuid.NewString() + `","origin":"console","provider":"github"}`
	declared := `{"tenant_id":"t1","name":"filed","uid":"abc","provider":"github"}`
	h.write("integrations.json", "["+entry+","+gone+","+declared+"]")
	got = get()
	if got.str("state") != "connected" || got.str("source") != "console" || got.str("display_name") != "Acme" {
		t.Errorf("connected = %s", got.raw)
	}
	list := h.want(h.call("GET", base, ""), 200, "")
	items, _ := list.body["integrations"].([]any)
	if len(items) != 2 || list.body["api_authoring"] != true {
		t.Fatalf("list = %s", list.raw)
	}
	first, _ := items[0].(map[string]any)
	if first["name"] != "filed" || first["source"] != "declared" || first["state"] != "connected" || first["console"] != nil {
		t.Errorf("declared = %v", first)
	}
	h.want(h.call("GET", base+"/gone", ""), 404, "resource_not_found")

	// A declared integration has no write.
	for _, got := range []httpAnswer{
		h.call("PUT", base+"/filed", `{"version":1,"display_name":"x","tools":true,"feedback":true,"account_linking":true}`),
		h.call("PUT", base+"/filed/credentials", `{"version":1,"webhook_secret":"`+markerNewWebhook+`"}`),
		h.call("DELETE", base+"/filed", ""),
	} {
		h.want(got, 409, "managed_by_resource")
	}
	h.want(h.call("DELETE", base+"/nothing", ""), 404, "resource_not_found")
	h.want(h.callAs("t2", "eve", "DELETE", base+"/github", ""), 404, "resource_not_found")
	// The name is held by the row and by each file.
	h.want(h.call("POST", base+"/github/setups", `{"name":"github"}`), 409, "conflict")
}

func TestConsoleIntegrationUpdate(t *testing.T) {
	store := &memConsoleStore{}
	h := newConsoleHarness(t, store, "t1")
	h.connect("github")
	put := func(body string) httpAnswer { return h.call("PUT", base+"/github", body) }

	h.want(put(`{"version":1,"display_name":"Mine"}`), 400, "validation_failed")
	h.want(put(`{"version":1,"display_name":"`+strings.Repeat("x", 129)+`","tools":true,"feedback":true,"account_linking":true}`), 400, "")
	got := h.want(put(`{"version":1,"display_name":"Mine","tools":false,"feedback":false,"account_linking":false}`), 200, "")
	console, _ := got.body["console"].(map[string]any)
	if got.str("display_name") != "Mine" || got.str("mcp_server") != "" || console["version"] != 2.0 || console["tools"] != false ||
		console["feedback"] != false || console["account_linking"] != false {
		t.Errorf("updated = %s", got.raw)
	}
	var spec v1.IntegrationSpec
	if err := json.Unmarshal(store.resources[0].Spec, &spec); err != nil {
		t.Fatal(err)
	}
	if spec.Tools == nil || *spec.Tools.Enabled || spec.Feedback == nil || *spec.Feedback.Enabled || spec.AccountLinking != nil {
		t.Errorf("spec = %s", store.resources[0].Spec)
	}
	h.want(put(`{"version":1,"display_name":"Late","tools":true,"feedback":true,"account_linking":true}`), 409, "conflict")
	// No change writes nothing and records nothing.
	h.want(put(`{"version":2,"display_name":"Mine","tools":false,"feedback":false,"account_linking":false}`), 200, "")
	got = h.want(put(`{"version":2,"display_name":"","tools":true,"feedback":true,"account_linking":true}`), 200, "")
	if got.str("display_name") != "Acme" || store.resources[0].Version != 3 {
		t.Errorf("restored = %s", got.raw)
	}
	if err := json.Unmarshal(store.resources[0].Spec, &spec); err != nil || spec.AccountLinking == nil || spec.AccountLinking.ClientID != "Iv1.client" {
		t.Errorf("account linking was not restored: %s", store.resources[0].Spec)
	}
	if len(store.events) != 3 || !strings.Contains(store.events[1], `"account_linking","display_name","feedback","tools"`) &&
		!strings.Contains(store.events[1], `"display_name","tools","feedback","account_linking"`) {
		t.Errorf("events = %v", store.events)
	}
	h.want(h.call("DELETE", base+"/github", ""), 204, "")
	if len(store.resources) != 0 || len(store.events) != 4 {
		t.Errorf("resources = %d, events = %d", len(store.resources), len(store.events))
	}
}

func TestConsoleCredentials(t *testing.T) {
	store := &memConsoleStore{}
	h := newConsoleHarness(t, store, "t1")
	h.connect("github")
	put := func(body map[string]any) httpAnswer {
		raw, _ := json.Marshal(body)
		return h.call("PUT", base+"/github/credentials", string(raw))
	}
	_, stranger := testRSAKey(t)
	h.want(put(map[string]any{"version": 1}), 400, "validation_failed")
	h.want(put(map[string]any{"version": 1, "private_key": "not a key"}), 400, "validation_failed")
	h.want(put(map[string]any{"version": 1, "private_key": stranger}), 400, "validation_failed")
	h.want(put(map[string]any{"version": 1, "webhook_secret": "short"}), 400, "validation_failed")
	h.want(put(map[string]any{"version": 1, "webhook_secret": "has a\ttab inside it"}), 400, "validation_failed")
	h.want(put(map[string]any{"version": 1, "webhook_secret": strings.Repeat("a", 257)}), 400, "validation_failed")
	h.want(put(map[string]any{"version": 9, "webhook_secret": markerNewWebhook}), 409, "conflict")

	key, keyPEM := testRSAKey(t)
	h.github.keys = append(h.github.keys, key)
	h.github.down = true
	h.want(put(map[string]any{"version": 1, "private_key": keyPEM}), 502, "github_unreachable")
	h.github.down = false
	appID := h.github.appID
	h.github.appID = 1
	h.want(put(map[string]any{"version": 1, "private_key": keyPEM}), 400, "validation_failed")
	h.github.appID = appID

	before := store.resources[0]
	h.want(put(map[string]any{"version": 1, "private_key": keyPEM, "webhook_secret": markerNewWebhook}), 200, "")
	after := store.resources[0]
	if after.Version != 2 || !after.CredentialUpdatedAt.After(before.CredentialUpdatedAt) || after.Sealed["client-secret"] != before.Sealed["client-secret"] {
		t.Errorf("after = %+v", after)
	}
	for field, want := range map[string]string{"private-key": keyPEM, "webhook-secret": markerNewWebhook} {
		got, err := h.box.Open(secretbox.ConsoleCredentialPlace("Integration", "t1", "github", field), after.Sealed[field])
		if err != nil || string(got) != want {
			t.Errorf("%s was not replaced: %v", field, err)
		}
	}
	if !strings.Contains(store.events[1], `"credential_updated_at"`) {
		t.Errorf("event = %s", store.events[1])
	}
}

func TestConsoleCommentToken(t *testing.T) {
	store := &memConsoleStore{}
	h := newConsoleHarness(t, store, "t1")
	h.connect("github")
	put := func(body map[string]any) httpAnswer {
		raw, _ := json.Marshal(body)
		return h.call("PUT", base+"/github/credentials", string(raw))
	}
	// commentRef is the reference in the stored spec.
	commentRef := func() *v1.SecretKeyRef {
		var spec v1.IntegrationSpec
		if err := json.Unmarshal(store.resources[0].Spec, &spec); err != nil {
			t.Fatal(err)
		}
		return spec.GitHub.CommentTokenRef
	}
	before := store.resources[0]
	refused := "github_pat_refused"
	h.want(put(map[string]any{"version": 1, "comment_token": refused}), 400, "validation_failed")
	h.want(put(map[string]any{"version": 1, "comment_token": "has a space"}), 400, "validation_failed")
	h.want(put(map[string]any{"version": 1, "comment_token": strings.Repeat("a", 1025)}), 400, "validation_failed")
	h.want(put(map[string]any{"version": 1, "comment_token": markerCommentToken, "remove_comment_token": true}), 400, "validation_failed")
	h.want(put(map[string]any{"version": 9, "comment_token": markerCommentToken}), 409, "conflict")
	h.github.down = true
	h.want(put(map[string]any{"version": 1, "comment_token": markerCommentToken}), 502, "github_unreachable")
	h.github.down = false
	if store.resources[0].Version != before.Version || commentRef() != nil {
		t.Fatal("a refused token changed the integration")
	}

	got := h.want(put(map[string]any{"version": 1, "comment_token": " " + markerCommentToken + "\n"}), 200, "")
	if !strings.Contains(got.raw, `"comment_account":"keelgate-bot"`) {
		t.Errorf("the answer does not name the account: %s", got.raw)
	}
	after := store.resources[0]
	if ref := commentRef(); ref == nil || ref.Key != "comment-token" {
		t.Errorf("comment token reference = %v", ref)
	}
	plain, err := h.box.Open(secretbox.ConsoleCredentialPlace("Integration", "t1", "github", "comment-token"), after.Sealed["comment-token"])
	if err != nil || string(plain) != markerCommentToken {
		t.Errorf("the comment token was not stored: %v", err)
	}
	if after.Sealed["private-key"] != before.Sealed["private-key"] || after.Sealed["webhook-secret"] != before.Sealed["webhook-secret"] {
		t.Error("another credential changed")
	}
	// Another change keeps the token.
	h.want(h.call("PUT", base+"/github", `{"version":2,"display_name":"Mine","tools":true,"feedback":true,"account_linking":true}`), 200, "")
	if commentRef() == nil || store.resources[0].Sealed["comment-token"] == "" {
		t.Error("an edit removed the comment token")
	}

	got = h.want(put(map[string]any{"version": 3, "remove_comment_token": true}), 200, "")
	if _, held := store.resources[0].Sealed["comment-token"]; held || commentRef() != nil || strings.Contains(got.raw, "comment_account") {
		t.Errorf("the comment token stays: %s", got.raw)
	}
	for where, text := range map[string]string{"log": h.log.String(), "answers": h.responses.String(), "events": strings.Join(store.events, "")} {
		if strings.Contains(text, markerCommentToken) || strings.Contains(text, refused) {
			t.Errorf("the %s hold a comment token", where)
		}
	}
}

func TestConsoleAuthoringDisabled(t *testing.T) {
	store := &memConsoleStore{}
	h := newConsoleHarness(t, store, "t1")
	id, _ := h.start("pending", "")
	h.tenants.off["t1"] = true
	for _, c := range [][3]string{
		{"POST", "/github/setups", `{"name":"x"}`},
		{"POST", "/github/setups/exchange", `{"state":"s","code":"c"}`},
		{"POST", "/github/setups/" + id + "/finish", ""},
		{"DELETE", "/setups/" + id, ""},
		{"PUT", "/pending", `{"version":1}`},
		{"PUT", "/pending/credentials", `{"version":1}`},
		{"DELETE", "/pending", ""},
	} {
		h.want(h.call(c[0], base+c[1], c[2]), 403, "api_authoring_disabled")
	}
	if got := h.want(h.call("GET", base, ""), 200, ""); got.body["api_authoring"] != false {
		t.Errorf("list = %s", got.raw)
	}
}

func TestConsoleResourcesRead(t *testing.T) {
	store := &memConsoleStore{}
	h := newConsoleHarness(t, store, "t1")
	controller := &ConsoleResourcesController{resources: store, logger: logging.NewLoggerWithOutput(h.log)}
	mux := api.NewMux(context.Background(), controller.logger)
	controller.Boot(mux)
	read := func(version string) (declarative.ConsoleResources, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/internal/console-resources?version="+version, nil))
		var out declarative.ConsoleResources
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("answered %d %s", w.Code, w.Body)
		}
		return out, w.Body.String()
	}
	empty, raw := read("")
	if empty.Unchanged || !strings.Contains(raw, `"resources":[]`) || empty.Version == "" {
		t.Errorf("empty = %s", raw)
	}
	h.connect("github")
	got, raw := read(empty.Version)
	if got.Unchanged || got.Version == empty.Version || len(got.Resources) != 1 {
		t.Fatalf("read = %s", raw)
	}
	r := got.Resources[0]
	if r.ID != store.resources[0].ID || r.TenantID != "t1" || r.Kind != "Integration" || r.Name != "github" || r.Version != 1 ||
		len(r.SealedCredentials) != 3 || !secretbox.Sealed([]byte(r.SealedCredentials["private-key"])) {
		t.Errorf("resource = %s", raw)
	}
	assertNoCredential(t, "the internal read", raw, h.github.pem)
	again, raw := read(got.Version)
	if !again.Unchanged || len(again.Resources) != 0 || again.Version != got.Version || !strings.Contains(raw, `"resources":[]`) {
		t.Errorf("unchanged = %s", raw)
	}
	// Only the config component is let in.
	chain := NewConsoleResourcesController(store, nil, controller.logger)
	if chain.Middleware() == nil {
		t.Error("no middleware")
	}
}

// assertNoCredential fails when text holds a part of a credential or of the code.
func assertNoCredential(t *testing.T, where, text string, keys ...string) {
	t.Helper()
	secrets := []string{markerCode, markerClientSecret, markerWebhookSecret, markerNewWebhook}
	for _, key := range keys {
		// The body lines of the PEM, which carry the key.
		lines := strings.Split(strings.TrimSpace(key), "\n")
		secrets = append(secrets, lines[1:len(lines)-1]...)
	}
	for _, secret := range secrets {
		if at := strings.Index(text, secret); at >= 0 {
			t.Errorf("%s holds a credential: ...%s...", where, text[max(0, at-200):min(len(text), at+20)])
			return
		}
	}
}

// runIntegrationFlow takes an integration through its whole life with marker
// credentials and failures on the way, and returns everything that was
// answered, logged or traced.
func runIntegrationFlow(t *testing.T, h *consoleHarness, name string) (seen string, keys []string) {
	t.Helper()
	spans := spanRecorder()
	// A client made now traces to the recorder whatever ran before.
	h.authoring.github = ghclient.NewClient(h.github.url, logging.NewLoggerWithOutput(h.log))

	_, state := h.start(name, "acme")
	h.github.down = true
	h.want(h.exchange(state, markerCode), 502, "")
	h.github.down = false
	id, state := h.start(name, "acme")
	h.want(h.exchange(state, "other-"+markerCode), 404, "")
	id, state = h.start(name, "acme")
	h.want(h.exchange(state, markerCode), 200, "")
	h.want(h.call("GET", base+"/setups", ""), 200, "")
	h.want(h.finish(id), 200, "")
	h.github.down = true
	h.want(h.finish(id), 502, "")
	h.github.down = false
	h.github.install("acme", h.github.appID, nil)
	h.want(h.finish(id), 200, "")
	h.want(h.call("GET", base, ""), 200, "")
	h.want(h.call("GET", base+"/"+name, ""), 200, "")
	h.want(h.call("PUT", base+"/"+name, `{"version":1,"display_name":"Mine","tools":false,"feedback":true,"account_linking":false}`), 200, "")

	key, keyPEM := testRSAKey(t)
	_, stranger := testRSAKey(t)
	body := func(v map[string]any) string { raw, _ := json.Marshal(v); return string(raw) }
	path := base + "/" + name + "/credentials"
	h.want(h.call("PUT", path, body(map[string]any{"version": 2, "private_key": stranger})), 400, "")
	h.want(h.call("PUT", path, `{"version":2,"private_key":"`+markerNewWebhook), 400, "")
	h.want(h.call("PUT", path, `{"version":"`+markerNewWebhook+`"}`), 400, "")
	h.github.keys = append(h.github.keys, key)
	h.want(h.call("PUT", path, body(map[string]any{"version": 2, "private_key": keyPEM, "webhook_secret": markerNewWebhook})), 200, "")
	h.want(h.call("DELETE", base+"/"+name, ""), 204, "")

	seen = h.responses.String() + h.log.String()
	ended := spans.Ended()
	conversion := false
	for _, s := range ended {
		conversion = conversion || strings.Contains(s.Name(), "conversions")
		seen += fmt.Sprint(s.Name(), s.Status().Description, s.Attributes())
		for _, e := range s.Events() {
			seen += fmt.Sprint(e.Name, e.Attributes)
		}
	}
	if !conversion {
		t.Error("the flow recorded no conversion span")
	}
	return seen, []string{h.github.pem, keyPEM, stranger}
}

func TestConsoleFlowNeverShowsACredential(t *testing.T) {
	store := &memConsoleStore{}
	h := newConsoleHarness(t, store, "t1")
	seen, keys := runIntegrationFlow(t, h, "flow")
	assertNoCredential(t, "a response, log or span", seen, keys...)
	if len(store.events) != 4 {
		t.Errorf("events = %v", store.events)
	}
	assertNoCredential(t, "a row or event", store.dump(), keys...)
}
