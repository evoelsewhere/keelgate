package dockerruntime

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEnsureTenantCreatesInternalNetworkAttachesControlAndFillsPool(t *testing.T) {
	d, eng, reg := newTestDriver(t, nil)
	ctx := context.Background()
	if err := d.EnsureTenant(ctx, "acme"); err != nil {
		t.Fatalf("EnsureTenant: %v", err)
	}
	d.Wait()

	n := eng.networks["keelgate-t-acme"]
	if !n.Internal || n.Subnet != netip.MustParsePrefix("172.30.0.0/24") {
		t.Fatalf("network = %+v, want internal 172.30.0.0/24", n)
	}
	if got := eng.connected["keelgate-t-acme"]["keelgate-agents"].Addr; got != netip.MustParseAddr("172.30.0.2") {
		t.Errorf("keelgate-agents attached at %s, want 172.30.0.2", got)
	}
	if got := eng.connected["keelgate-t-acme"]["proxy"].Aliases; !slices.Contains(got, "identity") {
		t.Errorf("proxy aliases = %v, want identity", got)
	}
	recs, _ := reg.List(ctx, "acme")
	if len(recs) != 2 {
		t.Fatalf("pool holds %d instances, want 2", len(recs))
	}
	for _, r := range recs {
		if r.Kind != KindPool || r.State != StateReady {
			t.Errorf("record %+v, want a ready pool instance", r)
		}
	}
	if recs[0].Addr == recs[1].Addr {
		t.Errorf("two instances share address %s", recs[0].Addr)
	}
}

func TestSecondTenantGetsItsOwnSubnet(t *testing.T) {
	d, eng, _ := newTestDriver(t, nil)
	ctx := context.Background()
	for _, tenant := range []string{"a", "b"} {
		if _, err := d.tenantNetwork(ctx, tenant); err != nil {
			t.Fatal(err)
		}
	}
	if eng.networks["keelgate-t-a"].Subnet == eng.networks["keelgate-t-b"].Subnet {
		t.Fatal("two tenants share a subnet")
	}
}

func TestTenantNetworkRefusesANetworkWithARouteOut(t *testing.T) {
	d, eng, _ := newTestDriver(t, nil)
	eng.networks["keelgate-t-acme"] = Network{Name: "keelgate-t-acme", Subnet: netip.MustParsePrefix("172.30.5.0/24"), Internal: false, Labels: map[string]string{LabelManaged: "true"}}
	if _, err := d.tenantNetwork(context.Background(), "acme"); !errors.Is(err, ErrNetworkNotInternal) {
		t.Fatalf("err = %v, want ErrNetworkNotInternal", err)
	}
}

func TestPoolContainerHardeningBaseline(t *testing.T) {
	d, eng, _ := newTestDriver(t, nil)
	if err := d.EnsureTenant(context.Background(), "acme"); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	for _, c := range eng.containers {
		s := c.spec
		if !s.ReadOnlyRootfs || s.User != "100:100" || !slices.Equal(s.CapDrop, []string{"ALL"}) || len(s.CapAdd) != 0 {
			t.Errorf("hardening missing: ro=%v user=%q drop=%v add=%v", s.ReadOnlyRootfs, s.User, s.CapDrop, s.CapAdd)
		}
		if !slices.Contains(s.SecurityOpt, "no-new-privileges") || slices.ContainsFunc(s.SecurityOpt, func(o string) bool { return strings.HasPrefix(o, "seccomp=") }) {
			t.Errorf("security options = %v, want no-new-privileges and the default seccomp profile", s.SecurityOpt)
		}
		if s.Network != "keelgate-t-acme" || !s.Endpoint.Addr.IsValid() {
			t.Errorf("network %q addr %s, want the tenant network at a static address", s.Network, s.Endpoint.Addr)
		}
		if s.Labels[LabelTenant] != "acme" || s.Labels[LabelKind] != "pool" || s.Labels[LabelManaged] != "true" {
			t.Errorf("labels = %v", s.Labels)
		}
	}
}

func TestBindTakesAPoolInstanceAndRefillsThePool(t *testing.T) {
	d, _, reg := newTestDriver(t, nil)
	ctx := context.Background()
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()

	inst, err := d.Bind(ctx, "acme", "agent-1", "cfg1", true)
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	d.Wait()
	if inst.Kind != KindAgent || inst.AgentTypeID != "agent-1" || inst.Generation != 2 || !inst.Busy {
		t.Errorf("bound = %+v", inst)
	}
	recs, _ := reg.List(ctx, "acme")
	var pool, agent int
	for _, r := range recs {
		switch r.Kind {
		case KindPool:
			pool++
		case KindAgent:
			agent++
		}
	}
	if pool != 2 || agent != 1 {
		t.Errorf("pool=%d agent=%d, want the pool refilled to 2 and one agent instance", pool, agent)
	}
	if ev := reg.eventList(); len(ev) != 1 || !strings.HasPrefix(ev[0], "bind ") {
		t.Errorf("events = %v, want one bind", ev)
	}
}

func TestBindWithAnEmptyPoolReportsNoPoolInstance(t *testing.T) {
	d, _, _ := newTestDriver(t, func(c *Config) { c.PoolSize = 0 })
	_, err := d.Bind(context.Background(), "acme", "agent-1", "cfg", false)
	if !errors.Is(err, ErrNoPoolInstance) {
		t.Fatalf("err = %v, want ErrNoPoolInstance", err)
	}
}

func TestInstancesReportWarmReadyAndFinished(t *testing.T) {
	d, eng, _ := newTestDriver(t, nil)
	ctx := context.Background()
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()
	a, _ := d.Bind(ctx, "acme", "agent-1", "cfg", false)
	b, _ := d.Bind(ctx, "acme", "agent-1", "cfg", false)
	d.Wait()

	if err := d.Shrink(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	eng.containers[b.ID].info.Status, eng.containers[b.ID].info.Running = "exited", false

	got, err := d.Instances(ctx, "acme", "agent-1")
	if err != nil || len(got) != 2 {
		t.Fatalf("Instances = %v, %v", got, err)
	}
	byID := map[string]Instance{got[0].ID: got[0], got[1].ID: got[1]}
	if x := byID[a.ID]; !x.Ready || !x.Warm || x.Finished {
		t.Errorf("shrunk instance = %+v, want ready and warm", x)
	}
	if x := byID[b.ID]; !x.Finished || x.Ready || x.OutOfMemory {
		t.Errorf("exited instance = %+v, want finished", x)
	}
	// The kernel stopped it for running out of memory. The flag alone also shows on one that lost a process earlier.
	for code, want := range map[int]bool{137: true, 0: false} {
		eng.containers[b.ID].info.OOMKilled, eng.containers[b.ID].info.ExitCode = true, code
		got, _ = d.Instances(ctx, "acme", "agent-1")
		for _, x := range got {
			if x.ID == b.ID && x.OutOfMemory != want {
				t.Errorf("exit code %d: out of memory = %t, want %t", code, x.OutOfMemory, want)
			}
		}
	}
	if err = d.Grow(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = d.Instances(ctx, "acme", "agent-1")
	for _, x := range got {
		if x.ID == a.ID && x.Warm {
			t.Error("a grown instance is still warm")
		}
	}
	if eng.containers[a.ID].info.Memory != 1<<30 {
		t.Error("the hard limit changed on a resize")
	}
}

func TestShrinkAndGrowAreIdempotent(t *testing.T) {
	d, eng, _ := newTestDriver(t, nil)
	ctx := context.Background()
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()
	a, _ := d.Bind(ctx, "acme", "agent-1", "cfg", false)
	d.Wait()
	_ = d.Shrink(ctx, a.ID)
	before := eng.called("container-update")
	_ = d.Shrink(ctx, a.ID)
	if eng.called("container-update") != before {
		t.Error("a second shrink updated the container again")
	}
}

func TestRemoveDrainsThenDeletesTheRowAndVolume(t *testing.T) {
	d, eng, reg := newTestDriver(t, nil)
	ctx := context.Background()
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()
	a, _ := d.Bind(ctx, "acme", "agent-1", "cfg", true)
	d.Wait()
	name := eng.containers[a.ID].info.Name

	if err := d.Remove(ctx, a.ID, 0); err != nil {
		t.Fatal(err)
	}
	if r, _ := reg.Get(ctx, a.ID); r.State != StateDraining && r.ID != "" {
		t.Errorf("state right after Remove = %q, want draining", r.State)
	}
	d.Wait()
	if _, ok := eng.containers[a.ID]; ok {
		t.Error("the container is still there")
	}
	if _, err := reg.Get(ctx, a.ID); !errors.Is(err, ErrNoRecord) {
		t.Errorf("row err = %v, want removed", err)
	}
	if _, ok := eng.volumes[workspaceVolume(name)]; ok {
		t.Error("the workspace volume is still there")
	}
	events := reg.eventList()
	if events[len(events)-1] != "remove "+a.ID {
		t.Errorf("events = %v, want a remove event last", events)
	}
}

func TestHostMemoryBudgetRefusesAContainerOverTheBudget(t *testing.T) {
	d, _, _ := newTestDriver(t, func(c *Config) { c.HostMemoryBudget = 2<<30 + 1<<20; c.PoolSize = 3 })
	ctx := context.Background()
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()
	used, budget, err := d.MemoryInUse(ctx)
	if err != nil || used != 2<<30 || budget != 2<<30+1<<20 {
		t.Fatalf("used=%d budget=%d err=%v, want two 1 GiB containers held", used, budget, err)
	}
	if _, err = d.launchPoolInstance(ctx, "acme"); !errors.Is(err, ErrHostBudget) {
		t.Fatalf("err = %v, want ErrHostBudget", err)
	}
}

// The default install: a 6 GiB budget holds one agent, a pool of two and no room for a 4 GiB sandbox.
func TestASandboxTakesMemoryFromTheIdlePool(t *testing.T) {
	d, _, _ := newTestDriver(t, func(c *Config) { c.HostMemoryBudget = 6 << 30 })
	host := boundHost(t, d)
	ctx := context.Background()
	req := sandboxRequest(host.ID)
	req.Memory = 4 << 30
	if _, err := d.ProvisionSandbox(ctx, req); err != nil {
		t.Fatalf("a sandbox that fits once the pool shrinks: %v", err)
	}
	d.Wait()
	if recs, _ := d.pool(ctx, "acme"); len(recs) != 1 {
		t.Errorf("pool = %d, want the one instance that still fits", len(recs))
	}
	if used, _, _ := d.MemoryInUse(ctx); used != 6<<30 {
		t.Errorf("held %d MiB, want 6144", used>>20)
	}
}

func TestAPoolIsKeptWhenItsMemoryIsNotEnough(t *testing.T) {
	d, _, _ := newTestDriver(t, func(c *Config) { c.HostMemoryBudget = 4 << 30 })
	host := boundHost(t, d)
	ctx := context.Background()
	req := sandboxRequest(host.ID)
	req.Memory = 4 << 30
	if _, err := d.ProvisionSandbox(ctx, req); !errors.Is(err, ErrHostBudget) {
		t.Fatalf("err = %v, want ErrHostBudget", err)
	}
	if recs, _ := d.pool(ctx, "acme"); len(recs) != 2 {
		t.Errorf("pool = %d, want 2: removing it would not have helped", len(recs))
	}
}

func TestATenantWithAWaitingAgentTakesAnIdleTenantsPool(t *testing.T) {
	d, _, _ := newTestDriver(t, func(c *Config) { c.HostMemoryBudget = 2 << 30 })
	ctx := context.Background()
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()
	_ = d.EnsureTenant(ctx, "globex")
	d.Wait()
	if recs, _ := d.pool(ctx, "globex"); len(recs) != 0 {
		t.Fatalf("globex pool = %d before an agent waits, want 0", len(recs))
	}
	_ = d.SizePool(ctx, "globex", 1)
	d.Wait()
	if recs, _ := d.pool(ctx, "globex"); len(recs) == 0 {
		t.Error("globex has an agent waiting and got no instance, while acme's pool sits idle")
	}
}

func TestSizePoolGrowsWithColdWaitsAndShrinksBack(t *testing.T) {
	d, _, reg := newTestDriver(t, nil)
	ctx := context.Background()
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()
	_ = d.SizePool(ctx, "acme", 2)
	d.Wait()
	if recs, _ := d.pool(ctx, "acme"); len(recs) != 4 {
		t.Fatalf("pool = %d, want 4", len(recs))
	}
	_ = d.SizePool(ctx, "acme", 0)
	d.Wait()
	if recs, _ := d.pool(ctx, "acme"); len(recs) != 2 {
		t.Fatalf("pool = %d after the waits ended, want 2", len(recs))
	}
	if left, _ := reg.List(ctx, "acme"); len(left) != 2 {
		t.Errorf("registry holds %d rows, want 2", len(left))
	}
}

func TestLiveInstanceFollowsTheAgentThenThePool(t *testing.T) {
	d, eng, _ := newTestDriver(t, nil)
	ctx := context.Background()
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()

	up, err := d.LiveInstance(ctx, "acme", "agent-1", time.Minute)
	if err != nil || !up {
		t.Fatalf("with no instance bound, a ready pool instance is coming up: %v %v", up, err)
	}
	a, _ := d.Bind(ctx, "acme", "agent-1", "cfg", false)
	d.Wait()
	// The agent's own instance exists but does not serve and has been started long ago: it is stuck, so the
	// pool does not count.
	d.probe = func(context.Context, netip.Addr, int) bool { return false }
	eng.containers[a.ID].info.StartedAt = time.Now().Add(-time.Hour)
	d.mu.Lock()
	clear(d.readyAt)
	d.mu.Unlock()
	if up, _ = d.LiveInstance(ctx, "acme", "agent-1", time.Minute); up {
		t.Error("a stuck agent instance with a pool behind it counted as coming up")
	}
	eng.containers[a.ID].info.StartedAt = time.Now()
	if up, _ = d.LiveInstance(ctx, "acme", "agent-1", time.Minute); !up {
		t.Error("an agent instance started a moment ago is coming up")
	}
}

func TestReconcileMarksLostRemovesOrphansAndDrainingRows(t *testing.T) {
	d, eng, reg := newTestDriver(t, nil)
	ctx := context.Background()
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()
	recs, _ := reg.List(ctx, "acme")
	gone, draining := recs[0], recs[1]
	delete(eng.containers, gone.ID)
	_ = reg.SetState(ctx, draining.ID, StateDraining)
	orphanID, _ := eng.CreateContainer(ctx, ContainerSpec{Name: "kg-i-orphan", Labels: map[string]string{LabelManaged: "true", LabelTenant: "acme"}})
	eng.volumes["kg-ws-stray"] = map[string]string{LabelManaged: "true"}

	if err := d.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	if r, _ := reg.Get(ctx, gone.ID); r.State != StateLost {
		t.Errorf("a row without a container is %q, want lost", r.State)
	}
	if _, ok := eng.containers[orphanID]; ok {
		t.Error("an unregistered container was not removed")
	}
	if _, ok := eng.volumes["kg-ws-stray"]; ok {
		t.Error("an unused managed volume was not removed")
	}
	if _, err := reg.Get(ctx, draining.ID); !errors.Is(err, ErrNoRecord) {
		t.Error("a draining row was not finished")
	}
}

func TestConfigValidate(t *testing.T) {
	cases := map[string]func(*Config){
		"prefix":      func(c *Config) { c.NetworkPrefix = "" },
		"subnet":      func(c *Config) { c.SubnetBits = 8 },
		"image":       func(c *Config) { c.SessionManager.Image = "" },
		"reservation": func(c *Config) { c.SessionManager.WarmReservation = c.SessionManager.Reservation + 1 },
		"host":        func(c *Config) { c.Control[0].Host = 1 },
		"alias":       func(c *Config) { c.Control[1].Aliases = []string{"identity", c.Control[0].Container} },
	}
	for name, mutate := range cases {
		cfg := testConfig()
		mutate(&cfg)
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: Validate accepted a bad config", name)
		}
	}
	if err := testConfig().Validate(); err != nil {
		t.Errorf("a good config: %v", err)
	}
}

func TestLaunchEnsuresTheImageBeforeItCreatesTheContainer(t *testing.T) {
	d, eng, reg := newTestDriver(t, nil)
	eng.imageErr = errors.New("manifest unknown")
	if _, err := d.launchPoolInstance(context.Background(), "acme"); err == nil || !strings.Contains(err.Error(), "sm:1") {
		t.Fatalf("err = %v, want the image named in the failure", err)
	}
	if eng.called("container-create") != 0 {
		t.Error("a container was created from an image that could not be pulled")
	}
	if recs, _ := reg.List(context.Background(), "acme"); len(recs) != 0 {
		t.Errorf("registry holds %d rows after a failed launch", len(recs))
	}
	eng.imageErr = nil
	if _, err := d.launchPoolInstance(context.Background(), "acme"); err != nil {
		t.Fatal(err)
	}
	if eng.called("image-ensure sm:1") == 0 {
		t.Error("the image was not ensured")
	}
}

func TestTenantNetworkTableFollowsTheNetworks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenant-networks", "tenant-networks.json")
	d, eng, _ := newTestDriver(t, func(c *Config) { c.TenantNetworksPath = path })
	ctx := context.Background()
	read := func() tenantNetworksFile {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("the table was not written: %v", err)
		}
		var f tenantNetworksFile
		if err = json.Unmarshal(raw, &f); err != nil {
			t.Fatalf("table is not JSON: %v: %s", err, raw)
		}
		return f
	}

	// A tenant network is in the table before any container is placed on it.
	if _, err := d.tenantNetwork(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	if got := read().Networks; len(got) != 1 || got[0] != (tenantNetworkEntry{"acme", "172.30.0.0/24"}) {
		t.Fatalf("table = %+v, want acme at 172.30.0.0/24", got)
	}
	if _, err := d.tenantNetwork(ctx, "beta"); err != nil {
		t.Fatal(err)
	}
	got := read().Networks
	if len(got) != 2 || got[1] != (tenantNetworkEntry{"beta", "172.30.1.0/24"}) {
		t.Fatalf("table = %+v, want both tenants with disjoint subnets", got)
	}

	// A preflight network carries no tenant, so it is not in the table. A removed network leaves it on the next sync.
	eng.networks["kg-preflight-x"] = Network{Name: "kg-preflight-x", Subnet: netip.MustParsePrefix("172.30.9.0/24"), Internal: true, Labels: map[string]string{LabelManaged: "true", LabelKind: "preflight"}}
	delete(eng.networks, "keelgate-t-acme")
	if err := d.SyncNetworkTable(ctx); err != nil {
		t.Fatal(err)
	}
	if got = read().Networks; len(got) != 1 || got[0].Tenant != "beta" {
		t.Errorf("table = %+v, want only beta", got)
	}

	// Reconcile rewrites a table that was lost.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	d.tableMu.Lock()
	d.lastTable = nil
	d.tableMu.Unlock()
	if err := d.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if len(read().Networks) != 1 {
		t.Error("Reconcile did not restore the table")
	}
}

func TestTenantNetworkTableIsNotWrittenWithoutAPath(t *testing.T) {
	d, _, _ := newTestDriver(t, nil)
	if _, err := d.tenantNetwork(context.Background(), "acme"); err != nil {
		t.Fatal(err)
	}
	if d.lastTable != nil {
		t.Error("a table was built with no path configured")
	}
}

func TestAFailedTableWriteFailsTheNetworkAndIsRetried(t *testing.T) {
	// A path under a regular file cannot be created.
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, _, _ := newTestDriver(t, func(c *Config) { c.TenantNetworksPath = filepath.Join(blocker, "t.json") })
	if _, err := d.tenantNetwork(context.Background(), "acme"); err == nil {
		t.Fatal("a network with no table was accepted: the proxy would deny every request on it")
	}
	d.mu.Lock()
	_, cached := d.nets["acme"]
	d.mu.Unlock()
	if cached {
		t.Error("the tenant network was cached after its table write failed, so it is never retried")
	}
}

func TestRemoveTenantRemovesPoolAndNetworkUnlessAgentsRun(t *testing.T) {
	d, eng, reg := newTestDriver(t, nil)
	ctx := context.Background()
	if err := d.EnsureTenant(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	if got, err := d.Tenants(ctx); err != nil || !slices.Equal(got, []string{"acme"}) {
		t.Fatalf("Tenants = %v, %v; want acme", got, err)
	}
	inst, err := d.Bind(ctx, "acme", "agent-1", "h", false)
	if err != nil {
		t.Fatal(err)
	}
	d.Wait()
	if err = d.RemoveTenant(ctx, "acme"); !errors.Is(err, ErrTenantBusy) {
		t.Fatalf("RemoveTenant with a bound agent = %v, want ErrTenantBusy", err)
	}
	if _, ok := eng.networks["keelgate-t-acme"]; !ok {
		t.Fatal("the network of a busy tenant is gone")
	}
	if err = d.Remove(ctx, inst.ID, time.Second); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	if err = d.RemoveTenant(ctx, "acme"); err != nil {
		t.Fatalf("RemoveTenant: %v", err)
	}
	if recs, _ := reg.List(ctx, "acme"); len(recs) != 0 {
		t.Errorf("%d instances left, want none", len(recs))
	}
	if got, _ := d.Tenants(ctx); len(got) != 0 {
		t.Errorf("tenants left = %v", got)
	}
	if err = d.RemoveTenant(ctx, "acme"); err != nil {
		t.Errorf("RemoveTenant of a missing tenant = %v, want nil", err)
	}
}

// stopContainers makes the engine hold every container of the driver as stopped, as after a host restart.
func stopContainers(eng *fakeEngine) {
	eng.mu.Lock()
	defer eng.mu.Unlock()
	for _, c := range eng.containers {
		c.info.Running, c.info.Status = false, "exited"
	}
}

func TestReconcileReplacesAPoolThatStoppedWithTheHost(t *testing.T) {
	d, eng, reg := newTestDriver(t, nil)
	ctx := context.Background()
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()
	before, _ := reg.List(ctx, "acme")
	stopContainers(eng)
	left, _ := eng.CreateContainer(ctx, ContainerSpec{Name: "kg-preflight-x", Labels: map[string]string{LabelManaged: "true", LabelKind: "preflight"}})
	eng.containers[left].info.Status = "exited"
	eng.networks["kg-preflight-x"] = Network{Name: "kg-preflight-x", Internal: true, Labels: map[string]string{LabelManaged: "true", LabelKind: "preflight"}}

	if err := d.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	if err := d.SizePool(ctx, "acme", 0); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	for _, r := range before {
		if _, err := reg.Get(ctx, r.ID); !errors.Is(err, ErrNoRecord) {
			t.Errorf("stopped pool instance %s is still registered", r.ID)
		}
	}
	if have, _ := d.pool(ctx, "acme"); len(have) != 2 {
		t.Errorf("pool holds %d instances, want 2 new ones", len(have))
	}
	if _, ok := eng.containers[left]; ok {
		t.Error("the container of an interrupted preflight was not removed")
	}
	if _, ok := eng.networks["kg-preflight-x"]; ok {
		t.Error("the network of an interrupted preflight was not removed")
	}
}

func TestBindSkipsAStoppedPoolInstance(t *testing.T) {
	d, eng, reg := newTestDriver(t, nil)
	ctx := context.Background()
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()
	recs, _ := reg.List(ctx, "acme")
	first, err := d.Bind(ctx, "acme", "probe", "h", false)
	if err != nil {
		t.Fatal(err)
	}
	d.Wait()
	// The oldest ready instance is the one a bind takes next.
	next := recs[0].ID
	if first.ID == next {
		next = recs[1].ID
	}
	eng.mu.Lock()
	eng.containers[next].info.Running, eng.containers[next].info.Status = false, "exited"
	eng.mu.Unlock()
	got, err := d.Bind(ctx, "acme", "agent-1", "h", false)
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	d.Wait()
	if got.ID == next {
		t.Error("the agent was bound to a stopped container")
	}
	if _, err = reg.Get(ctx, next); !errors.Is(err, ErrNoRecord) {
		t.Error("the stopped instance is still registered")
	}
}

func TestAnUpgradeReplacesPoolInstancesAndMarksBoundOnesOutdated(t *testing.T) {
	d, eng, reg := newTestDriver(t, nil)
	ctx := context.Background()
	if err := d.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()
	bound, err := d.Bind(ctx, "acme", "agent-1", "h", false)
	if err != nil {
		t.Fatal(err)
	}
	d.Wait()
	if got, _ := d.Instances(ctx, "acme", "agent-1"); len(got) != 1 || got[0].Outdated {
		t.Fatalf("before the upgrade: %+v", got)
	}
	before, _ := d.pool(ctx, "acme")

	cfg := d.cfg
	cfg.SessionManager.Image = "session-manager:next"
	next, err := New(eng, reg, cfg, d.logger)
	if err != nil {
		t.Fatal(err)
	}
	next.probe = d.probe
	if err = next.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	next.Wait()
	if err = next.SizePool(ctx, "acme", 0); err != nil {
		t.Fatal(err)
	}
	next.Wait()
	for _, r := range before {
		if _, err = reg.Get(ctx, r.ID); !errors.Is(err, ErrNoRecord) {
			t.Errorf("pool instance %s of the old image is still registered", r.ID)
		}
	}
	if have, _ := next.pool(ctx, "acme"); len(have) != 2 {
		t.Errorf("pool holds %d instances, want 2 on the new image", len(have))
	}
	got, _ := next.Instances(ctx, "acme", "agent-1")
	if len(got) != 1 || got[0].ID != bound.ID || !got[0].Outdated || got[0].Finished {
		t.Errorf("the bound instance must stay and be outdated, got %+v", got)
	}
}
