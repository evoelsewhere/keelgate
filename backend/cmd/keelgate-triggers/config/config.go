// Package triggersConfig holds the configuration for the keelgate-triggers binary.
package triggersConfig

import (
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	platformmetrics "github.com/evoelsewhere/keelgate/backend/internal/platform/metrics"
)

// Config holds keelgate-triggers configuration values.
//
// Values are loaded from:
//
//  1. cmd/keelgate-triggers/config/base.yaml      — service defaults
//  2. cmd/keelgate-triggers/config/{env}.yaml     — env overrides (optional)
//
// keelgate-triggers owns the platform's inbound surfaces for starting work: the
// webhook ingestion endpoint, the trigger management API, the cron scheduler,
// and the manual fire endpoint. It is deliberately separate from identity so
// that unauthenticated, internet-reachable ingestion does not share a process
// with the platform's token authority.
// See docs/adr/2026-06-20-extended-trigger-types.md, Decision 1.
type Config struct {
	App struct {
		Version string `yaml:"version"`
	} `yaml:"app"`

	Server struct {
		// Port serves webhook ingestion, the management API, and health.
		Port int `yaml:"port"`
		// BasePath prefixes every route. The webhook ingestion path is
		// BasePath + "/webhooks/", which the ingress routes here.
		// It must stay stable: registered sources post to it.
		BasePath            string `yaml:"basePath"`
		ShutdownTimeoutSecs int    `yaml:"shutdownTimeoutSecs"`
	} `yaml:"server"`

	Identity struct {
		// InternalURL is the control-network base URL for identity. Used to
		// mint each trigger's short-lived SERVICE token. The component
		// credential authenticates the call and is not configured here.
		InternalURL string `yaml:"internalURL"`
	} `yaml:"identity"`

	Agents struct {
		// InternalURL is the control-network base URL for keelgate-agents, the
		// dispatch target for every trigger kind.
		InternalURL string `yaml:"internalURL"`
	} `yaml:"agents"`

	Inference struct {
		// InternalURL is the control-network base URL for the inference gateway,
		// which routing calls for its decision model.
		InternalURL string `yaml:"internalURL"`
	} `yaml:"inference"`

	Events struct {
		// InternalURL is the control-network base URL for keelgate-events, whose
		// internal stream fires event triggers.
		InternalURL string `yaml:"internalURL"`
	} `yaml:"events"`

	EgressGateway struct {
		// InternalURL is the egress gateway's admin listener with its base
		// path. Feedback writes ask it for an integration's token.
		InternalURL string `yaml:"internalURL"`
	} `yaml:"egressGateway"`

	Feedback struct {
		// ConsoleURL is the console's public URL, the base of the run page
		// links feedback writes.
		ConsoleURL string `yaml:"consoleURL"`
	} `yaml:"feedback"`

	Policy struct {
		// PolicyServiceInternalURL is the base URL for route+scope registration.
		PolicyServiceInternalURL string `yaml:"policyServiceInternalURL"`
		// BundleEndpoint is the policy-service bundle-polling endpoint the
		// in-process evaluator polls for authorization decisions.
		BundleEndpoint string `yaml:"bundleEndpoint"`
		// BundlePollIntervalSecs is how often the evaluator polls for bundles.
		// Kept short so a removed grant stops working soon. A new one does not
		// wait for the poll: the evaluator refreshes before it refuses.
		BundlePollIntervalSecs int `yaml:"bundlePollIntervalSecs"`
	} `yaml:"policy"`

	Observability struct {
		ServiceName string `yaml:"serviceName"`
	} `yaml:"observability"`

	Metrics platformmetrics.Config `yaml:"metrics"`

	Registry struct {
		// TenantsPath is the tenants registry `keelgate apply` writes.
		TenantsPath string `yaml:"tenantsPath"`
		// IntegrationRegistryPath is the integrations.json `keelgate apply` writes.
		IntegrationRegistryPath string `yaml:"integrationRegistryPath"`
	} `yaml:"registry"`
}

// ShutdownTimeout returns the configured graceful-shutdown timeout.
func (c *Config) ShutdownTimeout() time.Duration {
	return time.Duration(c.Server.ShutdownTimeoutSecs) * time.Second
}

// BundlePollInterval returns the evaluator bundle-poll interval, default 30s.
func (c *Config) BundlePollInterval() time.Duration {
	if c.Policy.BundlePollIntervalSecs <= 0 {
		return 30 * time.Second
	}
	return time.Duration(c.Policy.BundlePollIntervalSecs) * time.Second
}

// Current holds non-secret configuration for keelgate-triggers.
var Current = config.MustLoadService[Config]("cmd/keelgate-triggers", config.Environment())
