package agents

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/apply"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

const (
	markerConnection = "marker-connection-credential"
	markerConnNew    = "marker-connection-replaced"
	markerHeader     = "marker-mcp-header-value"
	markerHeaderNew  = "marker-mcp-header-replaced"
)

var itemMarkers = []string{markerConnection, markerConnNew, markerHeader, markerHeaderNew}

// visibleSlugs is an agentVisibility that shows the agents of these slugs.
type visibleSlugs []string

func (v visibleSlugs) filterAgentTypes(_ context.Context, ats []AgentType) ([]AgentType, error) {
	return slices.DeleteFunc(ats, func(at AgentType) bool { return !slices.Contains(v, at.Slug) }), nil
}

// itemHarness drives the routes of the console items over HTTP, and projects
// what they stored into the registry directory they read.
type itemHarness struct {
	t         *testing.T
	store     *memConsoleStore
	box       *secretbox.Box
	items     *ConsoleItems
	tenants   switchFake
	dir       string
	mux       *api.Mux
	log       *syncBuffer
	responses *syncBuffer
	reports   strings.Builder
}

const itemTenant = "example"

func newItemHarness(t *testing.T) *itemHarness {
	t.Helper()
	base := newConsoleHarness(t, &memConsoleStore{}, itemTenant)
	h := &itemHarness{t: t, store: &memConsoleStore{users: map[string][]AgentType{}}, box: base.box, tenants: switchFake{off: map[string]bool{}},
		dir: t.TempDir(), log: &syncBuffer{}, responses: &syncBuffer{}}
	logger := logging.NewLoggerWithOutput(h.log)
	h.items = NewConsoleItems(h.store, h.box, h.tenants, visibleSlugs{"mine"}, NewConnectionCatalog(h.path("connections"), logger), ConsoleItemsConfig{
		IntegrationsPath: h.path("integrations"), ConnectionsPath: h.path("connections"),
		MCPServersPath: h.path("servers"), OAuthClientsPath: h.path("oauth"),
	})
	h.mux = api.NewMux(context.Background(), logger)
	(&ConsoleItemController{items: h.items, logger: logger}).Boot(h.mux)
	h.write("tenants", `{"version":"v1","tenants":[{"id":"example","namespace":"keelgate-tenant-example","state":"active","apiAuthoring":"Enabled"}]}`)
	return h
}

// path is where a registry file of the name lies.
func (h *itemHarness) path(name string) string {
	rel := map[string]string{
		"tenants": apply.RegistryFile, "connections": apply.ConnectionsDir + "/" + apply.ConnectionsFile,
		"servers": apply.MCPServersDir + "/" + apply.MCPServersFile, "oauth": apply.OAuthClientsDir + "/" + apply.OAuthClientsFile,
		"integrations": apply.IntegrationsDir + "/" + apply.IntegrationsFile,
	}[name]
	return filepath.Join(h.dir, filepath.FromSlash(rel))
}

func (h *itemHarness) write(name, content string) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Dir(h.path(name)), 0o700); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(h.path(name), []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h *itemHarness) callAs(tenant, method, path, body string) httpAnswer {
	h.t.Helper()
	claims := &token.PlatformClaims{}
	claims.Subject, claims.Keelgate.TenantID, claims.Keelgate.PrincipalType = "ann", tenant, token.PrincipalTypeHuman
	w := httptest.NewRecorder()
	h.mux.ServeHTTP(w, httptest.NewRequestWithContext(token.WithClaims(h.t.Context(), claims), method, "/api/v1/"+path, strings.NewReader(body)))
	out := httpAnswer{status: w.Code, raw: w.Body.String()}
	_, _ = io.WriteString(h.responses, out.raw)
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out.body); err != nil {
			h.t.Fatalf("%s %s answered %q", method, path, out.raw)
		}
	}
	return out
}

func (h *itemHarness) call(method, path, body string) httpAnswer {
	h.t.Helper()
	return h.callAs(itemTenant, method, path, body)
}

func (h *itemHarness) want(a httpAnswer, status int, code string) httpAnswer {
	h.t.Helper()
	if a.status != status || (code != "" && a.str("code") != code) {
		h.t.Fatalf("answered %d %s, want %d %s", a.status, a.raw, status, code)
	}
	return a
}

// item returns the item of name in a list answer, or nil.
func (h *itemHarness) item(path, key, name string) map[string]any {
	h.t.Helper()
	got := h.want(h.call("GET", path, ""), 200, "")
	list, _ := got.body[key].([]any)
	for _, e := range list {
		if m, _ := e.(map[string]any); m["name"] == name {
			return m
		}
	}
	return nil
}

// sync projects the stored rows as config-sync does, over the wire it reads them from.
func (h *itemHarness) sync() {
	h.t.Helper()
	w := httptest.NewRecorder()
	(&ConsoleResourcesController{resources: h.store, logger: logging.NewLoggerWithOutput(h.log)}).
		handleList(w, httptest.NewRequestWithContext(h.t.Context(), "GET", "/internal/console-resources", nil))
	var answer declarative.ConsoleResources
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
		h.t.Fatal(err)
	}
	rep, err := apply.New(apply.Options{OutDir: h.dir, Origin: declarative.OriginConsole, Box: h.box, Prune: true}).Sync(h.t.Context(), answer.Resources)
	if err != nil {
		h.t.Fatal(err)
	}
	h.reports.WriteString(rep.Summary())
	if !rep.OK() {
		h.t.Fatalf("sync: %s", rep.Summary())
	}
}

// secrets opens the sealed files of a directory of the registry.
func (h *itemHarness) secrets(dir string) []string {
	h.t.Helper()
	var out []string
	files, err := os.ReadDir(filepath.Join(h.dir, dir))
	if err != nil {
		return nil
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(h.dir, dir, f.Name()))
		if err != nil {
			h.t.Fatal(err)
		}
		plain, err := h.box.Open(secretbox.RegistryFilePlace(dir, f.Name()), string(data))
		if err != nil {
			h.t.Fatalf("open %s/%s: %v", dir, f.Name(), err)
		}
		out = append(out, string(plain))
	}
	slices.Sort(out)
	return out
}

// noCredential fails when a response, log, event, row, report or file holds a credential in the clear.
func (h *itemHarness) noCredential() {
	h.t.Helper()
	texts := map[string]string{
		"a response": h.responses.String(), "a log": h.log.String(), "a row": h.store.dump(),
		"an event": strings.Join(h.store.events, "\n"), "a report": h.reports.String(),
	}
	err := filepath.WalkDir(h.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == apply.LockFile {
			return err
		}
		data, readErr := os.ReadFile(path)
		texts[path] = string(data)
		return readErr
	})
	if err != nil {
		h.t.Fatal(err)
	}
	for where, text := range texts {
		for _, marker := range itemMarkers {
			if strings.Contains(text, marker) {
				h.t.Errorf("%s holds %s", where, marker)
			}
		}
	}
}

func connectionBody(name, host, credential string) string {
	return `{"name":"` + name + `","adapter":"apikey","base_host":"` + host + `","credential":"` + credential + `",` +
		`"config":{"headers":[{"name":"X-Api-Key","prefix":""}],"placeholder_env":"ACME_KEY"}}`
}

func TestConsoleConnectionLife(t *testing.T) {
	h := newItemHarness(t)
	got := h.want(h.call("POST", "connections", connectionBody("acme", "API.acme.test", markerConnection+`\n`)), 201, "")
	if got.str("state") != "connecting" || got.str("managed_by") != "console" || got.str("base_host") != "api.acme.test" {
		t.Errorf("created = %s", got.raw)
	}
	h.sync()
	item := h.item("connections", "connections", "acme")
	if item["state"] != "connected" || item["version"] != float64(1) || item["credential_updated_at"] == nil {
		t.Errorf("after sync = %v", item)
	}
	if got := h.secrets(apply.ConnectionSecretsDir); !slices.Equal(got, []string{markerConnection}) {
		t.Errorf("projected secrets = %v", got)
	}

	// A change that leaves the host keeps the credential.
	h.want(h.call("PATCH", "connections/acme", `{"version":1,"config":{"headers":[{"name":"X-Key","prefix":"Token "}]}}`), 200, "")
	h.want(h.call("PATCH", "connections/acme", `{"version":1,"ca_cert":""}`), 409, "conflict")
	// A new host does not.
	h.want(h.call("PATCH", "connections/acme", `{"version":2,"base_host":"api.other.test"}`), 422, "credential_required")
	h.want(h.call("PATCH", "connections/acme", `{"version":2,"adapter":"kubernetes"}`), 400, "validation_failed")
	got = h.want(h.call("PATCH", "connections/acme", `{"version":2,"base_host":"api.other.test","credential":"`+markerConnNew+`"}`), 200, "")
	if got.body["version"] != float64(3) {
		t.Errorf("patched = %s", got.raw)
	}
	h.sync()
	if got := h.secrets(apply.ConnectionSecretsDir); !slices.Equal(got, []string{markerConnNew}) {
		t.Errorf("projected secrets = %v", got)
	}

	h.want(h.call("DELETE", "connections/acme", ""), 204, "")
	// The row is gone, so the entry that is still in the file is not listed.
	if item := h.item("connections", "connections", "acme"); item != nil {
		t.Errorf("deleted item is listed: %v", item)
	}
	h.sync()
	if got := h.secrets(apply.ConnectionSecretsDir); len(got) != 0 {
		t.Errorf("secrets after delete = %v", got)
	}
	h.want(h.call("DELETE", "connections/acme", ""), 404, "resource_not_found")

	events := strings.Join(h.store.events, "\n")
	for _, want := range []string{"agents.connection.created.v1", "agents.connection.updated.v1", "agents.connection.deleted.v1", `"credential_updated_at"`, `"base_host"`} {
		if !strings.Contains(events, want) {
			t.Errorf("events lack %s", want)
		}
	}
	h.noCredential()
}

func TestConsoleConnectionRefusals(t *testing.T) {
	h := newItemHarness(t)
	h.write("connections", `[{"tenant_id":"example","name":"filed","adapter":"apikey","base_host":"filed.test"},
		{"tenant_id":"other","name":"theirs","adapter":"apikey","base_host":"theirs.test"},
		{"tenant_id":"example","name":"github","adapter":"github_app","base_host":"github.com","integration":"github"}]`)
	h.write("integrations", `[{"tenant_id":"example","name":"github","provider":"github"}]`)
	h.write("servers", `[{"tenant_id":"","name":"global"}]`)
	h.store.setups = []integrationSetup{{ID: "s", TenantID: itemTenant, Name: "pending", ExpiresAt: time.Now().Add(time.Hour)}}
	h.store.resources = []consoleResource{{ID: "i", TenantID: itemTenant, Kind: v1.KindIntegration, Name: "ig",
		Spec: []byte(`{"provider":"github","github":{"owner":"acme"}}`)}}

	for _, c := range []struct {
		body   string
		status int
		code   string
	}{
		{connectionBody("filed", "a.test", "k"), 409, "conflict"},
		{connectionBody("global", "a.test", "k"), 409, "conflict"},
		{connectionBody("pending", "a.test", "k"), 409, "conflict"},
		{connectionBody("ig", "a.test", "k"), 409, "conflict"},
		{connectionBody("new", "filed.test", "k"), 409, "conflict"},
		{connectionBody("new", "api.github.com", "k"), 409, "conflict"},
		{connectionBody("Bad Name", "a.test", "k"), 400, "validation_failed"},
		{connectionBody("new", "https://a.test/x", "k"), 400, "validation_failed"},
		{connectionBody("new", "10.0.0.1", "k"), 400, "validation_failed"},
		{connectionBody("new", "a.test:99999", "k"), 400, "validation_failed"},
		{connectionBody("new", "a.test", ""), 400, "validation_failed"},
		{connectionBody("new", "a.test", `a\u0001b`), 400, "validation_failed"},
		{`{"name":"new","adapter":"github_app","base_host":"a.test","credential":"k"}`, 400, "validation_failed"},
		{`{"name":"new","adapter":"apikey","base_host":"a.test","credential":"k","ca_cert":"not a certificate"}`, 400, "validation_failed"},
		{`{"name":"new","adapter":"apikey","base_host":"a.test","credential":"k","config":{"headers":[]}}`, 400, "validation_failed"},
		{`{"name":"kube","adapter":"kubernetes","base_host":"kube.test:6443","credential":"k","config":{"git_basic_user":"x"}}`, 400, "validation_failed"},
		{`{"name":"kube","adapter":"kubernetes","base_host":"kube.test:6443","credential":"k"}`, 201, ""},
		{connectionBody("again", "kube.test", "k"), 409, "conflict"},
	} {
		if got := h.call("POST", "connections", c.body); got.status != c.status || c.code != "" && got.str("code") != c.code {
			t.Errorf("%s answered %d %s, want %d %s", c.body, got.status, got.raw, c.status, c.code)
		}
	}
	h.want(h.call("PATCH", "connections/filed", `{"version":1}`), 409, "managed_by_resource")
	h.want(h.call("DELETE", "connections/filed", ""), 409, "managed_by_resource")
	h.want(h.call("DELETE", "connections/ig", ""), 409, "conflict")
	h.want(h.callAs("other", "DELETE", "connections/kube", ""), 404, "resource_not_found")
	if item := h.item("connections", "connections", "filed"); item["managed_by"] != "file" || item["version"] != nil {
		t.Errorf("filed = %v", item)
	}
	if h.item("connections", "connections", "theirs") != nil {
		t.Error("another tenant's connection is listed")
	}

	h.tenants.off[itemTenant] = true
	h.want(h.call("POST", "connections", connectionBody("locked", "locked.test", "k")), 403, "api_authoring_disabled")
	h.want(h.call("DELETE", "connections/kube", ""), 403, "api_authoring_disabled")
	if got := h.want(h.call("GET", "connections", ""), 200, ""); got.body["api_authoring"] != false {
		t.Errorf("list = %s", got.raw)
	}
}

func serverBody(name, endpoint, value string) string {
	return `{"name":"` + name + `","display_name":"Tools","endpoint":"` + endpoint + `",` +
		`"auth_headers":[{"name":"Authorization","prefix":"Bearer ","value":"` + value + `"}],"headers":[{"name":"X-Workspace","value":"one"}]}`
}

func TestConsoleMCPServerLife(t *testing.T) {
	h := newItemHarness(t)
	got := h.want(h.call("POST", "mcp-servers", serverBody("tools", "https://mcp.acme.test/mcp", markerHeader)), 201, "")
	if got.body["reintrospect_interval_seconds"] != float64(defaultReintrospectSeconds) {
		t.Errorf("created = %s", got.raw)
	}
	h.sync()
	if item := h.item("mcp-servers", "mcp_servers", "tools"); item["state"] != "connected" {
		t.Errorf("after sync = %v", item)
	}
	if got := h.secrets(apply.MCPServerSecretsDir); !slices.Equal(got, []string{markerHeader}) {
		t.Errorf("projected secrets = %v", got)
	}

	// The same scheme, host and port keep a stored value.
	h.want(h.call("PATCH", "mcp-servers/tools", `{"version":1,"endpoint":"https://MCP.acme.test:443/v2"}`), 200, "")
	h.want(h.call("PATCH", "mcp-servers/tools", `{"version":2,"auth_headers":[{"name":"authorization","prefix":"Token "}]}`), 200, "")
	h.sync()
	if got := h.secrets(apply.MCPServerSecretsDir); !slices.Equal(got, []string{markerHeader}) {
		t.Errorf("kept secrets = %v", got)
	}
	// Another destination or header name does not.
	for _, body := range []string{
		`{"version":3,"endpoint":"https://mcp.other.test/v2"}`,
		`{"version":3,"endpoint":"https://mcp.acme.test:8443/v2"}`,
		`{"version":3,"endpoint":"https://mcp.other.test/v2","auth_headers":[{"name":"Authorization"}]}`,
		`{"version":3,"auth_headers":[{"name":"X-Token"}]}`,
	} {
		h.want(h.call("PATCH", "mcp-servers/tools", body), 422, "credential_required")
	}
	h.want(h.call("PATCH", "mcp-servers/tools",
		`{"version":3,"endpoint":"https://mcp.other.test/v2","auth_headers":[{"name":"X-Token","value":"`+markerHeaderNew+`"}]}`), 200, "")
	h.sync()
	if got := h.secrets(apply.MCPServerSecretsDir); !slices.Equal(got, []string{markerHeaderNew}) {
		t.Errorf("replaced secrets = %v", got)
	}
	h.want(h.call("DELETE", "mcp-servers/tools", ""), 204, "")
	h.sync()
	if got := h.secrets(apply.MCPServerSecretsDir); len(got) != 0 {
		t.Errorf("secrets after delete = %v", got)
	}
	if !strings.Contains(strings.Join(h.store.events, "\n"), "agents.mcp_server.deleted.v1") {
		t.Error("no delete event")
	}
	h.noCredential()
}

func TestConsoleMCPServerRefusals(t *testing.T) {
	h := newItemHarness(t)
	h.write("servers", `[{"tenant_id":"","name":"keelgate","endpoint":"http://platform.test"},{"tenant_id":"","name":"global","endpoint":"https://g.test"}]`)
	for _, c := range []struct {
		body   string
		status int
	}{
		{serverBody("keelgate", "https://a.test", "v"), 400},
		{serverBody("global", "https://a.test", "v"), 409},
		{serverBody("a", "http://a.test", "v"), 400},
		{serverBody("a", "https://user:pw@a.test", "v"), 400},
		{serverBody("a", "https://a.test/?key=1", "v"), 400},
		{serverBody("a", "https://a.test/#x", "v"), 400},
		{serverBody("a", "a.test", "v"), 400},
		{serverBody("a", "https://a.test", ""), 400},
		{`{"name":"a","endpoint":"https://a.test","auth_headers":[{"name":"Host","value":"v"}]}`, 400},
		{`{"name":"a","endpoint":"https://a.test","auth_headers":[{"name":"X-A","value":"v"},{"name":"x-a","value":"w"}]}`, 400},
		{`{"name":"a","endpoint":"https://a.test","headers":[{"name":"Cookie","value":"v"}]}`, 400},
		{`{"name":"a","endpoint":"https://a.test","reintrospect_interval_seconds":-1}`, 400},
		{`{"name":"a","endpoint":"https://a.test"}`, 201},
	} {
		if got := h.call("POST", "mcp-servers", c.body); got.status != c.status {
			t.Errorf("%s answered %d %s, want %d", c.body, got.status, got.raw, c.status)
		}
	}
	h.want(h.call("PATCH", "mcp-servers/global", `{"version":1}`), 409, "managed_by_resource")
	if item := h.item("mcp-servers", "mcp_servers", "global"); item["global"] != true || item["managed_by"] != "file" {
		t.Errorf("global = %v", item)
	}
	h.items.cfg.AllowPrivateEndpoints = true
	h.want(h.call("POST", "mcp-servers", serverBody("plain", "http://mcp.lan:8000", "v")), 201, "")
}

func TestConsoleOAuthClientLife(t *testing.T) {
	h := newItemHarness(t)
	h.write("oauth", `[{"tenant_id":"other","name":"filed","client_id":"taken","redirect_uris":["https://a.test/cb"]}]`)
	body := func(name, id, redirect string) string {
		return `{"name":"` + name + `","client_id":"` + id + `","client_name":"App","redirect_uris":["` + redirect + `"]}`
	}
	h.want(h.call("POST", "oauth-clients", body("app", "taken", "https://a.test/cb")), 409, "client_id_taken")
	for _, bad := range []string{"http://a.test/cb", "https://a.test/cb#x", "custom://cb", "https://u@a.test/cb"} {
		h.want(h.call("POST", "oauth-clients", body("app", "app", bad)), 400, "validation_failed")
	}
	h.want(h.call("POST", "oauth-clients", body("app", "has space", "https://a.test/cb")), 400, "validation_failed")
	got := h.want(h.call("POST", "oauth-clients", body("app", "app", "http://127.0.0.1:7777/cb")), 201, "")
	if got.body["credential_updated_at"] != nil {
		t.Errorf("a client has no credential: %s", got.raw)
	}
	h.want(h.call("POST", "oauth-clients", body("second", "app", "https://a.test/cb")), 409, "client_id_taken")
	h.want(h.call("POST", "oauth-clients", body("app", "another", "https://a.test/cb")), 409, "conflict")
	h.sync()
	if item := h.item("oauth-clients", "oauth_clients", "app"); item["state"] != "connected" {
		t.Errorf("after sync = %v", item)
	}
	h.want(h.call("PATCH", "oauth-clients/app", `{"version":1,"client_id":"renamed"}`), 400, "validation_failed")
	got = h.want(h.call("PATCH", "oauth-clients/app", `{"version":1,"client_name":"New","redirect_uris":["https://a.test/new"]}`), 200, "")
	if got.str("client_name") != "New" || got.body["version"] != float64(2) {
		t.Errorf("patched = %s", got.raw)
	}
	h.want(h.call("DELETE", "oauth-clients/app", ""), 204, "")
	h.sync()
	data, err := os.ReadFile(h.path("oauth"))
	if err != nil || strings.Contains(string(data), `"client_id":"app"`) || !strings.Contains(string(data), `"client_id":"taken"`) {
		t.Errorf("oauth-clients.json = %s, %v", data, err)
	}
}

// A refused delete names the agents the caller may read and counts the others.
func TestConsoleDeleteInUse(t *testing.T) {
	h := newItemHarness(t)
	h.want(h.call("POST", "connections", connectionBody("acme", "a.test", "k")), 201, "")
	h.store.users["acme"] = []AgentType{{ID: "1", Name: "Mine", Slug: "mine"}, {ID: "2", Name: "Secret plan", Slug: "theirs"}}
	got := h.want(h.call("DELETE", "connections/acme", ""), 409, "in_use")
	details, _ := got.body["details"].(map[string]any)
	agents, _ := details["agents"].([]any)
	if len(agents) != 1 || details["others"] != float64(1) || strings.Contains(got.raw, "Secret plan") {
		t.Errorf("in use = %s", got.raw)
	}
	if h.item("connections", "connections", "acme") == nil {
		t.Error("the item in use was deleted")
	}
}
