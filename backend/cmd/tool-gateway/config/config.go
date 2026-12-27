// Package toolGatewayConfig holds the configuration for the tool-gateway binary.
package toolGatewayConfig

import (
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	platformmetrics "github.com/evoelsewhere/keelgate/backend/internal/platform/metrics"
)

// Config holds tool-gateway configuration values.
//
// Values are loaded from:
//
//  1. cmd/tool-gateway/config/base.yaml      — service defaults
//  2. cmd/tool-gateway/config/{env}.yaml     — env overrides (optional)
//  3. /etc/keelgate/config/cmd/tool-gateway.yaml — rendered by the Compose bundle, one per service
//
// The tool-gateway runs in two modes from one binary: the publisher (reads the
// registry, introspects, publishes scopes) and the request-path proxy/PEP. Both
// share this config.
type Config struct {
	App struct {
		Version string `yaml:"version"`
	} `yaml:"app"`

	// Mode selects the run mode: "publisher" (introspection + scope publishing +
	// catalog write; run exactly one) or "proxy" (the request-path PEP + MCP
	// proxy).
	Mode string `yaml:"mode"`

	// PublicHosts is the trusted-host allowlist for the protected-resource
	// metadata and 401 challenge, canonical host first (ADR 2026-07-04).
	PublicHosts []string `yaml:"publicHosts"`

	Server struct {
		// HTTPPort serves health, the catalog and, in proxy mode, the MCP request path.
		HTTPPort            int    `yaml:"httpPort"`
		BasePath            string `yaml:"basePath"`
		ShutdownTimeoutSecs int    `yaml:"shutdownTimeoutSecs"`
	} `yaml:"server"`

	Identity struct {
		// InternalURL is the control-network base URL of identity. The gateway
		// exchanges its component credential there for the platform token it
		// registers routes with.
		InternalURL string `yaml:"internalURL"`
	} `yaml:"identity"`

	EgressGateway struct {
		// InternalURL is the egress gateway's admin listener with its base
		// path. The gateway asks it for the token an integration's MCP server takes.
		InternalURL string `yaml:"internalURL"`
	} `yaml:"egressGateway"`

	Policy struct {
		// PolicyServiceInternalURL is the base URL for the policy-service
		// route+scope registration endpoint (the ScopePublisher target).
		PolicyServiceInternalURL string `yaml:"policyServiceInternalURL"`
		// BundleEndpoint is the policy-service bundle-polling endpoint the
		// in-process evaluator (proxy mode) polls for per-tool authz.
		BundleEndpoint string `yaml:"bundleEndpoint"`
		// BundlePollIntervalSecs is how often the evaluator polls for bundles.
		BundlePollIntervalSecs int `yaml:"bundlePollIntervalSecs"`
	} `yaml:"policy"`

	Registry struct {
		// ServersPath is the servers.json file `keelgate apply` writes. The
		// gateway parses it into the server registry and hot-reloads on change.
		// Absent/empty means no servers.
		ServersPath string `yaml:"serversPath"`
		// SecretsDir is the directory `keelgate apply` writes the values of
		// servers' auth headers to, one file per key.
		SecretsDir string `yaml:"secretsDir"`
		// PlatformEndpoints are the endpoints of the MCP servers keelgate itself
		// runs. A server an Integration projects at one of them is dialed on the
		// control network without the declared endpoint check.
		PlatformEndpoints []string `yaml:"platformEndpoints"`
	} `yaml:"registry"`

	Introspection struct {
		// ReintrospectIntervalSecs is the tick rate of the publisher's
		// re-introspection timer (besides on registry reload). It is the
		// polling granularity, not a per-server cadence: on each tick, a
		// server is only actually re-introspected once its own
		// reintrospectIntervalSeconds has elapsed since its last introspection
		// (0 = reload-only, never due on the timer). A server never reached is
		// retried on a short backoff between ticks, whatever its interval.
		ReintrospectIntervalSecs int `yaml:"reintrospectIntervalSecs"`
	} `yaml:"introspection"`

	Calls struct {
		// TimeoutSecs is how long a tool of an MCP server may take, 10 minutes
		// when unset. The gateway cuts it at 12: the harnesses wait 13.
		TimeoutSecs int `yaml:"timeoutSecs"`
	} `yaml:"calls"`

	Observability struct {
		ServiceName string `yaml:"serviceName"`
	} `yaml:"observability"`

	Metrics platformmetrics.Config `yaml:"metrics"`
}

// ShutdownTimeout returns the configured graceful-shutdown timeout.
func (c *Config) ShutdownTimeout() time.Duration {
	return time.Duration(c.Server.ShutdownTimeoutSecs) * time.Second
}

// ReintrospectInterval returns the configured re-introspection interval,
// defaulting to 5 minutes.
func (c *Config) ReintrospectInterval() time.Duration {
	if c.Introspection.ReintrospectIntervalSecs <= 0 {
		return 5 * time.Minute
	}
	return time.Duration(c.Introspection.ReintrospectIntervalSecs) * time.Second
}

// CallTimeout returns how long a tool may take, defaulting to 10 minutes.
func (c *Config) CallTimeout() time.Duration {
	if c.Calls.TimeoutSecs <= 0 {
		return 10 * time.Minute
	}
	return time.Duration(c.Calls.TimeoutSecs) * time.Second
}

// BundlePollInterval returns the evaluator bundle-poll interval, default 30s.
func (c *Config) BundlePollInterval() time.Duration {
	if c.Policy.BundlePollIntervalSecs <= 0 {
		return 30 * time.Second
	}
	return time.Duration(c.Policy.BundlePollIntervalSecs) * time.Second
}

// IsProxyMode reports whether the binary runs the request-path proxy/PEP.
func (c *Config) IsProxyMode() bool { return c.Mode == "proxy" }

// Current holds non-secret configuration for the tool-gateway.
var Current = config.MustLoadService[Config]("cmd/tool-gateway", config.Environment())
