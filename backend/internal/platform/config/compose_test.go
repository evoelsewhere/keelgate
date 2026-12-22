package config_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	egressConfig "github.com/evoelsewhere/keelgate/backend/cmd/egress-gateway/config"
	identityConfig "github.com/evoelsewhere/keelgate/backend/cmd/identity/config"
	inferenceConfig "github.com/evoelsewhere/keelgate/backend/cmd/inference-gateway/config"
	agentsConfig "github.com/evoelsewhere/keelgate/backend/cmd/keelgate-agents/config"
	eventsConfig "github.com/evoelsewhere/keelgate/backend/cmd/keelgate-events/config"
	mcpConfig "github.com/evoelsewhere/keelgate/backend/cmd/keelgate-mcp/config"
	slackMCPConfig "github.com/evoelsewhere/keelgate/backend/cmd/keelgate-slack-mcp/config"
	triggersConfig "github.com/evoelsewhere/keelgate/backend/cmd/keelgate-triggers/config"
	policyServiceConfig "github.com/evoelsewhere/keelgate/backend/cmd/policy-service/config"
	skillsServiceConfig "github.com/evoelsewhere/keelgate/backend/cmd/skills-service/config"
	toolGatewayConfig "github.com/evoelsewhere/keelgate/backend/cmd/tool-gateway/config"
	"github.com/evoelsewhere/keelgate/backend/internal/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// moduleLoaders loads each config module the Compose bundle renders, the way its binary does.
var moduleLoaders = map[string]func() error{
	"cmd/egress-gateway":     loadService[egressConfig.Config]("cmd/egress-gateway"),
	"cmd/identity":           loadService[identityConfig.Config]("cmd/identity"),
	"cmd/inference-gateway":  loadService[inferenceConfig.Config]("cmd/inference-gateway"),
	"cmd/keelgate-agents":    loadService[agentsConfig.Config]("cmd/keelgate-agents"),
	"cmd/keelgate-events":    loadService[eventsConfig.Config]("cmd/keelgate-events"),
	"cmd/keelgate-mcp":       loadService[mcpConfig.Config]("cmd/keelgate-mcp"),
	"cmd/keelgate-slack-mcp": loadService[slackMCPConfig.Config]("cmd/keelgate-slack-mcp"),
	"cmd/keelgate-triggers":  loadService[triggersConfig.Config]("cmd/keelgate-triggers"),
	"cmd/policy-service":     loadService[policyServiceConfig.Config]("cmd/policy-service"),
	"cmd/skills-service":     loadService[skillsServiceConfig.Config]("cmd/skills-service"),
	"cmd/tool-gateway":       loadService[toolGatewayConfig.Config]("cmd/tool-gateway"),

	"internal/identity": func() error {
		_, err := identity.LoadConfig()
		return err
	},
	"internal/platform/token": loadService[token.Config]("internal/platform/token"),
	"internal/platform/brand": loadService[brand.Config]("internal/platform/brand"),

	"internal/platform/observability": loadService[observability.ObservabilityConfig]("internal/platform/observability"),
	"internal/platform/storage": func() error {
		_, err := config.Load[storage.StorageConfig]("internal/platform/storage", "production")
		return err
	},
}

func loadService[T any](module string) func() error {
	return func() error {
		_, err := config.LoadService[T](module, "production")
		return err
	}
}

// The tool-gateway trusts a platform MCP server by its exact address, and `keelgate apply` registers it by the
// address compose.yaml gives the config service. A difference turns the server's token checks off silently.
func TestComposePlatformMCPAddressesAgree(t *testing.T) {
	read := func(parts ...string) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(append([]string{"..", "..", "..", "..", "deploy", "compose"}, parts...)...))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	match := regexp.MustCompile(`KEELGATE_CONFIG_PLATFORM_MCP: (\S+)`).FindStringSubmatch(read("compose.yaml"))
	if match == nil {
		t.Fatal("compose.yaml gives the config service no KEELGATE_CONFIG_PLATFORM_MCP")
	}
	gateway := read("config", "cmd.tool-gateway.yaml")
	for entry := range strings.SplitSeq(match[1], ",") {
		_, endpoint, _ := strings.Cut(entry, "=")
		if !strings.Contains(gateway, strconv.Quote(endpoint)) {
			t.Errorf("platformEndpoints of cmd.tool-gateway.yaml does not list %q", endpoint)
		}
	}
}

// The ingress routes the policy API path by path. The bundles hold every grant of a tenant and the route registry decides
// which scope a path needs, so neither may become reachable from outside.
func TestIngressKeepsInternalPolicyPathsPrivate(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "compose", "haproxy", "haproxy.cfg"))
	if err != nil {
		t.Fatal(err)
	}
	public := func(path string) bool {
		for line := range strings.Lines(string(raw)) {
			f := strings.Fields(line)
			if len(f) < 4 || f[0] != "acl" || f[1] != "route_policy" {
				continue
			}
			for _, p := range f[3:] {
				if path == p || f[2] == "path_beg" && strings.HasPrefix(path, p) {
					return true
				}
			}
		}
		return false
	}
	for path, want := range map[string]bool{
		"/api/v1/policy/grants":          true,
		"/api/v1/policy/grants/g1":       true,
		"/api/v1/policy/roles/r/budget":  true,
		"/api/v1/policy/routes":          false,
		"/api/v1/policy/routes/register": false,
		"/api/v1/policy/bundles/acme":    false,
		"/api/v1/policy/bundles/gateway": false,
	} {
		if got := public(path); got != want {
			t.Errorf("%s public = %v, want %v", path, got, want)
		}
	}
}

// TestComposeConfigDecodes renders the config templates of deploy/compose the way its
// render-config service does and loads each module through its own loader, so a key the Go
// config does not declare fails here rather than when the service starts.
func TestComposeConfigDecodes(t *testing.T) {
	src := filepath.Join("..", "..", "..", "..", "deploy", "compose", "config")
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	replacer := strings.NewReplacer(
		"${KEELGATE_HOST}", "keelgate.example.com",
		"${KEELGATE_IMAGE_PREFIX}", "ghcr.io/evoelsewhere/keelgate-",
		"${KEELGATE_TAG}", "latest",
		"${KEELGATE_HOST_MEMORY_BUDGET}", "6Gi",
	)
	var modules []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		module := strings.ReplaceAll(strings.TrimSuffix(e.Name(), ".yaml"), ".", "/")
		dst := filepath.Join(root, filepath.FromSlash(module)+".yaml")
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte(replacer.Replace(string(raw))), 0o644); err != nil {
			t.Fatal(err)
		}
		modules = append(modules, module)
	}
	config.SetOverlayRoot(root)
	t.Cleanup(func() { config.SetOverlayRoot("/etc/keelgate/config") })
	for _, module := range modules {
		load, ok := moduleLoaders[module]
		if !ok {
			t.Errorf("no loader for rendered module %q", module)
			continue
		}
		t.Run(module, func(t *testing.T) {
			if err := load(); err != nil {
				t.Errorf("load: %v", err)
			}
		})
	}
}
