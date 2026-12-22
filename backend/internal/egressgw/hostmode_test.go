package egressgw

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// ── fakes ─────────────────────────────────────────────────────────────────────

func quietLogger() logging.Logger { return logging.NewLoggerWithOutput(io.Discard) }

// fakeRegistry answers LookupInstance for one address and counts the calls.
type fakeRegistry struct {
	mu    sync.Mutex
	byIP  map[string]agentsclient.Instance
	err   error
	calls int
}

func (f *fakeRegistry) LookupInstance(_ context.Context, tenant string, addr netip.Addr) (agentsclient.Instance, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return agentsclient.Instance{}, f.err
	}
	inst, ok := f.byIP[tenant+"@"+addr.String()]
	if !ok {
		return agentsclient.Instance{}, agentsclient.ErrInstanceNotFound
	}
	return inst, nil
}

func (f *fakeRegistry) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type fakeTokens struct {
	token string
	err   error
	calls atomic.Int32
	got   []agentsclient.Instance
	mu    sync.Mutex
}

func (f *fakeTokens) Token(_ context.Context, inst agentsclient.Instance) (string, error) {
	f.calls.Add(1)
	f.mu.Lock()
	f.got = append(f.got, inst)
	f.mu.Unlock()
	return f.token, f.err
}

type fakeDelegations struct{ token string }

func (f fakeDelegations) TokenFor(_ context.Context, _ agentsclient.Instance, path string) (string, bool) {
	if f.token != "" && strings.HasPrefix(path, "/run/") {
		return f.token, true
	}
	return "", false
}

type fakePolicy struct {
	tenants  []string
	decision PolicyVerdict
	err      error
	calls    atomic.Int32
	mu       sync.Mutex
	inputs   []map[string]any
}

func (f *fakePolicy) Decide(_ context.Context, tenant string, input any) (PolicyVerdict, error) {
	f.tenants = append(f.tenants, tenant)
	f.calls.Add(1)
	f.mu.Lock()
	f.inputs = append(f.inputs, input.(map[string]any))
	f.mu.Unlock()
	return f.decision, f.err
}

// ── harness ───────────────────────────────────────────────────────────────────

// loopbackInstance is the registered agent instance every test request comes from.
func loopbackInstance() agentsclient.Instance {
	return agentsclient.Instance{
		ID: "c1", TenantID: "acme", Kind: agentsclient.InstanceKindAgent, AgentTypeID: "at-1",
		Addr: "127.0.0.1", State: agentsclient.InstanceStateBound, Generation: 4,
	}
}

type hostHarness struct {
	registry     *fakeRegistry
	tokens       *fakeTokens
	policy       *fakePolicy
	gate         *HostGate
	upstream     *httptest.Server
	upstreamHits atomic.Int32
	upstreamReq  atomic.Pointer[http.Request]
	metrics      *HostMetrics
}

// newHostHarness builds a gate whose tenant table maps the loopback range to acme.
func newHostHarness(t *testing.T, subnets map[string]string) *hostHarness {
	t.Helper()
	h := &hostHarness{
		registry: &fakeRegistry{byIP: map[string]agentsclient.Instance{"acme@127.0.0.1": loopbackInstance()}},
		tokens:   &fakeTokens{token: "platform-jwt"},
		policy:   &fakePolicy{decision: PolicyVerdict{Allow: true, Reason: "grant:test"}},
	}
	h.upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.upstreamHits.Add(1)
		h.upstreamReq.Store(r.Clone(context.Background()))
		_, _ = io.WriteString(w, "upstream ok")
	}))
	t.Cleanup(h.upstream.Close)

	networks, err := NewStaticTenantNetworks(subnets)
	if err != nil {
		t.Fatal(err)
	}
	cache := NewInstanceCache(h.registry, 0, quietLogger())
	h.gate = NewHostGate(NewAttributor(networks, cache), h.tokens, fakeDelegations{token: "delegation-jwt"}, h.policy, nil, quietLogger())
	return h
}

func (h *hostHarness) platform(t *testing.T, noToken bool) *httptest.Server {
	t.Helper()
	up, err := url.Parse(h.upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	route := PlatformRoute{Alias: "inference-gateway", Port: 8081, Upstream: up, NoToken: noToken}
	srv := httptest.NewServer(NewPlatformHandler(h.gate, route, http.DefaultTransport, quietLogger()))
	t.Cleanup(srv.Close)
	return srv
}

var loopbackNetwork = map[string]string{"acme": "127.0.0.0/8"}

func do(t *testing.T, method, url string, headers map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// ── the request pipeline ──────────────────────────────────────────────────────

func TestPlatformHandler_ForwardsWithTheInstanceToken(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	srv := h.platform(t, false)

	status, body := do(t, http.MethodPost, srv.URL+"/run/run-1/v1/chat/completions", map[string]string{
		// Everything an agent might send to impersonate or escalate is replaced.
		"Authorization":               "Bearer agent-chosen",
		"Proxy-Authorization":         "Basic x",
		"X-Keelgate-Delegation-Token": "forged-delegation",
		"X-Keelgate-Instance-Id":      "other",
		"X-Keelgate-Instance-Tenant":  "globex",
		"X-Keelgate-Instance-Addr":    "10.9.9.9",
	})
	if status != http.StatusOK || body != "upstream ok" {
		t.Fatalf("status %d body %q", status, body)
	}
	got := h.upstreamReq.Load()
	if got.Header.Get("Authorization") != "Bearer platform-jwt" {
		t.Errorf("upstream Authorization = %q, want the instance's platform token", got.Header.Get("Authorization"))
	}
	if got.Header.Get("X-Keelgate-Delegation-Token") != "delegation-jwt" {
		t.Errorf("upstream delegation = %q, want the proxy's, never the agent's", got.Header.Get("X-Keelgate-Delegation-Token"))
	}
	for _, name := range []string{"Proxy-Authorization", "X-Keelgate-Instance-Id", "X-Keelgate-Instance-Tenant", "X-Keelgate-Instance-Addr"} {
		if got.Header.Get(name) != "" {
			t.Errorf("upstream saw %s = %q", name, got.Header.Get(name))
		}
	}
	if got.URL.Path != "/run/run-1/v1/chat/completions" {
		t.Errorf("upstream path = %q", got.URL.Path)
	}
	if len(h.tokens.got) != 1 || h.tokens.got[0].ID != "c1" || h.tokens.got[0].Generation != 4 {
		t.Errorf("token asked for %+v", h.tokens.got)
	}
}

// The policy input holds the injected token and the request's HTTP attributes.
func TestPlatformHandler_OPAInputHoldsTheHTTPAttributes(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	srv := h.platform(t, false)

	if status, _ := do(t, http.MethodGet, srv.URL+"/v1/models?x=1", map[string]string{"Authorization": "Bearer agent-chosen"}); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if len(h.policy.inputs) != 1 {
		t.Fatalf("OPA called %d times", len(h.policy.inputs))
	}
	attrs := h.policy.inputs[0]["attributes"].(map[string]any)
	httpAttrs := attrs["request"].(map[string]any)["http"].(map[string]any)
	headers := httpAttrs["headers"].(map[string]string)
	if httpAttrs["method"] != "GET" || httpAttrs["path"] != "/v1/models?x=1" {
		t.Errorf("method/path = %v %v", httpAttrs["method"], httpAttrs["path"])
	}
	if headers["authorization"] != "Bearer platform-jwt" {
		t.Errorf("OPA saw authorization %q, want the injected platform token", headers["authorization"])
	}
	if headers[":path"] != "/v1/models?x=1" || headers[":method"] != "GET" || headers[":authority"] == "" {
		t.Errorf("pseudo-headers = %v", headers)
	}
	source := attrs["source"].(map[string]any)["address"].(map[string]any)["socketAddress"].(map[string]any)
	if source["address"] != "127.0.0.1" {
		t.Errorf("source address = %v", source["address"])
	}
}

// ── bypass: an unregistered source is rejected ────────────────────────────────

// An address the registry does not hold gets nothing: no token is requested,
// OPA is not consulted and the upstream is never reached.
func TestHostGate_UnregisteredSourceIsRejected(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	h.registry.byIP = map[string]agentsclient.Instance{} // 127.0.0.1 holds no instance
	srv := h.platform(t, false)

	status, body := do(t, http.MethodGet, srv.URL+"/v1/models", map[string]string{"Authorization": "Bearer stolen-token"})
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body %s", status, body)
	}
	if h.tokens.calls.Load() != 0 || h.policy.calls.Load() != 0 || h.upstreamHits.Load() != 0 {
		t.Errorf("tokens %d, policy %d, upstream %d; an unregistered source must reach none", h.tokens.calls.Load(), h.policy.calls.Load(), h.upstreamHits.Load())
	}
}

// A source on no tenant network (the control network, the host) has no tenant, so it is rejected before the registry is asked.
func TestHostGate_SourceOnNoTenantNetworkIsRejected(t *testing.T) {
	h := newHostHarness(t, map[string]string{"acme": "10.201.0.0/24"})
	srv := h.platform(t, false)

	status, _ := do(t, http.MethodGet, srv.URL+"/v1/models", nil)
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", status)
	}
	if h.registry.callCount() != 0 || h.tokens.calls.Load() != 0 || h.upstreamHits.Load() != 0 {
		t.Errorf("registry %d, tokens %d, upstream %d", h.registry.callCount(), h.tokens.calls.Load(), h.upstreamHits.Load())
	}
}

func TestHostGate_UnusableInstancesAreRejected(t *testing.T) {
	for name, mutate := range map[string]func(*agentsclient.Instance){
		"unbound pool container":     func(i *agentsclient.Instance) { i.Kind, i.AgentTypeID = agentsclient.InstanceKindPool, "" },
		"lost instance":              func(i *agentsclient.Instance) { i.State = agentsclient.InstanceStateLost },
		"instance in creation":       func(i *agentsclient.Instance) { i.State = agentsclient.InstanceStateCreating },
		"answer for another tenant":  func(i *agentsclient.Instance) { i.TenantID = "globex" },
		"answer for another address": func(i *agentsclient.Instance) { i.Addr = "10.7.0.4" },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHostHarness(t, loopbackNetwork)
			inst := loopbackInstance()
			mutate(&inst)
			h.registry.byIP["acme@127.0.0.1"] = inst
			srv := h.platform(t, false)

			status, _ := do(t, http.MethodGet, srv.URL+"/v1/models", nil)
			if status != http.StatusForbidden || h.tokens.calls.Load() != 0 || h.upstreamHits.Load() != 0 {
				t.Errorf("status %d, tokens %d, upstream %d", status, h.tokens.calls.Load(), h.upstreamHits.Load())
			}
		})
	}
}

// ── fail closed ───────────────────────────────────────────────────────────────

func TestHostGate_FailsClosedWhenTheRegistryIsDown(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	h.registry.err = errors.New("connection refused")
	srv := h.platform(t, false)

	status, _ := do(t, http.MethodGet, srv.URL+"/v1/models", nil)
	if status != http.StatusServiceUnavailable || h.upstreamHits.Load() != 0 || h.policy.calls.Load() != 0 {
		t.Errorf("status %d, upstream %d, policy %d", status, h.upstreamHits.Load(), h.policy.calls.Load())
	}
}

func TestHostGate_FailsClosedWhenOPAFails(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	h.policy.err = errors.New("opa unreachable")
	srv := h.platform(t, false)

	status, _ := do(t, http.MethodGet, srv.URL+"/v1/models", nil)
	if status != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", status)
	}
	if h.upstreamHits.Load() != 0 {
		t.Errorf("the upstream was reached %d times with OPA down", h.upstreamHits.Load())
	}
}

func TestHostGate_DeniedByPolicy(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	h.policy.decision = PolicyVerdict{Allow: false, Reason: "deny:no_matching_grant"}
	srv := h.platform(t, false)

	status, body := do(t, http.MethodGet, srv.URL+"/v1/models", nil)
	if status != http.StatusForbidden || h.upstreamHits.Load() != 0 {
		t.Fatalf("status %d, upstream %d", status, h.upstreamHits.Load())
	}
	// The reason stays in the log: a denial never tells the agent which grant is missing.
	if strings.Contains(body, "no_matching_grant") {
		t.Errorf("response leaks the policy reason: %s", body)
	}
}

func TestHostGate_TokenFailures(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		status int
	}{
		{"refused by identity", fmt.Errorf("instance refused: %w", identityclient.ErrExchangeRefused), http.StatusForbidden},
		{"identity unreachable", errors.New("connection refused"), http.StatusServiceUnavailable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newHostHarness(t, loopbackNetwork)
			h.tokens.err = tc.err
			srv := h.platform(t, false)

			status, _ := do(t, http.MethodGet, srv.URL+"/v1/models", nil)
			if status != tc.status || h.upstreamHits.Load() != 0 || h.policy.calls.Load() != 0 {
				t.Errorf("status %d (want %d), upstream %d, policy %d", status, tc.status, h.upstreamHits.Load(), h.policy.calls.Load())
			}
		})
	}
}

// ── routes ────────────────────────────────────────────────────────────────────

// The collector takes no token, and nothing the agent sent as a credential reaches it.
func TestPlatformHandler_NoTokenRoute(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	srv := h.platform(t, true)

	status, _ := do(t, http.MethodPost, srv.URL+"/opentelemetry.proto.collector.trace.v1.TraceService/Export",
		map[string]string{"Authorization": "Bearer agent-chosen", "X-Keelgate-Delegation-Token": "forged"})
	if status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	got := h.upstreamReq.Load()
	if got.Header.Get("Authorization") != "" || got.Header.Get("X-Keelgate-Delegation-Token") != "" {
		t.Errorf("the collector saw credentials: %v", got.Header)
	}
	if h.tokens.calls.Load() != 0 {
		t.Errorf("a token was requested for a no-token route")
	}
	if h.policy.calls.Load() != 1 {
		t.Errorf("OPA must still decide a no-token route, called %d times", h.policy.calls.Load())
	}
}

func TestPlatformHandler_RefusesConnect(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodConnect, "example.com:443", nil)
	up, _ := url.Parse(h.upstream.URL)
	NewPlatformHandler(h.gate, PlatformRoute{Alias: "identity", Port: 8080, Upstream: up}, http.DefaultTransport, quietLogger()).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || h.upstreamHits.Load() != 0 {
		t.Errorf("status %d, upstream %d", rec.Code, h.upstreamHits.Load())
	}
}

func TestPlatformRoute_ServesOnlyItsPaths(t *testing.T) {
	callbacks := PlatformRoute{Alias: "keelgate-agents", Paths: []string{"/internal/runs"}}
	blobs := PlatformRoute{Alias: "skills-service", Paths: []string{"/internal/v1/blobs"}}
	tests := []struct {
		route PlatformRoute
		path  string
		want  bool
	}{
		{callbacks, "/internal/runs/r1/events", true},
		{callbacks, "/internal/runs", true},
		{callbacks, "/internal/runs-other", false},
		{callbacks, "/internal/runtime/instances", false},
		{callbacks, "/internal/runs/../runtime/instances", false},
		{callbacks, "//internal/runs/r1/../../runtime/instances", false},
		{callbacks, "/api/v1/runs", false},
		{callbacks, "/run/internal/runs", false},
		{blobs, "/run/r1/internal/v1/blobs", true},
		{blobs, "/run/r1/internal/v1/runs/skills", false},
		{blobs, "/v1/marketplaces", false},
		{PlatformRoute{Alias: "identity"}, "/anything", true},
	}
	for _, tc := range tests {
		if got := tc.route.serves(tc.path); got != tc.want {
			t.Errorf("%s %s: served = %v, want %v", tc.route.Alias, tc.path, got, tc.want)
		}
	}
}

func TestPlatformHandler_RefusesAPathTheRouteDoesNotServe(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	up, _ := url.Parse(h.upstream.URL)
	handler := NewPlatformHandler(h.gate, PlatformRoute{Alias: "keelgate-agents", Port: 8091, Upstream: up, Paths: []string{"/internal/runs"}}, http.DefaultTransport, quietLogger())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/runs", nil))
	if rec.Code != http.StatusForbidden || h.upstreamHits.Load() != 0 {
		t.Errorf("status %d, upstream %d", rec.Code, h.upstreamHits.Load())
	}
}

// ── CONNECT front ─────────────────────────────────────────────────────────────

// connectProbe is the chain behind the front: it records what the CONNECT carried.
type connectProbe struct {
	reached atomic.Int32
	auth    atomic.Value
	deleg   atomic.Value
}

func (c *connectProbe) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.reached.Add(1)
	c.auth.Store(r.Header.Get("Authorization"))
	c.deleg.Store(r.Header.Get("X-Keelgate-Delegation-Token"))
	w.WriteHeader(http.StatusOK)
}

func serveConnect(t *testing.T, front http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(front)
	t.Cleanup(srv.Close)
	return srv
}

func connectRequest(t *testing.T, srv *httptest.Server, headers map[string]string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodConnect, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "github.com:443"
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode
}

func TestHostConnectHandler_AdmitsARegisteredCaller(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	probe := &connectProbe{}
	srv := serveConnect(t, NewHostConnectHandler(h.gate, probe))

	if status := connectRequest(t, srv, map[string]string{"Proxy-Authorization": "Basic x"}); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if probe.auth.Load() != "Bearer platform-jwt" {
		t.Errorf("the chain saw Authorization %q, want the platform token", probe.auth.Load())
	}
	if h.policy.calls.Load() != 1 {
		t.Errorf("OPA called %d times, want 1 for the egress posture", h.policy.calls.Load())
	}
	input := h.policy.inputs[0]["attributes"].(map[string]any)["request"].(map[string]any)["http"].(map[string]any)
	if input["method"] != "CONNECT" || input["host"] != "github.com:443" || input["path"] != "github.com:443" {
		t.Errorf("CONNECT input = %v", input)
	}
}

func TestHostConnectHandler_UnregisteredSourceNeverReachesTheBroker(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	h.registry.byIP = map[string]agentsclient.Instance{}
	probe := &connectProbe{}
	srv := serveConnect(t, NewHostConnectHandler(h.gate, probe))

	if status := connectRequest(t, srv, map[string]string{"Authorization": "Bearer stolen-token"}); status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", status)
	}
	if probe.reached.Load() != 0 {
		t.Error("an unregistered source reached the CONNECT chain")
	}
}

func TestHostConnectHandler_OPAFailureClosesTheTunnel(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	h.policy.err = errors.New("opa unreachable")
	probe := &connectProbe{}
	srv := serveConnect(t, NewHostConnectHandler(h.gate, probe))

	if status := connectRequest(t, srv, nil); status != http.StatusServiceUnavailable || probe.reached.Load() != 0 {
		t.Errorf("status %d, reached %d", status, probe.reached.Load())
	}
}

func TestHostConnectHandler_PostureDenialStopsBeforeTheBroker(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	h.policy.decision = PolicyVerdict{Allow: false, Reason: "deny:no_matching_grant"}
	probe := &connectProbe{}
	srv := serveConnect(t, NewHostConnectHandler(h.gate, probe))

	if status := connectRequest(t, srv, nil); status != http.StatusForbidden || probe.reached.Load() != 0 {
		t.Errorf("status %d, reached %d", status, probe.reached.Load())
	}
}

// ── layout ────────────────────────────────────────────────────────────────────

func TestHostConfig_Validate(t *testing.T) {
	good := func(alias string, port int, upstream string) PlatformRoute {
		u, _ := url.Parse(upstream)
		return PlatformRoute{Alias: alias, Port: port, Upstream: u}
	}
	tests := []struct {
		name    string
		routes  []PlatformRoute
		wantErr string
	}{
		{"valid", []PlatformRoute{good("identity", 8080, "http://keelgate-identity:8080"), good("inference-gateway", 8081, "http://keelgate-inference:8081")}, ""},
		{"no routes", nil, ""},
		{"upstream is the alias", []PlatformRoute{good("identity", 8080, "http://identity:8080")}, "the proxy itself"},
		{"shared port", []PlatformRoute{good("identity", 8080, "http://a:1"), good("tool-gateway", 8080, "http://b:1")}, "share port"},
		{"no port", []PlatformRoute{good("identity", 0, "http://a:1")}, "port"},
		{"relative upstream", []PlatformRoute{{Alias: "identity", Port: 8080, Upstream: &url.URL{Path: "/x"}}}, "absolute upstream"},
	}
	for _, tc := range tests {
		err := HostConfig{Routes: tc.routes}.Validate()
		if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.wantErr)
		}
	}
}

// The Host header is the agent's to choose and the policy reads it, so the proxy decides on its route's own authority.
func TestPlatformHandler_DecidesOnTheRoutesAuthorityNotTheAgentsHost(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	srv := h.platform(t, false)

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "console.example.com"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	httpAttrs := h.policy.inputs[0]["attributes"].(map[string]any)["request"].(map[string]any)["http"].(map[string]any)
	if httpAttrs["host"] != "inference-gateway:8081" {
		t.Errorf("OPA decided on host %v, want the route's authority", httpAttrs["host"])
	}
	if got := h.upstreamReq.Load().Host; got != "inference-gateway:8081" {
		t.Errorf("upstream saw Host %q", got)
	}
}

// The tenant is the attributed instance's, so a policy is asked about the right bundle.
func TestHostGate_DecidesWithTheInstancesTenantPolicy(t *testing.T) {
	h := newHostHarness(t, loopbackNetwork)
	srv := h.platform(t, false)
	if status, _ := do(t, http.MethodGet, srv.URL+"/v1/models", nil); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if len(h.policy.tenants) != 1 || h.policy.tenants[0] != "acme" {
		t.Errorf("policy asked for tenants %v, want [acme]", h.policy.tenants)
	}
}

// A tenant with no policy bundle is denied, and a failure to load one is the proxy's own.
func TestHostGate_PolicyErrors(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		status int
	}{
		{"no bundle for the tenant", ErrNoTenantPolicy, http.StatusForbidden},
		{"bundle cannot be loaded", fmt.Errorf("%w: policy service down", ErrPolicyUnavailable), http.StatusServiceUnavailable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newHostHarness(t, loopbackNetwork)
			h.policy.err = tc.err
			srv := h.platform(t, false)
			status, _ := do(t, http.MethodGet, srv.URL+"/v1/models", nil)
			if status != tc.status || h.upstreamHits.Load() != 0 {
				t.Errorf("status %d (want %d), upstream %d", status, tc.status, h.upstreamHits.Load())
			}
		})
	}
}
