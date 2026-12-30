// Package agentsConfig holds configuration for the keelgate-agents binary.
package agentsConfig

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/landlockmode"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	platformmetrics "github.com/evoelsewhere/keelgate/backend/internal/platform/metrics"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/quantity"
)

// Config holds keelgate-agents configuration values.
//
// Values are loaded from:
//
//  1. cmd/keelgate-agents/config/base.yaml  — service defaults
//  2. cmd/keelgate-agents/config/{env}.yaml — env overrides (optional)
//  3. /etc/keelgate/config/cmd/keelgate-agents.yaml — rendered by the Compose bundle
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

	Metrics platformmetrics.Config `yaml:"metrics"`

	// Runtime configures the Docker runtime that runs the agents.
	Runtime RuntimeConfig `yaml:"runtime"`

	Platform struct {
		// IdentityServiceURL is the base URL of the keelgate-identity service. Used by the identity client's
		// token function to obtain keelgate-agents' own platform token.
		IdentityServiceURL string `yaml:"identityServiceURL"`
		// PolicyServiceURL is the base URL of the keelgate-policy-service.
		PolicyServiceURL string `yaml:"policyServiceURL"`
		// InferenceGatewayURL is the base URL of the inference gateway, asked which
		// ceiling stopped a budget_exhausted run. When empty, the run_state event has no budget.
		InferenceGatewayURL string `yaml:"inferenceGatewayURL"`
		// EventsURL is the base URL of keelgate-events, whose internal stream carries
		// the run changes the run list stream serves.
		EventsURL string `yaml:"eventsURL"`
		// TriggersURL is the base URL of keelgate-triggers with its base path, which writes the triggers of an import
		// from a repository. When empty, nothing can be imported.
		TriggersURL string `yaml:"triggersURL"`
		// SkillsServiceURL is the base URL of skills-service, which lists a
		// tenant's skill bundles. When empty, bundle assignments are not checked.
		SkillsServiceURL string `yaml:"skillsServiceURL"`
		// EgressGatewayURL is the admin API of the egress gateway, which lists the repositories of a connection for
		// the composer. Empty lists none.
		EgressGatewayURL string `yaml:"egressGatewayURL"`
	} `yaml:"platform"`

	// Console is the public addresses of this install, which the GitHub App of an integration connected in the console
	// points at. Neither has a trailing slash.
	Console struct {
		URL    string `yaml:"url"`
		APIURL string `yaml:"apiURL"`
	} `yaml:"console"`

	// GitHub is GitHub's addresses. A request cannot change them.
	GitHub struct {
		WebURL string `yaml:"webURL"`
		APIURL string `yaml:"apiURL"`
	} `yaml:"github"`

	Policy PolicyConfig `yaml:"policy"`

	Drafts DraftsConfig `yaml:"drafts"`

	RunRecords struct {
		// KeptDays is for how many days after its end a run keeps its messages and events, and 0 for good. Unset follows
		// the platform setting of the console.
		KeptDays *int `yaml:"keptDays"`
	} `yaml:"runRecords"`

	Agents struct {
		// SessionManagerImage is the container image for session-manager pool containers.
		SessionManagerImage string `yaml:"sessionManagerImage"`
		// SandboxImage is the base image, which every tenant sees as keelgate-base.
		SandboxImage string `yaml:"sandboxImage"`
		// BundledSandboxImages are the other images the platform provides in every tenant, by their key: go, python and
		// node. A key without a reference is not offered.
		BundledSandboxImages map[string]string `yaml:"bundledSandboxImages"`
		// SoftwareImagePrefix and SoftwareImageTag name the images of the software tools:
		// `<prefix>software-<name>-<version>:<tag>`.
		SoftwareImagePrefix string `yaml:"softwareImagePrefix"`
		SoftwareImageTag    string `yaml:"softwareImageTag"`
		// Environments bounds environment sizes. Default also sizes the
		// built-in default environment. CPU is a quantity such as "2" or "500m", memory and disk
		// are quantities such as "4Gi".
		Environments struct {
			DefaultSize EnvironmentSize `yaml:"defaultSize"`
			MaxSize     EnvironmentSize `yaml:"maxSize"`
		} `yaml:"environments"`
		// SandboxGitAuthorName/Email set the git identity (GIT_AUTHOR_* and
		// GIT_COMMITTER_*) for commits the agent makes inside the sandbox.
		SandboxGitAuthorName  string `yaml:"sandboxGitAuthorName"`
		SandboxGitAuthorEmail string `yaml:"sandboxGitAuthorEmail"`
		// MaxConcurrentRuns is the default ceiling applied to new agent types.
		MaxConcurrentRuns int `yaml:"maxConcurrentRuns"`
		// Guardrails are the install's sandbox provisioning settings, sent with
		// every run.
		Guardrails struct {
			SandboxProvisionAttempts    int `yaml:"sandboxProvisionAttempts"`
			SandboxProvisionBackoffSecs int `yaml:"sandboxProvisionBackoffSecs"`
			SandboxProvisionBudgetSecs  int `yaml:"sandboxProvisionBudgetSecs"`
		} `yaml:"guardrails"`
		// IdleTimeout is how long a run may sit idle before its session closes,
		// by how the run started. Sent to the session-manager with each run.
		IdleTimeout struct {
			// ManualSecs applies to a run a person started, and to a trigger run once a person messages it.
			ManualSecs int `yaml:"manualSecs"`
			// TriggerSecs applies to a run a trigger started.
			TriggerSecs int `yaml:"triggerSecs"`
		} `yaml:"idleTimeout"`
		// SilenceTimeoutSecs is how long an active run may record no events before the
		// reaper fails it. Zero takes the service default (15 minutes).
		SilenceTimeoutSecs int `yaml:"silenceTimeoutSecs"`
		// Pool is each tenant's unbound session-manager containers.
		Pool struct {
			// Size is how many unbound containers each tenant keeps ready.
			Size int32 `yaml:"size"`
		} `yaml:"pool"`
		// Scheduling configures the run scheduler that starts pending runs.
		Scheduling struct {
			// WorkerConcurrency is how many runs one replica starts at once.
			WorkerConcurrency int `yaml:"workerConcurrency"`
			// ScalerConcurrency is how many agents one replica's scaler checks at once.
			ScalerConcurrency int `yaml:"scalerConcurrency"`
			// PollIntervalSecs is how often the scheduler claims pending runs, and how long a released run waits.
			PollIntervalSecs int `yaml:"pollIntervalSecs"`
			// StartBudgetSecs is how long a run may stay pending with no agent instance Ready or coming up before it fails.
			StartBudgetSecs int `yaml:"startBudgetSecs"`
			// ProvisionBudgetSecs is how long a run may wait for its agent to finish provisioning before it fails.
			ProvisionBudgetSecs int `yaml:"provisionBudgetSecs"`
			// MinReplicas is the floor of each agent's session-manager containers. The scaler adds containers above it as runs need them.
			MinReplicas int32 `yaml:"minReplicas"`
			// MaxReplicas is the ceiling of each agent's session-manager containers. The scaler never adds containers past it or the agent's total.
			MaxReplicas int32 `yaml:"maxReplicas"`
			// DrainGracePeriodSecs is how long a removed session-manager container waits for its runs to end.
			DrainGracePeriodSecs int64 `yaml:"drainGracePeriodSecs"`
			// HostMemoryBudget is the most memory, as the sum of the hard limits of the runtime's containers, that the runtime
			// may hold at once. Placement refuses a container that would exceed it, and a pending run that cannot be placed
			// inside it fails after the start budget. Zero means no budget, and "auto" takes it from the engine's memory.
			HostMemoryBudget MemoryBudget `yaml:"hostMemoryBudget"`
			// PlacementWatermark is the fraction of a container's memory.max below which it takes a run.
			PlacementWatermark float64 `yaml:"placementWatermark"`
			// PressureLimit is the fraction of memory.max at which the session-manager kills its newest run.
			PressureLimit float64 `yaml:"pressureLimit"`
			// StartingRunAllowance is the memory a starting run is assumed to take before the next reading, by harness.
			StartingRunAllowance StartingRunAllowance `yaml:"startingRunAllowance"`
			// StartingRunWindowSecs is how long after its instance assignment a live run still counts as starting.
			StartingRunWindowSecs int `yaml:"startingRunWindowSecs"`
			// WarmAfterSecs is how long an agent stays idle before its containers shrink to the warm reservation. Zero turns the warm tier off.
			WarmAfterSecs int `yaml:"warmAfterSecs"`
			// ColdAfterSecs is how long an agent with no pending, starting, active or idle run keeps its containers before the
			// scaler removes them. Zero keeps every agent at its floor of containers.
			ColdAfterSecs int `yaml:"coldAfterSecs"`
		} `yaml:"scheduling"`
		// ConnectionRegistryPath is the mounted connections.json file, the registry of the tenants' connections.
		// keelgate-agents reads it to serve the read-only connection catalog (GET /api/v1/connections).
		// Absent/empty yields an empty catalog.
		ConnectionRegistryPath string `yaml:"connectionRegistryPath"`
		// IntegrationRegistryPath is the mounted integrations.json, the registry of the integrations.
		// An absent file yields no integrations.
		IntegrationRegistryPath string `yaml:"integrationRegistryPath"`
		// MCPServerRegistryPath is the mounted servers.json, whose names an integration connected in the console must not
		// take. Empty takes mcp-servers/servers.json beside the directory of connections.json.
		MCPServerRegistryPath string `yaml:"mcpServerRegistryPath"`
		// TenantsPath is the tenants registry, which can lock a tenant's agents and environments to its declarative resources.
		TenantsPath string `yaml:"tenantsPath"`
		// SessionManager sizes and configures the session-manager containers keelgate-agents runs.
		SessionManager struct {
			// Memory is the hard limit of a session-manager container. A bound container never exceeds it.
			Memory quantity.Bytes `yaml:"memory"`
			// Reservation is the soft limit of a full-size container, and WarmReservation that of a warm one. A warm
			// container keeps its hard limit, so shrinking never kills a process.
			Reservation     quantity.Bytes `yaml:"reservation"`
			WarmReservation quantity.Bytes `yaml:"warmReservation"`
			// CPU is the CPU limit as a quantity such as "1" or "500m".
			CPU string `yaml:"cpu"`
			// PidsLimit caps the processes of a container.
			PidsLimit int64 `yaml:"pidsLimit"`
			// User is the non-root "uid:gid" the session-manager and the sandboxes run as.
			User string `yaml:"user"`
			// Landlock is enforce or bestEffort. enforce refuses to run agents on a host whose kernel cannot confine them.
			Landlock string `yaml:"landlock"`
		} `yaml:"sessionManager"`
		// SandboxMount gives each sandbox a working folder at /workspaces/<run>/sandbox, a directory of the run's
		// workspace volume that the session-manager and the sandbox both see.
		SandboxMount bool `yaml:"sandboxMount"`
		// Grading configures the grading worker.
		Grading struct {
			// WindowTokens is a decision model's input window that a run's state is fitted to. A chat model's comes from
			// the gateway's catalog.
			WindowTokens int `yaml:"windowTokens"`
			// Concurrency is how many grade jobs one replica grades at once.
			Concurrency int `yaml:"concurrency"`
			// PollIntervalSecs is how often the worker claims due grade jobs.
			PollIntervalSecs int `yaml:"pollIntervalSecs"`
		} `yaml:"grading"`
	} `yaml:"agents"`
}

// RuntimeConfig configures the Docker runtime driver.
type RuntimeConfig struct {
	// Host is the address of the container engine's API: "unix:///var/run/docker.sock", or the socket proxy's
	// "tcp://docker-socket-proxy:2375". Empty takes DOCKER_HOST, then the default socket. Only keelgate-agents reaches the
	// engine, and only through the socket proxy (see cmd/keelgate-agents/README.md).
	Host string `yaml:"host"`
	// TenantNetworkPrefix is prepended to a tenant ID to name the tenant's internal network, such as "keelgate-t-".
	TenantNetworkPrefix string `yaml:"tenantNetworkPrefix"`
	// SubnetPool is the IPv4 range the tenant networks take their subnets from, each of SubnetBits bits.
	SubnetPool string `yaml:"subnetPool"`
	SubnetBits int    `yaml:"subnetBits"`
	// TenantNetworksPath is the table of each tenant's network name and subnet that the enforcement proxy reads to tell a
	// tenant's source address from any other. keelgate-agents rewrites it when a tenant network is created or found.
	// Empty writes no table.
	TenantNetworksPath string `yaml:"tenantNetworksPath"`
	// SelfContainer is the name of the keelgate-agents container, which every tenant network attaches so it can reach
	// each session-manager. Empty skips the attachment, for a controller that runs on the host.
	SelfContainer string `yaml:"selfContainer"`
	// Proxy is the enforcement proxy container every tenant network attaches, and the aliases it answers to there.
	ProxyContainer string   `yaml:"proxyContainer"`
	ProxyAliases   []string `yaml:"proxyAliases"`
	// Service URLs the session-manager and the sandboxes use on the tenant network. Each name is an alias of the proxy.
	InferenceGatewayURL string `yaml:"inferenceGatewayURL"`
	ToolGatewayURL      string `yaml:"toolGatewayURL"`
	SkillsServiceURL    string `yaml:"skillsServiceURL"`
	AgentsURL           string `yaml:"agentsURL"`
	// EgressProxyURL is the proxy's address on the tenant network that a sandbox uses as HTTPS_PROXY.
	EgressProxyURL string `yaml:"egressProxyURL"`
	// TenantCADir is where keelgate-agents creates each tenant's issuing CA (`<tenant>.ca.crt` and `.ca.key`). The enforcement
	// proxy reads the same directory, and TenantCAVolume is the volume mounted there. Empty creates none.
	TenantCADir string `yaml:"tenantCADir"`
	// TenantCAVolume is the named volume that holds the tenant CA root (`<tenant>.ca.crt`) the proxy signs with. A sandbox mounts only its own tenant's certificate file, never the volume's root, which also holds the keys. Empty mounts none.
	TenantCAVolume string `yaml:"tenantCAVolume"`
	// WorkspaceRoot is where a session-manager mounts its workspace volume.
	WorkspaceRoot string `yaml:"workspaceRoot"`
	// SandboxReadyWaitSecs bounds the wait for a sandbox to serve, when the guardrails set none.
	SandboxReadyWaitSecs int `yaml:"sandboxReadyWaitSecs"`
	// Preflight configures the startup checks of the engine.
	Preflight struct {
		// Image runs the throwaway containers. It needs sleep and getent.
		Image string `yaml:"image"`
		// LandlockCommand exits zero when the kernel can create a Landlock ruleset. Empty checks in this process.
		LandlockCommand []string `yaml:"landlockCommand"`
		// Skip names checks to skip, for an engine that cannot do one of them.
		Skip []string `yaml:"skip"`
	} `yaml:"preflight"`
}

// StartingRunAllowance holds one memory allowance per harness.
type StartingRunAllowance struct {
	ClaudeCode quantity.Bytes `yaml:"claudeCode"`
	Codex      quantity.Bytes `yaml:"codex"`
	Evo        quantity.Bytes `yaml:"evo"`
}

// errMaxReplicas means maxReplicas is below the floor of containers, so the scaler could never add one.
var errMaxReplicas = errors.New("agents.scheduling.maxReplicas must be at least minReplicas and at least 1")

// errScalerConcurrency means the scaler could check no agent.
var errScalerConcurrency = errors.New("agents.scheduling.scalerConcurrency must be at least 1")

// errWarmAfter means a negative idle threshold.
var errWarmAfter = errors.New("agents.scheduling.warmAfterSecs must be at least 0")

// errColdAfter means a negative cold threshold.
var errColdAfter = errors.New("agents.scheduling.coldAfterSecs must be at least 0")

// errPoolSize means a negative number of pool containers per tenant.
var errPoolSize = errors.New("agents.pool.size must be at least 0")

// errStartingRunAllowance means a harness has no positive starting-run allowance.
var errStartingRunAllowance = errors.New("agents.scheduling.startingRunAllowance: claudeCode, codex and evo must each be a positive quantity")

// errHostMemoryBudget means a negative host memory budget.
var errHostMemoryBudget = errors.New("agents.scheduling.hostMemoryBudget must be at least 0")

// errSessionManagerSize means the session-manager memory settings do not nest: 0 < warm <= reservation <= memory.
var errSessionManagerSize = errors.New("agents.sessionManager: memory, reservation and warmReservation must satisfy 0 < warmReservation <= reservation <= memory")

// errSubnetPool means the tenant subnet pool is not an IPv4 prefix with room for a tenant subnet.
var errSubnetPool = errors.New("runtime.subnetPool must be an IPv4 prefix shorter than runtime.subnetBits, and subnetBits at most 28")

// errTenantNetworkPrefix means no prefix to name tenant networks.
var errTenantNetworkPrefix = errors.New("runtime.tenantNetworkPrefix must be set")

// autoBudget is the host memory budget that follows the engine's memory.
const autoBudget = "auto"

// MemoryBudget is the host memory budget: a quantity such as "6Gi", or "auto" for one taken from the engine's memory.
type MemoryBudget struct {
	Auto  bool
	Bytes quantity.Bytes
}

// UnmarshalJSON implements json.Unmarshaler, which the configuration loader's decode hook uses.
func (b *MemoryBudget) UnmarshalJSON(data []byte) error {
	if string(data) == strconv.Quote(autoBudget) {
		*b = MemoryBudget{Auto: true}
		return nil
	}
	*b = MemoryBudget{}
	return b.Bytes.UnmarshalJSON(data)
}

// EnvironmentSize is a sandbox's CPU, memory and local disk.
type EnvironmentSize struct {
	CPU    string `yaml:"cpu"`
	Memory string `yaml:"memory"`
	Disk   string `yaml:"disk"`
}

// PolicyConfig configures the in-process OPA policy evaluator.
type PolicyConfig struct {
	// BundleEndpoint is the base URL for the policy-service bundle API.
	// e.g. http://policy-service:8083/api/v1/policy/bundles
	BundleEndpoint         string `yaml:"bundleEndpoint"`
	BundlePollIntervalSecs int    `yaml:"bundlePollIntervalSecs"`
}

// DraftsConfig configures the agent type draft reaper. Abandoned drafts are
// swept after the retention window.
type DraftsConfig struct {
	// ReaperIntervalSecs is how often the draft reaper sweeps. Defaults to
	// hourly when <= 0.
	ReaperIntervalSecs int `yaml:"reaperIntervalSecs"`
	// RetentionDays is how long an untouched draft survives before the reaper
	// deletes it. Defaults to 30 days when <= 0.
	RetentionDays int `yaml:"retentionDays"`
}

// ReaperInterval returns the configured sweep interval, defaulting to 1 hour.
func (c *DraftsConfig) ReaperInterval() time.Duration {
	if c.ReaperIntervalSecs <= 0 {
		return time.Hour
	}
	return time.Duration(c.ReaperIntervalSecs) * time.Second
}

// RetentionDuration returns the configured draft retention, defaulting to 30 days.
func (c *DraftsConfig) RetentionDuration() time.Duration {
	if c.RetentionDays <= 0 {
		return 30 * 24 * time.Hour
	}
	return time.Duration(c.RetentionDays) * 24 * time.Hour
}

// BundlePollInterval returns the configured poll interval, defaulting to 30s.
func (c *PolicyConfig) BundlePollInterval() time.Duration {
	if c.BundlePollIntervalSecs <= 0 {
		return 30 * time.Second
	}
	return time.Duration(c.BundlePollIntervalSecs) * time.Second
}

// ShutdownTimeout returns the server shutdown timeout as a time.Duration.
func (c *Config) ShutdownTimeout() time.Duration {
	return time.Duration(c.Server.ShutdownTimeoutSecs) * time.Second
}

// Current holds all non-secret configuration for keelgate-agents.
// Secrets (Postgres DSN) must be supplied via environment variables.
var Current = config.MustLoadService[Config]("cmd/keelgate-agents", config.Environment())

// Validate rejects a configuration the runtime cannot run with. main calls it at startup.
func Validate(cfg *Config) error {
	if cfg.Runtime.TenantNetworkPrefix == "" {
		return errTenantNetworkPrefix
	}
	pool, err := netip.ParsePrefix(cfg.Runtime.SubnetPool)
	if err != nil || !pool.Addr().Is4() || cfg.Runtime.SubnetBits <= pool.Bits() || cfg.Runtime.SubnetBits > 28 {
		return errSubnetPool
	}
	if _, err = landlockmode.Parse(cfg.Agents.SessionManager.Landlock); err != nil {
		return err
	}
	if err = validateScheduling(cfg); err != nil {
		return err
	}
	if days := cfg.RunRecords.KeptDays; days != nil {
		if err = platformsettings.CheckRunRecordDays(*days); err != nil {
			return fmt.Errorf("runRecords.keptDays: %w", err)
		}
	}
	return validateSessionManager(cfg)
}

// validateScheduling checks the scaler's, the pool's and the start budget's settings.
func validateScheduling(cfg *Config) error {
	if s := cfg.Agents.Scheduling; s.MaxReplicas < max(s.MinReplicas, 1) {
		return errMaxReplicas
	}
	if cfg.Agents.Scheduling.ScalerConcurrency < 1 {
		return errScalerConcurrency
	}
	if cfg.Agents.Scheduling.WarmAfterSecs < 0 {
		return errWarmAfter
	}
	if cfg.Agents.Scheduling.ColdAfterSecs < 0 {
		return errColdAfter
	}
	if cfg.Agents.Scheduling.HostMemoryBudget.Bytes < 0 {
		return errHostMemoryBudget
	}
	if cfg.Agents.Pool.Size < 0 {
		return errPoolSize
	}
	a := cfg.Agents.Scheduling.StartingRunAllowance
	for _, q := range []quantity.Bytes{a.ClaudeCode, a.Codex, a.Evo} {
		if q <= 0 {
			return errStartingRunAllowance
		}
	}
	return nil
}

// validateSessionManager checks the agent container's size.
func validateSessionManager(cfg *Config) error {
	sm := cfg.Agents.SessionManager
	if sm.WarmReservation <= 0 || sm.WarmReservation > sm.Reservation || sm.Reservation > sm.Memory {
		return errSessionManagerSize
	}
	if sm.CPU != "" {
		if _, err := quantity.ParseMilli(sm.CPU); err != nil {
			return fmt.Errorf("agents.sessionManager.cpu: %w", err)
		}
	}
	return nil
}

// errConsoleURL means a console or API address a GitHub App cannot be pointed at.
var errConsoleURL = errors.New("must be an https URL with no trailing slash, query or user (http only for localhost)")

// errGitHubURL means a GitHub address that is not a plain http or https URL.
var errGitHubURL = errors.New("must be an http or https URL with no trailing slash, query or user")

// ValidateConsole checks the addresses the console's GitHub integration uses. main calls it at startup.
func ValidateConsole(cfg *Config) error {
	for _, a := range []struct{ setting, value string }{{"console.url", cfg.Console.URL}, {"console.apiURL", cfg.Console.APIURL}} {
		u, ok := plainURL(a.value)
		if !ok || (u.Scheme != "https" && !localHost(u.Hostname())) {
			return fmt.Errorf("%s %w", a.setting, errConsoleURL)
		}
	}
	for _, a := range []struct{ setting, value string }{{"github.webURL", cfg.GitHub.WebURL}, {"github.apiURL", cfg.GitHub.APIURL}} {
		if _, ok := plainURL(a.value); !ok {
			return fmt.Errorf("%s %w", a.setting, errGitHubURL)
		}
	}
	return nil
}

func plainURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	ok := err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil &&
		u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && !strings.HasSuffix(raw, "/")
	return u, ok
}

func localHost(host string) bool {
	host = strings.ToLower(host)
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

// OAuthClientsPath is where oauth-clients.json is read: beside the other
// directories of the registry.
func (c *Config) OAuthClientsPath() string {
	if c.Agents.ConnectionRegistryPath == "" {
		return ""
	}
	return path.Join(path.Dir(path.Dir(c.Agents.ConnectionRegistryPath)), "oauth-clients", "oauth-clients.json")
}

// MCPServersPath is where servers.json is read.
func (c *Config) MCPServersPath() string {
	if c.Agents.MCPServerRegistryPath != "" || c.Agents.ConnectionRegistryPath == "" {
		return c.Agents.MCPServerRegistryPath
	}
	return path.Join(path.Dir(path.Dir(c.Agents.ConnectionRegistryPath)), "mcp-servers", "servers.json")
}
