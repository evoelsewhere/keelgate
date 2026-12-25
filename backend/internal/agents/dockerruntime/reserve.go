package dockerruntime

import (
	"context"
	"fmt"
	"maps"
	"time"
)

// reservationTTL is how long the host keeps memory for the sandbox of a run that was placed. A run asks for its sandbox
// with its first command, so one that did not by then most likely needs none.
const reservationTTL = 5 * time.Minute

// overtakeLimit is how long a queued run lets later ones that need less memory start before it. One that needs as much
// never does.
const overtakeLimit = 5 * time.Minute

// reservation is the host memory kept for a run that was placed and has no sandbox yet.
type reservation struct {
	agentTypeID string
	sandbox     int64
	// container is the memory of the agent container the run binds, zero once it is bound.
	container int64
	at        time.Time
}

func runWaiter(runID string) string { return "run/" + runID }

// Ahead is a queued run that stands before another one in line and waits for host memory.
type Ahead struct {
	Bytes int64
	// Since is when it began to wait for memory.
	Since time.Time
}

// ShortError is the ErrHostBudget of a request that waits for memory: what it needs, and what the host has free beside
// what others hold, were promised or come first for. Sandbox is the part of Needed that is for a run's sandbox.
type ShortError struct{ Needed, Sandbox, Free int64 }

func (e *ShortError) Error() string {
	return fmt.Sprintf("%v: %d MiB needed, %d MiB free", ErrHostBudget, e.Needed>>20, e.Free>>20)
}

func (e *ShortError) Unwrap() error { return ErrHostBudget }

// ReserveSandbox keeps host memory for the sandbox a run will ask for, and for its agent's container when the agent has
// none, so that a run starts only when it can also work. It fails with a ShortError, and the run counts as waiting, when
// the host has no room beside what others hold, were promised or come first for. ahead are the runs before it in line. A
// sandbox that would not fit an empty host is not waited for.
func (d *Driver) ReserveSandbox(ctx context.Context, tenantID, agentTypeID, runID string, bytes int64, ahead []Ahead) error {
	budget := d.budget()
	if budget <= 0 || d.checkEverFits(KindSandbox, bytes) != nil {
		return nil
	}
	d.budgetMu.Lock()
	defer d.budgetMu.Unlock()
	recs, err := d.reg.ListAll(ctx)
	if err != nil {
		return fmt.Errorf("list instances to reserve a sandbox: %w", err)
	}
	infos, err := d.engine.ListContainers(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		return fmt.Errorf("list containers to reserve a sandbox: %w", err)
	}
	held, used := heldMemory(infos)
	r := reservation{agentTypeID: agentTypeID, sandbox: bytes, container: d.cfg.SessionManager.Memory, at: d.now()}
	for _, rec := range recs {
		switch {
		case inPool(rec):
			// A run binds it, or a sandbox takes its memory.
			used -= held[rec.ID]
		case rec.Kind == KindAgent && rec.AgentTypeID == agentTypeID && rec.State == StateBound:
			r.container = 0
		}
	}
	need := r.sandbox + r.container
	if free := budget - used - d.promised(KindSandbox, runID) - d.firstInLine(need, ahead); need > free {
		d.noteWaiter(runWaiter(runID), waiter{kind: KindSandbox, tenantID: tenantID, bytes: need, queued: true})
		return &ShortError{Needed: need, Sandbox: r.sandbox, Free: max(free, 0)}
	}
	d.mu.Lock()
	d.reserved[runID] = r
	d.mu.Unlock()
	d.served(runWaiter(runID))
	return nil
}

// ReleaseSandbox gives back what ReserveSandbox keeps for the run.
func (d *Driver) ReleaseSandbox(runID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.reserved, runID)
}

// promised is the memory kept for the runs other than runID. For a pool instance it leaves out the containers, since the
// instance is what one of those runs binds.
func (d *Driver) promised(kind Kind, runID string) int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	maps.DeleteFunc(d.reserved, func(_ string, r reservation) bool { return d.now().Sub(r.at) >= reservationTTL })
	var sum int64
	for id, r := range d.reserved {
		if id != runID {
			sum += r.sandbox
			if kind == KindSandbox {
				sum += r.container
			}
		}
	}
	return sum
}

// firstInLine is the memory a run that needs need bytes must leave to others: to the sandboxes of runs that work already,
// and to the runs ahead of it that need no more than it does or let others pass for overtakeLimit.
func (d *Driver) firstInLine(need int64, ahead []Ahead) int64 {
	var sum int64
	for _, w := range d.waiters() {
		if w.kind == KindSandbox && !w.queued {
			sum += w.bytes
		}
	}
	for _, a := range ahead {
		if a.Bytes <= need || d.now().Sub(a.Since) >= overtakeLimit {
			sum += a.Bytes
		}
	}
	return sum
}

// containerBound takes the agent's container out of what is kept for its runs.
func (d *Driver) containerBound(agentTypeID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, r := range d.reserved {
		if r.agentTypeID == agentTypeID {
			r.container = 0
			d.reserved[id] = r
		}
	}
}

// NoteQueuedRun records that a run of the agent waits for one more container, because those it has are full.
func (d *Driver) NoteQueuedRun(ctx context.Context, tenantID, agentTypeID string) error {
	want := d.cfg.SessionManager.Memory
	if d.checkEverFits(KindAgent, want) != nil || d.checkBudget(ctx, launchPlan{kind: KindPool, spec: ContainerSpec{Memory: want}}) == nil {
		return nil
	}
	d.noteWaiter(agentWaiter(agentTypeID), waiter{kind: KindAgent, tenantID: tenantID, bytes: want})
	return nil
}
