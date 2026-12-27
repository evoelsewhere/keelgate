package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/execauth"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/mount"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/quantity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

// SessionManagerPort is the port each session-manager container listens on. It must match
// cmd/session-manager/config/base.yaml server.port and the sessionManagerPort in internal/platform/clients/sessionmanager.
const SessionManagerPort = 8090

// sandboxExecCommand is where the base image installs sandbox-exec.
const sandboxExecCommand = "/usr/local/bin/sandbox-exec"

// sandboxExecTokenEnv carries the per-run secret sandbox-exec requires on every Execute.
const sandboxExecTokenEnv = execauth.TokenEnv

// errNoInstanceAddr is returned for an instance that has no address.
var errNoInstanceAddr = errors.New("agent instance has no address")

// runWorkspaceDir is the run's workspace path, the same in the session-manager and in its sandbox.
func runWorkspaceDir(runID string) string { return mount.RunWorkspace(runID) }

// Sandbox is a ready sandbox container: where to reach its exec server, and the per-run token that server requires.
type Sandbox struct {
	Endpoint  string `json:"endpoint"`
	ExecToken string `json:"exec_token"`
	// CanaryHost is a host the agent may reach, which the session-manager probes before handing the sandbox over.
	// Empty skips the probe.
	CanaryHost string `json:"canary_host,omitempty"`
	// Software is what the agent is told about the sandbox's tools and services, empty without any.
	Software string `json:"software,omitempty"`
	// Created reports that this call started the container. It is false for a reused live container.
	Created bool `json:"-"`
	// ID is the sandbox's container. SetupKey is the setup it was made for, and SetupRestored that its home folder
	// started as a copy of the kept one.
	ID            string `json:"-"`
	SetupKey      string `json:"-"`
	SetupRestored bool   `json:"-"`
}

// SandboxSpec is what the run's environment decides about its sandbox container.
type SandboxSpec struct {
	// EnvironmentID is empty for the built-in default environment.
	EnvironmentID string
	Environment   string
	// Image is pinned by digest. A host's cached copy always matches it.
	Image string
	Size  EnvironmentSize
	// PlaceholderEnvs names env vars set to placeholderToken, one per
	// granted apikey connection with config.placeholderEnv.
	PlaceholderEnvs []string
	// RepositoryContentOff tells the sandbox not to offer what the repositories in it hold.
	RepositoryContentOff bool
	// Software is the environment's tools and services, resolved against the catalog.
	Software software.Resolved
	// Catalog is what Software was resolved against, nil for that of the release.
	Catalog *software.Catalog
	// ServiceAuths pull the images of the team's services. They go to the engine and nowhere else.
	ServiceAuths PullAuths
	// Variables are the environment's own variables. None is a secret.
	Variables []software.Variable
	// SetupScript prepares the home folder before the agent's first command. Empty runs none.
	SetupScript string
	// Setup is the setup the sandbox belongs to, nil without a script.
	Setup *SandboxSetup
	// Access is what the environment adds to what the sandbox may reach, which keys a setup's result.
	Access environmentAccessKey
}

// SandboxSetup is the setup of one sandbox.
type SandboxSetup struct {
	Key string
	// Restore starts the home folder as a copy of the kept one.
	Restore bool
}

// RuntimeConfig holds what the provisioner needs that the agent type and the run model do not decide.
type RuntimeConfig struct {
	// SessionManagerMemory is the session-manager's hard memory limit in bytes, the scaler's fallback for memory.max.
	SessionManagerMemory int64
	SandboxGRPCPort      int
	// SandboxUser is the sandbox's non-root "uid:gid", and SandboxPidsLimit its process cap.
	SandboxUser      string
	SandboxPidsLimit int64
	// GitAuthorName and GitAuthorEmail set the git identity of the commits the agent makes in the sandbox.
	GitAuthorName  string
	GitAuthorEmail string
	// EgressProxyURL is the enforcement proxy's address on the tenant network, which a sandbox uses as HTTPS_PROXY.
	// Empty gives the sandbox no external egress setup.
	EgressProxyURL string
	// TenantCAVolume is the named volume that holds the tenant CA root (ca.crt). Empty mounts no CA.
	TenantCAVolume string
	// SandboxMount gives the sandbox a working folder, the directory of the run's workspace both containers see at
	// /workspaces/<run>/sandbox.
	SandboxMount bool
	// HelperImage creates the directories a sandbox mounts by subpath. Empty uses the sandbox image.
	HelperImage string
	// SoftwareImagePrefix and SoftwareImageTag name the images of the catalogue's tools:
	// `<prefix>software-<name>-<version>:<tag>`.
	SoftwareImagePrefix string
	SoftwareImageTag    string
}

// runtimeDriver is what the provisioner asks of the Docker driver.
type runtimeDriver interface {
	EnsureTenant(ctx context.Context, tenantID string) error
	RemoveTenant(ctx context.Context, tenantID string) error
	Tenants(ctx context.Context) ([]string, error)
	RemoveAgent(ctx context.Context, tenantID, agentTypeID string) error
	Instances(ctx context.Context, tenantID, agentTypeID string) ([]dockerruntime.Instance, error)
	Bind(ctx context.Context, tenantID, agentTypeID, configHash string, busy bool) (dockerruntime.Instance, error)
	Remove(ctx context.Context, id string, grace time.Duration) error
	SetBusy(ctx context.Context, id string, busy bool) (bool, error)
	Shrink(ctx context.Context, id string) error
	Grow(ctx context.Context, id string) error
	SizePool(ctx context.Context, tenantID string, waits int32) error
	Repair(ctx context.Context) error
	Addr(ctx context.Context, id string) (dockerruntime.Record, error)
	LiveInstance(ctx context.Context, tenantID, agentTypeID string, notReadyLimit time.Duration) (bool, error)
	ProvisionSandbox(ctx context.Context, req dockerruntime.SandboxRequest) (dockerruntime.SandboxResult, error)
	LookupSandbox(ctx context.Context, tenantID, runID, tokenEnv string, port int) (dockerruntime.SandboxResult, bool, error)
	SandboxEnvironment(ctx context.Context, tenantID, runID string) (envID string, live bool, err error)
	DeleteSandbox(ctx context.Context, tenantID, runID string) (bool, error)
	RunsWithContainer(ctx context.Context) (map[string]bool, error)
	Wait()
	PrefetchImage(ctx context.Context, ref string, auths []string)
	PrefetchImageThen(ctx context.Context, ref string, auths []string, then func(context.Context, error))
	ImageOnHost(ctx context.Context, ref string) (bool, error)
	SaveSetup(ctx context.Context, tenantID, runID, key string, maxBytes int64) (int64, error)
	RemoveSetup(ctx context.Context, key string) error
	SetupKeys(ctx context.Context) ([]string, error)
	MemoryInUse(ctx context.Context) (used, budget int64, err error)
	MemoryShortage(ctx context.Context) ([]int64, error)
	ReserveSandbox(ctx context.Context, tenantID, agentTypeID, runID string, bytes int64, ahead []dockerruntime.Ahead) error
	ReleaseSandbox(runID string)
	NoteQueuedRun(ctx context.Context, tenantID, agentTypeID string) error
	SandboxMemory(ctx context.Context) (map[string]int64, error)
	Counts(ctx context.Context) (map[dockerruntime.Kind]int, error)
	Figures() dockerruntime.Figures
	SetUsageSink(sink func(context.Context, dockerruntime.SandboxUsage))
}

// RuntimeProvisioner runs the workloads of keelgate-agents on the Docker runtime: the tenant networks and pools, the
// agent instances, the sandboxes, and each agent's policy grant. It is the one concrete type behind scalerRuntime,
// liveInstances, instanceGrower, sandboxRemover, missingProvisioner and the provisioner interface of the services.
type RuntimeProvisioner struct {
	driver runtimeDriver
	cfg    RuntimeConfig
	grants *grantManager
	logger logging.Logger
}

// NewRuntimeProvisioner builds a provisioner. policyClient may be nil: grant creation is skipped when unset.
func NewRuntimeProvisioner(driver runtimeDriver, cfg RuntimeConfig, policyClient *policyclient.Client, logger logging.Logger) *RuntimeProvisioner {
	return &RuntimeProvisioner{
		driver: driver, cfg: cfg, logger: logger,
		grants: &grantManager{policyClient: policyClient, logger: logger},
	}
}

// SetScopeResolver installs the resolver that adds the attached environments' egress and connectors to an agent's grant.
// Without it, grant reconciliation uses the agent's own scopes.
func (p *RuntimeProvisioner) SetScopeResolver(r *ScopeResolver) { p.grants.scopeResolver = r }

// SetOpenRunModels installs the source of the models that an agent's open runs use, so that the agent's grant keeps
// them until the runs end.
func (p *RuntimeProvisioner) SetOpenRunModels(runs openRunModels) { p.grants.openRuns = runs }

// EnsureTenant creates the tenant's network and starts filling its pool.
func (p *RuntimeProvisioner) EnsureTenant(ctx context.Context, tenantID string) error {
	return p.driver.EnsureTenant(ctx, tenantID)
}

// RemoveTenant removes the tenant's pool and network. It fails with dockerruntime.ErrTenantBusy while its agents run.
func (p *RuntimeProvisioner) RemoveTenant(ctx context.Context, tenantID string) error {
	return p.driver.RemoveTenant(ctx, tenantID)
}

// Tenants lists the tenants that have a network.
func (p *RuntimeProvisioner) Tenants(ctx context.Context) ([]string, error) {
	return p.driver.Tenants(ctx)
}

// ── Agent type provisioning ───────────────────────────────────────────────────

// ProvisionAgentType makes the agent's tenant ready, which creates its network and starts filling its pool, and
// reconciles the agent's policy grant.
func (p *RuntimeProvisioner) ProvisionAgentType(ctx context.Context, at AgentType) error {
	return p.provision(ctx, at)
}

// ProvisionMissing does what ProvisionAgentType does. Both are idempotent and neither rolls an instance: the scaler
// binds the agent's instances. Run start uses it.
func (p *RuntimeProvisioner) ProvisionMissing(ctx context.Context, at AgentType) error {
	return p.provision(ctx, at)
}

func (p *RuntimeProvisioner) provision(ctx context.Context, at AgentType) error {
	if err := p.driver.EnsureTenant(ctx, at.TenantID); err != nil {
		return fmt.Errorf("ensure tenant runtime: %w", err)
	}
	if err := p.grants.ensureAgentGrant(ctx, at); err != nil {
		return err
	}
	return nil
}

// EnsureAgentGrant reconciles the policy-service grant for the agent type.
func (p *RuntimeProvisioner) EnsureAgentGrant(ctx context.Context, at AgentType) error {
	return p.grants.ensureAgentGrant(ctx, at)
}

// UnknownScopes returns the scopes that the policy service would refuse the agent's grant for.
func (p *RuntimeProvisioner) UnknownScopes(ctx context.Context, at AgentType) ([]string, error) {
	return p.grants.unknownScopes(ctx, at)
}

// GetAgentBudget returns the budget currently carried by the agent's grant.
func (p *RuntimeProvisioner) GetAgentBudget(ctx context.Context, at AgentType) (*AgentBudget, error) {
	return p.grants.getAgentBudget(ctx, at)
}

// DeprovisionAgentType removes the agent's instances, which skip the drain grace because the agent is being deleted and
// its runs end with it, and the agent's grant. The first failure is returned after both ran.
func (p *RuntimeProvisioner) DeprovisionAgentType(ctx context.Context, at AgentType) error {
	err := p.driver.RemoveAgent(ctx, at.TenantID, at.ID)
	p.grants.deleteAgentGrant(ctx, at)
	return err
}

// ── Instances ─────────────────────────────────────────────────────────────────

// Instances returns the agent's bound instances.
func (p *RuntimeProvisioner) Instances(ctx context.Context, at AgentType) (agentInstances, error) {
	insts, err := p.driver.Instances(ctx, at.TenantID, at.ID)
	if err != nil {
		return agentInstances{}, fmt.Errorf("read instances of %s: %w", at.Slug, err)
	}
	out := agentInstances{MemoryLimitBytes: p.cfg.SessionManagerMemory}
	for _, i := range insts {
		if i.Finished {
			out.Finished = append(out.Finished, i.ID)
			if i.OutOfMemory {
				out.OutOfMemory = append(out.OutOfMemory, i.ID)
			}
			continue
		}
		// The registry last writes a live agent instance's row when it binds the instance.
		view := agentInstance{ID: i.ID, Ready: i.Ready, Warm: i.Warm, Config: i.ConfigHash, Busy: i.Busy, BoundAt: i.UpdatedAt}
		if i.Outdated {
			// No agent config hashes to "", so the scaler rolls the instance onto the current pool template.
			view.Config = ""
		}
		if i.Ready {
			view.IP = i.Addr.String()
		}
		out.Live = append(out.Live, view)
	}
	return out, nil
}

// BindInstance binds a ready pool instance to the agent and returns its id. A bind that places a run passes busy.
func (p *RuntimeProvisioner) BindInstance(ctx context.Context, at AgentType, busy bool) (string, error) {
	inst, err := p.driver.Bind(ctx, at.TenantID, at.ID, agentConfigHash(at), busy)
	if err != nil {
		empty := errNoPoolInstance
		switch {
		case errors.Is(err, dockerruntime.ErrTenantNoPool):
			empty = errNoPoolTenant
		case !errors.Is(err, dockerruntime.ErrNoPoolInstance):
			return "", err
		}
		if errors.Is(err, dockerruntime.ErrHostBudget) && !errors.Is(err, dockerruntime.ErrNeverFits) {
			return "", fmt.Errorf("%w for tenant %s: %w: %w", empty, at.TenantID, errHostFull, err)
		}
		return "", fmt.Errorf("%w for tenant %s", empty, at.TenantID)
	}
	return inst.ID, nil
}

// InstanceAddr returns the address of the bound instance id, ready or draining. Session-manager calls go to it.
func (p *RuntimeProvisioner) InstanceAddr(ctx context.Context, id string) (string, error) {
	rec, err := p.driver.Addr(ctx, id)
	if err != nil {
		return "", fmt.Errorf("look up instance %s: %w", id, err)
	}
	if !rec.Addr.IsValid() {
		return "", fmt.Errorf("%w: %s", errNoInstanceAddr, id)
	}
	return rec.Addr.String(), nil
}

// MarkBusy marks a live instance busy and reports whether it is live. Placement calls it under the agent lock
// before it assigns a run, after which the scaler does not remove the instance.
func (p *RuntimeProvisioner) MarkBusy(ctx context.Context, id string) (bool, error) {
	return p.driver.SetBusy(ctx, id, true)
}

// ClearBusy clears the busy mark.
func (p *RuntimeProvisioner) ClearBusy(ctx context.Context, id string) error {
	_, err := p.driver.SetBusy(ctx, id, false)
	return err
}

// RemoveInstance drains and removes an instance with the configured drain grace.
func (p *RuntimeProvisioner) RemoveInstance(ctx context.Context, id string) error {
	return p.driver.Remove(ctx, id, 0)
}

// Shrink sets an instance's memory reservation to the warm size.
func (p *RuntimeProvisioner) Shrink(ctx context.Context, id string) error {
	return p.driver.Shrink(ctx, id)
}

// Grow sets an instance's memory reservation to the full size. The engine applies it at once, so a run can start right after.
func (p *RuntimeProvisioner) Grow(ctx context.Context, id string) error {
	return p.driver.Grow(ctx, id)
}

// SizePool sets the tenant pool to its configured size plus the cold waits.
func (p *RuntimeProvisioner) SizePool(ctx context.Context, tenantID string, waits int32) error {
	return p.driver.SizePool(ctx, tenantID, waits)
}

// SandboxMemory is the memory each run's sandbox holds of the host memory budget, by run id.
func (p *RuntimeProvisioner) SandboxMemory(ctx context.Context) (map[string]int64, error) {
	return p.driver.SandboxMemory(ctx)
}

// MemoryShortage is how many bytes of the host memory budget must become free for the first waiting run or sandbox, for the
// first two, and so on. It is empty when none misses memory.
func (p *RuntimeProvisioner) MemoryShortage(ctx context.Context) ([]int64, error) {
	return p.driver.MemoryShortage(ctx)
}

// ReserveSandbox keeps host memory for the sandbox the run will ask for. It fails with errHostFull while the host has none
// beside what the runs ahead of it in line come first for.
func (p *RuntimeProvisioner) ReserveSandbox(ctx context.Context, at AgentType, runID string, bytes int64, ahead []dockerruntime.Ahead) error {
	err := p.driver.ReserveSandbox(ctx, at.TenantID, at.ID, runID, bytes, ahead)
	if errors.Is(err, dockerruntime.ErrHostBudget) {
		return fmt.Errorf("%w: %w: %w", errNoReadyInstance, errHostFull, err)
	}
	return err
}

// ReleaseSandbox gives back what ReserveSandbox keeps for a run that did not start.
func (p *RuntimeProvisioner) ReleaseSandbox(runID string) { p.driver.ReleaseSandbox(runID) }

// NoteQueuedRun records that a run of the agent waits for one more instance.
func (p *RuntimeProvisioner) NoteQueuedRun(ctx context.Context, at AgentType) error {
	return p.driver.NoteQueuedRun(ctx, at.TenantID, at.ID)
}

// Repair retries failed removals and attaches missing control containers.
func (p *RuntimeProvisioner) Repair(ctx context.Context) error { return p.driver.Repair(ctx) }

// LiveInstance reports whether the agent has an instance coming up or ready, or whether the tenant pool has one a bind can
// take. An instance that keeps failing to serve is not coming up.
func (p *RuntimeProvisioner) LiveInstance(ctx context.Context, at AgentType, notReadyLimit time.Duration) (bool, error) {
	return p.driver.LiveInstance(ctx, at.TenantID, at.ID, notReadyLimit)
}

// resizeRefused reports whether the engine refused a resize for good, such as a rootless engine without the memory
// controller. A retry on the next pass would fail the same way.
func resizeRefused(err error) bool { return errors.Is(err, dockerruntime.ErrResizeRefused) }

// ── Sandboxes ─────────────────────────────────────────────────────────────────

// ProvisionSandbox creates the run's sandbox on the tenant network and waits until sandbox-exec serves. It returns where
// to reach the exec server and the per-run token that server requires on every call; a caller holding only the endpoint
// cannot execute anything. The caller (session-manager) writes both into the run's workspace.
//
// run.InstanceID is the session-manager instance that hosts the run. The sandbox mounts that instance's workspace volume
// scoped to the run's directories, so a sandbox only ever sees its own run (https://github.com/evoelsewhere/keelgate/issues/134).
func (p *RuntimeProvisioner) ProvisionSandbox(ctx context.Context, run Run, agentTypeSlug string, spec SandboxSpec) (Sandbox, error) {
	token, err := newSandboxExecToken()
	if err != nil {
		return Sandbox{}, fmt.Errorf("mint sandbox exec token: %w", err)
	}
	memory, err := quantity.Parse(spec.Size.Memory)
	if err != nil {
		return Sandbox{}, fmt.Errorf("%w: size.memory %q: %w", errSandboxSize, spec.Size.Memory, err)
	}
	milli, err := quantity.ParseMilli(spec.Size.CPU)
	if err != nil {
		return Sandbox{}, fmt.Errorf("%w: size.cpu %q: %w", errSandboxSize, spec.Size.CPU, err)
	}
	disk, err := quantity.Parse(spec.Size.Disk)
	if err != nil {
		return Sandbox{}, fmt.Errorf("%w: size.disk %q: %w", errSandboxSize, spec.Size.Disk, err)
	}
	workspace := runWorkspaceDir(run.ID)
	plan := mount.ForSandbox(run.ID, run.TenantID, p.cfg.TenantCAVolume != "", p.cfg.SandboxMount)
	req := dockerruntime.SandboxRequest{
		TenantID: run.TenantID, AgentTypeID: run.AgentTypeID, AgentTypeSlug: agentTypeSlug, RunID: run.ID, HostInstance: run.InstanceID,
		EnvironmentID: spec.EnvironmentID, Environment: spec.Environment, Image: spec.Image,
		Command: []string{sandboxExecCommand}, Env: sandboxEnv(p.cfg, spec, workspace, token),
		Memory: memory, Disk: disk, NanoCPUs: milli * 1_000_000, PidsLimit: p.cfg.SandboxPidsLimit, User: p.cfg.SandboxUser,
		Port: p.cfg.SandboxGRPCPort, TokenEnv: sandboxExecTokenEnv, TenantCAVolume: p.cfg.TenantCAVolume, DirsImage: p.cfg.HelperImage,
		EnsureDirs: map[dockerruntime.MountSource][]string{},
	}
	for source, dirs := range plan.Dirs {
		req.EnsureDirs[driverSource(source)] = dirs
	}
	for _, e := range plan.Entries {
		req.Mounts = append(req.Mounts, dockerruntime.SandboxMount{
			Source: driverSource(e.Source), Subpath: e.Subpath, Target: e.Target, ReadOnly: e.ReadOnly, TmpfsSize: e.Size,
		})
	}
	if strings.TrimSpace(spec.SetupScript) != "" {
		keepHomeAtOnePath(&req)
	}
	if spec.Setup != nil {
		req.Setup = &dockerruntime.SetupRequest{Key: spec.Setup.Key, Restore: spec.Setup.Restore}
	}
	if err = p.addSoftware(&req, spec); err != nil {
		return Sandbox{}, err
	}
	res, err := p.driver.ProvisionSandbox(ctx, req)
	if err != nil {
		// A replacement after an out-of-memory exit is running, and the caller is told why it was replaced. Its next call
		// reuses the replacement.
		return Sandbox{}, mapSandboxError(err, workspace)
	}
	return Sandbox{
		Endpoint: res.Endpoint, ExecToken: res.ExecToken, Created: res.Created, Software: softwareGuide(spec, res),
		ID: res.ID, SetupKey: res.SetupKey, SetupRestored: res.SetupRestored,
	}, nil
}

// keepHomeAtOnePath makes the sandbox's home folder the same path in every run. A setup's result is copied from one
// run into another, and much of what a script installs, such as a Python environment, holds the path it was made at.
// The folder stays mounted at the run's own path too.
func keepHomeAtOnePath(req *dockerruntime.SandboxRequest) {
	home := ""
	for _, m := range req.Mounts {
		if m.Source == dockerruntime.SourceLocal && m.Target != "/tmp" {
			home = m.Subpath
		}
	}
	req.Mounts = slices.DeleteFunc(req.Mounts, func(m dockerruntime.SandboxMount) bool { return m.Target == mount.ImageHome })
	req.Mounts = append(req.Mounts, dockerruntime.SandboxMount{Source: dockerruntime.SourceLocal, Subpath: home, Target: mount.ImageHome})
	req.Env = append(req.Env, runfs.HomeVariable+"="+mount.ImageHome)
}

// SaveSetup keeps the home folder of the run's sandbox. See dockerruntime.Driver.SaveSetup.
func (p *RuntimeProvisioner) SaveSetup(ctx context.Context, runID, tenantID, key string, maxBytes int64) (int64, error) {
	return p.driver.SaveSetup(ctx, tenantID, runID, key, maxBytes)
}

// RemoveSetup removes a kept home folder.
func (p *RuntimeProvisioner) RemoveSetup(ctx context.Context, key string) error {
	return p.driver.RemoveSetup(ctx, key)
}

// SetupKeys lists the keys that have a kept home folder.
func (p *RuntimeProvisioner) SetupKeys(ctx context.Context) ([]string, error) {
	return p.driver.SetupKeys(ctx)
}

// PrefetchImage pulls a sandbox image to the host in the background. See dockerruntime.Driver.PrefetchImage.
func (p *RuntimeProvisioner) PrefetchImage(ctx context.Context, ref string, auths []string) {
	p.driver.PrefetchImage(ctx, ref, auths)
}

// PrefetchImageThen is PrefetchImage with a call of then when the pull ends.
func (p *RuntimeProvisioner) PrefetchImageThen(ctx context.Context, ref string, auths []string, then func(context.Context, error)) {
	p.driver.PrefetchImageThen(ctx, ref, auths, then)
}

// ImageOnHost reports whether the host holds the image.
func (p *RuntimeProvisioner) ImageOnHost(ctx context.Context, ref string) (bool, error) {
	return p.driver.ImageOnHost(ctx, ref)
}

// driverSource maps a mount plan source to the driver's.
func driverSource(s mount.Source) dockerruntime.MountSource {
	switch s {
	case mount.Workspace:
		return dockerruntime.SourceWorkspace
	case mount.Local:
		return dockerruntime.SourceLocal
	case mount.TenantCA:
		return dockerruntime.SourceTenantCA
	}
	return dockerruntime.SourceTmpfs
}

// LookupSandbox returns the run's sandbox as its container describes it, and whether one exists. It creates nothing.
// The container is the durable record: it carries the exec token in its environment and the endpoint in its network
// settings, and it outlives both the session-manager's memory and anything the agent can delete from its workspace.
func (p *RuntimeProvisioner) LookupSandbox(ctx context.Context, runID, tenantID string) (Sandbox, bool, error) {
	res, found, err := p.driver.LookupSandbox(ctx, tenantID, runID, sandboxExecTokenEnv, p.cfg.SandboxGRPCPort)
	if err != nil || !found {
		return Sandbox{}, false, mapSandboxError(err, runWorkspaceDir(runID))
	}
	return Sandbox{Endpoint: res.Endpoint, ExecToken: res.ExecToken, ID: res.ID, SetupKey: res.SetupKey}, true, nil
}

// SandboxEnvironment returns the environment ID the run's live sandbox was built for.
func (p *RuntimeProvisioner) SandboxEnvironment(ctx context.Context, runID, tenantID string) (string, bool, error) {
	return p.driver.SandboxEnvironment(ctx, tenantID, runID)
}

// DeleteSandbox removes the run's sandbox container and its volume. A missing sandbox is silently ignored. It reports
// whether there was one.
func (p *RuntimeProvisioner) DeleteSandbox(ctx context.Context, runID, tenantID string) (bool, error) {
	return p.driver.DeleteSandbox(ctx, tenantID, runID)
}

// RunsWithContainer returns the runs that a container on the host belongs to, a stopped one included.
func (p *RuntimeProvisioner) RunsWithContainer(ctx context.Context) (map[string]bool, error) {
	return p.driver.RunsWithContainer(ctx)
}

// Wait blocks until the runtime's background pool fills and removals have finished. keelgate-agents calls it at
// shutdown, after the scheduler stopped, so a removal in flight is not cut off.
func (p *RuntimeProvisioner) Wait() { p.driver.Wait() }

// Server is what the server can give sandboxes, from the figures the driver last read. It never calls the engine.
func (p *RuntimeProvisioner) Server() ServerFigures {
	f := p.driver.Figures()
	budget := f.Budget
	if budget <= 0 {
		// Without a budget nothing is refused, and sizes still follow the engine.
		budget = dockerruntime.AutoBudget(f.MemoryBytes)
	}
	return ServerFigures{
		CPUs: f.CPUs, Memory: f.MemoryBytes, AgentMemory: budget, Used: f.Used,
		AgentContainer: p.cfg.SessionManagerMemory, DiskLimit: string(f.DiskLimit),
		Holdings: f.Holdings, ReadAt: f.ReadAt,
	}
}
