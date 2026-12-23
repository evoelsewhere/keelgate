package toolgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mcpkit "github.com/evoelsewhere/keelgate/backend/internal/platform/mcp"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	platformtoken "github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

// openEndpoints lets the guarded transport reach a server of the test.
func openEndpoints() *ConsoleEndpoints {
	return NewConsoleEndpoints(&httpclient.EndpointGuard{AllowPrivate: true, Check: func(netip.Addr) error { return nil }})
}

func testBox(t *testing.T, fill byte) *secretbox.Box {
	t.Helper()
	box, err := secretbox.New(bytes.Repeat([]byte{fill}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func sealed(t *testing.T, box *secretbox.Box, key, value string) string {
	t.Helper()
	s, err := box.Seal(secretbox.RegistryFilePlace("mcp-server-secrets", key), []byte(value))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func consoleServer(endpoint string) Server {
	return Server{TenantID: "acme", Name: "exa", Endpoint: endpoint, Origin: declarative.OriginConsole, AuthHeaders: authHeaders}
}

// A server made in the console is checked on the address it connects to, at
// introspection and at a call, and a server of a file is dialed as before.
func TestConsoleServerAddressGuard(t *testing.T) {
	endpoint, requests := authedUpstream(t)
	creds := NewUpstreamCredentials(secretsDir(t, map[string]string{"ns.exa.authorization": goodBearer, "ns.exa.x-api-key": goodAPIKey}), nil)
	srv := consoleServer(endpoint)
	// The default refuses the loopback address of the test server.
	introspector := NewIntrospector(creds, "test", testLogger())
	if _, err := introspector.introspectOne(context.Background(), srv); !errors.Is(err, integrations.ErrAddressRefused) {
		t.Errorf("introspection: err = %v, want the address refused", err)
	}
	// With private addresses allowed, loopback still is not.
	private := NewConsoleEndpoints(&httpclient.EndpointGuard{AllowPrivate: true})
	if _, err := NewProxy(creds, "test", testLogger()).WithConsoleEndpoints(private).
		CallTool(context.Background(), srv, "search", nil, nil); !errors.Is(err, integrations.ErrAddressRefused) {
		t.Errorf("call: err = %v, want the address refused", err)
	}
	if requests.Load() != 0 {
		t.Fatalf("the server got %d requests", requests.Load())
	}

	if _, err := NewProxy(creds, "test", testLogger()).WithConsoleEndpoints(openEndpoints()).
		CallTool(context.Background(), srv, "search", nil, nil); err != nil {
		t.Errorf("call through an open guard: %v", err)
	}
	// Plain http needs the setting.
	strict := NewConsoleEndpoints(&httpclient.EndpointGuard{Check: func(netip.Addr) error { return nil }})
	if _, err := NewProxy(creds, "test", testLogger()).WithConsoleEndpoints(strict).
		CallTool(context.Background(), srv, "search", nil, nil); !errors.Is(err, integrations.ErrAddressRefused) {
		t.Errorf("http without the setting: err = %v", err)
	}
	// A pooled connection of a file server never serves a console one.
	declared := srv
	declared.Origin = ""
	proxy := NewProxy(creds, "test", testLogger())
	if _, err := proxy.CallTool(context.Background(), declared, "search", nil, nil); err != nil {
		t.Fatalf("a file server: %v", err)
	}
	if _, err := proxy.CallTool(context.Background(), srv, "search", nil, nil); !errors.Is(err, integrations.ErrAddressRefused) {
		t.Errorf("after a file server to the same host: err = %v", err)
	}
}

// A console server typed at the address of a platform server is not trusted as one.
func TestLoadRegistry_ConsoleServerIsNoPlatformEndpoint(t *testing.T) {
	const platform = "http://slack-mcp:8100/mcp"
	path := filepath.Join(t.TempDir(), "servers.json")
	data := `[{"tenant_id":"acme","name":"typed","endpoint":"` + platform + `","origin":"console"},
		{"tenant_id":"acme","name":"slack","endpoint":"` + platform + `","origin":"console","integration_namespace":"acme","integration":"slack"}]`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := LoadRegistry(context.Background(), path, testLogger(), platform)
	if err != nil {
		t.Fatal(err)
	}
	s := reg.Servers()
	if s[0].PlatformEndpoint || !s[0].guarded() || !s[1].PlatformEndpoint || s[1].guarded() {
		t.Errorf("servers = %+v", s)
	}
}

func TestConsoleServerRedirectKeepsCredential(t *testing.T) {
	var reached atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	t.Cleanup(other.Close)
	redirect := httptest.NewServer(http.RedirectHandler(other.URL+"/mcp", http.StatusTemporaryRedirect))
	t.Cleanup(redirect.Close)

	creds := NewUpstreamCredentials(secretsDir(t, map[string]string{"ns.exa.authorization": goodBearer, "ns.exa.x-api-key": goodAPIKey}), nil)
	srv := consoleServer(redirect.URL + "/mcp")
	if _, err := NewProxy(creds, "test", testLogger()).WithConsoleEndpoints(openEndpoints()).
		CallTool(context.Background(), srv, "search", nil, nil); err == nil {
		t.Error("a redirected call succeeded")
	}
	if _, err := NewIntrospector(creds, "test", testLogger()).WithConsoleEndpoints(openEndpoints()).
		introspectOne(context.Background(), srv); err == nil {
		t.Error("a redirected introspection succeeded")
	}
	if reached.Load() != 0 {
		t.Errorf("the other host got %d requests", reached.Load())
	}
}

func TestUpstreamCredentials_Sealed(t *testing.T) {
	box := testBox(t, 1)
	const key = "acme.exa.x-api-key"
	value := sealed(t, box, key, goodAPIKey)
	dir := secretsDir(t, map[string]string{key: value, "plain": goodBearer, "moved": value})
	headers := func(box *secretbox.Box, key string) (string, error) {
		creds := NewUpstreamCredentials(dir, nil, WithSecretsBox(box))
		h, err := creds.Headers(context.Background(), Server{AuthHeaders: []AuthHeader{{Name: "x-api-key", SecretKey: key}}}, nil)
		return h.Get("X-Api-Key"), err
	}
	if got, err := headers(box, key); err != nil || got != goodAPIKey {
		t.Errorf("sealed file: %q, %v", got, err)
	}
	// A file that is not sealed needs no key.
	if got, err := headers(nil, "plain"); err != nil || got != goodBearer {
		t.Errorf("plain file: %q, %v", got, err)
	}
	for name, c := range map[string]struct {
		box *secretbox.Box
		key string
	}{"no key": {nil, key}, "another key": {testBox(t, 2), key}, "copied to another file": {box, "moved"}} {
		got, err := headers(c.box, c.key)
		if got != "" || !errors.Is(err, ErrCredentialUnavailable) {
			t.Errorf("%s: %q, %v", name, got, err)
			continue
		}
		if strings.Contains(err.Error(), value) || strings.Contains(err.Error(), goodAPIKey) {
			t.Errorf("%s: the error holds the value: %v", name, err)
		}
		if c.box == nil && !strings.Contains(err.Error(), secretbox.EnvKey) {
			t.Errorf("%s: the error does not name the variable: %v", name, err)
		}
	}
}

// testRoute calls the handler of the test route as a tenant admin.
func testRoute(t *testing.T, c *ServerTestController, body string) (int, testResult, string) {
	t.Helper()
	claims := &platformtoken.PlatformClaims{}
	claims.Keelgate.TenantID = "acme"
	claims.Subject = "admin-1"
	req := httptest.NewRequest(http.MethodPost, "/mcp/servers/test", strings.NewReader(body)).
		WithContext(platformtoken.WithClaims(context.Background(), claims))
	rec := httptest.NewRecorder()
	c.handleTest(rec, req)
	var result testResult
	_ = json.Unmarshal(rec.Body.Bytes(), &result)
	return rec.Code, result, rec.Body.String()
}

func testServerController(logger logging.Logger, console *ConsoleEndpoints, servers []Server, creds UpstreamCredentials) *ServerTestController {
	return &ServerTestController{
		cfg:     ServerTestConfig{Registry: &Registry{servers: servers, loaded: true}, Credentials: creds, Console: console, Version: "test"},
		timeout: 2 * time.Second,
		logger:  logger,
	}
}

func formBody(endpoint, bearer string) string {
	return `{"endpoint":"` + endpoint + `","auth_headers":[{"name":"Authorization","prefix":"Bearer ","value":"` + bearer +
		`"},{"name":"x-api-key","value":"` + goodAPIKey + `\n"}]}`
}

func TestServerTest_Tools(t *testing.T) {
	upstream := mcpkit.NewServer("upstream", "v0")
	upstream.AddTool(&sdk.Tool{
		Name: "search", Description: "echoes " + goodAPIKey + "\u0007 " + strings.Repeat("é", 2000),
		InputSchema: json.RawMessage(`{"type":"object"}`),
	}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{}, nil
	})
	ts := httptest.NewServer(mcpkit.NewController("/mcp", upstream).Handler())
	t.Cleanup(ts.Close)

	var logs bytes.Buffer
	c := testServerController(logging.NewLoggerWithOutput(&logs), openEndpoints(), nil, nil)
	code, result, body := testRoute(t, c, formBody(ts.URL+"/mcp", goodBearer))
	if code != http.StatusOK || !result.OK || len(result.Tools) != 1 || result.Truncated {
		t.Fatalf("%d %s", code, body)
	}
	got := result.Tools[0]
	if got.Name != "search" || !strings.HasPrefix(got.Description, "echoes [redacted] é") || len(got.Description) > maxTestDescriptionBytes {
		t.Errorf("tool = %+v", got)
	}
	for _, v := range []string{goodBearer, goodAPIKey} {
		if strings.Contains(body+logs.String(), v) {
			t.Errorf("answer or logs hold %q", v)
		}
	}
}

func TestServerTest_Reasons(t *testing.T) {
	serve := func(h http.HandlerFunc) string {
		ts := httptest.NewServer(h)
		t.Cleanup(ts.Close)
		return ts.URL + "/mcp"
	}
	authed, _ := authedUpstream(t)
	tlsServer := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(tlsServer.Close)
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	release := make(chan struct{})
	slow := serve(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	})
	t.Cleanup(func() { close(release) })

	cases := map[string]struct{ endpoint, want string }{
		"wrong credential":  {authed, reasonUnauthorized},
		"forbidden":         {serve(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusForbidden) }), reasonUnauthorized},
		"redirect":          {serve(http.RedirectHandler("http://elsewhere.invalid/", http.StatusFound).ServeHTTP), reasonRedirected},
		"not found":         {serve(http.NotFound), reasonNotMCP},
		"a page":            {serve(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>" + goodBearer)) }), reasonNotMCP},
		"unknown authority": {tlsServer.URL + "/mcp", reasonTLS},
		"https to http":     {strings.Replace(serve(http.NotFound), "http:", "https:", 1), reasonTLS},
		"nobody listens":    {closed.URL + "/mcp", reasonUnreachable},
		"no answer":         {slow, reasonTimeout},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := testServerController(testLogger(), openEndpoints(), nil, nil)
			code, result, body := testRoute(t, c, formBody(tc.endpoint, wrongKey))
			if code != http.StatusOK || result.OK || result.Reason != tc.want {
				t.Errorf("%d %s, want reason %s", code, body, tc.want)
			}
			if strings.Contains(body, wrongKey) || strings.Contains(body, goodBearer) {
				t.Errorf("the answer repeats a credential: %s", body)
			}
		})
	}
}

// The default guard refuses the address at the test, and nothing is sent.
func TestServerTest_AddressRefused(t *testing.T) {
	endpoint, requests := authedUpstream(t)
	c := testServerController(testLogger(), NewConsoleEndpoints(&httpclient.EndpointGuard{AllowPrivate: true}), nil, nil)
	code, result, body := testRoute(t, c, formBody(endpoint, goodBearer))
	if code != http.StatusOK || result.Reason != reasonAddressRefused || requests.Load() != 0 {
		t.Errorf("%d %s, %d requests", code, body, requests.Load())
	}
}

func TestServerTest_Saved(t *testing.T) {
	endpoint, _ := authedUpstream(t)
	box := testBox(t, 1)
	dir := secretsDir(t, map[string]string{
		"ns.exa.authorization": sealed(t, box, "ns.exa.authorization", goodBearer),
		"ns.exa.x-api-key":     sealed(t, box, "ns.exa.x-api-key", goodAPIKey),
	})
	servers := []Server{
		consoleServer(endpoint),
		{Name: "global", Endpoint: endpoint},
		{TenantID: "other", Name: "theirs", Endpoint: endpoint},
	}
	c := testServerController(testLogger(), openEndpoints(), servers, NewUpstreamCredentials(dir, nil, WithSecretsBox(box)))
	if code, result, body := testRoute(t, c, `{"server":"exa"}`); code != http.StatusOK || !result.OK || len(result.Tools) != 1 {
		t.Errorf("%d %s", code, body)
	}
	for _, name := range []string{"global", "theirs", "missing"} {
		if code, _, body := testRoute(t, c, `{"server":"`+name+`"}`); code != http.StatusNotFound {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if code, _, body := testRoute(t, c, `{"server":"exa","endpoint":"https://elsewhere.example/mcp"}`); code != http.StatusBadRequest {
		t.Errorf("both forms: %d %s", code, body)
	}
	c.cfg.Credentials = NewUpstreamCredentials(dir, nil)
	if code, _, body := testRoute(t, c, `{"server":"exa"}`); code != http.StatusServiceUnavailable || !strings.Contains(body, errCodeCredentialUnavailable) {
		t.Errorf("no key: %d %s", code, body)
	}
}

func TestServerTest_Refusals(t *testing.T) {
	c := testServerController(testLogger(), openEndpoints(), nil, nil)
	for name, body := range map[string]string{
		"no endpoint":     `{}`,
		"a query":         `{"endpoint":"https://a.example/mcp?k=v"}`,
		"a user":          `{"endpoint":"https://u:p@a.example/mcp"}`,
		"another scheme":  `{"endpoint":"file:///etc/passwd"}`,
		"reserved header": `{"endpoint":"https://a.example/mcp","headers":[{"name":"Host","value":"x"}]}`,
		"no value":        `{"endpoint":"https://a.example/mcp","auth_headers":[{"name":"x-api-key"}]}`,
		"two of a header": `{"endpoint":"https://a.example/mcp","auth_headers":[{"name":"x-key","value":"a"},{"name":"X-Key","value":"b"}]}`,
		"a line in value": `{"endpoint":"https://a.example/mcp","auth_headers":[{"name":"x-key","value":"a\r\nb"}]}`,
	} {
		if code, _, got := testRoute(t, c, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, code, got)
		}
	}
	if code, _, got := testRoute(t, c, `{"endpoint":"`+strings.Repeat("a", maxTestBodyBytes)+`"}`); code != http.StatusRequestEntityTooLarge {
		t.Errorf("a large body: %d %s", code, got)
	}
}

// The route needs the scope that writes MCP servers.
func TestServerTest_Scope(t *testing.T) {
	signer := tokentest.NewSigner(t)
	for _, allow := range []bool{false, true} {
		eval := &fakeEval{checkOK: allow}
		c := NewServerTestController(ServerTestConfig{
			Registry: &Registry{}, Console: openEndpoints(), Verifier: signer.Verifier, Revoked: tokentest.Blocklist{},
			Evaluator: eval, BasePath: "/v1",
		}, testLogger())
		handler := c.Middleware()(http.HandlerFunc(c.handleTest))
		rec := httptest.NewRecorder()
		req := tokentest.Request(http.MethodPost, "/mcp/servers/test", signer.Person(t, "jti-1", "acme"), "")
		req.Body = io.NopCloser(strings.NewReader(`{}`))
		handler.ServeHTTP(rec, req)
		want := http.StatusForbidden
		if allow {
			want = http.StatusBadRequest
		}
		if rec.Code != want || eval.lastCheck.ResourceType != "platform" || eval.lastCheck.Action != "write" ||
			strings.Join(eval.lastCheck.PathSegments, ":") != "mcp-servers" {
			t.Errorf("allow %v: %d %s, check %+v", allow, rec.Code, rec.Body, eval.lastCheck)
		}
	}
}

// The server of an integration connected in the console may be on a private
// address when the operator allows it; a declared integration's never is.
func TestIntegrationServerDialRule(t *testing.T) {
	fromConsole := Server{Origin: declarative.OriginConsole, IntegrationNamespace: "acme"}
	declared := Server{IntegrationNamespace: "acme"}
	if !fromConsole.guarded() || fromConsole.declaredEndpoint() || declared.guarded() || !declared.declaredEndpoint() {
		t.Errorf("console guarded=%t declared=%t, declared guarded=%t declared=%t",
			fromConsole.guarded(), fromConsole.declaredEndpoint(), declared.guarded(), declared.declaredEndpoint())
	}
}
