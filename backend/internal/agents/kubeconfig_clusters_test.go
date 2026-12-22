package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/kubeconfig"
	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// stubConns is a connectionResolver whose registry can be empty (nothing
// resolves) to model the window before connections.json is mounted.
type stubConns struct {
	entries map[string]struct{ adapter, baseHost string }
}

func (s stubConns) ResolveConnection(_ context.Context, _, name string) (string, string, bool, error) {
	e, ok := s.entries[name]
	if !ok {
		return "", "", false, nil
	}
	return e.adapter, e.baseHost, true, nil
}

func kubeConnector(name string) Connector {
	return Connector{Connection: name, Actions: []string{"cluster:read"}}
}

// TestKubeClusters_OnlyKubernetesAdapters locks that the adapter check is an
// explicit allowlist: a github_app connector contributes no kubeconfig entry,
// and doing so is not "unresolved".
func TestKubeClusters_OnlyKubernetesAdapters(t *testing.T) {
	r := NewScopeResolver(nil, stubConns{entries: map[string]struct{ adapter, baseHost string }{
		"prod-cluster": {platformconns.AdapterKubernetesBearer, "k8s.example.com:443"},
		"github":       {platformconns.AdapterGitHubApp, "github.com"},
	}})

	at := AgentType{TenantID: "t1", Connectors: []Connector{kubeConnector("prod-cluster"), kubeConnector("github")}}
	clusters, unresolved, err := r.KubeClusters(context.Background(), at.TenantID, at.Connectors)
	if err != nil {
		t.Fatalf("KubeClusters: %v", err)
	}
	if unresolved != 0 {
		t.Errorf("unresolved = %d, want 0 — both connections resolve", unresolved)
	}
	if len(clusters) != 1 || clusters[0].Name != "prod-cluster" {
		t.Fatalf("clusters = %+v, want only the kubernetes connection", clusters)
	}
	if clusters[0].Server != "https://k8s.example.com:443" {
		t.Errorf("server = %q, want the https URL", clusters[0].Server)
	}
}

// TestKubeClusters_UnresolvedIsNotTheSameAsNone is the distinction the warm-up
// path depends on. A registry that has not loaded resolves nothing, which must
// NOT be mistaken for "this agent has no Kubernetes connection" — otherwise a
// sandbox is warmed with no kubeconfig and then reused for the whole run.
func TestKubeClusters_UnresolvedIsNotTheSameAsNone(t *testing.T) {
	cold := NewScopeResolver(nil, stubConns{}) // registry not mounted yet
	clusters, unresolved, err := cold.KubeClusters(context.Background(), "t1", []Connector{kubeConnector("prod-cluster")})
	if err != nil {
		t.Fatalf("KubeClusters: %v", err)
	}
	if len(clusters) != 0 {
		t.Errorf("clusters = %+v, want none from a cold registry", clusters)
	}
	if unresolved != 1 {
		t.Errorf("unresolved = %d, want 1 — the caller must be able to tell this apart from an agent with no k8s connector", unresolved)
	}

	// Contrast: a loaded registry, agent holds only a github connector. Nothing
	// to render, but nothing unresolved either — warm-up must proceed.
	warm := NewScopeResolver(nil, stubConns{entries: map[string]struct{ adapter, baseHost string }{
		"github": {platformconns.AdapterGitHubApp, "github.com"},
	}})
	clusters, unresolved, err = warm.KubeClusters(context.Background(), "t1", []Connector{kubeConnector("github")})
	if err != nil {
		t.Fatalf("KubeClusters: %v", err)
	}
	if len(clusters) != 0 || unresolved != 0 {
		t.Errorf("clusters=%+v unresolved=%d, want none/0", clusters, unresolved)
	}
}

func TestKubeClusters_NoResolverWired(t *testing.T) {
	r := NewScopeResolver(nil, nil)
	clusters, unresolved, err := r.KubeClusters(context.Background(), "t1", []Connector{kubeConnector("c")})
	if err != nil || clusters != nil || unresolved != 0 {
		t.Errorf("KubeClusters with no resolver = (%v, %d, %v), want (nil, 0, nil)", clusters, unresolved, err)
	}
}

// testRuntimeConfig is the provisioner configuration the sandbox environment tests use.
func testRuntimeConfig() RuntimeConfig {
	return RuntimeConfig{SandboxGRPCPort: 50051, EgressProxyURL: "http://egress-gateway:8085"}
}

// envValue returns the value of name in a KEY=value list.
func envValue(env []string, name string) (string, bool) {
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, name+"="); ok {
			return v, true
		}
	}
	return "", false
}

// TestSandboxEnv_KubeClusters locks that the resolved clusters actually reach the sandbox as
// KEELGATE_KUBE_CLUSTERS, and that an agent with none gets no env var at all rather than an empty/"null" one.
func TestSandboxEnv_KubeClusters(t *testing.T) {
	cfg := testRuntimeConfig()

	env := sandboxEnv(cfg, SandboxSpec{KubeClusters: []kubeconfig.Cluster{{Name: "c", Server: "https://x:443"}}}, "/workspaces/run-1", "test-exec-token")
	got, _ := envValue(env, kubeconfig.ClustersEnvVar)
	if got == "" {
		t.Fatalf("%s not set on the sandbox container", kubeconfig.ClustersEnvVar)
	}
	clusters, err := kubeconfig.Decode(got)
	if err != nil || len(clusters) != 1 || clusters[0].Name != "c" {
		t.Errorf("decoded %+v (err %v), want the one cluster", clusters, err)
	}
	if v, ok := envValue(sandboxEnv(cfg, SandboxSpec{}, "/workspaces/run-1", "test-exec-token"), kubeconfig.ClustersEnvVar); ok {
		t.Errorf("%s must be omitted when the agent has no kubernetes connection, got %q", kubeconfig.ClustersEnvVar, v)
	}
}

// The sandbox reaches the outside only through the enforcement proxy, and trusts the tenant CA the proxy signs with.
func TestSandboxEnv_ProxyAndTenantCA(t *testing.T) {
	env := sandboxEnv(testRuntimeConfig(), SandboxSpec{}, "/workspaces/run-1", "tok")
	for name, want := range map[string]string{
		"HTTPS_PROXY":         "http://egress-gateway:8085",
		"SSL_CERT_FILE":       "/var/run/keelgate/tenant-ca/ca.crt",
		"GIT_SSL_CAINFO":      "/var/run/keelgate/tenant-ca/ca.crt",
		"WORKSPACE":           "/workspaces/run-1",
		"SANDBOX_EXEC_PORT":   "50051",
		sandboxExecTokenEnv:   "tok",
		"GH_TOKEN":            kubeconfig.PlaceholderToken,
		"NODE_EXTRA_CA_CERTS": "/var/run/keelgate/tenant-ca/ca.crt",
	} {
		if got, ok := envValue(env, name); !ok || got != want {
			t.Errorf("%s = %q (set %v), want %q", name, got, ok, want)
		}
	}
	// With no proxy configured the sandbox has no external egress setup at all.
	bare := sandboxEnv(RuntimeConfig{SandboxGRPCPort: 50051}, SandboxSpec{}, "/workspaces/run-1", "tok")
	for _, name := range []string{"HTTPS_PROXY", "SSL_CERT_FILE", "GH_TOKEN"} {
		if _, ok := envValue(bare, name); ok {
			t.Errorf("%s set with no proxy configured", name)
		}
	}
}

// The git identity is set only when both halves are configured.
func TestSandboxEnv_GitIdentity(t *testing.T) {
	cfg := testRuntimeConfig()
	cfg.GitAuthorName = "Bot"
	if _, ok := envValue(sandboxEnv(cfg, SandboxSpec{}, "/w", "t"), "GIT_AUTHOR_NAME"); ok {
		t.Error("GIT_AUTHOR_NAME set without an email")
	}
	cfg.GitAuthorEmail = "bot@example.com"
	if v, _ := envValue(sandboxEnv(cfg, SandboxSpec{}, "/w", "t"), "GIT_COMMITTER_EMAIL"); v != "bot@example.com" {
		t.Errorf("GIT_COMMITTER_EMAIL = %q", v)
	}
}

// placeholderConns is a connectionResolver that also serves placeholderEnv.
type placeholderConns struct {
	stubConns
	envs map[string]string
}

func (p placeholderConns) PlaceholderEnv(_ context.Context, _, name string) (string, bool, error) {
	env, ok := p.envs[name]
	return env, ok, nil
}

func TestPlaceholderEnvs_OnlyGrantedConnections(t *testing.T) {
	r := NewScopeResolver(nil, placeholderConns{envs: map[string]string{"npm": "NPM_TOKEN", "other": "OTHER_TOKEN"}})
	conn := func(n string) Connector { return Connector{Connection: n, Actions: []string{"read"}} }

	got, err := r.PlaceholderEnvs(context.Background(), "t1", []Connector{conn("npm"), conn("npm"), conn("missing")})
	if err != nil {
		t.Fatalf("PlaceholderEnvs: %v", err)
	}
	if len(got) != 1 || got[0] != "NPM_TOKEN" {
		t.Errorf("granted = %v, want only NPM_TOKEN (OTHER_TOKEN is not granted)", got)
	}

	none, err := r.PlaceholderEnvs(context.Background(), "t1", nil)
	if err != nil || len(none) != 0 {
		t.Errorf("no grant = (%v, %v), want none", none, err)
	}
	if got, _ := NewScopeResolver(nil, stubConns{}).PlaceholderEnvs(context.Background(), "t1", []Connector{conn("npm")}); got != nil {
		t.Errorf("resolver without placeholder support = %v, want nil", got)
	}
}

func TestSandboxEnv_PlaceholderEnvs(t *testing.T) {
	cfg := testRuntimeConfig()
	env := sandboxEnv(cfg, SandboxSpec{PlaceholderEnvs: []string{"NPM_TOKEN", "GH_TOKEN"}}, "/workspaces/run-1", "exec")
	if v, ok := envValue(env, "NPM_TOKEN"); !ok || v != kubeconfig.PlaceholderToken {
		t.Errorf("NPM_TOKEN = %q (set %v), want the placeholder", v, ok)
	}
	n := 0
	for _, e := range env {
		if strings.HasPrefix(e, "GH_TOKEN=") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("GH_TOKEN set %d times, want once", n)
	}
	if _, ok := envValue(sandboxEnv(cfg, SandboxSpec{}, "/workspaces/run-1", "exec"), "NPM_TOKEN"); ok {
		t.Error("NPM_TOKEN set without the grant")
	}
}

// TestCatalogPlaceholderEnv_NoRealToken locks that the catalog reads the
// variable name only: a registry entry carrying a secret-looking value never
// reaches the sandbox env.
func TestCatalogPlaceholderEnv_NoRealToken(t *testing.T) {
	const real = "real-token-must-not-leak"
	path := filepath.Join(t.TempDir(), "connections.json")
	registry := `[
	 {"tenant_id":"t1","name":"npm","adapter":"apikey","base_host":"registry.npmjs.org","secret_ref":"` + real + `","config":{"placeholderEnv":"NPM_TOKEN"}},
	 {"tenant_id":"t1","name":"plain","adapter":"apikey","base_host":"a.example.com","config":{}},
	 {"tenant_id":"t1","name":"gh","adapter":"github_app","base_host":"github.com","config":{"placeholderEnv":"GHX"}},
	 {"tenant_id":"t2","name":"npm2","adapter":"apikey","base_host":"b.example.com","config":{"placeholderEnv":"T2_TOKEN"}}]`
	if err := os.WriteFile(path, []byte(registry), 0o600); err != nil {
		t.Fatal(err)
	}
	cat := NewConnectionCatalog(path, logging.NewLogger())
	r := NewScopeResolver(nil, cat)

	cs := []Connector{{Connection: "npm"}, {Connection: "plain"}, {Connection: "gh"}, {Connection: "npm2"}}
	envs, err := r.PlaceholderEnvs(context.Background(), "t1", cs)
	if err != nil {
		t.Fatal(err)
	}
	if len(envs) != 1 || envs[0] != "NPM_TOKEN" {
		t.Fatalf("envs = %v, want only NPM_TOKEN (not unset, non-apikey or other-tenant)", envs)
	}
	for _, e := range sandboxEnv(testRuntimeConfig(), SandboxSpec{PlaceholderEnvs: envs}, "/workspaces/run-1", "exec") {
		if strings.Contains(e, real) {
			t.Errorf("real token reached sandbox env %s", e)
		}
	}
}

func TestSandboxEnv_SkipsInvalidPlaceholderEnvs(t *testing.T) {
	for _, e := range sandboxEnv(testRuntimeConfig(), SandboxSpec{PlaceholderEnvs: []string{"LD_PRELOAD", "A=B"}}, "/workspaces/r", "exec") {
		if strings.HasPrefix(e, "LD_PRELOAD=") || strings.HasPrefix(e, "A=B") {
			t.Errorf("invalid name set: %q", e)
		}
	}
}

// TestCatalogPlaceholderEnv_BadConnectionSkipped locks that one connection with
// an invalid placeholderEnv or malformed config is skipped and does not remove
// the placeholders of the other granted connections.
func TestCatalogPlaceholderEnv_BadConnectionSkipped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "connections.json")
	registry := `[
	 {"tenant_id":"t1","name":"good1","adapter":"apikey","base_host":"a.example.com","config":{"placeholderEnv":"NPM_TOKEN"}},
	 {"tenant_id":"t1","name":"reserved","adapter":"apikey","base_host":"b.example.com","config":{"placeholderEnv":"LD_PRELOAD"}},
	 {"tenant_id":"t1","name":"toolong","adapter":"apikey","base_host":"c.example.com","config":{"placeholderEnv":"` + strings.Repeat("A", 129) + `"}},
	 {"tenant_id":"t1","name":"badjson","adapter":"apikey","base_host":"d.example.com","config":"not-an-object"},
	 {"tenant_id":"t1","name":"good2","adapter":"apikey","base_host":"e.example.com","config":{"placeholderEnv":"PYPI_TOKEN"}}]`
	if err := os.WriteFile(path, []byte(registry), 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewScopeResolver(nil, NewConnectionCatalog(path, logging.NewLogger()))

	cs := []Connector{{Connection: "good1"}, {Connection: "reserved"}, {Connection: "toolong"}, {Connection: "badjson"}, {Connection: "good2"}}
	envs, err := r.PlaceholderEnvs(context.Background(), "t1", cs)
	if err != nil {
		t.Fatalf("PlaceholderEnvs: %v", err)
	}
	if len(envs) != 2 || envs[0] != "NPM_TOKEN" || envs[1] != "PYPI_TOKEN" {
		t.Fatalf("envs = %v, want [NPM_TOKEN PYPI_TOKEN] with the bad connections skipped", envs)
	}
}

// TestProvisionSandbox_SetsPlaceholderEnvs fails if ProvisionSandbox stops
// copying the granted apikey connections' placeholderEnv names into the spec.
func TestProvisionSandbox_SetsPlaceholderEnvs(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	svc.run.SetScopeResolver(NewScopeResolver(nil, placeholderConns{envs: map[string]string{"npm": "NPM_TOKEN", "other": "OTHER_TOKEN"}}))
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot",
		Connectors: []Connector{{Connection: "npm", Actions: []string{"read"}}}})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})

	if _, err := svc.run.ProvisionSandbox(context.Background(), "run-1", "", false); err != nil {
		t.Fatal(err)
	}
	if got := rt.provisionSpec.PlaceholderEnvs; len(got) != 1 || got[0] != "NPM_TOKEN" {
		t.Errorf("PlaceholderEnvs = %v, want [NPM_TOKEN]", got)
	}
}
