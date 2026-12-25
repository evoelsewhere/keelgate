package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// The line of queued runs: what each one waits for, and which come first. A run stands in line from its creation, or from
// the time a move gave it.

// WaitReason is what a queued run waits for.
type WaitReason string

// The reasons a queued run waits.
const (
	// WaitMemory is a host whose memory other work holds.
	WaitMemory WaitReason = "memory"
	// WaitAgentLimit is an agent with as many runs at work as it may have.
	WaitAgentLimit WaitReason = "agent_limit"
	// WaitAgentFull is an agent whose containers have no room for one more run.
	WaitAgentFull WaitReason = "agent_full"
	// WaitContainer is a container for the agent that is starting.
	WaitContainer WaitReason = "container"
	// WaitAgentSetup is an agent that is still being set up.
	WaitAgentSetup WaitReason = "agent_setup"
	// WaitRetry is the pause after a start that failed.
	WaitRetry WaitReason = "retry"
	// WaitPaused is a pause of new runs on the whole install. It is never stored.
	WaitPaused WaitReason = "paused"
	// WaitTurn is a run that nothing but the runs before it holds up. It is never stored.
	WaitTurn WaitReason = "turn"
)

// RunWait is what the last attempt to start a run found it waits for. runs.wait_for stores it.
type RunWait struct {
	Reason WaitReason `json:"reason"`
	// Needed and Free are bytes of host memory, for WaitMemory, and Sandbox the part of Needed that is for the run's
	// sandbox. The rest is for its agent's container.
	Needed  int64 `json:"needed,omitempty"`
	Sandbox int64 `json:"sandbox,omitempty"`
	Free    int64 `json:"free,omitempty"`
}

// waitOf is what a run waits for when its start was given up for cause, nil for nothing but its turn.
func waitOf(cause error) *RunWait {
	switch {
	case errors.Is(cause, errHostFull):
		w := &RunWait{Reason: WaitMemory}
		if short, ok := errors.AsType[*dockerruntime.ShortError](cause); ok {
			w.Needed, w.Sandbox, w.Free = short.Needed, short.Sandbox, short.Free
		}
		return w
	case errors.Is(cause, errAgentAtTotal):
		return &RunWait{Reason: WaitAgentLimit}
	case errors.Is(cause, errNoFreeInstance):
		return &RunWait{Reason: WaitAgentFull}
	case errors.Is(cause, errAgentProvisioning):
		return &RunWait{Reason: WaitAgentSetup}
	case errors.Is(cause, errNoReadyInstance):
		return &RunWait{Reason: WaitContainer}
	}
	return nil
}

// waitStandsFor is how long after an attempt its finding counts. A waiting run is tried about once a second, and one whose
// start failed within startBackoffCap.
const waitStandsFor = 2 * time.Minute

// runAhead is a run before another one in line that waits for host memory.
type runAhead struct {
	ID, TenantID, AgentTypeID string
	Needed, Sandbox, Free     int64
	Since                     time.Time
}

// memoryAhead is what the runtime is told about the runs ahead.
func memoryAhead(ahead []runAhead) []dockerruntime.Ahead {
	out := make([]dockerruntime.Ahead, len(ahead))
	for i, a := range ahead {
		out[i] = dockerruntime.Ahead{Bytes: a.Needed, Since: a.Since}
	}
	return out
}

// sameAgentAhead counts the agent's runs ahead whose sandbox needs no more than sandboxBytes: each can start whenever a run
// with a sandbox of that size could.
func sameAgentAhead(ahead []runAhead, agentTypeID string, sandboxBytes int64) int {
	n := 0
	for _, a := range ahead {
		if a.AgentTypeID == agentTypeID && a.Sandbox <= sandboxBytes {
			n++
		}
	}
	return n
}

// instanceAhead returns the tenant's first run ahead that waits for no more than the memory of one agent instance.
func instanceAhead(ahead []runAhead, tenantID string, instanceBytes int64) (runAhead, bool) {
	i := slices.IndexFunc(ahead, func(a runAhead) bool { return a.TenantID == tenantID && a.Needed <= instanceBytes })
	if i < 0 {
		return runAhead{}, false
	}
	return ahead[i], true
}

// RunAgentRef names an agent.
type RunAgentRef struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// QueuedRun is a queued run and what it waits for, as one caller may see it.
type QueuedRun struct {
	RunID  string      `json:"run_id"`
	Agent  RunAgentRef `json:"agent"`
	Reason WaitReason  `json:"reason"`
	// Since is when the run began to wait for this.
	Since time.Time `json:"since"`
	// NeededBytes and FreeBytes are the memory the run needs and what the host has free for it. HeldBy are the agents
	// that hold the rest and whose runs the caller may read, and HeldByOthers says that other work holds some too.
	NeededBytes  int64         `json:"needed_bytes,omitempty"`
	FreeBytes    int64         `json:"free_bytes,omitempty"`
	HeldBy       []RunAgentRef `json:"held_by,omitempty"`
	HeldByOthers bool          `json:"held_by_others,omitempty"`
	// Running and Limit are the agent's runs at work and how many it may have, for WaitAgentLimit.
	Running int `json:"running,omitempty"`
	Limit   int `json:"limit,omitempty"`
	// PauseReason says why new runs are paused and PauseEndsAt until when, for WaitPaused.
	PauseReason string     `json:"pause_reason,omitempty"`
	PauseEndsAt *time.Time `json:"pause_ends_at,omitempty"`
	// Place is the run's place among the tenant's runs that wait for the same, from 1, and zero where there is no line.
	// OthersAhead says that other work on the host waits before it.
	Place       int  `json:"place,omitempty"`
	OthersAhead bool `json:"others_ahead,omitempty"`
	// Failures is how often the start failed, and RetryAt when the next try is, for WaitRetry.
	Failures int        `json:"failures,omitempty"`
	RetryAt  *time.Time `json:"retry_at,omitempty"`
}

// lineRun is a queued run of a tenant as stored.
type lineRun struct {
	Run
	// LineAt is since when the run stands in line.
	LineAt       time.Time
	NotBefore    time.Time
	Wait         *RunWait
	WaitingSince *time.Time
	// Claimed is a run that a worker starts right now.
	Claimed bool
	// AtWork is the agent's live runs and MaxRuns how many it may have.
	AtWork, MaxRuns int
}

// reason is what the run waits for at now. The agent's limit is counted, and the rest is what the last attempt found
// while that stands.
func (r lineRun) reason(now time.Time) WaitReason {
	switch {
	case r.AtWork >= r.MaxRuns:
		return WaitAgentLimit
	case r.Wait == nil || now.Sub(r.UpdatedAt) > waitStandsFor:
		return WaitTurn
	}
	return r.Wait.Reason
}

// linePause is a pause of new runs.
type linePause struct {
	Reason string
	EndsAt time.Time
}

// line is a tenant's queued runs in line, and what holds the host's memory.
type line struct {
	runs []lineRun
	// pause is the pause that is on, nil for none.
	pause *linePause
	// holders are the tenant's agents that hold host memory, and othersHold says that other tenants' do too.
	holders    []RunAgentRef
	othersHold bool
	// othersWaitFrom is since when the first run of another tenant that waits for memory stands in line, zero for none.
	othersWaitFrom time.Time
}

// reason is what the run r waits for at now. A pause holds every run that no worker starts already.
func (l line) reason(r lineRun, now time.Time) WaitReason {
	if l.pause != nil && !r.Claimed {
		return WaitPaused
	}
	return r.reason(now)
}

// holdersSeenBy is the agents that hold host memory and whose runs scope reads, and whether other work holds some too.
func (l line) holdersSeenBy(scope RunScope) (held []RunAgentRef, others bool) {
	others = l.othersHold
	for _, h := range l.holders {
		if slices.Contains(scope.AgentTypeIDs, h.ID) {
			held = append(held, h)
		} else {
			others = true
		}
	}
	return held, others
}

// seenBy is what each run in the line waits for, for a caller of tenant with scope. Runs the caller may not read are left
// out and still count for the places.
func (l line) seenBy(tenant string, scope RunScope, now time.Time) []QueuedRun {
	held, heldByOthers := l.holdersSeenBy(scope)
	out := []QueuedRun{}
	waiting, ofAgent := map[WaitReason]int{}, map[string]int{}
	for _, r := range l.runs {
		reason := l.reason(r, now)
		waiting[reason]++
		if reason != WaitRetry {
			ofAgent[r.AgentTypeID]++
		}
		if !readsRun(tenant, scope, &r.Run) {
			continue
		}
		q := QueuedRun{RunID: r.ID, Agent: RunAgentRef{ID: r.AgentTypeID, Slug: r.AgentSlug, Name: r.AgentName}, Reason: reason, Since: r.CreatedAt}
		if r.Wait != nil && r.Wait.Reason == reason && r.WaitingSince != nil {
			q.Since = *r.WaitingSince
		}
		switch reason {
		case WaitMemory:
			q.NeededBytes, q.FreeBytes, q.HeldBy, q.HeldByOthers = r.Wait.Needed, r.Wait.Free, held, heldByOthers
			q.Place, q.OthersAhead = waiting[reason], !l.othersWaitFrom.IsZero() && l.othersWaitFrom.Before(r.LineAt)
		case WaitAgentLimit:
			q.Running, q.Limit, q.Place = r.AtWork, r.MaxRuns, ofAgent[r.AgentTypeID]
		case WaitRetry:
			q.Failures, q.RetryAt = r.StartFailures, &r.NotBefore
		case WaitPaused:
			q.PauseReason, q.PauseEndsAt, q.Place = l.pause.Reason, &l.pause.EndsAt, waiting[reason]
		case WaitTurn:
			q.Place = waiting[reason]
		}
		out = append(out, q)
	}
	return out
}

// QueuedRuns returns the tenant's queued runs the caller may read, in line, each with what it waits for. ids narrows them
// when it is not empty.
func (s *RunService) QueuedRuns(ctx context.Context, ids []string) ([]QueuedRun, error) {
	tenantID := tenantFromContext(ctx)
	ctx, span := agentsTracer.Start(ctx, "agents.QueuedRuns")
	defer span.End()
	scope, err := s.readableRunScope(ctx, tenantID)
	if err != nil {
		observability.RecordFailure(span, err, errSpanRunScope)
		return nil, err
	}
	l, err := s.repo.RunLine(ctx, tenantID)
	if err != nil {
		observability.RecordFailure(span, err, errSpanListRuns)
		return nil, fmt.Errorf("read the line of runs: %w", err)
	}
	runs := l.seenBy(tenantID, scope, time.Now())
	if len(ids) > 0 {
		runs = slices.DeleteFunc(runs, func(r QueuedRun) bool { return !slices.Contains(ids, r.RunID) })
	}
	return runs, nil
}
