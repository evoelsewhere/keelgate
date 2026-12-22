// Package eventsconfig holds the configuration for the keelgate-events binary.
package eventsconfig

import (
	"fmt"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	platformmetrics "github.com/evoelsewhere/keelgate/backend/internal/platform/metrics"
)

// Config holds keelgate-events configuration. Secrets come from
// internal/platform/storage.
type Config struct {
	App struct {
		Version string `yaml:"version"`
	} `yaml:"app"`

	Server struct {
		Port int `yaml:"port"`
		// BasePath is / because the public API sits under /v1 and the
		// internal stream under /internal/v1.
		BasePath            string `yaml:"basePath"`
		ShutdownTimeoutSecs int    `yaml:"shutdownTimeoutSecs"`
	} `yaml:"server"`

	Identity struct {
		// InternalURL is the control-network base URL for identity, which
		// exchanges the component credential for the token route registration uses.
		InternalURL string `yaml:"internalURL"`
	} `yaml:"identity"`

	Policy struct {
		BundleEndpoint         string `yaml:"bundleEndpoint"`
		BundlePollIntervalSecs int    `yaml:"bundlePollIntervalSecs"`
		PolicyServiceURL       string `yaml:"policyServiceURL"`
	} `yaml:"policy"`

	Observability struct {
		ServiceName string `yaml:"serviceName"`
	} `yaml:"observability"`

	Metrics platformmetrics.Config `yaml:"metrics"`

	Registry struct {
		// TenantsPath is the tenants registry `keelgate apply` writes.
		TenantsPath string `yaml:"tenantsPath"`
	} `yaml:"registry"`

	Retention struct {
		// DefaultDays applies to tenants whose KeelgateTenant sets no retention.
		DefaultDays int `yaml:"defaultDays"`
	} `yaml:"retention"`

	Schema struct {
		// BaseURL is the public URL of GET /v1/events/types/. The Compose bundle
		// sets it from the API host. Empty leaves dataschema off the events.
		BaseURL string `yaml:"baseURL"`
	} `yaml:"schema"`
}

// ShutdownTimeout returns the server shutdown timeout.
func (c *Config) ShutdownTimeout() time.Duration {
	return time.Duration(c.Server.ShutdownTimeoutSecs) * time.Second
}

// BundlePollInterval returns the evaluator bundle poll interval, defaulting to 30s.
func (c *Config) BundlePollInterval() time.Duration {
	if c.Policy.BundlePollIntervalSecs <= 0 {
		return 30 * time.Second
	}
	return time.Duration(c.Policy.BundlePollIntervalSecs) * time.Second
}

// Validate rejects settings the service cannot run with.
func (c *Config) Validate() error {
	if c.Retention.DefaultDays < 1 {
		return fmt.Errorf("retention.defaultDays must be at least 1, got %d", c.Retention.DefaultDays)
	}
	return nil
}

// Current holds the keelgate-events configuration.
var Current = config.MustLoadService[Config]("cmd/keelgate-events", config.Environment())
