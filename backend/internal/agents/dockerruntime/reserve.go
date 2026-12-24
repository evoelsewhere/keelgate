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

// overtakeLimit is how long a queued run lets later ones that need less memory start before it.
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

// ReserveSandbox keeps host memory for the sandbox a run will ask for, and for its agent's container when the agent has
// none, so that a run starts only when it can also work. It fails with ErrHostBudget, and the run counts as waiting, when
// the host has no room beside what others hold, were promised or waited for longer. A sandbox that would not fit an
// empty host is not waited for.
func (d *Driver) ReserveSandbox(ctx context.Context, tenantID, agentTypeID, runID string, bytes int64) error {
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
	if promised := d.promised(KindSandbox, runID) + d.waitedLonger(runID); used+promised+need > budget {
		d.noteWaiter(runWaiter(runID), waiter{kind: KindSandbox, tenantID: tenantID, bytes: need, queued: true})
		return fmt.Errorf("%w: %d MiB held and %d MiB promised of %d MiB, %d MiB needed for the run and its sandbox",
			ErrHostBudget, used>>20, promised>>20, budget>>20, need>>20)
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

// waitedLonger is the memory the run must leave to others: to the sandboxes of runs that work already, and to queued runs
// that came first and let others pass for overtakeLimit.
func (d *Driver) waitedLonger(runID string) int64 {
	waiting := d.waiters()
	own, queued := waiting[runWaiter(runID)]
	var sum int64
	for key, w := range waiting {
		switch {
		case key == runWaiter(runID) || w.kind != KindSandbox:
		case !w.queued:
			sum += w.bytes
		case d.now().Sub(w.since) >= overtakeLimit && (!queued || w.since.Before(own.since)):
			sum += w.bytes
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
