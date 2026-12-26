package dockerruntime

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
)

func TestAutoBudget(t *testing.T) {
	for _, tc := range []struct {
		name        string
		total, want int64
	}{
		{"unreported", 0, 0},
		{"large host keeps 2 GiB for the platform", 64 * gib, 62 * gib},
		{"4 GiB is where both rules meet", 4 * gib, 2 * gib},
		{"small host keeps half", 3 * gib, 3 * gib / 2},
		{"whole MiB", 8*gib + 12345, 6 * gib},
	} {
		if got := AutoBudget(tc.total); got != tc.want {
			t.Errorf("%s: AutoBudget(%d) = %d, want %d", tc.name, tc.total, got, tc.want)
		}
	}
}

func TestFigures(t *testing.T) {
	for _, tc := range []struct {
		name     string
		auto     bool
		explicit int64
		budget   int64
	}{
		{"automatic", true, 0, 10 * gib},
		{"explicit", false, 6 * gib, 6 * gib},
		{"none", false, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, eng, _ := newTestDriver(t, func(c *Config) { c.AutoHostMemoryBudget, c.HostMemoryBudget = tc.auto, tc.explicit })
			if got := d.Figures(); got.CPUs != 0 || got.MemoryBytes != 0 || got.DiskLimit != DiskLimitUnknown {
				t.Fatalf("before the first read: %+v", got)
			}
			eng.info.NCPU, eng.info.MemTotal = 12, 12*gib
			if err := d.RefreshFigures(context.Background()); err != nil {
				t.Fatal(err)
			}
			got := d.Figures()
			if got.CPUs != 12 || got.MemoryBytes != 12*gib || got.Budget != tc.budget {
				t.Errorf("figures = %+v, want 12 CPUs, 12 GiB and budget %d", got, tc.budget)
			}
		})
	}
}

// A server without a run says that nothing is in use, although its pool holds instances ready.
func TestFiguresCountOnlyWhatAgentsHold(t *testing.T) {
	d, _, _ := newTestDriver(t, nil)
	ctx := context.Background()
	used := func() int64 {
		t.Helper()
		if err := d.RefreshFigures(ctx); err != nil {
			t.Fatal(err)
		}
		return d.Figures().Used
	}
	if err := d.EnsureTenant(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	if held, _, err := d.MemoryInUse(ctx); err != nil || held == 0 {
		t.Fatalf("the pool holds %d bytes, %v; the test needs a filled pool", held, err)
	}
	if got := used(); got != 0 {
		t.Errorf("used = %d with only the pool, want 0", got)
	}
	f := d.Figures()
	if f.ReadAt.IsZero() || len(f.Holdings) == 0 || !f.Holdings[0].Spare || f.Holdings[0].TenantID != "acme" || f.Holdings[0].Bytes == 0 {
		t.Errorf("holdings = %+v read at %v, want the spare instance of acme", f.Holdings, f.ReadAt)
	}
	boundHost(t, d)
	if got, want := used(), d.cfg.SessionManager.Memory; got != want {
		t.Errorf("used = %d with one bound instance, want %d", got, want)
	}
}

// The automatic budget is the one the driver enforces.
func TestAutoBudgetIsEnforced(t *testing.T) {
	d, eng, _ := newTestDriver(t, func(c *Config) { c.AutoHostMemoryBudget = true })
	eng.info.MemTotal = 8 * gib
	if err := d.RefreshFigures(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := d.checkBudget(context.Background(), launchPlan{spec: ContainerSpec{Memory: 6 * gib}}); err != nil {
		t.Errorf("6 GiB of 6 GiB: %v", err)
	}
	if err := d.checkBudget(context.Background(), launchPlan{spec: ContainerSpec{Memory: 6*gib + 1}}); !errors.Is(err, ErrHostBudget) {
		t.Errorf("above the budget: %v, want ErrHostBudget", err)
	}
	if _, budget, err := d.MemoryInUse(context.Background()); err != nil || budget != 6*gib {
		t.Errorf("MemoryInUse budget = %d, %v", budget, err)
	}
}

func TestDiskLimitProbe(t *testing.T) {
	for _, tc := range []struct {
		name     string
		quotaErr error
		want     DiskLimit
	}{
		{"engine limits volumes", nil, DiskLimitEnforced},
		{"engine refuses a size", errors.New("quota size requested but no quota support"), DiskLimitNotEnforced},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, eng, _ := newTestDriver(t, nil)
			eng.quotaErr = tc.quotaErr
			if err := d.RefreshFigures(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := d.Figures().DiskLimit; got != tc.want {
				t.Errorf("disk limit = %q, want %q", got, tc.want)
			}
			if len(eng.volumes) != 0 {
				t.Errorf("the probe left volumes: %v", eng.volumes)
			}
		})
	}
}

// Each container is paired with its memory: a service with the agent of its sandbox, a row without a container left out.
func TestHoldingsOf(t *testing.T) {
	recs := []Record{
		{ID: "a", TenantID: "acme", AgentTypeID: "builder", Kind: KindAgent, State: StateBound},
		{ID: "b", TenantID: "acme", AgentTypeID: "builder", Kind: KindSandbox, State: StateReady, RunID: "run-1"},
		{ID: "gone", TenantID: "acme", AgentTypeID: "builder", Kind: KindAgent, State: StateBound},
		{ID: "p", TenantID: "acme", Kind: KindPool, State: StateReady},
	}
	container := func(id, memory string, labels map[string]string) ContainerInfo {
		all := map[string]string{LabelMemory: memory}
		maps.Copy(all, labels)
		return ContainerInfo{ID: id, Labels: all}
	}
	infos := []ContainerInfo{
		container("a", "10", nil), container("b", "20", nil), container("p", "40", nil),
		container("s", "5", map[string]string{LabelTenant: "acme", LabelKind: string(KindService), LabelSandboxRun: "run-1"}),
	}
	held, _ := heldMemory(infos)
	want := []Holding{
		{TenantID: "acme", AgentTypeID: "builder", Kind: KindAgent, State: StateBound, Bytes: 10},
		{TenantID: "acme", AgentTypeID: "builder", Kind: KindSandbox, State: StateReady, Bytes: 20},
		{TenantID: "acme", Kind: KindPool, State: StateReady, Bytes: 40, Spare: true},
		{TenantID: "acme", AgentTypeID: "builder", Kind: KindService, State: StateReady, Bytes: 5},
	}
	if got := holdingsOf(recs, infos, held); !slices.Equal(got, want) {
		t.Errorf("holdings = %+v, want %+v", got, want)
	}
}
