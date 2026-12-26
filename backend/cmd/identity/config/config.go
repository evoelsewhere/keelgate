// Package identityConfig holds the configuration for the identity service binary.
package identityConfig

import (
	"fmt"
	"net/url"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	platformmetrics "github.com/evoelsewhere/keelgate/backend/internal/platform/metrics"
)

// Config holds the identity service's own configuration values.
// Platform-wide settings (OTLP endpoint, sampling rate, log format) are
// owned by the observability package and are not repeated here.
//
// Values are loaded from:
//
//  1. cmd/identity/config/base.yaml        — service defaults
//  2. cmd/identity/config/{env}.yaml       — service env overrides (optional)
//  3. /etc/keelgate/config/cmd/identity.yaml  — mounted by the Compose bundle
type Config struct {
	App struct {
		Version string `yaml:"version"`
	} `yaml:"app"`

	Server struct {
		Port                int    `yaml:"port"`
		BasePath            string `yaml:"basePath"`
		ShutdownTimeoutSecs int    `yaml:"shutdownTimeoutSecs"`
	} `yaml:"server"`

	Observability struct {
		ServiceName string `yaml:"serviceName"`
	} `yaml:"observability"`

	// PublicHosts is the trusted-host allowlist for OAuth discovery metadata,
	// canonical host first (ADR 2026-07-04). Empty disables validation.
	PublicHosts []string `yaml:"publicHosts"`

	// Console.URL is the console's origin, which the OAuth metadata names. Empty derives it from
	// the request's host less a leading "api.".
	Console struct {
		URL string `yaml:"url"`
	} `yaml:"console"`

	// PolicyServiceURL is the policy service's base URL, for PAT
	// grant management and the policy bundle.
	PolicyServiceURL string `yaml:"policyServiceURL"`

	// AgentsURL is the keelgate-agents base URL. The identity service reads the
	// instance registry there when the egress gateway asks about an instance.
	AgentsURL string `yaml:"agentsURL"`

	// HealthChecks are the services that the health of the platform asks, by the id it reports them under.
	HealthChecks []identity.HealthTarget `yaml:"healthChecks"`

	Metrics platformmetrics.Config `yaml:"metrics"`
}

// Validate refuses a console address a browser could not be sent to.
func (c *Config) Validate() error {
	if c.Console.URL == "" {
		return nil
	}
	u, err := url.Parse(c.Console.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("console.url must be an absolute http(s) URL, got %q", c.Console.URL)
	}
	return nil
}

// ShutdownTimeout returns the server shutdown timeout as a time.Duration.
func (c *Config) ShutdownTimeout() time.Duration {
	return time.Duration(c.Server.ShutdownTimeoutSecs) * time.Second
}

// Current holds all non-secret configuration for the identity service.
// Secrets must be supplied via environment variables — never via config files.
var Current = config.MustLoadService[Config]("cmd/identity", config.Environment())
