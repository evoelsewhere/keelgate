package config_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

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

// composeService is the part of a service of compose.yaml the bundle tests read.
type composeService struct {
	Image    string   `json:"image"`
	User     string   `json:"user"`
	Restart  string   `json:"restart"`
	ReadOnly bool     `json:"read_only"`
	Command  []string `json:"command"`
	Networks any      `json:"networks"`
	Profiles []string `json:"profiles"`
	// NetworkMode is "none" for a service without a network.
	NetworkMode string   `json:"network_mode"`
	Ports       []string `json:"ports"`
	Volumes     []string `json:"volumes"`
	// StopGracePeriod is how long Docker waits for the container before it kills it.
	StopGracePeriod string            `json:"stop_grace_period"`
	Environment     map[string]string `json:"-"`
	RawEnv          map[string]any    `json:"environment"`
}

func composeServices(t *testing.T) map[string]composeService {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "compose", "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Services map[string]composeService `json:"services"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	for name, s := range file.Services {
		s.Environment = map[string]string{}
		for k, v := range s.RawEnv {
			if text, ok := v.(string); ok {
				s.Environment[k] = text
			}
		}
		file.Services[name] = s
	}
	return file.Services
}

// config-sync writes the registry and holds the secrets key, so it gets no route out and nothing more than that needs.
func TestComposeConfigSync(t *testing.T) {
	services := composeServices(t)
	sync, config := services["config-sync"], services["config"]

	if sync.Image != config.Image || !slices.Equal(sync.Command, []string{"sync-console"}) {
		t.Errorf("image %q command %q, want the config image running sync-console", sync.Image, sync.Command)
	}
	if networks, ok := sync.Networks.([]any); !ok || len(networks) != 1 || networks[0] != "keelgate-control" {
		t.Errorf("networks = %v, want keelgate-control only", sync.Networks)
	}
	if !sync.ReadOnly || len(sync.Ports) != 0 || sync.User != "65532:65532" || sync.Restart != "unless-stopped" {
		t.Errorf("config-sync = %+v", sync)
	}
	if !slices.Equal(sync.Volumes, []string{"registry:/var/lib/keelgate/registry", "platform-settings:/var/lib/keelgate/platform"}) {
		t.Errorf("volumes = %q, want the registry and the platform settings, writable", sync.Volumes)
	}
	// Both writers register the same platform MCP servers, into the same directory, as the same principal.
	for _, name := range []string{"KEELGATE_CONFIG_OUT", "KEELGATE_CONFIG_PLATFORM_MCP", "KEELGATE_COMPONENT_NAME"} {
		if sync.Environment[name] == "" || sync.Environment[name] != config.Environment[name] {
			t.Errorf("%s = %q, config has %q", name, sync.Environment[name], config.Environment[name])
		}
	}
}

// The backup command holds both keys of the install and reads every secret of the registry, so it gets no network.
func TestComposeBackup(t *testing.T) {
	services := composeServices(t)
	backup, migrate := services["backup"], services["migrate"]
	if backup.Image != migrate.Image || !slices.Equal(backup.Profiles, []string{"tools"}) {
		t.Errorf("image %q profiles %q, want the migrate image, started by hand only", backup.Image, backup.Profiles)
	}
	if backup.NetworkMode != "none" || backup.Networks != nil || !backup.ReadOnly || backup.User != "65532:65532" {
		t.Errorf("backup = %+v", backup)
	}
	if !slices.Equal(backup.Volumes, []string{"registry:/data/registry", "tenant-ca:/data/tenant-ca"}) {
		t.Errorf("volumes = %q, want the two a backup holds", backup.Volumes)
	}
}

// The services that seal or open a stored credential hold the key of the install, and so does the backup, which notes in
// its file which key it was. No other does.
func TestComposeSecretsKeyHolders(t *testing.T) {
	var holders []string
	for name, s := range composeServices(t) {
		if _, ok := s.Environment["KEELGATE_SECRETS_ENCRYPTION_KEY"]; ok {
			holders = append(holders, name)
		}
	}
	slices.Sort(holders)
	want := []string{"agents", "backup", "config-sync", "egress-gateway", "identity", "inference-gateway", "skills-service", "tool-gateway", "tool-gateway-publisher"}
	if !slices.Equal(holders, want) {
		t.Errorf("services with the secrets key = %v, want %v", holders, want)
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
		"${KEELGATE_API_HOST}", "api.keelgate.example.com",
		"${KEELGATE_API_HOSTNAME}", "api.keelgate.example.com",
		"${KEELGATE_IMAGE_PREFIX}", "ghcr.io/evoelsewhere/keelgate-",
		"${KEELGATE_TAG}", "latest",
		"${KEELGATE_HOST_MEMORY_BUDGET}", "auto",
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

// keelgate-mcp answers agents, so it reads the platform settings from a volume of its own and never the registry, which
// holds secrets. render-config gives that volume to the user config-sync writes it as.
func TestComposeMCPReadsNoRegistry(t *testing.T) {
	services := composeServices(t)
	mcp, sync, render := services["mcp"], services["config-sync"], services["render-config"]

	for _, v := range mcp.Volumes {
		if strings.HasPrefix(v, "registry:") {
			t.Errorf("mcp mounts %q", v)
		}
	}
	if !slices.Contains(mcp.Volumes, "platform-settings:/etc/keelgate/registry:ro") {
		t.Errorf("mcp volumes = %v, want the platform settings where the file is read", mcp.Volumes)
	}
	out := sync.Environment["KEELGATE_CONFIG_PLATFORM_OUT"]
	if out == "" || !slices.Contains(sync.Volumes, "platform-settings:"+out) {
		t.Errorf("config-sync writes %q and mounts %v", out, sync.Volumes)
	}
	if !slices.Contains(render.Volumes, "platform-settings:/platform") || !strings.Contains(strings.Join(render.Command, "\n"), "chown 65532:65532 /platform") {
		t.Errorf("render-config does not give the volume to the writer: %v", render.Volumes)
	}
}
