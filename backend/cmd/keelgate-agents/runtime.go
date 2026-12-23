package main

import (
	"context"
	"fmt"
	"io"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"time"

	agentsConfig "github.com/evoelsewhere/keelgate/backend/cmd/keelgate-agents/config"
	"github.com/evoelsewhere/keelgate/backend/internal/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/landlockmode"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/ports"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/quantity"
)

// initRuntime connects to the container engine, verifies it can run the driver's design, reconciles the registry with the
// engine's containers and returns the provisioner. It fails with a message that names the missing capability.
func initRuntime(ctx context.Context, logger logging.Logger, registry dockerruntime.Registry, pc *policyclient.Client, b brand.Brand) (*agents.RuntimeProvisioner, error) {
	cfg := agentsConfig.Current
	driverCfg, runtimeCfg, err := runtimeConfigs(cfg, b)
	if err != nil {
		return nil, err
	}
	engine, err := dockerruntime.NewMoby(cfg.Runtime.Host)
	if err != nil {
		return nil, err
	}
	driver, err := dockerruntime.New(engine, registry, driverCfg, logger)
	if err != nil {
		return nil, fmt.Errorf("runtime config: %w", err)
	}
	if err = driver.Preflight(ctx); err != nil {
		return nil, err
	}
	if err = driver.Reconcile(ctx); err != nil {
		return nil, fmt.Errorf("reconcile the runtime with the engine: %w", err)
	}
	if err = driver.RefreshFigures(ctx); err != nil {
		return nil, err
	}
	driver.FollowFigures(context.WithoutCancel(ctx))
	rt := agents.NewRuntimeProvisioner(driver, runtimeCfg, pc, logger)
	logger.Info(ctx, "container runtime ready",
		logging.Field{Key: "engine", Value: cfg.Runtime.Host},
		logging.Field{Key: "pool_size", Value: cfg.Agents.Pool.Size},
		logging.Field{Key: "host_memory_budget_bytes", Value: driver.Figures().Budget})
	return rt, nil
}

// runtimeConfigs builds the driver's and the provisioner's configuration from the service config.
func runtimeConfigs(cfg *agentsConfig.Config, b brand.Brand) (dockerruntime.Config, agents.RuntimeConfig, error) {
	pool, err := netip.ParsePrefix(cfg.Runtime.SubnetPool)
	if err != nil {
		return dockerruntime.Config{}, agents.RuntimeConfig{}, fmt.Errorf("runtime.subnetPool: %w", err)
	}
	sm := cfg.Agents.SessionManager
	var nanoCPUs int64
	if sm.CPU != "" {
		milli, cpuErr := quantity.ParseMilli(sm.CPU)
		if cpuErr != nil {
			return dockerruntime.Config{}, agents.RuntimeConfig{}, fmt.Errorf("agents.sessionManager.cpu: %w", cpuErr)
		}
		nanoCPUs = milli * 1_000_000
	}
	skip := make([]dockerruntime.Check, 0, len(cfg.Runtime.Preflight.Skip))
	for _, s := range cfg.Runtime.Preflight.Skip {
		skip = append(skip, dockerruntime.Check(s))
	}
	mode, err := landlockmode.Parse(sm.Landlock)
	if err != nil {
		return dockerruntime.Config{}, agents.RuntimeConfig{}, err
	}
	required := landlockmode.RequiredABI
	if mode == landlockmode.BestEffort {
		required = 1
	}
	rt := cfg.Runtime
	driver := dockerruntime.Config{
		NetworkPrefix: rt.TenantNetworkPrefix, SubnetPool: pool, SubnetBits: rt.SubnetBits, TenantNetworksPath: rt.TenantNetworksPath, TenantCADir: rt.TenantCADir,
		Control: []dockerruntime.ControlAttachment{
			// keelgate-agents dials session-managers by address and holds no alias: the session-managers reach it through the proxy,
			// which injects their token, under the proxy's keelgate-agents alias.
			{Container: rt.SelfContainer, Host: 2},
			{Container: rt.ProxyContainer, Host: 3, Aliases: proxyAliases(rt)},
		},
		SessionManager: dockerruntime.Workload{
			Image: cfg.Agents.SessionManagerImage, Memory: sm.Memory.Int64(), Reservation: sm.Reservation.Int64(),
			WarmReservation: sm.WarmReservation.Int64(), NanoCPUs: nanoCPUs, PidsLimit: sm.PidsLimit, User: sm.User,
			Env: sessionManagerEnv(cfg), LaunchEnv: func() []string { return []string{brand.EnvProductName + "=" + b.ProductName()} },
			Port: agents.SessionManagerPort, WorkspaceRoot: rt.WorkspaceRoot,
			TmpSize: 256 << 20, HomeSize: 64 << 20, HomeDir: "/home/keelgate",
		},
		SandboxGRPCPort: ports.SandboxExecGRPC, SandboxReadyWait: sandboxReadyWait(cfg),
		PoolSize: int(cfg.Agents.Pool.Size), HostMemoryBudget: cfg.Agents.Scheduling.HostMemoryBudget.Bytes.Int64(),
		AutoHostMemoryBudget: cfg.Agents.Scheduling.HostMemoryBudget.Auto,
		DrainGrace:           time.Duration(cfg.Agents.Scheduling.DrainGracePeriodSecs) * time.Second,
		DeleteGrace:          30 * time.Second,
		Preflight: dockerruntime.PreflightConfig{
			Image: rt.Preflight.Image, LandlockCommand: rt.Preflight.LandlockCommand, Skip: skip,
			ProbeLandlock: landlockmode.KernelABI, RequiredLandlockABI: required,
		},
	}
	provisioner := agents.RuntimeConfig{
		SessionManagerMemory: sm.Memory.Int64(), SandboxGRPCPort: ports.SandboxExecGRPC,
		SandboxUser: sm.User, SandboxPidsLimit: sm.PidsLimit,
		GitAuthorName: cfg.Agents.SandboxGitAuthorName, GitAuthorEmail: cfg.Agents.SandboxGitAuthorEmail,
		EgressProxyURL: rt.EgressProxyURL, TenantCAVolume: rt.TenantCAVolume, SandboxMount: cfg.Agents.SandboxMount,
		HelperImage:         rt.Preflight.Image,
		SoftwareImagePrefix: cfg.Agents.SoftwareImagePrefix, SoftwareImageTag: cfg.Agents.SoftwareImageTag,
	}
	return driver, provisioner, nil
}

// sandboxReadyWait is how long a sandbox may take to serve: the longest the guardrails let a run wait, else the configured wait.
func sandboxReadyWait(cfg *agentsConfig.Config) time.Duration {
	if wait := sandboxGuardrails(cfg).ReadyWait(); wait > 0 {
		return wait
	}
	return time.Duration(cfg.Runtime.SandboxReadyWaitSecs) * time.Second
}

// sessionManagerEnv is the environment of every session-manager container. It holds no secret and no database
// credential: the session-manager reaches Postgres through keelgate-agents. The service URLs name aliases on the tenant
// network, which the enforcement proxy answers.
func sessionManagerEnv(cfg *agentsConfig.Config) []string {
	rt := cfg.Runtime
	return append(observability.TenantOTLPEnv(),
		"ANTHROPIC_BASE_URL="+rt.InferenceGatewayURL,
		"OTEL_METRICS_EXPORTER="+os.Getenv("OTEL_METRICS_EXPORTER"),
		"KEELGATE_SAMPLING_RATE="+observability.SamplingRateString(),
		// keelgate-agents URL for live event push (docs/adr/2026-05-11-agent-event-streaming-protocol.md).
		"KEELGATE_AGENTS_URL="+rt.AgentsURL,
		// Codex, OpenCode and MCP URLs.
		"KEELGATE_INFERENCE_GATEWAY_URL="+rt.InferenceGatewayURL,
		"KEELGATE_TOOL_GATEWAY_URL="+rt.ToolGatewayURL,
		"KEELGATE_SKILLS_SERVICE_URL="+rt.SkillsServiceURL,
		// Placeholder key; the enforcement proxy attributes the container by its address and injects the platform token
		// on every request. Claude Code requires a non-empty value to start in --bare mode.
		"ANTHROPIC_API_KEY=keelgate-managed",
		landlockmode.EnvVar+"="+cfg.Agents.SessionManager.Landlock,
		// The session-manager ends its drain before the engine stops the container.
		"KEELGATE_TERMINATION_GRACE_PERIOD_SECS="+strconv.FormatInt(cfg.Agents.Scheduling.DrainGracePeriodSecs, 10),
		"KEELGATE_PRESSURE_LIMIT="+strconv.FormatFloat(cfg.Agents.Scheduling.PressureLimit, 'f', -1, 64),
	)
}

// proxyAliases are the names the enforcement proxy answers to on a tenant network: the configured platform services, and
// the telemetry collector when one is configured.
func proxyAliases(rt agentsConfig.RuntimeConfig) []string {
	if observability.CollectorURL() == nil {
		return rt.ProxyAliases
	}
	return append(slices.Clone(rt.ProxyAliases), observability.CollectorAlias)
}

// landlockProbe reports whether this process's kernel can create a Landlock ruleset at the ABI that confines an agent. It
// returns the exit code: zero when it can. The preflight runs it in a throwaway container, which proves the kernel
// feature and the engine's seccomp profile together.
func landlockProbe(w io.Writer) int {
	abi := landlockmode.KernelABI()
	if abi < landlockmode.RequiredABI {
		_, _ = fmt.Fprintf(w, "landlock ABI v%d is below the required v%d\n", abi, landlockmode.RequiredABI)
		return 1
	}
	_, _ = fmt.Fprintf(w, "landlock ABI v%d\n", abi)
	return 0
}
