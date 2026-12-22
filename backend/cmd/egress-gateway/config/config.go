// Package egressGatewayConfig holds the configuration for the egress-gateway binary.
package egressGatewayConfig

import (
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	platformmetrics "github.com/evoelsewhere/keelgate/backend/internal/platform/metrics"
)

// Config holds egress-gateway configuration values.
//
// Values are loaded from:
//
//  1. cmd/egress-gateway/config/base.yaml        service defaults
//  2. cmd/egress-gateway/config/{env}.yaml       env overrides (optional)
//  3. /etc/keelgate/config/cmd/egress-gateway.yaml  rendered by the Compose bundle
//
// No secret is in this struct. The gateway reads credential material from the
// registry and tenant CA volumes, and links no database.
type Config struct {
	App struct {
		Version string `yaml:"version"`
	} `yaml:"app"`

	Server struct {
		// HTTPPort is the CONNECT port the gateway binds, the HTTPS_PROXY of
		// every agent. It serves ONLY the credential-broker CONNECT pipeline.
		HTTPPort int `yaml:"httpPort"`
		// AdminHTTPPort is a separate, plain-HTTP port serving the read-only
		// admin API (health + GET /api/v1/connections) and the mint endpoint,
		// reachable from the control network only.
		AdminHTTPPort       int    `yaml:"adminHTTPPort"`
		BasePath            string `yaml:"basePath"`
		ShutdownTimeoutSecs int    `yaml:"shutdownTimeoutSecs"`
	} `yaml:"server"`

	Identity struct {
		// InternalURL is the control-network base URL of identity. The gateway
		// exchanges its component credential there for its SYSTEM token, and the
		// token of each runtime instance it attributes.
		InternalURL string `yaml:"internalURL"`
	} `yaml:"identity"`

	Agents struct {
		// InternalURL is the control-network base URL of keelgate-agents. The
		// gateway reads a run's trace context there to link its CONNECT spans to
		// the run trace, and the instance registry to attribute a source address.
		InternalURL string `yaml:"internalURL"`
	} `yaml:"agents"`

	// Host is the listener layout of the enforcement proxy.
	Host struct {
		// TenantNetworksPath is the file keelgate-agents writes with the subnet of
		// every tenant network: {"networks":[{"tenant":"acme","subnet":"10.201.0.0/24"}]}.
		TenantNetworksPath string `yaml:"tenantNetworksPath"`
		// InstanceMaxAgeSecs bounds how long a registry answer is trusted when no
		// bind or remove event arrives. Zero selects 30 seconds.
		InstanceMaxAgeSecs int `yaml:"instanceMaxAgeSecs"`
		// Routes are the platform services agents call, one listener each. The
		// proxy holds the alias of each on every tenant network.
		Routes []HostRoute `yaml:"routes"`
	} `yaml:"host"`

	Policy struct {
		// BundleEndpoint is the base URL for the policy-service bundle polling endpoint.
		BundleEndpoint string `yaml:"bundleEndpoint"`
		// BundlePollIntervalSecs is how often the in-process evaluator polls
		// for new bundles.
		BundlePollIntervalSecs int `yaml:"bundlePollIntervalSecs"`
		// PolicyServiceInternalURL is the base URL for the policy-service
		// route+scope registration endpoint.
		PolicyServiceInternalURL string `yaml:"policyServiceInternalURL"`
	} `yaml:"policy"`

	// Secrets describes where the gateway reads tenant CA material and
	// connection secrets from. Each root is one flat directory that holds the
	// files of every tenant.
	Secrets struct {
		// TenantCARoot is the directory containing per-tenant CA material.
		// For tenant {tenant}, the gateway expects:
		//   {TenantCARoot}/{tenant}.ca.crt
		//   {TenantCARoot}/{tenant}.ca.key
		TenantCARoot string `yaml:"tenantCARoot"`

		// ConnectionSecretRoot is the directory containing per-connection
		// secrets. A connection's secret_ref is interpreted as a relative path
		// under this root, e.g. secret_ref = "acme.github.key" reads
		// {ConnectionSecretRoot}/acme.github.key.
		ConnectionSecretRoot string `yaml:"connectionSecretRoot"`

		// ConnectionRegistryPath is the connections.json file `keelgate apply`
		// writes. The gateway parses it into the connection registry and
		// hot-reloads on change. Absent/empty means no connections are brokered.
		ConnectionRegistryPath string `yaml:"connectionRegistryPath"`
	} `yaml:"secrets"`

	Observability struct {
		ServiceName string `yaml:"serviceName"`
	} `yaml:"observability"`

	Metrics platformmetrics.Config `yaml:"metrics"`
}

// ShutdownTimeout returns the configured graceful-shutdown timeout.
func (c *Config) ShutdownTimeout() time.Duration {
	return time.Duration(c.Server.ShutdownTimeoutSecs) * time.Second
}

// BundlePollInterval returns the configured poll interval, defaulting to 30s.
func (c *Config) BundlePollInterval() time.Duration {
	if c.Policy.BundlePollIntervalSecs <= 0 {
		return 30 * time.Second
	}
	return time.Duration(c.Policy.BundlePollIntervalSecs) * time.Second
}

// Current holds non-secret configuration for the egress-gateway.
var Current = config.MustLoadService[Config]("cmd/egress-gateway", config.Environment())

// HostRoute is one platform service an agent calls through the proxy.
type HostRoute struct {
	// Alias is the network alias the proxy holds on every tenant network and
	// the name the agent dials, such as identity or inference-gateway.
	Alias string `yaml:"alias"`
	// Port is the port the agent dials and the proxy listens on.
	Port int `yaml:"port"`
	// Upstream is the service's address on the control network. It must not
	// resolve to the alias, which on a tenant network is the proxy itself.
	Upstream string `yaml:"upstream"`
	// NoToken forwards the request with no platform token, for the telemetry
	// collector. Policy still decides it.
	NoToken bool `yaml:"noToken"`
	// Paths are the only path prefixes the route serves, each after an optional /run/{id} prefix. Empty serves every path.
	Paths []string `yaml:"paths"`
}

// InstanceMaxAge returns how long a registry answer is trusted without an event.
func (c *Config) InstanceMaxAge() time.Duration {
	return time.Duration(c.Host.InstanceMaxAgeSecs) * time.Second
}
