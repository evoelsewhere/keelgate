package dockerruntime

import (
	"context"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// fakeEngine is an in-memory container engine.
type fakeEngine struct {
	mu         sync.Mutex
	info       EngineInfo
	networks   map[string]Network
	connected  map[string]map[string]Endpoint // network -> container -> endpoint
	volumes    map[string]map[string]string
	containers map[string]*fakeContainer
	seq        int
	calls      []string
	// runOnce decides the result of a throwaway container, by its first command word.
	runOnce func(spec ContainerSpec) (RunResult, error)
	// updateErr fails UpdateContainer.
	updateErr error
	// netCreateErr fails EnsureNetwork, and imageErr fails EnsureImage.
	netCreateErr error
	imageErr     error
	// imageGate, when set, holds EnsureImage until it closes. imageAuths are the credentials of the last call that had any.
	imageGate  chan struct{}
	imageAuths []string
	// quotaErr fails an EnsureVolume with a size, and volumeSizes holds the sizes the engine accepted.
	quotaErr    error
	volumeSizes map[string]int64
	// startErr fails StartContainer.
	startErr error
	// external are containers the driver did not create, such as the control containers, by name.
	external map[string]bool
}

type fakeContainer struct {
	info ContainerInfo
	spec ContainerSpec
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{
		info:        EngineInfo{APIVersion: "1.47", CgroupVersion: "2", Name: "Fake Engine 1"},
		networks:    map[string]Network{},
		connected:   map[string]map[string]Endpoint{},
		volumes:     map[string]map[string]string{},
		volumeSizes: map[string]int64{},
		containers:  map[string]*fakeContainer{},
	}
}

func (f *fakeEngine) record(format string, args ...any) {
	f.calls = append(f.calls, fmt.Sprintf(format, args...))
}

func (f *fakeEngine) called(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *fakeEngine) Info(context.Context) (EngineInfo, error) { return f.info, nil }

func (f *fakeEngine) EnsureNetwork(_ context.Context, spec NetworkSpec) (Network, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.netCreateErr != nil {
		return Network{}, f.netCreateErr
	}
	if n, ok := f.networks[spec.Name]; ok {
		return n, nil
	}
	n := Network{ID: "net-" + spec.Name, Name: spec.Name, Subnet: spec.Subnet, Internal: spec.Internal, Labels: spec.Labels}
	f.networks[spec.Name] = n
	f.record("network-create %s %s internal=%v", spec.Name, spec.Subnet, spec.Internal)
	return n, nil
}

func (f *fakeEngine) ListNetworks(_ context.Context, labels map[string]string) ([]Network, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Network
	for _, n := range f.networks {
		if hasLabels(n.Labels, labels) {
			out = append(out, n)
		}
	}
	return out, nil
}

func (f *fakeEngine) ConnectNetwork(_ context.Context, network, container string, ep Endpoint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.connected[network] == nil {
		f.connected[network] = map[string]Endpoint{}
	}
	f.connected[network][container] = ep
	f.record("network-connect %s %s %s", network, container, ep.Addr)
	return nil
}

func (f *fakeEngine) DisconnectNetwork(_ context.Context, network, container string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.connected[network], container)
	return nil
}

// RemoveNetwork refuses a network with attached containers, as the engine does.
func (f *fakeEngine) RemoveNetwork(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n := len(f.connected[name]); n > 0 {
		return fmt.Errorf("network %s has %d active endpoints", name, n)
	}
	delete(f.networks, name)
	return nil
}

func (f *fakeEngine) EnsureVolume(_ context.Context, name string, labels map[string]string, size int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if size > 0 {
		if f.quotaErr != nil {
			return f.quotaErr
		}
		f.volumeSizes[name] = size
	}
	f.volumes[name] = labels
	return nil
}

func (f *fakeEngine) RemoveVolume(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.volumes[name]; !ok {
		return ErrNotFound
	}
	delete(f.volumes, name)
	f.record("volume-remove %s", name)
	return nil
}

func (f *fakeEngine) ListVolumes(_ context.Context, labels map[string]string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for n, l := range f.volumes {
		if hasLabels(l, labels) {
			out = append(out, n)
		}
	}
	return out, nil
}

func (f *fakeEngine) CreateContainer(_ context.Context, spec ContainerSpec) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.containers {
		if c.info.Name == spec.Name {
			return "", ErrExists
		}
		if spec.Network != "" && c.info.Addrs[spec.Network] == spec.Endpoint.Addr && c.info.Status != "exited" {
			return "", ErrAddrInUse
		}
	}
	f.seq++
	id := fmt.Sprintf("c%04d", f.seq)
	info := ContainerInfo{
		ID: id, Name: spec.Name, Labels: spec.Labels, Env: spec.Env, Status: "created",
		Addrs: map[string]netip.Addr{}, Memory: spec.Memory, MemoryReservation: spec.MemoryReservation, CreatedAt: time.Now(),
	}
	for _, m := range spec.Mounts {
		if m.Volume != "" {
			info.Mounts = append(info.Mounts, m)
		}
	}
	if spec.Network != "" {
		info.Addrs[spec.Network] = spec.Endpoint.Addr
	}
	f.containers[id] = &fakeContainer{info: info, spec: spec}
	f.record("container-create %s %s", spec.Name, spec.Endpoint.Addr)
	return id, nil
}

func (f *fakeEngine) find(id string) *fakeContainer {
	if c, ok := f.containers[id]; ok {
		return c
	}
	for _, c := range f.containers {
		if c.info.Name == id {
			return c
		}
	}
	return nil
}

func (f *fakeEngine) StartContainer(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return f.startErr
	}
	c := f.find(id)
	if c == nil {
		return ErrNotFound
	}
	c.info.Status, c.info.Running, c.info.StartedAt = "running", true, time.Now()
	return nil
}

func (f *fakeEngine) StopContainer(_ context.Context, id string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.find(id)
	if c == nil {
		return ErrNotFound
	}
	c.info.Status, c.info.Running = "exited", false
	f.record("container-stop %s", c.info.Name)
	return nil
}

func (f *fakeEngine) RemoveContainer(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.find(id)
	if c == nil {
		return ErrNotFound
	}
	delete(f.containers, c.info.ID)
	f.record("container-remove %s", c.info.Name)
	return nil
}

func (f *fakeEngine) InspectContainer(_ context.Context, id string) (ContainerInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.find(id)
	if c == nil && f.external[id] {
		info := ContainerInfo{ID: id, Name: id, Status: "running", Running: true, Addrs: map[string]netip.Addr{}}
		for network, ends := range f.connected {
			if ep, ok := ends[id]; ok {
				info.Addrs[network] = ep.Addr
			}
		}
		return info, nil
	}
	if c == nil {
		return ContainerInfo{}, ErrNotFound
	}
	return c.info, nil
}

func (f *fakeEngine) ListContainers(_ context.Context, labels map[string]string) ([]ContainerInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []ContainerInfo
	for _, c := range f.containers {
		if hasLabels(c.info.Labels, labels) {
			out = append(out, c.info)
		}
	}
	slices.SortFunc(out, func(a, b ContainerInfo) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

func (f *fakeEngine) UpdateContainer(_ context.Context, id string, r Resources) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateErr != nil {
		return f.updateErr
	}
	c := f.find(id)
	if c == nil {
		return ErrNotFound
	}
	if r.MemoryReservation > 0 {
		c.info.MemoryReservation = r.MemoryReservation
	}
	f.record("container-update %s reservation=%d", c.info.Name, r.MemoryReservation)
	return nil
}

func (f *fakeEngine) RunOnce(_ context.Context, spec ContainerSpec) (RunResult, error) {
	f.mu.Lock()
	run := f.runOnce
	f.record("run-once %s", strings.Join(append(slices.Clone(spec.Entrypoint), spec.Command...), " "))
	f.mu.Unlock()
	if run == nil {
		return RunResult{Output: io.EOF.Error()}, nil
	}
	return run(spec)
}

func hasLabels(have, want map[string]string) bool {
	for k, v := range want {
		if have[k] != v {
			return false
		}
	}
	return true
}

// fakeRegistry is an in-memory instance registry.
type fakeRegistry struct {
	mu     sync.Mutex
	rows   map[string]Record
	seq    int
	events []string
	// toolUnused is since when each tool volume is unused.
	toolUnused map[string]time.Time
	// deletedInTx reports a delete that ran in the transaction of its caller.
	deletedInTx bool
}

func newFakeRegistry() *fakeRegistry {
	return &fakeRegistry{rows: map[string]Record{}, toolUnused: map[string]time.Time{}}
}

func (r *fakeRegistry) UseToolVolume(_ context.Context, volume string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.toolUnused, volume)
	return nil
}

func (r *fakeRegistry) UnusedToolVolumes(_ context.Context, volumes []string, now, before time.Time) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	since := map[string]time.Time{}
	var out []string
	for _, v := range volumes {
		first, seen := r.toolUnused[v]
		if !seen {
			first = now
		}
		since[v] = first
		if !first.After(before) {
			out = append(out, v)
		}
	}
	r.toolUnused = since
	return out, nil
}

func (r *fakeRegistry) RemoveToolVolume(ctx context.Context, volume string, before time.Time, remove func(context.Context) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if since, ok := r.toolUnused[volume]; !ok || since.After(before) {
		return nil
	}
	if err := remove(ctx); err != nil {
		return err
	}
	delete(r.toolUnused, volume)
	return nil
}

func (r *fakeRegistry) Insert(_ context.Context, rec Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, o := range r.rows {
		if o.TenantID == rec.TenantID && o.Addr == rec.Addr && o.State != StateLost {
			return ErrAddrTaken
		}
	}
	r.seq++
	rec.CreatedAt = time.Unix(int64(r.seq), 0)
	r.rows[rec.ID] = rec
	return nil
}

func (r *fakeRegistry) SetState(_ context.Context, id string, state State) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.rows[id]
	if !ok {
		return ErrNoRecord
	}
	rec.State = state
	r.rows[id] = rec
	return nil
}

func (r *fakeRegistry) Drain(ctx context.Context, id string, until time.Time) error {
	if err := r.SetState(ctx, id, StateDraining); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.rows[id]
	rec.DrainUntil = until
	r.rows[id] = rec
	return nil
}

func (r *fakeRegistry) BindPool(_ context.Context, tenantID, agentTypeID, configHash string) (Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var pick *Record
	for _, rec := range r.rows {
		if rec.TenantID == tenantID && rec.Kind == KindPool && rec.State == StateReady && (pick == nil || rec.CreatedAt.Before(pick.CreatedAt)) {
			c := rec
			pick = &c
		}
	}
	if pick == nil {
		return Record{}, ErrNoPoolInstance
	}
	pick.Kind, pick.State, pick.AgentTypeID, pick.ConfigHash = KindAgent, StateBound, agentTypeID, configHash
	pick.Generation++
	r.rows[pick.ID] = *pick
	r.events = append(r.events, "bind "+pick.ID)
	return *pick, nil
}

func (r *fakeRegistry) Get(_ context.Context, id string) (Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.rows[id]
	if !ok {
		return Record{}, ErrNoRecord
	}
	return rec, nil
}

func (r *fakeRegistry) list(tenant string) []Record {
	var out []Record
	for _, rec := range r.rows {
		if (tenant == "" || rec.TenantID == tenant) && rec.State != StateLost {
			out = append(out, rec)
		}
	}
	slices.SortFunc(out, func(a, b Record) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out
}

func (r *fakeRegistry) List(_ context.Context, tenantID string) ([]Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.list(tenantID), nil
}

func (r *fakeRegistry) ListAll(_ context.Context) ([]Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.list(""), nil
}

func (r *fakeRegistry) Delete(ctx context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := storage.TxFromContext(ctx); ok {
		r.deletedInTx = true
	}
	if _, ok := r.rows[id]; ok {
		delete(r.rows, id)
		r.events = append(r.events, "remove "+id)
	}
	return nil
}

func (r *fakeRegistry) eventList() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}

// nopLogger discards every log call.
type nopLogger struct{}

func (nopLogger) Debug(context.Context, string, ...logging.Field) {}
func (nopLogger) Info(context.Context, string, ...logging.Field)  {}
func (nopLogger) Warn(context.Context, string, ...logging.Field)  {}
func (nopLogger) Error(context.Context, string, ...logging.Field) {}

func testConfig() Config {
	return Config{
		NetworkPrefix: "keelgate-t-", SubnetPool: netip.MustParsePrefix("172.30.0.0/16"), SubnetBits: 24,
		Control: []ControlAttachment{
			{Container: "keelgate-agents", Host: 2, Aliases: []string{"keelgate-agents"}},
			{Container: "proxy", Host: 3, Aliases: []string{"identity", "inference-gateway"}},
		},
		SessionManager: Workload{
			Image: "sm:1", Memory: 1 << 30, Reservation: 512 << 20, WarmReservation: 64 << 20, Port: 8090,
			User: "100:100", WorkspaceRoot: "/workspaces", HomeDir: "/home/keelgate",
		},
		SandboxGRPCPort: 50051, PoolSize: 2, DrainGrace: time.Minute, DeleteGrace: 5 * time.Second,
		PoolReadyWait: time.Second, SandboxReadyWait: time.Second,
		Preflight: PreflightConfig{Image: "base:1", ProbeLandlock: func() int { return 3 }},
	}
}

func newTestDriver(t *testing.T, mutate func(*Config)) (*Driver, *fakeEngine, *fakeRegistry) {
	t.Helper()
	cfg := testConfig()
	if mutate != nil {
		mutate(&cfg)
	}
	eng, reg := newFakeEngine(), newFakeRegistry()
	d, err := New(eng, reg, cfg, nopLogger{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	d.probe = func(context.Context, netip.Addr, int) bool { return true }
	return d, eng, reg
}

func (f *fakeEngine) EnsureImage(_ context.Context, ref string, auths ...string) error {
	f.mu.Lock()
	gate := f.imageGate
	if len(auths) > 0 {
		f.imageAuths = auths
	}
	f.mu.Unlock()
	if gate != nil && len(auths) > 0 {
		<-gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("image-ensure %s", ref)
	if f.imageErr != nil {
		return f.imageErr
	}
	return nil
}
