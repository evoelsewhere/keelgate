package dockerruntime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

var tracer = otel.Tracer("github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime")

// Static span statuses for failed driver spans.
var (
	errSpanBind    = errors.New("bind pool instance")
	errSpanLaunch  = errors.New("launch instance")
	errSpanRemove  = errors.New("remove instance")
	errSpanSandbox = errors.New("provision sandbox")
	errSpanService = errors.New("run service")
)

// Driver errors.
var (
	// ErrHostBudget refuses a container that would take the runtime past the host memory budget.
	ErrHostBudget = errors.New("host memory budget exhausted")
	// ErrNeverFits is the ErrHostBudget of a container that does not fit an empty host, so waiting does not help.
	ErrNeverFits = errors.New("more memory than the host may give")
	// ErrResizeRefused reports that the engine cannot change a running container's memory reservation, such as a
	// rootless engine without the memory controller delegated. A retry fails the same way.
	ErrResizeRefused = errors.New("the engine refused to resize the container")
	// ErrTenantNoPool reports a bind in a tenant that holds no pool instance at all, not even one coming up. The caller
	// provisions the tenant, which creates its network and starts filling its pool.
	ErrTenantNoPool = errors.New("the tenant has no pool")
	// errNotReady reports a container that did not serve before the wait ended.
	errNotReady = errors.New("instance did not become ready")
)

// Driver runs the workloads of keelgate-agents as containers.
type Driver struct {
	engine Engine
	reg    Registry
	cfg    Config
	logger logging.Logger

	// probe reports whether something accepts a connection at addr:port. Tests replace it.
	probe func(ctx context.Context, addr netip.Addr, port int) bool
	// now is the clock of the volume sweep and of the drains. Tests replace it.
	now func() time.Time

	// mu guards the maps below. netMu serializes tenant network creation and budgetMu the budget check
	// together with container creation.
	mu       sync.Mutex
	netMu    sync.Mutex
	budgetMu sync.Mutex
	nets     map[string]Network
	locks    map[string]*sync.Mutex
	busy     map[string]bool
	waits    map[string]int32
	// waiting holds the requests the host memory budget refused, by sandboxWaiter or agentWaiter.
	waiting map[string]waiter
	// reserved is the memory kept for the sandboxes of placed runs, by run id.
	reserved map[string]reservation
	filling  map[string]bool
	readyAt  map[string]time.Time
	// removals holds the instances this process decided to remove and has not removed, by id.
	removals map[string]removal
	// unusedSince is when the volume sweep first saw each managed volume that no container mounts, and
	// volumesListed when it last looked.
	unusedSince   map[string]time.Time
	volumesListed time.Time
	// volumeUse is read-locked by a launch from before it creates a volume until the container that mounts it exists.
	// The volume sweep only TryLocks it. Nothing waits for the write lock, so a launch may read-lock it twice.
	volumeUse sync.RWMutex
	// pulls holds the background pulls that wait or run, by image reference.
	pulls map[string]*pull
	// pullSlot holds a value while a background pull runs, so they run one after the other.
	pullSlot chan struct{}
	// template is the hash of the pool template, "" until Reconcile resolved it.
	template string

	// noQuota is set once the engine refused to limit a volume, and quota once it limited one.
	noQuota atomic.Bool
	quota   atomic.Bool

	// engineCPUs and engineMemory are the engine's figures as last read, used is Figures.Used as last counted, and
	// holdings are the containers it was counted from.
	engineCPUs   atomic.Int64
	engineMemory atomic.Int64
	used         atomic.Int64
	holdings     atomic.Pointer[holdingsRead]

	// tableMu guards lastTable, the tenant network table last written.
	tableMu   sync.Mutex
	lastTable []byte

	// runLocks serializes the changes to a run's services with the removal of its sandbox.
	runLocks map[string]*runLock
	// fills holds the tool volumes being filled, toolFilled those filled, and toolUnused when the sweep first saw
	// each tool volume that no container mounts.
	fills      map[string]*fill
	toolFilled map[string]bool
	toolUnused map[string]time.Time

	// usageSink takes what each removed sandbox used.
	usageSink func(context.Context, SandboxUsage)
	// usage holds what was last read of each running sandbox and service, and sampled when. Guarded by mu.
	usage    map[string]ContainerUsage
	sampled  time.Time
	sampling bool

	// bg tracks the background pool fills and removals, so a test and a shutdown can wait for them.
	bg sync.WaitGroup
}

// New builds a driver. It does not talk to the engine: call Preflight and Reconcile at startup.
func New(engine Engine, reg Registry, cfg Config, logger logging.Logger) (*Driver, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &Driver{
		engine: engine, reg: reg, cfg: cfg, logger: logger, probe: dialProbe,
		nets: map[string]Network{}, locks: map[string]*sync.Mutex{}, busy: map[string]bool{},
		waits: map[string]int32{}, waiting: map[string]waiter{}, reserved: map[string]reservation{}, filling: map[string]bool{}, readyAt: map[string]time.Time{},
		runLocks: map[string]*runLock{}, usage: map[string]ContainerUsage{}, fills: map[string]*fill{}, toolFilled: map[string]bool{},
		pulls: map[string]*pull{}, pullSlot: make(chan struct{}, 1), removals: map[string]removal{}, now: time.Now,
	}, nil
}

// Wait blocks until every background pool fill and removal has finished.
func (d *Driver) Wait() { d.bg.Wait() }

// dialProbe reports whether a TCP connection to addr:port succeeds.
func dialProbe(ctx context.Context, addr netip.Addr, port int) bool {
	dialer := net.Dialer{Timeout: 500 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(addr.String(), strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// Instance is an instance as the scaler and the scheduler read it.
type Instance struct {
	Record
	// Ready reports a running container that serves.
	Ready bool
	// Warm reports a container whose memory reservation is below the full size.
	Warm bool
	// Busy reports an instance a run was placed on.
	Busy bool
	// Finished reports a container that exited or is gone, which still holds its registry row.
	Finished bool
	// OutOfMemory reports a finished container that the kernel stopped for running out of memory.
	OutOfMemory bool
	// Outdated reports a container created from another pool template, such as the image of the release before.
	Outdated bool
	// MemoryLimit is the container's hard memory limit in bytes.
	MemoryLimit int64
}

// launchPlan is one container to create and register.
type launchPlan struct {
	kind        Kind
	tenantID    string
	agentTypeID string
	runID       string
	configHash  string
	spec        ContainerSpec
	volumes     []string
	volumeLabel map[string]string
	// volumeSize limits each volume in bytes, where the engine can. Zero is no limit.
	volumeSize int64
	port       int
	// beside is the memory of the containers that come with this one, which its label holds and the budget counts.
	beside int64
}

// memory is what the container takes of the host budget.
func (p launchPlan) memory() int64 { return p.spec.Memory + p.beside }

// launch creates the container on the tenant network at a static address, records it, and starts it. The record is
// written before the container starts, so the proxy never sees a source address it cannot attribute.
func (d *Driver) launch(ctx context.Context, p launchPlan) (Record, error) {
	ctx, span := tracer.Start(observability.WithTenant(ctx, p.tenantID), "dockerruntime.Driver.launch",
		trace.WithAttributes(observability.AgentIDKey.String(p.agentTypeID)))
	defer span.End()

	net, err := d.tenantNetwork(ctx, p.tenantID)
	if err != nil {
		observability.RecordFailure(span, err, errSpanLaunch)
		return Record{}, err
	}
	// Before the lock: a long pull must not hold up the tenant's other launches.
	if err = d.waitPull(ctx, p.spec.Image); err != nil {
		observability.RecordFailure(span, err, errSpanLaunch)
		return Record{}, err
	}
	if err = d.engine.EnsureImage(ctx, p.spec.Image); err != nil {
		observability.RecordFailure(span, err, errSpanLaunch)
		return Record{}, fmt.Errorf("image %s: %w", p.spec.Image, err)
	}
	lock := d.tenantLock(p.tenantID)
	lock.Lock()
	defer lock.Unlock()

	// Until the container exists nothing mounts the volumes: no sweep runs meanwhile.
	d.volumeUse.RLock()
	defer d.volumeUse.RUnlock()
	for _, v := range p.volumes {
		if err = d.ensureVolume(ctx, v, p.volumeLabel, p.volumeSize); err != nil {
			observability.RecordFailure(span, err, errSpanLaunch)
			return Record{}, fmt.Errorf("create volume %s: %w", v, err)
		}
	}
	p.spec.Network = net.Name
	if p.spec.Labels == nil {
		p.spec.Labels = map[string]string{}
	}
	p.spec.Labels[LabelManaged] = "true"
	p.spec.Labels[LabelTenant] = p.tenantID
	p.spec.Labels[LabelKind] = string(p.kind)
	p.spec.Labels[LabelMemory] = strconv.FormatInt(p.memory(), 10)
	if p.runID != "" {
		p.spec.Labels[LabelRun] = p.runID
	}

	const attempts = 5
	for range attempts {
		id, addr, createErr := d.createWithAddr(ctx, p, net)
		if errors.Is(createErr, ErrAddrInUse) {
			continue
		}
		if createErr != nil {
			d.dropVolumes(ctx, p.volumes)
			observability.RecordFailure(span, createErr, errSpanLaunch)
			return Record{}, createErr
		}
		rec := Record{ID: id, TenantID: p.tenantID, Kind: p.kind, AgentTypeID: p.agentTypeID, RunID: p.runID,
			Addr: addr, State: StateCreating, Generation: 1, ConfigHash: p.configHash}
		if insertErr := d.reg.Insert(ctx, rec); insertErr != nil {
			_ = d.engine.RemoveContainer(context.WithoutCancel(ctx), id)
			if errors.Is(insertErr, ErrAddrTaken) {
				continue
			}
			d.dropVolumes(ctx, p.volumes)
			observability.RecordFailure(span, insertErr, errSpanLaunch)
			return Record{}, fmt.Errorf("record instance: %w", insertErr)
		}
		if startErr := d.engine.StartContainer(ctx, id); startErr != nil {
			// A failed removal stays in the registry as draining, and Repair retries it.
			_ = d.removeNow(ctx, rec, 0)
			observability.RecordFailure(span, startErr, errSpanLaunch)
			return Record{}, fmt.Errorf("start container: %w", startErr)
		}
		d.logger.Info(ctx, "runtime instance started",
			logging.Field{Key: "instance", Value: id}, logging.Field{Key: "kind", Value: string(p.kind)},
			logging.Field{Key: "tenant_id", Value: p.tenantID}, logging.Field{Key: "addr", Value: addr.String()})
		return rec, nil
	}
	err = fmt.Errorf("%w: no free address after %d attempts", ErrAddrInUse, attempts)
	observability.RecordFailure(span, err, errSpanLaunch)
	return Record{}, err
}

// createWithAddr checks the host budget, picks a free address and creates the container there. A pool instance holds no work,
// so it gives its memory to a container that has some.
func (d *Driver) createWithAddr(ctx context.Context, p launchPlan, net Network) (string, netip.Addr, error) {
	d.budgetMu.Lock()
	defer d.budgetMu.Unlock()
	if p.kind == KindPool {
		held, err := d.spareHeldBack(ctx, p.tenantID)
		if err != nil {
			return "", netip.Addr{}, err
		}
		if held {
			return "", netip.Addr{}, fmt.Errorf("%w: a run or a sandbox waits for it", ErrHostBudget)
		}
	}
	if err := d.takeRoom(ctx, p); err != nil {
		return "", netip.Addr{}, err
	}
	taken, err := d.takenAddrs(ctx, p.tenantID, net)
	if err != nil {
		return "", netip.Addr{}, err
	}
	addr, err := freeAddr(net.Subnet, taken)
	if err != nil {
		return "", netip.Addr{}, err
	}
	p.spec.Endpoint.Addr = addr
	id, err := d.engine.CreateContainer(ctx, p.spec)
	if err != nil {
		return "", netip.Addr{}, fmt.Errorf("create container %s: %w", p.spec.Name, err)
	}
	if p.kind == KindSandbox {
		d.served(sandboxWaiter(p.runID))
		d.ReleaseSandbox(p.runID)
	}
	return id, addr, nil
}

// takeRoom refuses the plan's container when it does not fit the host memory budget, also with the memory the pool can
// spare. A sandbox that is refused counts as waiting. The caller holds budgetMu.
func (d *Driver) takeRoom(ctx context.Context, p launchPlan) error {
	if err := d.checkEverFits(p.kind, p.memory()); err != nil {
		return err
	}
	err := d.checkBudget(ctx, p)
	if err == nil || errors.Is(err, ErrHostBudget) && d.reclaimPool(ctx, p) {
		return nil
	}
	// A pool instance's waiter is the run whose bind found none, which Bind records.
	if errors.Is(err, ErrHostBudget) && p.kind == KindSandbox {
		d.noteWaiter(sandboxWaiter(p.runID), waiter{kind: KindSandbox, tenantID: p.tenantID, bytes: p.memory()})
	}
	return err
}

// checkEverFits refuses a container that would not fit an empty host. A sandbox needs its run's agent container beside it.
func (d *Driver) checkEverFits(kind Kind, want int64) error {
	budget := d.budget()
	if kind == KindSandbox {
		want += d.cfg.SessionManager.Memory
	}
	if budget <= 0 || want <= budget {
		return nil
	}
	return fmt.Errorf("%w: %w: %d MiB needed, the agent's own included, of %d MiB in all", ErrHostBudget, ErrNeverFits, want>>20, budget>>20)
}

// checkBudget refuses a container that would take the sum of hard limits, with what is kept for other runs,
// past the host memory budget.
func (d *Driver) checkBudget(ctx context.Context, p launchPlan) error {
	budget := d.budget()
	if budget <= 0 {
		return nil
	}
	used, err := d.memoryInUse(ctx)
	if err != nil {
		return err
	}
	if want, free := p.memory(), budget-used-d.promised(p.kind, p.runID); want > free {
		return fmt.Errorf("%w (%d MiB held of %d MiB)", &ShortError{Needed: want, Free: max(free, 0)}, used>>20, budget>>20)
	}
	return nil
}

// memoryInUse sums the hard limits of the runtime's containers. A container that exited and was not removed
// still counts until it is.
func (d *Driver) memoryInUse(ctx context.Context) (int64, error) {
	infos, err := d.engine.ListContainers(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		return 0, fmt.Errorf("list containers for the memory budget: %w", err)
	}
	var used int64
	for _, c := range infos {
		if n, parseErr := strconv.ParseInt(c.Labels[LabelMemory], 10, 64); parseErr == nil {
			used += n
		}
	}
	return used, nil
}

// MemoryInUse is the sum of the hard limits the runtime holds, and the budget it must stay within.
func (d *Driver) MemoryInUse(ctx context.Context) (used, budget int64, err error) {
	used, err = d.memoryInUse(ctx)
	return used, d.budget(), err
}

func (d *Driver) dropVolumes(ctx context.Context, volumes []string) {
	ctx = context.WithoutCancel(ctx)
	for _, v := range volumes {
		d.dropVolume(ctx, v)
	}
}

// dropVolume removes the volume. A failure is logged, and the volume sweep tries again.
func (d *Driver) dropVolume(ctx context.Context, v string) {
	if err := d.engine.RemoveVolume(ctx, v); err != nil && !errors.Is(err, ErrNotFound) {
		d.logger.Warn(ctx, "remove volume failed", logging.Field{Key: "volume", Value: v}, logging.Field{Key: "error", Value: err.Error()})
	}
}

func (d *Driver) tenantLock(tenantID string) *sync.Mutex {
	d.mu.Lock()
	defer d.mu.Unlock()
	l, ok := d.locks[tenantID]
	if !ok {
		l = &sync.Mutex{}
		d.locks[tenantID] = l
	}
	return l
}

// waitReady polls until the instance serves, the container stops, or the wait ends.
func (d *Driver) waitReady(ctx context.Context, rec Record, port int, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		info, err := d.engine.InspectContainer(ctx, rec.ID)
		switch {
		case errors.Is(err, ErrNotFound):
			return fmt.Errorf("%w: the container is gone", errNotReady)
		case err == nil && stopped(info):
			return &StoppedError{Info: info}
		}
		if d.probe(ctx, rec.Addr, port) {
			return nil
		}
		select {
		case <-ctx.Done():
			return &NotReadyError{Info: info, Err: ctx.Err()}
		case <-tick.C:
		}
	}
}

// StoppedError reports a container that exited before it served.
type StoppedError struct{ Info ContainerInfo }

func (e *StoppedError) Error() string {
	if e.Info.OOMKilled {
		return "the container ran out of memory and exited"
	}
	return fmt.Sprintf("the container exited with code %d: %s", e.Info.ExitCode, e.Info.Error)
}

// NotReadyError reports a container that was placed and started but did not serve before the wait ended.
type NotReadyError struct {
	Info ContainerInfo
	Err  error
}

// Detail is one line on the container's state. It holds no address, because anyone who can read the run reads it.
func (e *NotReadyError) Detail() string {
	parts := []string{"status " + e.Info.Status}
	if e.Info.Health != "" {
		parts = append(parts, "health "+e.Info.Health)
	}
	if e.Info.Error != "" {
		parts = append(parts, e.Info.Error)
	}
	return strings.Join(parts, "; ")
}

func (e *NotReadyError) Error() string   { return fmt.Sprintf("%s: %v", e.Detail(), e.Err) }
func (e *NotReadyError) Unwrap() []error { return []error{errNotReady, e.Err} }

// newKey is a random 12-hex-digit key that names an instance's container and volume.
func newKey() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random instance key: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// fieldInstance is the log field that names an instance.
func fieldInstance(id string) logging.Field { return logging.Field{Key: "instance", Value: id} }

func fieldVolume(name string) logging.Field { return logging.Field{Key: "volume", Value: name} }

func fieldError(err error) logging.Field { return logging.Field{Key: "error", Value: err.Error()} }
