package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	agentsConfig "github.com/evoelsewhere/keelgate/backend/cmd/keelgate-agents/config"
	"github.com/evoelsewhere/keelgate/backend/internal/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

// stubSlugLister is the whole repository surface scope registration uses.
type stubSlugLister struct {
	slugs []string
	err   error
}

func (s stubSlugLister) ListAllAgentTypeSlugs(context.Context) ([]string, error) {
	return s.slugs, s.err
}

type stubFactories []agents.FactoryScope

func (f stubFactories) FactoryScopes(context.Context) ([]agents.FactoryScope, error) { return f, nil }

// registration is the wire payload the policy service receives.
type registration struct {
	Service string                         `json:"service"`
	Routes  []routescopes.RouteScope       `json:"routes"`
	Scopes  []routescopes.ScopeDeclaration `json:"scopes"`
}

// testToken stands in for the identity client's self token source.
func testToken(context.Context) (string, error) { return "self-token", nil }

// capturingPolicyService stands in for the policy service's
// POST /api/v1/policy/routes/register endpoint.
func capturingPolicyService(t *testing.T, got chan<- registration) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reg registration
		if err := json.NewDecoder(r.Body).Decode(&reg); err != nil {
			t.Errorf("decode registration: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		select {
		case got <- reg:
		default:
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

// withPolicyServiceURL points the package config at srv for the duration of the
// test.
func withPolicyServiceURL(t *testing.T, url string) {
	t.Helper()
	prev := agentsConfig.Current.Platform.PolicyServiceURL
	agentsConfig.Current.Platform.PolicyServiceURL = url
	t.Cleanup(func() { agentsConfig.Current.Platform.PolicyServiceURL = prev })
}

func newAgentTypeService() *agents.AgentTypeService {
	// Only SetAgentTypeHook is exercised, so the collaborators can stay nil.
	return agents.NewAgentTypeService(nil, nil, nil, nil, nil, nil, agents.AgentTypeServiceConfig{}, logging.NewLogger())
}

// TestInitScopeRegistrationPublishesRoutesAndSlugScopes asserts the register
// function keelgate-agents hands to KeepRegistered sends the right payload: the
// whole route table, authenticated-only routes included, and a vocabulary
// covering both the static scopes and the per-agent-type ones.
func TestInitScopeRegistrationPublishesRoutesAndSlugScopes(t *testing.T) {
	got := make(chan registration, 1)
	srv := capturingPolicyService(t, got)
	defer srv.Close()
	withPolicyServiceURL(t, srv.URL)

	register := initScopeRegistration(logging.NewLogger(), testToken, stubSlugLister{slugs: []string{"triage"}}, stubFactories{{ID: "f-1", Slugs: []string{"just-made", "triage"}}}, newAgentTypeService())
	if register == nil {
		t.Fatal("expected a register function when a policy service URL is configured")
	}
	if err := register(t.Context()); err != nil {
		t.Fatalf("register: %v", err)
	}

	var reg registration
	select {
	case reg = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("policy service received no registration")
	}

	if reg.Service != "keelgate-agents" {
		t.Errorf("registered as %q, want keelgate-agents", reg.Service)
	}
	if want := len(agentRoutes()); len(reg.Routes) != want {
		t.Fatalf("registered %d routes, want %d", len(reg.Routes), want)
	}

	declared := make(map[string]struct{}, len(reg.Scopes))
	for _, s := range reg.Scopes {
		declared[s.Scope] = struct{}{}
	}
	// The skills service owns this shared scope. Agents only binds it to the usage route.
	if _, owned := declared["skills:read"]; owned {
		t.Fatal("agents claimed the skills service's scope")
	}
	// The egress gateway owns the two scopes of connections, and publishes them with the per-connection ones.
	shared := map[string]bool{"platform:connections:read": true, "platform:connections:write": true}
	for scope := range shared {
		if _, owned := declared[scope]; owned {
			t.Fatalf("agents claimed the egress gateway's scope %q", scope)
		}
	}
	// All other required scopes must be declared in this vocabulary.
	// Authenticated-only routes carry no scope.
	for _, r := range reg.Routes {
		if r.RequiredScope == "" || shared[r.RequiredScope] || (r.PathPrefix == "/api/v1/runs/skill-usage" && r.RequiredScope == "skills:read") {
			continue
		}
		if _, ok := declared[r.RequiredScope]; !ok {
			t.Errorf("route %s %s requires undeclared scope %q", r.Method, r.PathPrefix, r.RequiredScope)
		}
	}
	for _, want := range []string{"agents:types:triage:read", "agents:runs:triage:read", "agents:runs:triage:write", "agents:usage:triage:read"} {
		if _, ok := declared[want]; !ok {
			t.Errorf("per-agent-type scope %q missing from the registration", want)
		}
	}
	for _, want := range []string{"agents:usage:read", "agents:delegated:read", "agents:runs:delegated:write"} {
		if _, ok := declared[want]; !ok {
			t.Errorf("scope %q missing from the registration", want)
		}
	}
}

// TestAgentRoutesPerAgentReadsAuthenticatedOnly guards F3: a parent scope at the
// route layer would refuse every per-agent holder before the service checks run.
func TestAgentRoutesPerAgentReadsAuthenticatedOnly(t *testing.T) {
	tests := []struct{ method, path string }{
		{"GET", "/api/v1/agent-types"},
		{"GET", "/api/v1/agent-types/abc"},
		{"GET", "/api/v1/agent-types/abc/effective-access"},
		{"GET", "/api/v1/runs"},
		{"GET", "/api/v1/runs/stats"},
		{"GET", "/api/v1/runs/activity"},
		{"GET", "/api/v1/runs/failures"},
		{"GET", "/api/v1/runs/stream"},
		{"GET", "/api/v1/runs/abc"},
		{"GET", "/api/v1/runs/abc/events"},
		{"GET", "/api/v1/run-outcomes"},
		{"GET", "/api/v1/run-stats/coder"},
		{"POST", "/api/v1/runs"},
		{"POST", "/api/v1/runs/abc/messages"},
		{"POST", "/api/v1/runs/abc/interrupt"},
		{"DELETE", "/api/v1/runs/abc"},
	}
	for _, tt := range tests {
		got, ok := mw.ResolveRequiredScope(agentRoutes(), tt.method, tt.path)
		if !ok || got != "" {
			t.Errorf("%s %s: scope %q (matched %v), want authenticated-only", tt.method, tt.path, got, ok)
		}
	}
}

func TestConnectionCatalogRouteNeedsConnectionsRead(t *testing.T) {
	got, ok := mw.ResolveRequiredScope(agentRoutes(), "GET", "/api/v1/connections")
	if !ok || got != "platform:connections:read" {
		t.Errorf("GET /api/v1/connections resolves to %q (matched %v), want platform:connections:read", got, ok)
	}
}

func TestIntegrationRoutesNeedIntegrationsRead(t *testing.T) {
	for _, path := range []string{"/api/v1/integrations", "/api/v1/integrations/github-example-org"} {
		got, ok := mw.ResolveRequiredScope(agentRoutes(), "GET", path)
		if !ok || got != "platform:integrations:read" {
			t.Errorf("GET %s resolves to %q (matched %v), want platform:integrations:read", path, got, ok)
		}
	}
}

// Every write of an integration, and the list of unfinished setups, needs the write scope; the reads need read.
func TestIntegrationWriteRoutesNeedIntegrationsWrite(t *testing.T) {
	for _, tt := range []struct{ method, path string }{
		{"POST", "/api/v1/integrations/github/setups"},
		{"POST", "/api/v1/integrations/slack/setups"},
		{"POST", "/api/v1/integrations/gitlab/setups/0b6c1f0e-0000-0000-0000-000000000000/finish"},
		{"GET", "/api/v1/integrations/setups"},
		{"POST", "/api/v1/integrations/github/setups/exchange"},
		{"POST", "/api/v1/integrations/github/setups/0b6c1f0e-0000-0000-0000-000000000000/finish"},
		{"DELETE", "/api/v1/integrations/setups/0b6c1f0e-0000-0000-0000-000000000000"},
		{"PUT", "/api/v1/integrations/github-example-org"},
		{"PUT", "/api/v1/integrations/github-example-org/credentials"},
		{"DELETE", "/api/v1/integrations/github-example-org"},
	} {
		got, ok := mw.ResolveRequiredScope(agentRoutes(), tt.method, tt.path)
		if !ok || got != "platform:integrations:write" {
			t.Errorf("%s %s resolves to %q (matched %v), want platform:integrations:write", tt.method, tt.path, got, ok)
		}
	}
	// A name that only starts like the setups route is an integration's detail.
	if got, _ := mw.ResolveRequiredScope(agentRoutes(), "GET", "/api/v1/integrations/setups-acme"); got != "platform:integrations:read" {
		t.Errorf("GET of an integration resolves to %q", got)
	}
	if !slices.ContainsFunc(agentScopes(nil, nil), func(d routescopes.ScopeDeclaration) bool { return d.Scope == "platform:integrations:write" }) {
		t.Error("platform:integrations:write is not declared")
	}
}

// The controllers share one mux, which panics on two patterns that conflict.
func TestIntegrationRoutesRegisterTogether(t *testing.T) {
	logger := logging.NewLogger()
	mux := api.NewMux(context.Background(), logger)
	agents.NewIntegrationController(nil, nil, tokentest.Blocklist{}, nil, agentRoutes(), "", logger).
		WithAuthoring(&agents.IntegrationAuthoring{}).Boot(mux)
	agents.NewConsoleResourcesController(nil, nil, logger).Boot(mux)
	agents.NewRuntimeInstancesController(nil, nil, logger).Boot(mux)
	declaredController(nil, logger, nil, nil, nil, nil, nil, nil).Boot(mux)
}

// Each write of a connection, MCP server or OAuth client needs its own write
// scope, and the two new read scopes are published.
func TestConsoleItemRoutesNeedTheirScopes(t *testing.T) {
	for _, kind := range []string{"connections", "mcp-servers", "oauth-clients"} {
		for method, verb := range map[string]string{"GET": "read", "POST": "write", "PATCH": "write", "DELETE": "write"} {
			path := "/api/v1/" + kind
			if method == "PATCH" || method == "DELETE" {
				path += "/x"
			}
			want := "platform:" + kind + ":" + verb
			if got, ok := mw.ResolveRequiredScope(agentRoutes(), method, path); !ok || got != want {
				t.Errorf("%s %s resolves to %q (matched %v), want %s", method, path, got, ok, want)
			}
		}
	}
	// platform:connections:read and :write are published by the egress gateway.
	for _, scope := range []string{"platform:mcp-servers:read", "platform:mcp-servers:write", "platform:oauth-clients:read", "platform:oauth-clients:write"} {
		if !slices.ContainsFunc(agentScopes(nil, nil), func(d routescopes.ScopeDeclaration) bool { return d.Scope == scope }) {
			t.Errorf("%s is not declared", scope)
		}
	}
}

func TestSkillUsageScope(t *testing.T) {
	got, ok := mw.ResolveRequiredScope(agentRoutes(), "GET", "/api/v1/runs/skill-usage")
	if !ok || got != "skills:read" {
		t.Fatalf("skill usage requires skills:read, got %q", got)
	}
}

// runsStub stands for the run list, and notes whether a request reached it.
type runsStub struct{ reached *bool }

func (runsStub) GroupedBy() string                { return "" }
func (runsStub) Middleware() mw.MiddlewareHandler { return mw.MiddlewareChain() }
func (s runsStub) Boot(mux *api.Mux) {
	mux.Handle("GET /api/v1/runs", func(http.ResponseWriter, *http.Request) { *s.reached = true })
}

func TestServer_RefusesURLTextPostgresCannotHold(t *testing.T) {
	ctx, logger := context.Background(), logging.NewLogger()
	for target, want := range map[string]int{
		"/api/v1/runs?q=a%00b":         http.StatusBadRequest,
		"/api/v1/runs?q=%ff":           http.StatusBadRequest,
		"/api/v1/runs?q=%C3%A9t%C3%A9": http.StatusOK,
	} {
		reached := false
		server := api.NewAPI(ctx, logger).Server(ctx, 0, "/", serverMiddleware(logger), runsStub{reached: &reached})
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		if w.Code != want || reached != (want == http.StatusOK) {
			t.Errorf("%s: status %d, run list reached %v, want %d", target, w.Code, reached, want)
		}
	}
}

// Every /api/v1 route the agents package serves is in the route table: a missing one answers 403 "no route match" to
// everybody, and no other test sees it.
func TestAgentRoutesCoverEveryServedRoute(t *testing.T) {
	files, err := filepath.Glob("../../internal/agents/*.go")
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`Handle\("([A-Z]+) (/api/v1/[^"]*)"`)
	param := regexp.MustCompile(`\{[^}]*\}`)
	served := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range pattern.FindAllStringSubmatch(string(src), -1) {
			served++
			if _, ok := mw.ResolveRequiredScope(agentRoutes(), m[1], param.ReplaceAllString(m[2], "x")); !ok {
				t.Errorf("%s %s (%s) is not in agentRoutes", m[1], m[2], filepath.Base(file))
			}
		}
	}
	if served < 50 {
		t.Fatalf("found %d routes, the pattern no longer fits the code", served)
	}
}

// The ingress sends a path to this service only when it is named there, and answers 404 otherwise.
func TestAgentRoutes_AreRoutedAtTheIngress(t *testing.T) {
	raw, err := os.ReadFile("../../../deploy/compose/haproxy/haproxy.cfg")
	if err != nil {
		t.Fatal(err)
	}
	var routed []string
	for line := range strings.Lines(string(raw)) {
		if f := strings.Fields(line); len(f) > 3 && f[0] == "acl" && f[1] == "route_agents" && f[2] == "path_beg" {
			routed = append(routed, f[3:]...)
		}
	}
	for _, r := range agentRoutes() {
		if !slices.ContainsFunc(routed, func(prefix string) bool { return strings.HasPrefix(r.PathPrefix, strings.TrimSuffix(prefix, "/")) }) {
			t.Errorf("%s %s reaches no service from outside: add it to route_agents in haproxy.cfg", r.Method, r.PathPrefix)
		}
	}
}

// The scope of a factory carries what is said of its agents, and the one over all factories what covers them all.
func TestFactoryScopesCarryTheirAgents(t *testing.T) {
	decls := map[string]routescopes.ScopeDeclaration{}
	for _, d := range agentScopes([]string{"helper", "writer", "other"}, []agents.FactoryScope{{ID: "f-1", Slugs: []string{"helper", "just-made", "writer"}}, {ID: "f-2"}}) {
		if _, twice := decls[d.Scope]; twice {
			t.Errorf("%s is declared twice", d.Scope)
		}
		if got := policy.DeriveRequiredScope(d.ResourceType, d.PathSegments, d.Action); got != d.Scope {
			t.Errorf("%s has the path of %s", d.Scope, got)
		}
		decls[d.Scope] = d
	}
	for scope, want := range map[string][]string{
		"factories:f-1:read": {
			"triggers:factories:f-1:read",
			"agents:types:helper:read", "agents:runs:helper:read", "agents:usage:helper:read", "triggers:agents:helper:read",
			"agents:types:writer:read", "agents:runs:writer:read", "agents:usage:writer:read", "triggers:agents:writer:read",
		},
		"factories:f-1:run": {
			"factories:f-1:read", "agents:runs:helper:write", "trigger:agents:helper:fire", "agents:runs:writer:write", "trigger:agents:writer:fire",
		},
		"factories:f-2:read": {"triggers:factories:f-2:read"},
		"factories:f-2:run":  {"factories:f-2:read"},
	} {
		d := decls[scope]
		if !slices.Equal(d.Requires, want) {
			t.Errorf("%s requires %q, want %q", scope, d.Requires, want)
		}
		for _, r := range d.Requires {
			if _, ok := decls[r]; !ok {
				t.Errorf("%s requires %s, which is not declared", scope, r)
			}
			// What the scope over all factories carries must cover it.
			all := decls["factories:"+d.Action]
			if len(policy.Uncovered(append([]string{all.Scope, "factories:read", "agents:types:read", "agents:runs:read", "agents:usage:read", "triggers:read"}, all.Requires...), []string{r})) > 0 {
				t.Errorf("%s does not cover %s of %s", all.Scope, r, scope)
			}
		}
	}
}
