package dockerruntime

import (
	"context"
	"errors"
	"testing"
	"time"
)

const gib = int64(1 << 30)

func shortage(t *testing.T, d *Driver) int64 {
	t.Helper()
	short, err := d.MemoryShortage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(short) == 0 {
		return 0
	}
	return short[len(short)-1]
}

func poolSize(t *testing.T, d *Driver, tenantID string) int {
	t.Helper()
	recs, err := d.pool(context.Background(), tenantID)
	if err != nil {
		t.Fatal(err)
	}
	return len(recs)
}

// The budget holds two containers, both bound, and a third agent's run waits.
func waitingRun(t *testing.T) (d *Driver, first Instance) {
	t.Helper()
	d, _, _ = newTestDriver(t, func(c *Config) { c.HostMemoryBudget = 2 * gib })
	ctx := context.Background()
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()
	first, err := d.Bind(ctx, "acme", "agent-1", "cfg", true)
	if err != nil {
		t.Fatal(err)
	}
	d.Wait()
	if _, err = d.Bind(ctx, "acme", "agent-2", "cfg", true); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	if _, err = d.Bind(ctx, "acme", "agent-3", "cfg", true); !errors.Is(err, ErrHostBudget) {
		t.Fatalf("err = %v, want ErrHostBudget", err)
	}
	d.Wait()
	return d, first
}

func TestARefusedPoolFillOrIdleBindIsNoShortage(t *testing.T) {
	d, _, _ := newTestDriver(t, func(c *Config) { c.HostMemoryBudget = gib; c.PoolSize = 2 })
	ctx := context.Background()
	_ = d.EnsureTenant(ctx, "acme")
	d.Wait()
	if _, err := d.Bind(ctx, "acme", "agent-1", "cfg", false); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	if _, err := d.Bind(ctx, "acme", "agent-2", "cfg", false); !errors.Is(err, ErrNoPoolInstance) {
		t.Fatalf("err = %v, want ErrNoPoolInstance", err)
	}
	d.Wait()
	if got := shortage(t, d); got != 0 {
		t.Errorf("shortage = %d, want none with nobody waiting", got)
	}
}

func TestAWaitingRunGetsTheFreedMemory(t *testing.T) {
	d, first := waitingRun(t)
	ctx := context.Background()
	if got := shortage(t, d); got != gib {
		t.Fatalf("shortage = %d, want 1 GiB", got)
	}
	if err := d.Remove(ctx, first.ID, 0); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	if got := shortage(t, d); got != 0 {
		t.Errorf("shortage = %d once the memory is free, want 0", got)
	}
	// An agent with no run does not take the memory.
	if _, err := d.Bind(ctx, "acme", "agent-4", "cfg", false); !errors.Is(err, ErrNoPoolInstance) {
		t.Errorf("err = %v, want ErrNoPoolInstance for a bind that places no run", err)
	}
	_ = d.SizePool(ctx, "acme", 1)
	d.Wait()
	if _, err := d.Bind(ctx, "acme", "agent-3", "cfg", true); err != nil {
		t.Fatalf("the waiting run: %v", err)
	}
	d.Wait()
	if len(d.waiters()) != 0 {
		t.Errorf("waiters = %v, want none once the run has its container", d.waiters())
	}
}

// A sandbox no empty host could hold beside its agent is refused for good and does not count as waiting.
func TestASandboxThatNeverFitsDoesNotWait(t *testing.T) {
	d, _, _ := newTestDriver(t, func(c *Config) { c.HostMemoryBudget = 4 * gib })
	host := boundHost(t, d)
	req := sandboxRequest(host.ID)
	req.Memory = 4 * gib
	if _, err := d.ProvisionSandbox(context.Background(), req); !errors.Is(err, ErrNeverFits) {
		t.Fatalf("err = %v, want ErrNeverFits", err)
	}
	if len(d.waiters()) != 0 {
		t.Errorf("waiters = %v, want none", d.waiters())
	}
}

func TestSandboxMemoryIsWhatEachRunHolds(t *testing.T) {
	d, _, _ := newTestDriver(t, func(c *Config) { c.HostMemoryBudget = 8 * gib })
	host := boundHost(t, d)
	req := sandboxRequest(host.ID)
	req.Memory = 3 * gib
	if _, err := d.ProvisionSandbox(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	got, err := d.SandboxMemory(context.Background())
	if err != nil || len(got) != 1 || got[req.RunID] != 3*gib {
		t.Errorf("SandboxMemory = %v, %v, want 3 GiB for %s", got, err, req.RunID)
	}
}

func TestAWaitingSandboxGetsTheMemoryBeforeThePool(t *testing.T) {
	d, _, _ := newTestDriver(t, func(c *Config) { c.HostMemoryBudget = 4 * gib })
	host := boundHost(t, d)
	d.Wait()
	ctx := context.Background()
	other, err := d.Bind(ctx, "acme", "agent-2", "cfg", true)
	if err != nil {
		t.Fatal(err)
	}
	d.Wait()
	req := sandboxRequest(host.ID)
	req.Memory = 3 * gib
	if _, err = d.ProvisionSandbox(ctx, req); !errors.Is(err, ErrHostBudget) {
		t.Fatalf("err = %v, want ErrHostBudget", err)
	}
	// 4 GiB held, 3 asked: the two idle pool instances give 2, one agent's container is missing.
	if got := shortage(t, d); got != gib {
		t.Fatalf("shortage = %d, want 1 GiB", got)
	}
	// A removal under way counts as free.
	d.startRemoval(other.ID, 0)
	if got := shortage(t, d); got != 0 {
		t.Errorf("shortage = %d during a removal, want 0", got)
	}
	d.endRemoval(other.ID, nil)
	if err = d.Remove(ctx, other.ID, 0); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	had := poolSize(t, d, "acme")
	_ = d.SizePool(ctx, "acme", 0)
	d.Wait()
	if got := poolSize(t, d, "acme"); got != had {
		t.Errorf("pool = %d, want %d: no spare while the sandbox waits", got, had)
	}
	if _, err = d.ProvisionSandbox(ctx, req); err != nil {
		t.Fatalf("the waiting sandbox: %v", err)
	}
	d.Wait()
	if len(d.waiters()) != 0 {
		t.Errorf("waiters = %v, want none once the sandbox exists", d.waiters())
	}
}

func TestAShortageExpires(t *testing.T) {
	d, _ := waitingRun(t)
	later := time.Now().Add(shortageTTL)
	d.now = func() time.Time { return later }
	if got := shortage(t, d); got != 0 {
		t.Errorf("shortage = %d after %s, want 0", got, shortageTTL)
	}
}
