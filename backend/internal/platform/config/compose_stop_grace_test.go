package config_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"sigs.k8s.io/yaml"
)

// Docker kills a container that has not stopped within its stop_grace_period, 10 s by default. A service that takes
// longer to shut down loses what it was finishing.
func TestComposeStopGraceOutlastsShutdown(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	// limit is the shutdown limit in the service's base config, or in the one the bundle renders over it.
	limit := func(module string) time.Duration {
		var secs int
		for _, path := range []string{
			filepath.Join(root, "backend", "cmd", module, "config", "base.yaml"),
			filepath.Join(root, "deploy", "compose", "config", "cmd."+module+".yaml"),
		} {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var file struct {
				Server struct {
					ShutdownTimeoutSecs int `json:"shutdownTimeoutSecs"`
				} `json:"server"`
			}
			if err := yaml.Unmarshal(raw, &file); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			if file.Server.ShutdownTimeoutSecs > 0 {
				secs = file.Server.ShutdownTimeoutSecs
			}
		}
		return time.Duration(secs) * time.Second
	}
	services := composeServices(t)
	for service, module := range map[string]string{
		"identity":               "identity",
		"policy-service":         "policy-service",
		"inference-gateway":      "inference-gateway",
		"egress-gateway":         "egress-gateway",
		"tool-gateway":           "tool-gateway",
		"tool-gateway-publisher": "tool-gateway",
		"skills-service":         "skills-service",
		"agents":                 "keelgate-agents",
		"triggers":               "keelgate-triggers",
		"events":                 "keelgate-events",
		"mcp":                    "keelgate-mcp",
		"slack-mcp":              "keelgate-slack-mcp",
	} {
		grace := 10 * time.Second
		if set := services[service].StopGracePeriod; set != "" {
			d, err := time.ParseDuration(set)
			if err != nil {
				t.Fatalf("%s: stop_grace_period %q: %v", service, set, err)
			}
			grace = d
		}
		if want := limit(module); grace <= want {
			t.Errorf("%s is killed after %s and may take %s to shut down", service, grace, want)
		}
	}
}
