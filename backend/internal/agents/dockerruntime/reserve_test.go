package dockerruntime

import (
	"context"
	"errors"
	"testing"
	"time"
)

// reserveDriver has a budget of 7 GiB. An agent container takes 1 GiB.
func reserveDriver(t *testing.T) *Driver {
	t.Helper()
	d, _, _ := newTestDriver(t, func(c *Config) { c.HostMemoryBudget = 7 * gib })
	_ = d.EnsureTenant(context.Background(), "acme")
	d.Wait()
	return d
}

func reserve(d *Driver, agent, run string, bytes int64, ahead ...Ahead) error {
	return d.ReserveSandbox(context.Background(), "acme", agent, run, bytes, ahead)
}

// Runs that start together must not take the containers that leave no room for any of their sandboxes.
func TestRunsReserveTheirSandboxBeforeTheyStart(t *testing.T) {
	d := reserveDriver(t)
	ctx := context.Background()
	if err := reserve(d, "agent-1", "run-1", 4*gib); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"2", "3"} {
		if err := reserve(d, "agent-"+id, "run-"+id, 4*gib); !errors.Is(err, ErrHostBudget) {
			t.Fatalf("run %s: err = %v, want ErrHostBudget", id, err)
		}
	}
	// A small run still fits beside the first.
	if err := reserve(d, "agent-4", "run-4", gib/2); err != nil {
		t.Fatalf("the small run: %v", err)
	}
	host, err := d.Bind(ctx, "acme", "agent-1", "cfg", true)
	if err != nil {
		t.Fatal(err)
	}
	d.Wait()
	req := sandboxRequest(host.ID)
	req.RunID, req.Memory = "run-1", 4*gib
	if _, err = d.ProvisionSandbox(ctx, req); err != nil {
		t.Fatalf("the reserved sandbox: %v", err)
	}
	if _, kept := d.reserved["run-1"]; kept {
		t.Error("the reservation outlived the creation of its sandbox")
	}
}

func TestAReservationEnds(t *testing.T) {
	d := reserveDriver(t)
	if err := reserve(d, "agent-1", "run-1", 5*gib); err != nil {
		t.Fatal(err)
	}
	if err := reserve(d, "agent-2", "run-2", 5*gib); !errors.Is(err, ErrHostBudget) {
		t.Fatalf("err = %v, want ErrHostBudget", err)
	}
	d.ReleaseSandbox("run-1")
	if err := reserve(d, "agent-2", "run-2", 5*gib); err != nil {
		t.Fatalf("after the release: %v", err)
	}
	later := time.Now().Add(reservationTTL)
	d.now = func() time.Time { return later }
	if err := reserve(d, "agent-3", "run-3", 5*gib); err != nil {
		t.Fatalf("a run that never asked for its sandbox keeps the memory: %v", err)
	}
}

// Small runs may pass a large one for a while, and then it comes first.
func TestAQueuedRunIsNotOvertakenForEver(t *testing.T) {
	d := reserveDriver(t)
	now := time.Now()
	d.now = func() time.Time { return now }
	if err := reserve(d, "agent-1", "run-1", 2*gib); err != nil {
		t.Fatal(err)
	}
	large := func() error { return reserve(d, "agent-2", "large", 5*gib) }
	short, ok := errors.AsType[*ShortError](large())
	// The run needs a container of 1 GiB too, and the first one keeps 3 GiB of the 7.
	if !ok || short.Needed != 6*gib || short.Sandbox != 5*gib || short.Free != 4*gib {
		t.Fatalf("shortage = %+v, want 6 GiB needed, 5 of them for the sandbox, and 4 GiB free", short)
	}
	ahead := Ahead{Bytes: short.Needed, Since: now}
	if err := reserve(d, "agent-3", "early", gib/2, ahead); err != nil {
		t.Fatalf("a small run right after: %v", err)
	}
	d.ReleaseSandbox("early")
	for range int(overtakeLimit / (30 * time.Second)) {
		now = now.Add(30 * time.Second)
		// The first run keeps its memory all the while.
		r := d.reserved["run-1"]
		r.at = now
		d.reserved["run-1"] = r
		_ = large()
	}
	if err := reserve(d, "agent-4", "late", gib/2, ahead); !errors.Is(err, ErrHostBudget) {
		t.Fatalf("err = %v, want the small run to wait behind the large one", err)
	}
	d.ReleaseSandbox("run-1")
	if err := large(); err != nil {
		t.Fatalf("the large run: %v", err)
	}
}

// Two runs of the same size take free memory in the order of the line, and not by which is tried first.
func TestARunLeavesRoomForThoseAheadThatNeedNoMore(t *testing.T) {
	d := reserveDriver(t)
	first := Ahead{Bytes: 5 * gib, Since: time.Now()}
	err := reserve(d, "agent-2", "second", 4*gib, first)
	if short, ok := errors.AsType[*ShortError](err); !ok || short.Free != 2*gib {
		t.Fatalf("err = %v, want a shortage with the 2 GiB that the first in line leaves free", err)
	}
	if err := reserve(d, "agent-1", "first", 4*gib); err != nil {
		t.Fatalf("the first in line: %v", err)
	}
	if err := reserve(d, "agent-3", "small", gib/2); err != nil {
		t.Fatalf("a run that fits beside it: %v", err)
	}
}

func TestARunWhoseSandboxNeverFitsIsNotHeld(t *testing.T) {
	d := reserveDriver(t)
	if err := reserve(d, "agent-1", "run-1", 7*gib); err != nil {
		t.Errorf("err = %v, want the run to start and its sandbox to say why it cannot", err)
	}
	if len(d.waiters()) != 0 {
		t.Errorf("waiters = %v, want none", d.waiters())
	}
}

// Each entry of the shortage serves one request more, the sandbox of a run at work first.
func TestTheShortageIsCountedInTurn(t *testing.T) {
	d := reserveDriver(t)
	ctx := context.Background()
	host, err := d.Bind(ctx, "acme", "agent-1", "cfg", true)
	if err != nil {
		t.Fatal(err)
	}
	d.Wait()
	req := sandboxRequest(host.ID)
	req.RunID, req.Memory = "run-1", 5*gib
	if _, err = d.ProvisionSandbox(ctx, req); err != nil {
		t.Fatal(err)
	}
	_ = reserve(d, "agent-2", "run-2", 4*gib)
	req.RunID, req.Memory = "run-1b", 2*gib
	if _, err = d.ProvisionSandbox(ctx, req); !errors.Is(err, ErrHostBudget) {
		t.Fatalf("err = %v, want ErrHostBudget", err)
	}
	d.Wait()
	got, err := d.MemoryShortage(ctx)
	// 6 GiB are held. The sandbox misses 1, and the queued run with its container 5 more.
	if err != nil || len(got) != 2 || got[0] != gib || got[1] != 6*gib {
		t.Errorf("shortage = %v, %v, want 1 and 6 GiB", got, err)
	}
}

func TestAnAgentWithFullContainersWaitsForMemory(t *testing.T) {
	d, _ := waitingRun(t)
	d.served(agentWaiter("agent-3"))
	if err := d.NoteQueuedRun(context.Background(), "acme", "agent-1"); err != nil {
		t.Fatal(err)
	}
	if got := shortage(t, d); got != gib {
		t.Errorf("shortage = %d, want 1 GiB for the agent's next container", got)
	}
}
