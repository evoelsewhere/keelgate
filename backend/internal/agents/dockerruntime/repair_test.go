package dockerruntime

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// failingEngine is a fake engine that fails or holds calls, as a socket proxy that restarts or a long drain does.
type failingEngine struct {
	*fakeEngine
	// down fails InspectContainer, and removeFails fails RemoveContainer.
	down, removeFails atomic.Bool
	// stopGate, when set, holds StopContainer until it closes. stops records the grace of each call.
	stopGate chan struct{}
	stopMu   sync.Mutex
	stops    []time.Duration
}

var errEngineDown = errors.New("dial tcp socket-proxy:2375: connection refused")

func (f *failingEngine) InspectContainer(ctx context.Context, id string) (ContainerInfo, error) {
	if f.down.Load() {
		return ContainerInfo{}, errEngineDown
	}
	return f.fakeEngine.InspectContainer(ctx, id)
}

func (f *failingEngine) RemoveContainer(ctx context.Context, id string) error {
	if f.removeFails.Load() {
		return errEngineDown
	}
	return f.fakeEngine.RemoveContainer(ctx, id)
}

func (f *failingEngine) StopContainer(ctx context.Context, id string, grace time.Duration) error {
	f.stopMu.Lock()
	f.stops = append(f.stops, grace)
	f.stopMu.Unlock()
	if f.stopGate != nil {
		<-f.stopGate
	}
	return f.fakeEngine.StopContainer(ctx, id, grace)
}

func (f *failingEngine) stopGraces() []time.Duration {
	f.stopMu.Lock()
	defer f.stopMu.Unlock()
	return slices.Clone(f.stops)
}

// boundInstance is a driver on a failingEngine with one instance bound to an agent.
func boundInstance(t *testing.T) (*Driver, *failingEngine, *fakeRegistry, Instance) {
	t.Helper()
	d, eng, reg := newTestDriver(t, func(c *Config) { c.PoolSize = 1 })
	failing := &failingEngine{fakeEngine: eng}
	d.engine = failing
	ctx := context.Background()
	if err := d.EnsureTenant(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	inst, err := d.Bind(ctx, "acme", "agent-1", "cfg", false)
	if err != nil {
		t.Fatal(err)
	}
	d.Wait()
	return d, failing, reg, inst
}

func repair(t *testing.T, d *Driver) {
	t.Helper()
	if err := d.Repair(context.Background()); err != nil {
		t.Fatalf("Repair: %v", err)
	}
}

func assertRemoved(t *testing.T, eng *failingEngine, reg *fakeRegistry, id string) {
	t.Helper()
	if _, err := reg.Get(context.Background(), id); !errors.Is(err, ErrNoRecord) {
		t.Errorf("the row of %s: err = %v, want it removed", id, err)
	}
	if _, err := eng.fakeEngine.InspectContainer(context.Background(), id); !errors.Is(err, ErrNotFound) {
		t.Errorf("the container of %s: err = %v, want it removed", id, err)
	}
}

func TestRepairRemovesAnInstanceWhoseRemovalFailed(t *testing.T) {
	d, eng, reg, inst := boundInstance(t)
	ctx := context.Background()
	eng.down.Store(true)
	if err := d.Remove(ctx, inst.ID, time.Hour); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	eng.down.Store(false)

	repair(t, d)
	d.Wait()

	assertRemoved(t, eng, reg, inst.ID)
	// The retry gives the instance the drain the removal was decided with.
	if got := eng.stopGraces(); !slices.Equal(got, []time.Duration{time.Hour}) {
		t.Errorf("stop graces = %v, want [1h]", got)
	}
}

func TestRepairReplacesAPoolInstanceThatNeverStarted(t *testing.T) {
	d, eng, reg := newTestDriver(t, func(c *Config) { c.PoolSize = 1; c.PoolReadyWait = 50 * time.Millisecond })
	failing := &failingEngine{fakeEngine: eng}
	d.engine = failing
	d.probe = func(context.Context, netip.Addr, int) bool { return false }
	ctx := context.Background()
	failing.down.Store(true) // the engine goes away while the pool instance starts
	if err := d.EnsureTenant(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	stuck := reg.list("acme")
	if len(stuck) != 1 {
		t.Fatalf("rows = %+v, want the one that never started", stuck)
	}
	failing.down.Store(false)
	d.probe = func(context.Context, netip.Addr, int) bool { return true }

	repair(t, d)
	if err := d.SizePool(ctx, "acme", 0); err != nil {
		t.Fatal(err)
	}
	d.Wait()

	assertRemoved(t, failing, reg, stuck[0].ID)
	if rows := reg.list("acme"); len(rows) != 1 || rows[0].State != StateReady {
		t.Errorf("rows = %+v, want one ready pool instance", rows)
	}
}

func TestRepairLeavesARunningRemovalAlone(t *testing.T) {
	d, eng, reg, inst := boundInstance(t)
	eng.stopGate = make(chan struct{})
	if err := d.Remove(context.Background(), inst.ID, time.Hour); err != nil {
		t.Fatal(err)
	}
	repair(t, d)
	repair(t, d)
	close(eng.stopGate)
	d.Wait()

	assertRemoved(t, eng, reg, inst.ID)
	if got := eng.stopGraces(); len(got) != 1 {
		t.Errorf("stop graces = %v, want one stop", got)
	}
}

// A deleted agent does not wait out a drain that already runs.
func TestRemoveAgentShortensARunningDrain(t *testing.T) {
	d, eng, reg, inst := boundInstance(t)
	eng.stopGate = make(chan struct{})
	ctx := context.Background()
	if err := d.Remove(ctx, inst.ID, time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveAgent(ctx, "acme", "agent-1"); err != nil {
		t.Fatal(err)
	}
	want := testConfig().DeleteGrace
	deadline := time.Now().Add(time.Second)
	for !slices.Contains(eng.stopGraces(), want) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := eng.stopGraces(); !slices.Contains(got, want) {
		t.Errorf("stop graces = %v, want a stop at %s", got, want)
	}
	close(eng.stopGate)
	d.Wait()
	assertRemoved(t, eng, reg, inst.ID)
}

// restarted is the driver of a keelgate-agents that restarted after elapsed, on the same engine and registry.
func restarted(t *testing.T, eng *failingEngine, reg *fakeRegistry, elapsed time.Duration) *Driver {
	t.Helper()
	d, err := New(eng, reg, testConfig(), nopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	d.probe = func(context.Context, netip.Addr, int) bool { return true }
	d.now = func() time.Time { return time.Now().Add(elapsed) }
	return d
}

func TestARestartedServiceContinuesADrain(t *testing.T) {
	short := testConfig().DeleteGrace
	for name, tc := range map[string]struct {
		elapsed  time.Duration
		deleted  bool
		min, max time.Duration
		finish   func(*Driver, context.Context) error
	}{
		"with the time left":                    {20 * time.Minute, false, 39 * time.Minute, 40 * time.Minute, (*Driver).Reconcile},
		"with the time left, by a repair":       {20 * time.Minute, false, 39 * time.Minute, 40 * time.Minute, (*Driver).Repair},
		"with the delete grace once it is over": {2 * time.Hour, false, short, short, (*Driver).Reconcile},
		"with the delete grace of its agent":    {0, true, short, short, (*Driver).Reconcile},
	} {
		t.Run(name, func(t *testing.T) {
			d, eng, reg, inst := boundInstance(t)
			ctx := context.Background()
			gate := make(chan struct{})
			eng.stopGate = gate
			if err := d.Remove(ctx, inst.ID, time.Hour); err != nil {
				t.Fatal(err)
			}
			if tc.deleted {
				if err := d.RemoveAgent(ctx, "acme", "agent-1"); err != nil {
					t.Fatal(err)
				}
			}
			again := &failingEngine{fakeEngine: eng.fakeEngine}
			next := restarted(t, again, reg, tc.elapsed)
			if err := tc.finish(next, ctx); err != nil {
				t.Fatal(err)
			}
			next.Wait()
			close(gate)
			d.Wait()

			// The restart may also replace the pool instance, with the delete grace.
			if got := slices.Max(append(again.stopGraces(), 0)); got < tc.min || got > tc.max {
				t.Errorf("stop grace after the restart = %s, want %s to %s", got, tc.min, tc.max)
			}
			assertRemoved(t, again, reg, inst.ID)
		})
	}
}

func TestLaunchThatCannotRemoveItsContainerLeavesItToRepair(t *testing.T) {
	d, eng, reg := newTestDriver(t, func(c *Config) { c.PoolSize = 1 })
	failing := &failingEngine{fakeEngine: eng}
	d.engine = failing
	ctx := context.Background()
	failing.removeFails.Store(true)
	eng.startErr = errors.New("no such device")
	if err := d.EnsureTenant(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	rows := reg.list("acme")
	if len(rows) != 1 || rows[0].State != StateDraining {
		t.Fatalf("rows = %+v, want one draining row", rows)
	}
	failing.removeFails.Store(false)

	repair(t, d)
	d.Wait()

	assertRemoved(t, failing, reg, rows[0].ID)
}

// controlContainers makes the fake engine hold the control containers, on the networks they are connected to.
func controlContainers(eng *fakeEngine, names ...string) {
	eng.mu.Lock()
	defer eng.mu.Unlock()
	eng.external = map[string]bool{}
	for _, n := range names {
		eng.external[n] = true
	}
}

func twoTenants(t *testing.T) (*Driver, *fakeEngine) {
	t.Helper()
	d, eng, _ := newTestDriver(t, func(c *Config) { c.PoolSize = 0 })
	controlContainers(eng, "keelgate-agents", "proxy")
	for _, tenant := range []string{"acme", "globex"} {
		if err := d.EnsureTenant(context.Background(), tenant); err != nil {
			t.Fatal(err)
		}
	}
	d.Wait()
	return d, eng
}

func TestRepairAttachesARecreatedProxyToEveryTenantNetwork(t *testing.T) {
	d, eng := twoTenants(t)
	want := map[string]Endpoint{}
	for name, ends := range eng.connected {
		want[name] = ends["proxy"]
		delete(ends, "proxy") // docker compose up --force-recreate
	}

	repair(t, d)

	for name, ep := range want {
		got, ok := eng.connected[name]["proxy"]
		if !ok || got.Addr != ep.Addr || !slices.Equal(got.Aliases, ep.Aliases) {
			t.Errorf("%s: proxy attached %v at %+v, want %+v", name, ok, got, ep)
		}
	}
}

func TestRepairLeavesAttachedControlContainersAlone(t *testing.T) {
	d, eng := twoTenants(t)
	before := eng.called("network-connect")

	repair(t, d)

	if after := eng.called("network-connect"); after != before {
		t.Errorf("Repair made %d connect calls on attached networks", after-before)
	}
}

func TestRepairGoesOnWithoutAMissingControlContainer(t *testing.T) {
	d, eng := twoTenants(t)
	for _, ends := range eng.connected {
		delete(ends, "proxy")
		delete(ends, "keelgate-agents")
	}
	controlContainers(eng, "keelgate-agents")

	repair(t, d)

	for name, ends := range eng.connected {
		if _, ok := ends["keelgate-agents"]; !ok {
			t.Errorf("%s: keelgate-agents was not attached", name)
		}
		if _, ok := ends["proxy"]; ok {
			t.Errorf("%s: a missing proxy was attached", name)
		}
	}
}

var errRegistryDown = errors.New("dial tcp postgres:5432: connection refused")

// failingRegistry is a fake registry whose writes and listings fail while it is down.
type failingRegistry struct {
	*fakeRegistry
	down atomic.Bool
}

func (r *failingRegistry) Drain(ctx context.Context, id string, until time.Time) error {
	if r.down.Load() {
		return errRegistryDown
	}
	return r.fakeRegistry.Drain(ctx, id, until)
}

func (r *failingRegistry) Delete(ctx context.Context, id string) error {
	if r.down.Load() {
		return errRegistryDown
	}
	return r.fakeRegistry.Delete(ctx, id)
}

func (r *failingRegistry) List(ctx context.Context, tenantID string) ([]Record, error) {
	if r.down.Load() {
		return nil, errRegistryDown
	}
	return r.fakeRegistry.List(ctx, tenantID)
}

// A pool instance that fails while the database is away keeps a row that says it is still coming up. The row counts
// toward the pool, so the pool would stay short of one until a restart.
func TestRepairRemovesACreationThatFailedWhileTheDatabaseWasAway(t *testing.T) {
	d, eng, fake := newTestDriver(t, func(c *Config) { c.PoolSize = 1; c.PoolReadyWait = 50 * time.Millisecond })
	reg := &failingRegistry{fakeRegistry: fake}
	d.reg = reg
	d.probe = func(context.Context, netip.Addr, int) bool {
		reg.down.Store(true) // the database goes away while the instance starts
		return false
	}
	ctx := t.Context()
	if err := d.EnsureTenant(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	if n := len(eng.containers); n != 0 {
		t.Fatalf("containers = %d, want the failed one removed", n)
	}
	reg.down.Store(false)
	d.probe = func(context.Context, netip.Addr, int) bool { return true }

	repair(t, d)
	d.Wait()
	if err := d.SizePool(ctx, "acme", 0); err != nil {
		t.Fatal(err)
	}
	d.Wait()

	if rows := fake.list("acme"); len(rows) != 1 || rows[0].State != StateReady {
		t.Errorf("rows = %+v, want one ready pool instance", rows)
	}
}
