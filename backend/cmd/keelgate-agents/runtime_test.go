package main

import (
	"bytes"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	egressConfig "github.com/evoelsewhere/keelgate/backend/cmd/egress-gateway/config"
	agentsConfig "github.com/evoelsewhere/keelgate/backend/cmd/keelgate-agents/config"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

func loadTestConfig(t *testing.T) *agentsConfig.Config {
	t.Helper()
	cfg, err := config.LoadService[agentsConfig.Config]("cmd/keelgate-agents", "production")
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	return cfg
}

func TestRuntimeConfigsFromTheBaseConfig(t *testing.T) {
	cfg := loadTestConfig(t)
	cfg.Agents.Scheduling.HostMemoryBudget = agentsConfig.MemoryBudget{Bytes: 6 << 30}
	b, err := brand.Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	driver, provisioner, err := runtimeConfigs(cfg, b)
	if err != nil {
		t.Fatal(err)
	}
	if err = driver.Validate(); err != nil {
		t.Fatalf("the base config does not give the driver a valid configuration: %v", err)
	}
	if driver.HostMemoryBudget != 6<<30 || driver.PoolSize != 2 {
		t.Errorf("budget %d pool %d, want the configured host memory budget and pool size", driver.HostMemoryBudget, driver.PoolSize)
	}
	// The two control containers every tenant network attaches, at fixed addresses, with the proxy answering the aliases.
	if len(driver.Control) != 2 || driver.Control[0].Container != "keelgate-agent-control" || driver.Control[1].Container != "keelgate-proxy" {
		t.Fatalf("control = %+v", driver.Control)
	}
	if !slices.Contains(driver.Control[1].Aliases, "identity") || !slices.Contains(driver.Control[1].Aliases, "inference-gateway") {
		t.Errorf("proxy aliases = %v, want the platform service names agents call", driver.Control[1].Aliases)
	}
	if driver.SessionManager.Memory != 1<<30 || driver.SessionManager.NanoCPUs != 1_000_000_000 || driver.SessionManager.User != "100:100" {
		t.Errorf("session-manager = %+v", driver.SessionManager)
	}
	if got := driver.SessionManager.LaunchEnv(); !slices.Equal(got, []string{brand.EnvProductName + "=" + b.ProductName()}) {
		t.Errorf("launch env = %v, want the product name", got)
	}
	if driver.DrainGrace != time.Hour {
		t.Errorf("drain grace = %v, want the configured hour", driver.DrainGrace)
	}
	if driver.SandboxReadyWait <= 0 {
		t.Errorf("sandbox ready wait = %v, want the guardrails' longest wait", driver.SandboxReadyWait)
	}
	if driver.Preflight.RequiredLandlockABI != 2 {
		t.Errorf("required Landlock ABI = %d, want v2 for enforce", driver.Preflight.RequiredLandlockABI)
	}
	if driver.NetworkPrefix != "keelgate-t-" || provisioner.EgressProxyURL == "" {
		t.Errorf("network prefix %q, provisioner = %+v", driver.NetworkPrefix, provisioner)
	}
}

func TestSessionManagerEnvHoldsNoSecret(t *testing.T) {
	cfg := loadTestConfig(t)
	env := sessionManagerEnv(cfg)
	have := map[string]string{}
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		have[k] = v
	}
	for name, want := range map[string]string{
		"ANTHROPIC_BASE_URL":                     "http://inference-gateway:8081",
		"KEELGATE_TOOL_GATEWAY_URL":              "http://tool-gateway:8096",
		"KEELGATE_LANDLOCK":                      "enforce",
		"KEELGATE_PRESSURE_LIMIT":                "0.9",
		"KEELGATE_TERMINATION_GRACE_PERIOD_SECS": "3600",
	} {
		if have[name] != want {
			t.Errorf("%s = %q, want %q", name, have[name], want)
		}
	}
	for name := range have {
		if strings.Contains(name, "PASSWORD") || strings.Contains(name, "DATABASE") || strings.Contains(name, "DSN") || strings.Contains(name, "SECRET") {
			t.Errorf("the session-manager environment carries %s", name)
		}
	}
	// The API key is the fixed placeholder, not a credential.
	if have["ANTHROPIC_API_KEY"] != "keelgate-managed" {
		t.Errorf("ANTHROPIC_API_KEY = %q, want the placeholder", have["ANTHROPIC_API_KEY"])
	}
}

func TestLandlockProbeReportsTheKernelABI(t *testing.T) {
	var out bytes.Buffer
	code := landlockProbe(&out)
	if !strings.Contains(out.String(), "landlock ABI") {
		t.Errorf("output = %q", out.String())
	}
	// Linux CI hosts with Landlock exit zero, Windows and old kernels do not. Either way the code and the text agree.
	if (code == 0) != !strings.Contains(out.String(), "below") {
		t.Errorf("exit code %d and output %q disagree", code, out.String())
	}
}

func TestTenantNetworksPathReachesTheDriver(t *testing.T) {
	cfg := loadTestConfig(t)
	b, err := brand.Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	driver, _, err := runtimeConfigs(cfg, b)
	if err != nil {
		t.Fatal(err)
	}
	if driver.TenantNetworksPath != "/var/run/keelgate/tenant-networks/tenant-networks.json" {
		t.Errorf("TenantNetworksPath = %q, want the table path the proxy reads", driver.TenantNetworksPath)
	}
}

// With a collector configured, a session-manager exports to the proxy, which answers the collector's alias.
func TestRuntimeConfigsWithACollector(t *testing.T) {
	saved := *observability.DefaultConfig
	t.Cleanup(func() { *observability.DefaultConfig = saved })
	b, err := brand.Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		collector, wantEnv string
		wantAlias          bool
	}{
		{"", "OTEL_EXPORTER_OTLP_ENDPOINT=", false},
		{"http://lgtm:4317", "OTEL_EXPORTER_OTLP_ENDPOINT=http://telemetry:4317", true},
	} {
		observability.DefaultConfig.TenantOTLPEndpoint = tc.collector
		cfg := loadTestConfig(t)
		cfg.Agents.Scheduling.HostMemoryBudget = agentsConfig.MemoryBudget{Bytes: 6 << 30}
		driver, _, err := runtimeConfigs(cfg, b)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(driver.SessionManager.Env, tc.wantEnv) {
			t.Errorf("collector %q: env = %v, want %s", tc.collector, driver.SessionManager.Env, tc.wantEnv)
		}
		if got := slices.Contains(driver.Control[1].Aliases, observability.CollectorAlias); got != tc.wantAlias {
			t.Errorf("collector %q: aliases = %v", tc.collector, driver.Control[1].Aliases)
		}
	}
}

// An instance reaches a platform service only through the proxy, which listens on one port per route. A URL without a
// route would answer 404 or 403 at run time, after every other check has passed.
func TestInstancePlatformURLsAreProxyRoutes(t *testing.T) {
	rt := loadTestConfig(t).Runtime
	proxy, err := config.LoadService[egressConfig.Config]("cmd/egress-gateway", "production")
	if err != nil {
		t.Fatalf("load the proxy's config: %v", err)
	}
	routes := map[string]bool{}
	for _, r := range proxy.Host.Routes {
		routes[net.JoinHostPort(r.Alias, strconv.Itoa(r.Port))] = true
		if !slices.Contains(rt.ProxyAliases, r.Alias) {
			t.Errorf("proxy route %q is not among the aliases the proxy gets on a tenant network", r.Alias)
		}
	}
	for name, raw := range map[string]string{
		"inferenceGatewayURL": rt.InferenceGatewayURL, "toolGatewayURL": rt.ToolGatewayURL,
		"skillsServiceURL": rt.SkillsServiceURL, "agentsURL": rt.AgentsURL,
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !routes[u.Host] {
			t.Errorf("%s calls %s, which is no platform route of the proxy", name, u.Host)
		}
	}
}
