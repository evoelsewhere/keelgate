package config_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	identityConfig "github.com/evoelsewhere/keelgate/backend/cmd/identity/config"
	agentsConfig "github.com/evoelsewhere/keelgate/backend/cmd/keelgate-agents/config"
	eventsConfig "github.com/evoelsewhere/keelgate/backend/cmd/keelgate-events/config"
	toolGatewayConfig "github.com/evoelsewhere/keelgate/backend/cmd/tool-gateway/config"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
)

// renderConfig runs the part of the render-config service that checks the settings and writes the
// config files, with its own shell script, so the defaults and refusals tested are the shipped ones.
func renderConfig(t *testing.T, host, apiHost string) (string, string, error) {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on this machine")
	}
	command := composeServices(t)["render-config"].Command
	if len(command) != 3 {
		t.Fatalf("render-config command = %q, want sh -c <script>", command)
	}
	script, _, found := strings.Cut(command[2], "# A placeholder left")
	if !found {
		t.Fatal("render-config script lost the comment that ends its rendering part")
	}
	src, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "deploy", "compose", "config"))
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	// `$$` is how a compose file writes `$`.
	script = strings.NewReplacer(
		"$$", "$",
		"/in/", filepath.ToSlash(src)+"/",
		"/out/", filepath.ToSlash(out)+"/",
	).Replace(script)
	cmd := exec.CommandContext(t.Context(), sh, "-c", script)
	cmd.Env = append(os.Environ(),
		"KEELGATE_HOST="+host,
		"KEELGATE_API_HOST="+apiHost,
		"KEELGATE_IMAGE_PREFIX=ghcr.io/evoelsewhere/keelgate-",
		"KEELGATE_TAG=latest",
		"KEELGATE_HOST_MEMORY_BUDGET=6Gi",
	)
	output, err := cmd.CombinedOutput()
	return out, string(output), err
}

func TestComposeAPIHost(t *testing.T) {
	for _, tc := range []struct {
		name, setting, host, hostname string
	}{
		{"unset", "", "api.keelgate.example.com", "api.keelgate.example.com"},
		{"custom", "gateway.example.net", "gateway.example.net", "gateway.example.net"},
		{"custom with port", "gateway.example.net:8443", "gateway.example.net:8443", "gateway.example.net"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, output, err := renderConfig(t, "keelgate.example.com", tc.setting)
			if err != nil {
				t.Fatalf("render: %v\n%s", err, output)
			}
			config.SetOverlayRoot(out)
			t.Cleanup(func() { config.SetOverlayRoot("/etc/keelgate/config") })

			identity := mustLoad[identityConfig.Config](t, "cmd/identity")
			if want := []string{"keelgate.example.com", tc.hostname}; !slices.Equal(identity.PublicHosts, want) {
				t.Errorf("identity publicHosts = %v, want %v", identity.PublicHosts, want)
			}
			if got := identity.Console.URL; got != "https://keelgate.example.com" {
				t.Errorf("identity console.url = %q", got)
			}
			gateway := mustLoad[toolGatewayConfig.Config](t, "cmd/tool-gateway")
			if want := []string{tc.hostname}; !slices.Equal(gateway.PublicHosts, want) {
				t.Errorf("tool gateway publicHosts = %v, want %v", gateway.PublicHosts, want)
			}
			agents := mustLoad[agentsConfig.Config](t, "cmd/keelgate-agents")
			if got, want := agents.Console.APIURL, "https://"+tc.host; got != want {
				t.Errorf("agents console.apiURL = %q, want %q", got, want)
			}
			if got := agents.Console.URL; got != "https://keelgate.example.com" {
				t.Errorf("agents console.url = %q", got)
			}
			events := mustLoad[eventsConfig.Config](t, "cmd/keelgate-events")
			if got, want := events.Schema.BaseURL, "https://"+tc.host+"/v1/events/types/"; got != want {
				t.Errorf("events schema.baseURL = %q, want %q", got, want)
			}
		})
	}
}

func mustLoad[T any](t *testing.T, module string) *T {
	t.Helper()
	cfg, err := config.LoadService[T](module, "production")
	if err != nil {
		t.Fatalf("load %s: %v", module, err)
	}
	return cfg
}

func TestComposeAPIHostRefused(t *testing.T) {
	for _, setting := range []string{
		"keelgate.example.com",
		"Keelgate.Example.com:8443",
		"https://gateway.example.net",
		"gateway.example.net/api",
		"gateway example.net",
		"gateway.example.net:443",
		"gateway.example.net:",
		`gateway.example.net"`,
	} {
		_, output, err := renderConfig(t, "keelgate.example.com", setting)
		if err == nil || !strings.Contains(output, "KEELGATE_API_HOST") {
			t.Errorf("KEELGATE_API_HOST=%q was not refused: %v %s", setting, err, output)
		}
	}
}

// The ingress and the console take the setting from compose.yaml, not from the rendered files.
func TestComposeAPIHostEnvironment(t *testing.T) {
	services := composeServices(t)
	for name, want := range map[string]string{
		"render-config": "${KEELGATE_API_HOST:-}",
		"frontend":      "${KEELGATE_API_HOST:-}",
		"ingress":       "${KEELGATE_API_HOST:-api.${KEELGATE_HOST:?set KEELGATE_HOST in .env}}",
	} {
		if got := services[name].Environment["KEELGATE_API_HOST"]; got != want {
			t.Errorf("%s KEELGATE_API_HOST = %q, want %q", name, got, want)
		}
	}
}

// TestIngressRoutesAPIHost evaluates the `host_api` ACL lines of haproxy.cfg.
func TestIngressRoutesAPIHost(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "compose", "haproxy", "haproxy.cfg"))
	if err != nil {
		t.Fatal(err)
	}
	acl := regexp.MustCompile(`(?m)^\s*acl host_api hdr\(host\) -i -m (beg|str) "?([^"\r\n]+?)"?\r?$`)
	lines := acl.FindAllStringSubmatch(string(raw), -1)
	if got := strings.Count(string(raw), "acl host_api "); got != len(lines) || got == 0 {
		t.Fatalf("read %d of %d host_api lines", len(lines), got)
	}
	isAPI := func(setting, header string) bool {
		header = strings.ToLower(header)
		for _, l := range lines {
			pattern := strings.ToLower(strings.ReplaceAll(l[2], "${KEELGATE_API_HOST}", setting))
			if l[1] == "str" && header == pattern || l[1] == "beg" && strings.HasPrefix(header, pattern) {
				return true
			}
		}
		return false
	}
	for _, tc := range []struct {
		setting, header string
		want            bool
	}{
		{"api.example.com", "api.example.com", true},
		{"api.example.com", "API.example.com:8443", true},
		{"api.example.com", "example.com", false},
		{"api.example.com", "example.com:8443", false},
		{"gateway.example.net", "gateway.example.net", true},
		{"gateway.example.net", "gateway.example.net:8443", true},
		{"gateway.example.net:8443", "gateway.example.net:8443", true},
		{"gateway.example.net", "api.example.com", true},
		{"gateway.example.net", "example.com", false},
		{"gateway.example.net", "gateway.example.net.evil.com", false},
		{"gateway.example.net", "xgateway.example.net", false},
	} {
		if got := isAPI(tc.setting, tc.header); got != tc.want {
			t.Errorf("setting %q, Host %q: API = %v, want %v", tc.setting, tc.header, got, tc.want)
		}
	}
}
