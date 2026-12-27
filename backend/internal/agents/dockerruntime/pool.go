package dockerruntime

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// Names the driver gives its containers and volumes.
const (
	instancePrefix  = "kg-i-"
	workspacePrefix = "kg-ws-"
	sandboxVolume   = "kg-sbx-"
	sandboxPrefix   = "sandbox-"
)

// instanceLogBytes bounds what the host keeps of the log of an agent's container, and of a sandbox's, which the agent's
// commands can write to.
const instanceLogBytes = 20 << 20

// workspaceVolume is the workspace volume of the session-manager container with this name.
func workspaceVolume(containerName string) string {
	return workspacePrefix + strings.TrimPrefix(containerName, instancePrefix)
}

// SandboxContainerName is the name of the run's sandbox container, and SandboxVolume the name of its local volume.
func SandboxContainerName(runID string) string { return sandboxPrefix + runID }

// SandboxVolume is the name of the run's sandbox volume.
func SandboxVolume(runID string) string { return sandboxVolume + runID }

// sessionManagerSpec is the pooled container template: a hardened, non-root session-manager with a read-only
// root, its workspace volume and the scratch tmpfs mounts a read-only root needs.
func (d *Driver) sessionManagerSpec(key string) ContainerSpec {
	w := d.cfg.SessionManager
	mounts := []Mount{
		{Volume: workspacePrefix + key, Target: w.WorkspaceRoot},
		{Tmpfs: true, Target: "/tmp", TmpfsSize: w.TmpSize, TmpfsMode: 0o1777},
	}
	if w.HomeDir != "" {
		mounts = append(mounts, Mount{Tmpfs: true, Target: w.HomeDir, TmpfsSize: w.HomeSize, TmpfsMode: 0o1777})
	}
	return ContainerSpec{
		Name: instancePrefix + key, Image: w.Image, Env: slices.Clone(w.Env), User: w.User,
		Mounts: mounts, Memory: w.Memory, MemoryReservation: w.Reservation, NanoCPUs: w.NanoCPUs, PidsLimit: w.PidsLimit,
		ReadOnlyRootfs: true, CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges"}, Init: true,
		StopTimeout: d.cfg.DrainGrace, LogBytes: instanceLogBytes,
	}
}

// poolTemplate is a hash of what a pooled container is created from: the image the engine holds for the reference and the
// container's settings. It differs after an upgrade or a config change.
func (d *Driver) poolTemplate(ctx context.Context) (string, error) {
	spec := d.sessionManagerSpec("")
	if err := d.engine.EnsureImage(ctx, spec.Image); err != nil {
		return "", fmt.Errorf("image %s: %w", spec.Image, err)
	}
	image := ""
	if ids, ok := d.engine.(ImageIdentifier); ok {
		var err error
		if image, err = ids.ImageID(ctx, spec.Image); err != nil {
			return "", fmt.Errorf("image %s: %w", spec.Image, err)
		}
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%+v", image, spec))
	return hex.EncodeToString(sum[:8]), nil
}

// outdated reports a container created from another pool template. Before the template is known none is.
func (d *Driver) outdated(c ContainerInfo) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.template != "" && c.Labels[LabelTemplate] != d.template
}

// launchPoolInstance creates one idle session-manager for the tenant and starts it. The instance is Creating
// until its port answers, then Ready.
func (d *Driver) launchPoolInstance(ctx context.Context, tenantID string) (Record, error) {
	key, err := newKey()
	if err != nil {
		return Record{}, err
	}
	spec := d.sessionManagerSpec(key)
	if env := d.cfg.SessionManager.LaunchEnv; env != nil {
		spec.Env = append(spec.Env, env()...)
	}
	d.mu.Lock()
	spec.Labels = map[string]string{LabelTemplate: d.template}
	d.mu.Unlock()
	rec, err := d.launch(ctx, launchPlan{
		kind: KindPool, tenantID: tenantID, spec: spec,
		volumes: []string{workspacePrefix + key}, volumeLabel: map[string]string{LabelManaged: "true", LabelTenant: tenantID},
		port: d.cfg.SessionManager.Port,
	})
	if err != nil {
		return Record{}, err
	}
	if err = d.waitReady(ctx, rec, d.cfg.SessionManager.Port, d.cfg.poolReadyWait()); err != nil {
		_ = d.removeNow(ctx, rec, 0)
		return Record{}, fmt.Errorf("pool instance %s: %w", rec.ID, err)
	}
	if err = d.reg.SetState(ctx, rec.ID, StateReady); err != nil {
		_ = d.removeNow(ctx, rec, 0)
		return Record{}, fmt.Errorf("mark pool instance ready: %w", err)
	}
	rec.State = StateReady
	return rec, nil
}

// EnsureTenant creates the tenant's network and starts filling its pool in the background.
func (d *Driver) EnsureTenant(ctx context.Context, tenantID string) error {
	if _, err := d.tenantNetwork(ctx, tenantID); err != nil {
		return err
	}
	d.fillPoolAsync(tenantID)
	return nil
}

// poolTarget is how many pool instances the tenant keeps: the configured size plus its cold waits.
func (d *Driver) poolTarget(tenantID string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfg.PoolSize + int(d.waits[tenantID])
}

// pool lists the tenant's pool instances that are creating or ready, oldest first.
func (d *Driver) pool(ctx context.Context, tenantID string) ([]Record, error) {
	recs, err := d.reg.List(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list pool instances: %w", err)
	}
	return slices.DeleteFunc(recs, func(r Record) bool {
		return r.Kind != KindPool || (r.State != StateCreating && r.State != StateReady)
	}), nil
}

// fillPoolAsync creates the pool instances the tenant is short of, one at a time, in the background.
// A fill already running for the tenant covers the call.
func (d *Driver) fillPoolAsync(tenantID string) {
	d.mu.Lock()
	if d.filling[tenantID] {
		d.mu.Unlock()
		return
	}
	d.filling[tenantID] = true
	d.mu.Unlock()
	d.bg.Go(func() {
		defer func() {
			d.mu.Lock()
			delete(d.filling, tenantID)
			d.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		d.fillPool(ctx, tenantID)
	})
}

// fillPool creates pool instances until the tenant holds its target. A failure ends the fill and the next
// scaler pass tries again.
func (d *Driver) fillPool(ctx context.Context, tenantID string) {
	for {
		have, err := d.pool(ctx, tenantID)
		if err != nil {
			d.logger.Warn(ctx, "read the tenant pool failed", logging.Field{Key: "tenant_id", Value: tenantID}, logging.Field{Key: "error", Value: err.Error()})
			return
		}
		if len(have) >= d.poolTarget(tenantID) {
			return
		}
		if _, err = d.launchPoolInstance(ctx, tenantID); errors.Is(err, ErrHostBudget) {
			// The host is full of containers that do work, or a request waits for the memory. The pool fills again later.
			d.logger.Debug(ctx, "no host memory for a pool instance", logging.Field{Key: "tenant_id", Value: tenantID}, logging.Field{Key: "error", Value: err.Error()})
			return
		}
		if err != nil {
			d.logger.Warn(ctx, "create pool instance failed", logging.Field{Key: "tenant_id", Value: tenantID}, logging.Field{Key: "error", Value: err.Error()})
			return
		}
	}
}

// reclaimPool removes ready pool instances until the plan's container fits the host memory budget, and reports whether it
// does. It removes none when all of them would not free enough. A sandbox takes from its own tenant's pool first. A pool
// instance takes only for a tenant with an agent waiting, from tenants with none. The caller holds budgetMu.
func (d *Driver) reclaimPool(ctx context.Context, p launchPlan) bool {
	infos, err := d.engine.ListContainers(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		d.logger.Warn(ctx, "list containers to reclaim pool memory failed", logging.Field{Key: "error", Value: err.Error()})
		return false
	}
	recs, err := d.reg.ListAll(ctx)
	if err != nil {
		d.logger.Warn(ctx, "list pool instances to reclaim failed", logging.Field{Key: "error", Value: err.Error()})
		return false
	}
	held, total := heldMemory(infos)
	d.mu.Lock()
	waits := maps.Clone(d.waits)
	d.mu.Unlock()
	if p.kind == KindPool && waits[p.tenantID] == 0 {
		return false
	}
	free := reclaimable(recs, p, held, waits)
	take := 0
	for left := total + p.memory() + d.promised(p.kind, p.runID) - d.budget(); left > 0; take++ {
		if take == len(free) {
			return false
		}
		left -= held[free[take].ID]
	}
	for _, r := range free[:take] {
		// An agent can bind the instance between the listing and here.
		if now, getErr := d.reg.Get(ctx, r.ID); getErr != nil || now.Kind != KindPool || now.State != StateReady {
			continue
		}
		d.logger.Info(ctx, "removing an idle pool instance to free host memory", fieldInstance(r.ID),
			logging.Field{Key: "tenant_id", Value: r.TenantID}, logging.Field{Key: "for", Value: string(p.kind)})
		// A failed removal leaves the memory held, which the budget check sees.
		_ = d.removeNow(ctx, r, 0)
	}
	return d.checkBudget(ctx, p) == nil
}

// heldMemory is the hard memory limit of each container, by id, and their sum.
func heldMemory(infos []ContainerInfo) (held map[string]int64, total int64) {
	held = make(map[string]int64, len(infos))
	for _, c := range infos {
		n, err := strconv.ParseInt(c.Labels[LabelMemory], 10, 64)
		if err != nil {
			continue
		}
		held[c.ID] = n
		total += n
	}
	return held, total
}

// reclaimable returns the ready pool instances the plan may take, in the order it takes them: its own tenant's first,
// then newest first, the order SizePool shrinks in.
func reclaimable(recs []Record, p launchPlan, held map[string]int64, waits map[string]int32) []Record {
	free := slices.DeleteFunc(recs, func(r Record) bool {
		if r.Kind != KindPool || r.State != StateReady || held[r.ID] == 0 {
			return true
		}
		return p.kind == KindPool && (r.TenantID == p.tenantID || waits[r.TenantID] > 0)
	})
	slices.Reverse(free)
	slices.SortStableFunc(free, func(a, b Record) int {
		return cmp.Compare(boolInt(a.TenantID != p.tenantID), boolInt(b.TenantID != p.tenantID))
	})
	return free
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SizePool sets the tenant pool to its configured size plus waits, the agents of the tenant with a pending run and no
// bound instance. It creates the missing instances in the background and
// removes the newest ready ones when the pool is over its size.
func (d *Driver) SizePool(ctx context.Context, tenantID string, waits int32) error {
	d.mu.Lock()
	d.waits[tenantID] = waits
	d.mu.Unlock()
	have, err := d.pool(ctx, tenantID)
	if err != nil {
		return err
	}
	if have, err = d.dropUnusable(ctx, tenantID, have); err != nil {
		return err
	}
	want := d.poolTarget(tenantID)
	switch {
	case len(have) < want:
		d.fillPoolAsync(tenantID)
	case len(have) > want:
		for _, r := range slices.Backward(have) {
			if len(have) <= want {
				break
			}
			if r.State != StateReady {
				continue
			}
			d.removeAsync(ctx, r, d.cfg.DeleteGrace)
			have = slices.DeleteFunc(have, func(x Record) bool { return x.ID == r.ID })
		}
	}
	return nil
}

// stopped reports whether the container ran and ended.
func stopped(c ContainerInfo) bool { return c.Status == "exited" || c.Status == "dead" }

// usable reports whether an agent can be bound to the pooled container: it runs, on the current template.
func (d *Driver) usable(c ContainerInfo) bool { return c.Running && !d.outdated(c) }

// dropUnusable removes the ready pool instances whose container is gone, stopped, such as after a crash, or outdated, and
// returns the others.
func (d *Driver) dropUnusable(ctx context.Context, tenantID string, pool []Record) ([]Record, error) {
	infos, err := d.engine.ListContainers(ctx, map[string]string{LabelManaged: "true", LabelTenant: tenantID})
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	usable := make(map[string]bool, len(infos))
	for _, c := range infos {
		usable[c.ID] = d.usable(c)
	}
	return slices.DeleteFunc(pool, func(r Record) bool {
		if r.State != StateReady || usable[r.ID] {
			return false
		}
		d.logger.Warn(ctx, "pool instance stopped or outdated; replacing it", fieldInstance(r.ID))
		d.removeAsync(ctx, r, d.cfg.DeleteGrace)
		return true
	}), nil
}

// bindUsable binds the oldest ready pool instance an agent can use. An instance that stopped or is outdated is removed, and
// the next one is tried.
func (d *Driver) bindUsable(ctx context.Context, tenantID, agentTypeID, configHash string) (Record, error) {
	for {
		rec, err := d.reg.BindPool(ctx, tenantID, agentTypeID, configHash)
		if err != nil {
			return Record{}, err
		}
		info, err := d.engine.InspectContainer(ctx, rec.ID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			d.removeAsync(ctx, rec, d.cfg.DeleteGrace)
			return Record{}, fmt.Errorf("inspect pool instance: %w", err)
		}
		if err == nil && d.usable(info) {
			return rec, nil
		}
		d.logger.Warn(ctx, "pool instance stopped or outdated at its bind; trying the next one", fieldInstance(rec.ID))
		d.removeAsync(ctx, rec, d.cfg.DeleteGrace)
	}
}

// Bind takes a ready pool instance of the tenant, binds it to the agent type and returns it. Two replicas cannot take
// one instance, because the registry hands it out under a row lock. A replacement is created in the background.
// busy marks the instance as holding a run, so the scaler keeps it. While a request waits for host memory, a bind that
// places no run takes nothing, and a bind that places a run and finds no instance for lack of memory is such a request.
func (d *Driver) Bind(ctx context.Context, tenantID, agentTypeID, configHash string, busy bool) (Instance, error) {
	ctx, span := tracer.Start(observability.WithTenant(ctx, tenantID), "dockerruntime.Driver.Bind",
		trace.WithAttributes(observability.AgentIDKey.String(agentTypeID)))
	defer span.End()

	if !busy && len(d.waiters()) > 0 {
		return Instance{}, fmt.Errorf("%w: a run or a sandbox waits for host memory", ErrNoPoolInstance)
	}
	rec, err := d.bindUsable(ctx, tenantID, agentTypeID, configHash)
	if err != nil {
		observability.RecordFailure(span, err, errSpanBind)
		d.fillPoolAsync(tenantID)
		if errors.Is(err, ErrNoPoolInstance) {
			// A pool the host has no memory for does not refill by itself.
			budgetErr := d.checkEverFits(KindAgent, d.cfg.SessionManager.Memory)
			if budgetErr == nil {
				budgetErr = d.checkBudget(ctx, launchPlan{kind: KindPool, spec: ContainerSpec{Memory: d.cfg.SessionManager.Memory}})
			}
			if errors.Is(budgetErr, ErrHostBudget) {
				err = fmt.Errorf("%w: %w", err, budgetErr)
				if busy && !errors.Is(budgetErr, ErrNeverFits) {
					d.noteWaiter(agentWaiter(agentTypeID),
						waiter{kind: KindAgent, tenantID: tenantID, bytes: d.cfg.SessionManager.Memory})
				}
			}
			if have, poolErr := d.pool(ctx, tenantID); poolErr == nil && len(have) == 0 {
				return Instance{}, fmt.Errorf("%w: %w", ErrTenantNoPool, err)
			}
		}
		return Instance{}, err
	}
	d.mu.Lock()
	if busy {
		d.busy[rec.ID] = true
	}
	d.mu.Unlock()
	d.served(agentWaiter(agentTypeID))
	d.containerBound(agentTypeID)
	d.logger.Info(ctx, "bound pool instance to agent",
		logging.Field{Key: "instance", Value: rec.ID}, logging.Field{Key: "agent_type_id", Value: agentTypeID})
	d.fillPoolAsync(tenantID)
	inst := d.view(ctx, rec, ContainerInfo{Running: true}, true)
	inst.Outdated = false
	return inst, nil
}

// Instances returns the agent's bound instances, oldest first, read from the registry and the engine.
func (d *Driver) Instances(ctx context.Context, tenantID, agentTypeID string) ([]Instance, error) {
	recs, err := d.reg.List(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list instances: %w", err)
	}
	infos, err := d.engine.ListContainers(ctx, map[string]string{LabelManaged: "true", LabelTenant: tenantID})
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	byID := make(map[string]ContainerInfo, len(infos))
	for _, c := range infos {
		byID[c.ID] = c
	}
	var out []Instance
	for _, r := range recs {
		if r.Kind != KindAgent || r.AgentTypeID != agentTypeID || r.State != StateBound {
			continue
		}
		info, found := byID[r.ID]
		if found {
			// A listing carries no memory reservation. One inspect reads it.
			if full, inspectErr := d.engine.InspectContainer(ctx, r.ID); inspectErr == nil {
				info = full
			}
		}
		out = append(out, d.view(ctx, r, info, found))
	}
	return out, nil
}

// exitKilled is the exit code of a container whose main process got SIGKILL, as the kernel sends it.
const exitKilled = 137

// view turns a record and the container's state into an Instance.
func (d *Driver) view(ctx context.Context, r Record, info ContainerInfo, found bool) Instance {
	w := d.cfg.SessionManager
	inst := Instance{Record: r, MemoryLimit: w.Memory, Outdated: found && d.outdated(info)}
	d.mu.Lock()
	inst.Busy = d.busy[r.ID]
	d.mu.Unlock()
	switch {
	case !found:
		inst.Finished = true
	case stopped(info):
		// The engine also flags a container that lost one process to the limit and went on. Then something else stopped it.
		inst.Finished, inst.OutOfMemory = true, info.OOMKilled && info.ExitCode == exitKilled
	default:
		inst.Ready = info.Running && d.serving(ctx, r, w.Port)
		inst.Warm = info.MemoryReservation > 0 && info.MemoryReservation < w.Reservation
	}
	return inst
}

// serving reports whether the instance's port answers. A positive answer is remembered for a moment, since the
// scaler reads every agent every few seconds.
func (d *Driver) serving(ctx context.Context, r Record, port int) bool {
	d.mu.Lock()
	at, ok := d.readyAt[r.ID]
	d.mu.Unlock()
	if ok && time.Since(at) < 2*time.Second {
		return true
	}
	if !d.probe(ctx, r.Addr, port) {
		return false
	}
	d.mu.Lock()
	d.readyAt[r.ID] = time.Now()
	d.mu.Unlock()
	return true
}

// Addr returns the address of the instance, whether it is ready or draining.
func (d *Driver) Addr(ctx context.Context, id string) (Record, error) {
	rec, err := d.reg.Get(ctx, id)
	if err != nil {
		return Record{}, err
	}
	return rec, nil
}

// SetBusy marks or clears the instance as holding a run. It reports whether the instance is live, which is false
// for one that is draining, finished or gone.
func (d *Driver) SetBusy(ctx context.Context, id string, busy bool) (bool, error) {
	rec, err := d.reg.Get(ctx, id)
	if errors.Is(err, ErrNoRecord) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	d.mu.Lock()
	if busy {
		d.busy[id] = true
	} else {
		delete(d.busy, id)
	}
	d.mu.Unlock()
	return rec.State == StateBound || rec.State == StateReady, nil
}

// LiveInstance reports whether the agent has an instance coming up or ready or, with no live instance of its own,
// whether the tenant has a pool instance coming up or ready. An instance that has been running without serving for
// longer than notReadyLimit is not coming up.
func (d *Driver) LiveInstance(ctx context.Context, tenantID, agentTypeID string, notReadyLimit time.Duration) (bool, error) {
	recs, err := d.reg.List(ctx, tenantID)
	if err != nil {
		return false, fmt.Errorf("list instances: %w", err)
	}
	now := time.Now()
	var agentLive, poolUp bool
	for _, r := range recs {
		own := r.Kind == KindAgent && r.AgentTypeID == agentTypeID && r.State == StateBound
		if !own && !inPool(r) {
			continue
		}
		runs, up, err := d.instanceUp(ctx, r, notReadyLimit, now)
		if err != nil {
			return false, err
		}
		if own && up {
			return true, nil
		}
		agentLive = agentLive || own && runs
		poolUp = poolUp || !own && up
	}
	return !agentLive && poolUp, nil
}

// inPool reports a pool instance that is coming up or ready.
func inPool(r Record) bool {
	return r.Kind == KindPool && (r.State == StateReady || r.State == StateCreating)
}

// instanceUp reports whether the instance's container has not stopped, and whether it is coming up or ready.
func (d *Driver) instanceUp(ctx context.Context, r Record, limit time.Duration, now time.Time) (runs, up bool, err error) {
	info, err := d.engine.InspectContainer(ctx, r.ID)
	if errors.Is(err, ErrNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("inspect %s: %w", r.ID, err)
	}
	if stopped(info) {
		return false, false, nil
	}
	return true, d.comingUp(ctx, r, info, limit, now), nil
}

// comingUp reports a container that serves, or was started within limit and may still start to.
func (d *Driver) comingUp(ctx context.Context, r Record, info ContainerInfo, limit time.Duration, now time.Time) bool {
	if info.Health == "unhealthy" {
		return false
	}
	if info.Running && d.serving(ctx, r, d.cfg.SessionManager.Port) {
		return true
	}
	since := info.StartedAt
	if since.IsZero() {
		since = info.CreatedAt
	}
	return since.IsZero() || now.Sub(since) <= limit
}

// Shrink sets the instance's memory reservation to the warm size. The hard limit is unchanged, so a shrink never
// kills a process.
func (d *Driver) Shrink(ctx context.Context, id string) error {
	return d.setReservation(ctx, id, d.cfg.SessionManager.WarmReservation)
}

// Grow sets the instance's memory reservation back to the full size.
func (d *Driver) Grow(ctx context.Context, id string) error {
	return d.setReservation(ctx, id, d.cfg.SessionManager.Reservation)
}

func (d *Driver) setReservation(ctx context.Context, id string, reservation int64) error {
	info, err := d.engine.InspectContainer(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect %s: %w", id, err)
	}
	if info.MemoryReservation == reservation {
		return nil
	}
	if err = d.engine.UpdateContainer(ctx, id, Resources{MemoryReservation: reservation}); err != nil {
		return fmt.Errorf("update memory reservation of %s: %w", id, err)
	}
	return nil
}

// Remove drains and removes the instance in the background: it leaves the registry only when the container is gone,
// so the proxy keeps attributing its draining runs. grace is how long the engine waits for the session-manager to end
// its runs. Zero takes the configured drain grace.
func (d *Driver) Remove(ctx context.Context, id string, grace time.Duration) error {
	rec, err := d.reg.Get(ctx, id)
	if errors.Is(err, ErrNoRecord) {
		d.removeOrphan(ctx, id)
		return nil
	}
	if err != nil {
		return err
	}
	if grace <= 0 {
		grace = d.cfg.DrainGrace
	}
	d.removeAsync(ctx, rec, grace)
	return nil
}

// RemoveAgent removes every instance bound to the agent type with the short delete grace. The agent is going away
// and its runs end with it.
func (d *Driver) RemoveAgent(ctx context.Context, tenantID, agentTypeID string) error {
	d.served(agentWaiter(agentTypeID))
	recs, err := d.reg.List(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("list instances: %w", err)
	}
	for _, r := range recs {
		if r.AgentTypeID == agentTypeID && r.Kind == KindAgent {
			d.removeAsync(ctx, r, d.cfg.DeleteGrace)
		}
	}
	return nil
}

// removeAsync marks the instance draining and stops and removes it in the background. An instance whose removal already
// runs is not removed twice; a shorter grace only stops it sooner.
func (d *Driver) removeAsync(ctx context.Context, rec Record, grace time.Duration) {
	if !d.startRemoval(rec.ID, grace) {
		d.shortenDrain(ctx, rec.ID, grace)
		return
	}
	d.markDraining(ctx, rec.ID, grace)
	// The scaler calls this inside the transaction that holds the agent's lock, and the removal ends after it. A row left
	// behind would keep naming the agent for an address the engine gives to the next container.
	ctx = storage.Detach(ctx)
	d.bg.Go(func() { d.endRemoval(rec.ID, d.removeWith(ctx, rec, grace)) })
}

// removeNow removes the instance and waits. It fails with errRemovalRunning when a removal of it already runs.
func (d *Driver) removeNow(ctx context.Context, rec Record, grace time.Duration) error {
	if !d.startRemoval(rec.ID, grace) {
		return fmt.Errorf("%w: %s", errRemovalRunning, rec.ID)
	}
	ctx = context.WithoutCancel(ctx)
	d.markDraining(ctx, rec.ID, grace)
	err := d.removeWith(ctx, rec, grace)
	d.endRemoval(rec.ID, err)
	return err
}

// markDraining records the decision to remove the instance and when its grace ends. A draining row leaves the pool
// count, and Repair retries it.
func (d *Driver) markDraining(ctx context.Context, id string, grace time.Duration) {
	if err := d.reg.Drain(ctx, id, d.now().Add(grace)); err != nil && !errors.Is(err, ErrNoRecord) {
		d.logger.Warn(ctx, "mark instance draining failed", logging.Field{Key: "instance", Value: id}, logging.Field{Key: "error", Value: err.Error()})
	}
}

// removeWith stops and removes the instance, its volume and its row. A sandbox's services go first.
func (d *Driver) removeWith(ctx context.Context, rec Record, grace time.Duration) error {
	ctx, span := tracer.Start(observability.WithTenant(ctx, rec.TenantID), "dockerruntime.Driver.remove")
	defer span.End()

	if rec.Kind == KindSandbox {
		if sandbox, err := d.engine.InspectContainer(ctx, rec.ID); err == nil {
			d.recordUsage(ctx, sandbox)
		}
		// Held until the sandbox is gone, so no service is added to it meanwhile.
		defer d.lockRun(rec.RunID)()
		if err := d.removeServices(ctx, rec.TenantID, rec.RunID); err != nil {
			observability.RecordFailure(span, err, errSpanRemove)
			d.logger.Warn(ctx, "remove the services of a sandbox failed", logging.Field{Key: "instance", Value: rec.ID}, logging.Field{Key: "error", Value: err.Error()})
			return err
		}
	}

	info, err := d.engine.InspectContainer(ctx, rec.ID)
	switch {
	case errors.Is(err, ErrNotFound):
	case err != nil:
		observability.RecordFailure(span, err, errSpanRemove)
		d.logger.Warn(ctx, "inspect instance before removal failed", logging.Field{Key: "instance", Value: rec.ID}, logging.Field{Key: "error", Value: err.Error()})
		return fmt.Errorf("inspect %s: %w", rec.ID, err)
	default:
		if info.Running {
			if stopErr := d.engine.StopContainer(ctx, rec.ID, grace); stopErr != nil && !errors.Is(stopErr, ErrNotFound) {
				d.logger.Warn(ctx, "stop instance failed; it is removed anyway", logging.Field{Key: "instance", Value: rec.ID}, logging.Field{Key: "error", Value: stopErr.Error()})
			}
		}
		if rmErr := d.engine.RemoveContainer(ctx, rec.ID); rmErr != nil && !errors.Is(rmErr, ErrNotFound) {
			observability.RecordFailure(span, rmErr, errSpanRemove)
			d.logger.Warn(ctx, "remove instance failed", logging.Field{Key: "instance", Value: rec.ID}, logging.Field{Key: "error", Value: rmErr.Error()})
			return fmt.Errorf("remove %s: %w", rec.ID, rmErr)
		}
	}
	// A sandbox's volume is named after its run, a session-manager's after its container, which may be gone already.
	switch {
	case rec.Kind == KindSandbox:
		d.dropVolumes(ctx, []string{SandboxVolume(rec.RunID)})
	case info.Name != "":
		d.dropVolumes(ctx, []string{workspaceVolume(info.Name)})
	}
	if delErr := d.reg.Delete(ctx, rec.ID); delErr != nil {
		observability.RecordFailure(span, delErr, errSpanRemove)
		d.logger.Warn(ctx, "delete instance row failed", logging.Field{Key: "instance", Value: rec.ID}, logging.Field{Key: "error", Value: delErr.Error()})
		return fmt.Errorf("delete the row of %s: %w", rec.ID, delErr)
	}
	d.mu.Lock()
	delete(d.busy, rec.ID)
	delete(d.readyAt, rec.ID)
	d.mu.Unlock()
	d.logger.Info(ctx, "runtime instance removed",
		logging.Field{Key: "instance", Value: rec.ID}, logging.Field{Key: "kind", Value: string(rec.Kind)})
	return nil
}

// removeOrphan removes a container the registry does not know, such as one left by a crash between its creation
// and its row.
func (d *Driver) removeOrphan(ctx context.Context, id string) {
	ctx = context.WithoutCancel(ctx)
	info, err := d.engine.InspectContainer(ctx, id)
	if err != nil || info.Labels[LabelManaged] != "true" {
		return
	}
	if info.Labels[LabelKind] == string(KindSandbox) {
		d.recordUsage(ctx, info)
	}
	if rmErr := d.engine.RemoveContainer(ctx, id); rmErr == nil {
		d.dropVolumes(ctx, []string{workspaceVolume(info.Name)})
	}
}

// Counts returns how many instances of each kind the registry holds, for the runtime's gauges.
func (d *Driver) Counts(ctx context.Context) (map[Kind]int, error) {
	recs, err := d.reg.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("list instances: %w", err)
	}
	out := map[Kind]int{KindPool: 0, KindAgent: 0, KindSandbox: 0}
	for _, r := range recs {
		out[r.Kind]++
	}
	return out, nil
}
