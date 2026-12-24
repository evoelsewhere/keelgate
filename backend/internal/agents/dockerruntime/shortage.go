package dockerruntime

import (
	"context"
	"fmt"
	"maps"
	"time"
)

// shortageTTL is how long a refused request counts as waiting after its last refusal. A waiting run is retried each
// second and a waiting sandbox after some seconds, so a request that ended is soon forgotten.
const shortageTTL = time.Minute

// waiter is a request the host memory budget refused: a sandbox, or the container of a run whose agent has none. A warm
// spare for a pool is never one (docs/adr/2026-12-15-docker-runtime.md, Amendment 5).
type waiter struct {
	kind     Kind
	tenantID string
	bytes    int64
	at       time.Time
}

func sandboxWaiter(runID string) string     { return "sandbox/" + runID }
func agentWaiter(agentTypeID string) string { return "agent/" + agentTypeID }

// noteWaiter records a refused request, or renews it.
func (d *Driver) noteWaiter(key string, w waiter) {
	d.mu.Lock()
	defer d.mu.Unlock()
	w.at = d.now()
	d.waiting[key] = w
}

// served forgets a request whose container exists.
func (d *Driver) served(key string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.waiting, key)
}

// waiters returns the requests that still wait and drops the others.
func (d *Driver) waiters() map[string]waiter {
	d.mu.Lock()
	defer d.mu.Unlock()
	maps.DeleteFunc(d.waiting, func(_ string, w waiter) bool { return d.now().Sub(w.at) >= shortageTTL })
	return maps.Clone(d.waiting)
}

// waitingAgents counts, per tenant, the agents whose run waits for a container.
func waitingAgents(waiting map[string]waiter) map[string]int {
	out := map[string]int{}
	for _, w := range waiting {
		if w.kind == KindAgent {
			out[w.tenantID]++
		}
	}
	return out
}

// spareHeldBack reports whether a new pool instance of the tenant would take memory a refused request waits for: some
// request waits, and the tenant's pool already holds an instance for each of its waiting agents.
func (d *Driver) spareHeldBack(ctx context.Context, tenantID string) (bool, error) {
	waiting := d.waiters()
	if len(waiting) == 0 {
		return false, nil
	}
	have, err := d.pool(ctx, tenantID)
	if err != nil {
		return false, err
	}
	d.mu.Lock()
	cold := int(d.waits[tenantID])
	d.mu.Unlock()
	return len(have) >= max(cold, waitingAgents(waiting)[tenantID]), nil
}

// SandboxMemory is the memory the budget counts for each run's sandbox and its services, by run id.
func (d *Driver) SandboxMemory(ctx context.Context) (map[string]int64, error) {
	infos, err := d.engine.ListContainers(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		return nil, fmt.Errorf("list sandboxes for their memory: %w", err)
	}
	held, _ := heldMemory(infos)
	out := map[string]int64{}
	for _, c := range infos {
		if kind := Kind(c.Labels[LabelKind]); kind == KindSandbox || kind == KindService {
			out[c.Labels[LabelRun]] += held[c.ID]
		}
	}
	return out, nil
}

// MemoryShortage is how many bytes of the host memory budget the waiting requests still miss, zero when none waits. It
// counts neither the containers already being removed nor the ready pool instances no waiting agent will bind, since a
// waiting request takes those itself.
func (d *Driver) MemoryShortage(ctx context.Context) (int64, error) {
	if len(d.waiters()) == 0 || d.budget() <= 0 {
		return 0, nil
	}
	// No container is created while the usage and the requests are read.
	d.budgetMu.Lock()
	defer d.budgetMu.Unlock()
	// The rows are read before the requests, so a bind in between cannot count a request and lose its pool instance.
	// The removals are read before the containers, so a removal that ends in between is not counted twice.
	recs, err := d.reg.ListAll(ctx)
	if err != nil {
		return 0, fmt.Errorf("list instances for the memory shortage: %w", err)
	}
	waiting := d.waiters()
	d.mu.Lock()
	removing := maps.Clone(d.removals)
	d.mu.Unlock()
	infos, err := d.engine.ListContainers(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		return 0, fmt.Errorf("list containers for the memory shortage: %w", err)
	}
	held, total := heldMemory(infos)
	unbound := waitingAgents(waiting)
	for _, r := range recs {
		switch {
		case removing[r.ID].running:
			total -= held[r.ID]
		case !inPool(r):
		case unbound[r.TenantID] > 0:
			// A waiting agent of the tenant binds it.
			unbound[r.TenantID]--
		case r.State == StateReady:
			total -= held[r.ID]
		}
	}
	var need int64
	for _, w := range waiting {
		if w.kind == KindSandbox {
			need += w.bytes
		}
	}
	for _, n := range unbound {
		need += int64(n) * d.cfg.SessionManager.Memory
	}
	if need == 0 {
		return 0, nil
	}
	return max(0, total+need-d.budget()), nil
}
