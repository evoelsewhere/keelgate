// Package keelgateMCPConfig holds the configuration for the keelgate-mcp binary.
package keelgateMCPConfig

import (
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	platformmetrics "github.com/evoelsewhere/keelgate/backend/internal/platform/metrics"
)

// Config holds keelgate-mcp configuration. Loaded from:
//  1. cmd/keelgate-mcp/config/base.yaml      — service defaults
//  2. cmd/keelgate-mcp/config/{env}.yaml     — env overrides (optional)
//  3. /etc/keelgate/config/cmd/keelgate-mcp.yaml — rendered by the Compose bundle
type Config struct {
	App struct {
		Version string `yaml:"version"`
	} `yaml:"app"`

	Server struct {
		HTTPPort            int    `yaml:"httpPort"`
		BasePath            string `yaml:"basePath"`
		ShutdownTimeoutSecs int    `yaml:"shutdownTimeoutSecs"`
	} `yaml:"server"`

	// Backends are the control-network base URLs of the keelgate services the tools call.
	Backends struct {
		Agents      string `yaml:"agents"`
		Policy      string `yaml:"policy"`
		Inference   string `yaml:"inference"`
		Identity    string `yaml:"identity"`
		Triggers    string `yaml:"triggers"`
		ToolGateway string `yaml:"toolGateway"`
		Events      string `yaml:"events"`
		Skills      string `yaml:"skills"`
		Egress      string `yaml:"egress"`
		Authorizer  string `yaml:"authorizer"`
	} `yaml:"backends"`

	Observability struct {
		ServiceName string `yaml:"serviceName"`
	} `yaml:"observability"`

	Metrics platformmetrics.Config `yaml:"metrics"`
}

func (c *Config) ShutdownTimeout() time.Duration {
	return time.Duration(c.Server.ShutdownTimeoutSecs) * time.Second
}

// Current holds non-secret configuration for keelgate-mcp.
var Current = config.MustLoadService[Config]("cmd/keelgate-mcp", config.Environment())
