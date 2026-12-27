package dockerruntime

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// Labels a sandbox container carries, besides the driver's own.
const (
	LabelEnvironment   = "keelgate.environment"
	LabelEnvironmentID = "keelgate.environment-id"
	// LabelHost is the id of the session-manager container whose workspace volume the sandbox shares.
	LabelHost = "keelgate.host"
)

// Sandbox errors.
var (
	// ErrSandboxUnusable reports a sandbox container that exists but cannot serve its run.
	ErrSandboxUnusable = errors.New("sandbox container unusable")
	// ErrEnvironmentMismatch reports a live sandbox built for another environment than the one asked for.
	ErrEnvironmentMismatch = errors.New("sandbox runs another environment")
	// ErrHostMismatch refuses a sandbox request whose session-manager belongs to another tenant or does not exist.
	ErrHostMismatch = errors.New("the run's session-manager is not an instance of the tenant")
)

// OutOfMemoryError reports a sandbox replaced because its sandbox-exec ran out of memory at a limit the
// replacement does not raise. The replacement is running.
type OutOfMemoryError struct{ Limit int64 }

func (e *OutOfMemoryError) Error() string {
	return fmt.Sprintf("the sandbox ran out of memory at its %d MiB limit and was restarted", e.Limit>>20)
}

// MountSource names the volume a sandbox mount reads from. The driver resolves it to a named volume.
type MountSource string

// Mount sources of a sandbox.
const (
	// SourceWorkspace is the workspace volume of the session-manager that hosts the run. The mount's subpath scopes it
	// to the run's own directories, so a sandbox never sees a sibling run.
	SourceWorkspace MountSource = "workspace"
	// SourceLocal is the sandbox's own volume, `kg-sbx-<run>`.
	SourceLocal MountSource = "local"
	// SourceTenantCA is the named volume that holds the tenant CA root, which the sandbox reads.
	SourceTenantCA MountSource = "tenant-ca"
	// SourceTmpfs is a tmpfs with no volume behind it.
	SourceTmpfs MountSource = "tmpfs"
)

// SandboxMount is one mount of the sandbox container.
type SandboxMount struct {
	Source    MountSource
	Subpath   string
	Target    string
	ReadOnly  bool
	TmpfsSize int64
}

// SandboxRequest is one sandbox container to provision for a run.
type SandboxRequest struct {
	TenantID      string
	AgentTypeSlug string
	RunID         string
	// HostInstance is the id of the session-manager container the run lives on.
	HostInstance string
	// AgentTypeID is the agent type the run belongs to, which the registry records for the sandbox.
	AgentTypeID   string
	EnvironmentID string
	Environment   string
	Image         string
	Command       []string
	Env           []string
	Mounts        []SandboxMount
	// EnsureDirs lists the directories that must exist in a volume before a mount takes a subpath of it.
	EnsureDirs map[MountSource][]string
	Memory     int64
	// Disk limits the run's sandbox volume in bytes, where the engine can limit a volume. Zero is no limit.
	Disk      int64
	NanoCPUs  int64
	PidsLimit int64
	User      string
	Port      int
	// TokenEnv names the environment variable that carries the run's exec token.
	TokenEnv string
	// TenantCAVolume names the volume SourceTenantCA reads. Empty drops such mounts.
	TenantCAVolume string
	// DirsImage creates EnsureDirs in a throwaway container, and waits for the services. Empty uses Image. Services
	// need bash in it.
	DirsImage string
	// Services run beside the sandbox, and Tools are mounted into it.
	Services []ServiceSpec
	Tools    []ToolSpec
	// PasswordEnv names the variable of Env that holds the sandbox's password, which its services take.
	PasswordEnv string
	// Software is recorded on the sandbox and returned with it, so that a reused sandbox is described as it was built.
	Software string
	// Setup is the setup the sandbox belongs to. Nil has none.
	Setup *SetupRequest
}

// helperImage runs the throwaway containers of the request.
func (r SandboxRequest) helperImage() string {
	if r.DirsImage != "" {
		return r.DirsImage
	}
	return r.Image
}

// SandboxResult is a ready sandbox.
type SandboxResult struct {
	// Addr is where sandbox-exec listens, "ip:port".
	Endpoint  string
	ExecToken string
	// Created reports that this call started the container. A reused live container leaves it false.
	Created bool
	ID      string
	// Password and Software are those of the sandbox's container, which may be older than the request.
	Password string
	Software string
	// Problems names the services that do not run or were started again.
	Problems []ServiceProblem
	// SetupKey is the setup the sandbox's container was created for, and SetupRestored that its home folder started
	// as a copy of the kept one.
	SetupKey      string
	SetupRestored bool
}

// ProvisionSandbox creates the run's sandbox on the tenant network and waits until sandbox-exec serves. A live
// sandbox of the run is reused, a dead one is replaced, and one that ran out of memory is replaced and reported.
func (d *Driver) ProvisionSandbox(ctx context.Context, req SandboxRequest) (SandboxResult, error) {
	ctx, span := tracer.Start(observability.WithRun(observability.WithTenant(ctx, req.TenantID), req.RunID), "dockerruntime.Driver.ProvisionSandbox")
	defer span.End()

	res, err := d.provisionSandbox(ctx, req)
	if err != nil {
		observability.RecordFailure(span, err, errSpanSandbox)
	}
	return res, err
}

func (d *Driver) provisionSandbox(ctx context.Context, req SandboxRequest) (SandboxResult, error) {
	host, err := d.reg.Get(ctx, req.HostInstance)
	if err != nil || host.TenantID != req.TenantID {
		return SandboxResult{}, fmt.Errorf("%w: %s", ErrHostMismatch, req.HostInstance)
	}
	hostInfo, err := d.engine.InspectContainer(ctx, req.HostInstance)
	if err != nil {
		return SandboxResult{}, fmt.Errorf("inspect the run's session-manager %s: %w", req.HostInstance, err)
	}
	name := SandboxContainerName(req.RunID)

	var oom *OutOfMemoryError
	existing, err := d.engine.InspectContainer(ctx, name)
	switch {
	case errors.Is(err, ErrNotFound):
	case err != nil:
		return SandboxResult{}, fmt.Errorf("inspect sandbox %s: %w", name, err)
	case sandboxLive(existing):
		return d.reuseSandbox(ctx, req, existing)
	default:
		// A dead sandbox is replaced. The same size would run out of memory again, so the caller is told.
		if existing.OOMKilled && existing.Memory > 0 && req.Memory <= existing.Memory {
			oom = &OutOfMemoryError{Limit: existing.Memory}
		}
		if _, err = d.removeSandbox(ctx, req.TenantID, req.RunID, existing); err != nil {
			return SandboxResult{}, err
		}
	}

	if err = d.pullImages(ctx, softwareImages(req)); err != nil {
		return SandboxResult{}, err
	}
	res, err := d.launchSandbox(ctx, req, hostInfo)
	if err != nil {
		return SandboxResult{}, err
	}
	if oom != nil {
		return res, oom
	}
	return res, nil
}

// launchSandbox creates the run's sandbox beside its session-manager and waits for it to serve.
func (d *Driver) launchSandbox(ctx context.Context, req SandboxRequest, hostInfo ContainerInfo) (SandboxResult, error) {
	rec, err := d.createSandbox(ctx, req, hostInfo)
	if err != nil {
		return SandboxResult{}, err
	}
	d.logger.Info(ctx, "sandbox container created, waiting for ready",
		logging.Field{Key: "run_id", Value: req.RunID}, logging.Field{Key: "instance", Value: rec.ID})
	if err = d.waitReady(ctx, rec, req.Port, d.cfg.sandboxReadyWait()); err != nil {
		return SandboxResult{}, fmt.Errorf("wait for sandbox ready (run %s): %w", req.RunID, err)
	}
	if err = d.reg.SetState(ctx, rec.ID, StateReady); err != nil {
		return SandboxResult{}, fmt.Errorf("mark sandbox ready: %w", err)
	}
	live, err := d.engine.InspectContainer(ctx, rec.ID)
	if err != nil {
		return SandboxResult{}, fmt.Errorf("inspect sandbox %s: %w", rec.ID, err)
	}
	res, err := d.sandboxResult(live, req, true)
	if err != nil {
		return SandboxResult{}, err
	}
	if len(req.Services) > 0 {
		res.Problems = d.runServices(ctx, d.sandboxNet(req, live, rec.Addr, true), req.Services)
		if err = ctx.Err(); err != nil {
			return SandboxResult{}, fmt.Errorf("start the services (run %s): %w", req.RunID, err)
		}
	}
	return res, nil
}

// softwareImages are the images of the request's services and tools, with the credentials to pull each.
func softwareImages(req SandboxRequest) map[string][]string {
	images := map[string][]string{}
	for _, s := range req.Services {
		images[s.Image] = s.Auths
	}
	for _, t := range req.Tools {
		images[t.Image] = nil
	}
	return images
}

func (d *Driver) sandboxNet(req SandboxRequest, sandbox ContainerInfo, addr netip.Addr, fresh bool) sandboxNet {
	image := req.helperImage()
	return sandboxNet{
		tenantID: req.TenantID, runID: req.RunID, sandbox: sandbox, addr: addr, probeImage: image, user: req.User,
		password: envValue(sandbox.Env, req.PasswordEnv), nanoCPUs: req.NanoCPUs, port: req.Port, fresh: fresh, disk: req.Disk,
	}
}

// createSandbox creates the directories the sandbox mounts and then its container, on the run's volume.
func (d *Driver) createSandbox(ctx context.Context, req SandboxRequest, hostInfo ContainerInfo) (Record, error) {
	// Held from before prepareDirs creates the volume until the sandbox's container mounts it.
	d.volumeUse.RLock()
	defer d.volumeUse.RUnlock()
	if err := d.prepareDirs(ctx, req, hostInfo.Name); err != nil {
		return Record{}, err
	}
	spec := d.sandboxSpec(req, hostInfo.Name)
	tools, err := d.toolMounts(ctx, req.Tools)
	if err != nil {
		return Record{}, err
	}
	spec.Mounts = append(spec.Mounts, tools...)
	plan := launchPlan{
		kind: KindSandbox, tenantID: req.TenantID, agentTypeID: req.AgentTypeID, runID: req.RunID, spec: spec,
		beside:  serviceMemory(req.Services),
		volumes: []string{SandboxVolume(req.RunID)}, volumeSize: req.Disk, volumeLabel: map[string]string{LabelManaged: "true", LabelTenant: req.TenantID, LabelRun: req.RunID},
		port: req.Port,
	}
	if req.Setup != nil && req.Setup.Restore {
		restored, restoreErr := d.restoreWithRoom(ctx, req, plan)
		if restoreErr != nil {
			d.dropVolumes(ctx, plan.volumes)
			return Record{}, restoreErr
		}
		if restored {
			spec.Labels[LabelSetupRestored] = "true"
		}
	}
	return d.launch(ctx, plan)
}

// restoreWithRoom is restoreSetup for a sandbox the host has memory for. One that waits for memory is tried again every
// few seconds, and would copy the folder each time.
func (d *Driver) restoreWithRoom(ctx context.Context, req SandboxRequest, plan launchPlan) (bool, error) {
	d.budgetMu.Lock()
	err := d.takeRoom(ctx, plan)
	d.budgetMu.Unlock()
	if err != nil {
		return false, err
	}
	return d.restoreSetup(ctx, req)
}

// reuseSandbox returns a live sandbox of the run after it checks its environment and waits for it to serve.
func (d *Driver) reuseSandbox(ctx context.Context, req SandboxRequest, existing ContainerInfo) (SandboxResult, error) {
	if existing.Labels[LabelEnvironmentID] != req.EnvironmentID {
		return SandboxResult{}, fmt.Errorf("%w", ErrEnvironmentMismatch)
	}
	rec := Record{ID: existing.ID, TenantID: req.TenantID, Kind: KindSandbox, RunID: req.RunID}
	if a, ok := existing.Addrs[d.NetworkName(req.TenantID)]; ok {
		rec.Addr = a
	}
	if err := d.waitReady(ctx, rec, req.Port, d.cfg.sandboxReadyWait()); err != nil {
		return SandboxResult{}, fmt.Errorf("wait for sandbox ready (run %s): %w", req.RunID, err)
	}
	if err := d.markServing(ctx, existing.ID); err != nil {
		return SandboxResult{}, err
	}
	res, err := d.sandboxResult(existing, req, false)
	if err != nil {
		return SandboxResult{}, err
	}
	services := recordedServices(existing.Labels[LabelServices], req.Services)
	if len(services) > 0 {
		if err = d.pullImages(ctx, softwareImages(SandboxRequest{Services: services})); err != nil {
			return SandboxResult{}, err
		}
		res.Problems = d.runServices(ctx, d.sandboxNet(req, existing, rec.Addr, false), services)
		if err = ctx.Err(); err != nil {
			return SandboxResult{}, fmt.Errorf("start the services (run %s): %w", req.RunID, err)
		}
	}
	return res, nil
}

// markServing marks a sandbox ready that serves only after its launch gave up on it. The egress gateway refuses one that
// is still creating, and Reconcile removes it.
func (d *Driver) markServing(ctx context.Context, id string) error {
	rec, err := d.reg.Get(ctx, id)
	if errors.Is(err, ErrNoRecord) || err == nil && rec.State != StateCreating {
		return nil
	}
	if err == nil {
		err = d.reg.SetState(ctx, id, StateReady)
	}
	if err != nil {
		return fmt.Errorf("mark sandbox ready: %w", err)
	}
	return nil
}

// sandboxLive reports a sandbox container that runs.
func sandboxLive(info ContainerInfo) bool {
	return info.Running && !stopped(info) && info.Status != "removing"
}

// sandboxResult builds the endpoint and the exec token from the container. The token is read off the container,
// not the request: a reused container holds the token it was created with.
func (d *Driver) sandboxResult(info ContainerInfo, req SandboxRequest, created bool) (SandboxResult, error) {
	addr, ok := info.Addrs[d.NetworkName(req.TenantID)]
	if !ok {
		return SandboxResult{}, fmt.Errorf("%w: sandbox %s has no address yet", ErrSandboxUnusable, info.ID)
	}
	token := envValue(info.Env, req.TokenEnv)
	if token == "" {
		return SandboxResult{}, fmt.Errorf("%w: sandbox %s carries no %s", ErrSandboxUnusable, info.ID, req.TokenEnv)
	}
	return SandboxResult{
		Endpoint: fmt.Sprintf("%s:%d", addr, req.Port), ExecToken: token, Created: created, ID: info.ID,
		Password: envValue(info.Env, req.PasswordEnv), Software: info.Labels[LabelSoftware],
		SetupKey: info.Labels[LabelSetup], SetupRestored: info.Labels[LabelSetupRestored] == "true",
	}, nil
}

// envValue returns the value of name in a KEY=value list.
func envValue(env []string, name string) string {
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, name+"="); ok {
			return v
		}
	}
	return ""
}

// sandboxSpec is the hardened sandbox container: non-root, default seccomp, no-new-privileges, every capability
// dropped, which includes NET_RAW and NET_ADMIN, so the container can neither forge a source address nor rewrite
// its interface, and a read-only root with scratch tmpfs mounts for the tools that ignore HOME and TMPDIR.
func (d *Driver) sandboxSpec(req SandboxRequest, hostName string) ContainerSpec {
	var mounts []Mount
	for _, m := range req.Mounts {
		out := Mount{Target: m.Target, Subpath: m.Subpath, ReadOnly: m.ReadOnly}
		switch m.Source {
		case SourceWorkspace:
			out.Volume = workspaceVolume(hostName)
		case SourceLocal:
			out.Volume = SandboxVolume(req.RunID)
		case SourceTenantCA:
			if req.TenantCAVolume == "" {
				continue
			}
			out.Volume = req.TenantCAVolume
		case SourceTmpfs:
			out.Tmpfs, out.TmpfsSize, out.TmpfsMode = true, m.TmpfsSize, 0o1777
		}
		mounts = append(mounts, out)
	}
	labels := map[string]string{
		LabelAgent: req.AgentTypeSlug, LabelEnvironment: req.Environment,
		LabelEnvironmentID: req.EnvironmentID, LabelHost: req.HostInstance,
	}
	if len(req.Services) > 0 {
		labels[LabelServices] = serviceRecord(req.Services)
	}
	if req.Software != "" {
		labels[LabelSoftware] = req.Software
	}
	if req.Setup != nil {
		labels[LabelSetup] = req.Setup.Key
	}
	return ContainerSpec{
		Name: SandboxContainerName(req.RunID), Image: req.Image, Command: req.Command, Env: req.Env, User: req.User,
		Labels: labels, Mounts: mounts, Memory: req.Memory, MemoryReservation: req.Memory, NanoCPUs: req.NanoCPUs, PidsLimit: req.PidsLimit,
		ReadOnlyRootfs: true, CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges"}, Init: true,
		StopTimeout: 10 * time.Second, LogBytes: instanceLogBytes,
	}
}

// sandboxStopGrace is how long a sandbox gets to stop before it is killed.
const sandboxStopGrace = 10 * time.Second

// dirsRoot is where prepareDirs mounts a volume. The platform images hold this directory, owned by the unprivileged user,
// and the engine gives a new volume the owner of the directory it is mounted over. Elsewhere the volume would belong to root.
const dirsRoot = "/workspaces"

// prepareDirs creates the directories a subpath mount needs. The engine refuses a subpath that does not exist, and
// the session-manager creates only the run's workspace, so a throwaway container creates the rest.
func (d *Driver) prepareDirs(ctx context.Context, req SandboxRequest, hostName string) error {
	image := req.helperImage()
	if err := d.engine.EnsureImage(ctx, image); err != nil {
		return fmt.Errorf("image %s: %w", image, err)
	}
	for _, source := range []MountSource{SourceWorkspace, SourceLocal} {
		dirs := req.EnsureDirs[source]
		if len(dirs) == 0 {
			continue
		}
		volume := workspaceVolume(hostName)
		if source == SourceLocal {
			volume = SandboxVolume(req.RunID)
			if err := d.ensureVolume(ctx, volume, map[string]string{LabelManaged: "true", LabelTenant: req.TenantID, LabelRun: req.RunID}, req.Disk); err != nil {
				return fmt.Errorf("create volume %s: %w", volume, err)
			}
		}
		script := "set -e; for d in \"$@\"; do mkdir -p \"$0/$d\"; done"
		res, err := d.engine.RunOnce(ctx, ContainerSpec{
			Name: "kg-dirs-" + req.RunID + "-" + string(source), Image: image, User: req.User,
			Entrypoint: []string{"/bin/sh", "-c", script, dirsRoot}, Command: dirs,
			Mounts:         []Mount{{Volume: volume, Target: dirsRoot}},
			Memory:         64 << 20,
			ReadOnlyRootfs: true, CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges"},
			Labels: map[string]string{LabelManaged: "true", LabelTenant: req.TenantID, LabelRun: req.RunID},
			// The helper joins the tenant network's neighbor, none: it needs no network.
			Remove: true,
		})
		if err != nil {
			return fmt.Errorf("prepare %s directories: %w", source, err)
		}
		if res.ExitCode != 0 {
			return fmt.Errorf("prepare %s directories: exit %d: %s", source, res.ExitCode, strings.TrimSpace(res.Output))
		}
	}
	return nil
}

// removeSandbox removes the run's sandbox: each of its rows with the row's container, and info's container when no row
// names it. The volume goes with it. It reports whether there was anything to remove.
func (d *Driver) removeSandbox(ctx context.Context, tenantID, runID string, info ContainerInfo) (bool, error) {
	recs, err := d.reg.List(ctx, tenantID)
	if err != nil {
		return false, fmt.Errorf("list instances: %w", err)
	}
	removed, recorded := false, false
	for _, r := range recs {
		if r.Kind != KindSandbox || r.RunID != runID {
			continue
		}
		if err = d.removeNow(ctx, r, sandboxStopGrace); err != nil {
			return false, fmt.Errorf("remove sandbox %s: %w", r.ID, err)
		}
		removed, recorded = true, recorded || r.ID == info.ID
	}
	if recorded || info.ID == "" {
		return removed, nil
	}
	// A container without a row: remove it directly.
	d.recordUsage(ctx, info)
	defer d.lockRun(runID)()
	if err = d.removeServices(ctx, tenantID, runID); err != nil {
		return false, err
	}
	if err = d.engine.RemoveContainer(ctx, info.ID); err != nil && !errors.Is(err, ErrNotFound) {
		return false, fmt.Errorf("remove sandbox %s: %w", info.ID, err)
	}
	d.dropVolumes(ctx, []string{SandboxVolume(runID)})
	return true, nil
}

// sandboxContainer finds the run's sandbox container, or reports there is none.
func (d *Driver) sandboxContainer(ctx context.Context, tenantID, runID string) (ContainerInfo, bool, error) {
	infos, err := d.engine.ListContainers(ctx, map[string]string{LabelManaged: "true", LabelTenant: tenantID, LabelKind: string(KindSandbox), LabelRun: runID})
	if err != nil {
		return ContainerInfo{}, false, fmt.Errorf("list sandboxes: %w", err)
	}
	if len(infos) == 0 {
		return ContainerInfo{}, false, nil
	}
	info, err := d.engine.InspectContainer(ctx, infos[0].ID)
	if errors.Is(err, ErrNotFound) {
		return ContainerInfo{}, false, nil
	}
	if err != nil {
		return ContainerInfo{}, false, fmt.Errorf("inspect sandbox %s: %w", infos[0].ID, err)
	}
	return info, true, nil
}

// LookupSandbox returns the run's sandbox as its container describes it, and whether one exists. It creates nothing.
// A container that exists but cannot be used is an error, not an absent sandbox: an absent sandbox tells keelgate-shell
// that the run never had one.
func (d *Driver) LookupSandbox(ctx context.Context, tenantID, runID, tokenEnv string, port int) (SandboxResult, bool, error) {
	ctx, span := tracer.Start(observability.WithTenant(ctx, tenantID), "dockerruntime.Driver.LookupSandbox", trace.WithAttributes())
	defer span.End()
	info, found, err := d.sandboxContainer(ctx, tenantID, runID)
	if err != nil || !found {
		return SandboxResult{}, false, err
	}
	if !sandboxLive(info) {
		return SandboxResult{}, false, fmt.Errorf("%w: sandbox %s is not running", ErrSandboxUnusable, info.ID)
	}
	res, err := d.sandboxResult(info, SandboxRequest{TenantID: tenantID, TokenEnv: tokenEnv, Port: port}, false)
	if err != nil {
		return SandboxResult{}, false, err
	}
	return res, true, nil
}

// SandboxEnvironment returns the environment id the run's live sandbox was built for.
func (d *Driver) SandboxEnvironment(ctx context.Context, tenantID, runID string) (envID string, live bool, err error) {
	info, found, err := d.sandboxContainer(ctx, tenantID, runID)
	if err != nil || !found || !sandboxLive(info) {
		return "", false, err
	}
	return info.Labels[LabelEnvironmentID], true, nil
}

// DeleteSandbox removes the run's sandbox, its row and its volume, a row whose container is gone included. It reports
// whether there was a sandbox, and fails when one could not be removed.
func (d *Driver) DeleteSandbox(ctx context.Context, tenantID, runID string) (bool, error) {
	d.served(sandboxWaiter(runID))
	d.served(runWaiter(runID))
	d.ReleaseSandbox(runID)
	info, found, err := d.sandboxContainer(ctx, tenantID, runID)
	if err != nil {
		return false, err
	}
	if found {
		d.logger.Info(ctx, "deleting sandbox container", logging.Field{Key: "run_id", Value: runID}, logging.Field{Key: "instance", Value: info.ID})
	}
	removed, err := d.removeSandbox(ctx, tenantID, runID, info)
	if err != nil || removed {
		return removed, err
	}
	// A sandbox removed by hand leaves its services.
	defer d.lockRun(runID)()
	return false, d.removeServices(ctx, tenantID, runID)
}

// RunsWithContainer returns the runs that a container of the runtime belongs to: a sandbox, one of its services, or the
// throwaway container that prepares its folders. A stopped container counts.
func (d *Driver) RunsWithContainer(ctx context.Context) (map[string]bool, error) {
	infos, err := d.engine.ListContainers(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		return nil, fmt.Errorf("list the containers of runs: %w", err)
	}
	out := map[string]bool{}
	for _, c := range infos {
		for _, label := range []string{LabelRun, LabelSandboxRun} {
			if id := c.Labels[label]; id != "" {
				out[id] = true
			}
		}
	}
	return out, nil
}
