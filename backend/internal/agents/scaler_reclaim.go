package agents

import (
	"context"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// earlyColdGrace is how long after its last run ended an agent keeps its instances under memory pressure, so that
// runs that follow each other do not wake the agent each time.
const earlyColdGrace = time.Minute

// finishedRunGrace is how long a trigger run stays idle before it may give its memory to a request that waits. A
// follow-up event that joins the run usually comes sooner.
const finishedRunGrace = 15 * time.Second

// stoppedRunGrace is finishedRunGrace for a run that a person stopped. Most who stop an agent to correct it write to it by then.
const stoppedRunGrace = time.Minute

// ownTimeoutGrace is finishedRunGrace for a run whose trigger set an idle timeout of its own.
const ownTimeoutGrace = 2 * time.Minute

// idleAgent is an agent that holds instances and no run.
type idleAgent struct {
	at    AgentType
	since time.Time
	// instances holds the live instances, oldest first, and size the memory each holds of the budget.
	instances []agentInstance
	size      int64
}

// inGrace reports an agent whose last run ended too recently for it to go cold early.
func (a idleAgent) inGrace() bool { return time.Since(a.since) < earlyColdGrace }

// held is the memory the agent's instances hold of the budget.
func (a idleAgent) held() int64 { return int64(len(a.instances)) * a.size }

// goesColdEarly reports whether an agent with no run may lose its instances under memory pressure. An operator who
// keeps instances, with no cold tier or a floor above 1, gets none removed.
func (s *Scaler) goesColdEarly() bool { return s.cfg.ColdAfter > 0 && s.cfg.MinReplicas <= 1 }

// reclaimMemory frees host memory while waiting runs or sandboxes miss some, for as many of them in turn as it can. Idle
// agents go cold early: the longest idle first, across tenants, and no more instances than cover what is missing. When they
// do not hold enough, the runs that finished their work end before their idle timeout, which frees their sandboxes
// and in time their agents. It frees nothing when all of it would not be enough for the first one.
func (s *Scaler) reclaimMemory(ctx context.Context, ats []AgentType) {
	short, err := s.runtime.MemoryShortage(ctx)
	if err != nil {
		s.logger.Warn(ctx, "read the host memory shortage failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	if len(short) == 0 {
		return
	}
	var idle []idleAgent
	if s.goesColdEarly() {
		idle = s.idleAgents(ctx, ats)
	}
	// An agent in its grace gives its memory in a moment, so no run ends for it.
	var free, soon int64
	for _, a := range idle {
		if a.inGrace() {
			soon += a.held()
		} else {
			free += a.held()
		}
	}
	finished := sync.OnceValue(func() finishedRuns { return s.finishedRuns(ctx, ats) })
	for _, missing := range slices.Backward(short) {
		if missing <= free {
			s.coolIdle(ctx, slices.DeleteFunc(idle, idleAgent.inGrace), missing)
			return
		}
		if missing <= free+soon {
			return
		}
		if s.endFinishedRuns(ctx, finished(), missing-free-soon) {
			return
		}
	}
	s.logger.Debug(ctx, "idle agents and finished runs do not hold the missing host memory",
		logging.Field{Key: "missing_bytes", Value: short[0]}, logging.Field{Key: "idle_bytes", Value: free + soon})
}

// coolIdle removes instances of the idle agents, the longest idle first, until they cover missing.
func (s *Scaler) coolIdle(ctx context.Context, idle []idleAgent, missing int64) {
	slices.SortFunc(idle, func(a, b idleAgent) int { return a.since.Compare(b.since) })
	for _, a := range idle {
		if missing <= 0 {
			return
		}
		freed, err := s.coolEarly(observability.WithTenant(ctx, a.at.TenantID), a.at, missing)
		if err != nil {
			s.logger.Warn(ctx, "remove the instances of an idle agent failed",
				logging.Field{Key: "agent_type_id", Value: a.at.ID}, logging.Field{Key: "error", Value: err.Error()})
		}
		missing -= freed
	}
}

// finishedRuns are the idle runs that may end early, in the order they end, the memory each frees, and what their
// sandboxes hold.
type finishedRuns struct {
	runs      []Run
	holds     []int64
	sandboxes map[string]int64
}

func (s *Scaler) finishedRuns(ctx context.Context, ats []AgentType) finishedRuns {
	runs := s.listFinished(ctx)
	if len(runs) == 0 {
		return finishedRuns{}
	}
	sandboxes, err := s.runtime.SandboxMemory(ctx)
	if err != nil {
		s.logger.Warn(ctx, "read the memory of the sandboxes failed", logging.Field{Key: "error", Value: err.Error()})
		return finishedRuns{}
	}
	return finishedRuns{runs: runs, holds: s.heldByRuns(ctx, ats, runs, sandboxes), sandboxes: sandboxes}
}

// endFinishedRuns ends finished runs in order until what they hold covers missing. A run holds its sandbox, and the last
// run of an agent also holds the agent's instances, which go once the agent is past earlyColdGrace. It ends none and
// reports false when all of them would not be enough.
func (s *Scaler) endFinishedRuns(ctx context.Context, f finishedRuns, missing int64) bool {
	var free int64
	last := 0
	for ; last < len(f.runs) && free < missing; last++ {
		free += f.holds[last]
	}
	if free < missing {
		return false
	}
	for i, run := range f.runs[:last] {
		// A run that holds nothing alone ends only with a later run of its agent, whose instances they hold together.
		sameAgent := func(r Run) bool { return r.AgentTypeID == run.AgentTypeID }
		if f.holds[i] == 0 && !slices.ContainsFunc(f.runs[i+1:last], sameAgent) {
			continue
		}
		s.endFinishedRun(ctx, run, "a run or a sandbox waits for host memory", logging.Field{Key: "sandbox_bytes", Value: f.sandboxes[run.ID]})
	}
	return true
}

// endFinishedRun ends the run and logs why.
func (s *Scaler) endFinishedRun(ctx context.Context, run Run, reason string, more ...logging.Field) {
	ended, err := s.runs.EndFinishedRun(observability.WithTenant(ctx, run.TenantID), run)
	if err != nil {
		s.logger.Warn(ctx, "end a finished run early failed", logging.Field{Key: "run_id", Value: run.ID},
			logging.Field{Key: "reason", Value: reason}, logging.Field{Key: "error", Value: err.Error()})
		return
	}
	if ended {
		s.logger.Info(ctx, "ended a finished run early", append([]logging.Field{{Key: "run_id", Value: run.ID},
			{Key: "agent_type_id", Value: run.AgentTypeID}, {Key: "reason", Value: reason}}, more...)...)
	}
}

// listFinished lists the runs that may end early, in the order they end.
func (s *Scaler) listFinished(ctx context.Context) []Run {
	now := time.Now()
	runs, err := s.store.FinishedRuns(ctx, now.Add(-finishedRunGrace), now.Add(-stoppedRunGrace), now.Add(-ownTimeoutGrace))
	if err != nil {
		s.logger.Warn(ctx, "list the finished runs failed", logging.Field{Key: "error", Value: err.Error()})
		return nil
	}
	return runs
}

// agentShortage is an agent with more work than it may run at once: Waiting due runs, and Over runs at work beyond its
// total, which happens after somebody lowers it.
type agentShortage struct{ Waiting, Over int }

// freePlaces ends finished runs of an agent whose other runs wait for a place among its runs at work, one for each that
// waits. It ends none when all of them would not let one more start.
func (s *Scaler) freePlaces(ctx context.Context) {
	short, err := s.store.AgentsShortOfPlaces(ctx)
	if err != nil {
		s.logger.Warn(ctx, "list the agents short of places failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	if len(short) == 0 {
		return
	}
	finished := map[string][]Run{}
	for _, run := range s.listFinished(ctx) {
		finished[run.AgentTypeID] = append(finished[run.AgentTypeID], run)
	}
	for id, agent := range short {
		runs := finished[id]
		if len(runs) <= agent.Over {
			continue
		}
		for _, run := range runs[:min(len(runs), agent.Over+agent.Waiting)] {
			s.endFinishedRun(ctx, run, "a run of the agent waits for its place")
		}
	}
}

// heldByRuns is the memory that ending each run frees, in order. An agent's instances count for the last of its runs,
// when every run it has is among them.
func (s *Scaler) heldByRuns(ctx context.Context, ats []AgentType, runs []Run, sandboxes map[string]int64) []int64 {
	holds := make([]int64, len(runs))
	last, count := map[string]int{}, map[string]int{}
	for i, run := range runs {
		holds[i] = sandboxes[run.ID]
		last[run.AgentTypeID] = i
		count[run.AgentTypeID]++
	}
	if !s.goesColdEarly() {
		return holds
	}
	for _, at := range ats {
		i, ok := last[at.ID]
		if !ok {
			continue
		}
		tenantCtx := observability.WithTenant(ctx, at.TenantID)
		counts, err := s.store.AgentRunCounts(tenantCtx, at.ID)
		if err != nil || counts.Pending+counts.Starting+counts.Active != count[at.ID] {
			continue
		}
		insts, err := s.runtime.Instances(tenantCtx, at)
		if err != nil {
			continue
		}
		holds[i] += int64(len(insts.Live)) * insts.MemoryLimitBytes
	}
	return holds
}

// idleAgents returns the agents that may go cold early, now or after their grace. An agent whose check fails is left out.
func (s *Scaler) idleAgents(ctx context.Context, ats []AgentType) []idleAgent {
	var (
		g    errgroup.Group
		mu   sync.Mutex
		idle []idleAgent
	)
	g.SetLimit(max(s.cfg.Concurrency, 1))
	for _, at := range ats {
		g.Go(func() error {
			tenantCtx := observability.WithTenant(ctx, at.TenantID)
			// An agent with no instance holds no memory and needs no lock.
			insts, err := s.runtime.Instances(tenantCtx, at)
			if err == nil && len(insts.Live) > 0 {
				_, err = s.store.WaitWithAgentLock(tenantCtx, at.ID, scalerLockTimeout, func(ctx context.Context) error {
					a, ok, checkErr := s.idleLocked(ctx, at)
					if ok {
						mu.Lock()
						defer mu.Unlock()
						idle = append(idle, a)
					}
					return checkErr
				})
			}
			if err != nil {
				s.logger.Warn(tenantCtx, "check an agent for idle memory failed",
					logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "error", Value: err.Error()})
			}
			return nil
		})
	}
	_ = g.Wait() // Each check logs its own failure.
	return idle
}

// idleLocked runs under the agent lock, which placement takes to assign a run. It reports whether the agent is active,
// and holds instances and no pending, starting, active, idle or completing run.
func (s *Scaler) idleLocked(ctx context.Context, at AgentType) (idleAgent, bool, error) {
	if active, err := s.stillActive(ctx, at.ID); !active || err != nil {
		return idleAgent{}, false, err
	}
	counts, err := s.store.AgentRunCounts(ctx, at.ID)
	if err != nil || counts.Pending+counts.Starting+counts.Active > 0 {
		return idleAgent{}, false, err
	}
	occupied, err := s.store.ActiveRunsPerInstance(ctx, at.ID)
	if err != nil {
		return idleAgent{}, false, err
	}
	insts, err := s.runtime.Instances(ctx, at)
	if err != nil || len(insts.Live) == 0 {
		return idleAgent{}, false, err
	}
	if slices.ContainsFunc(insts.Live, func(inst agentInstance) bool { return occupied[inst.ID] > 0 }) {
		return idleAgent{}, false, nil
	}
	since, err := s.idleSince(ctx, at)
	if err != nil {
		return idleAgent{}, false, err
	}
	return idleAgent{at: at, since: since, instances: insts.Live, size: insts.MemoryLimitBytes}, true, nil
}

// coolEarly checks the agent again under its lock and removes its instances, newest first, until they cover missing.
// It returns the memory they held. An agent left with none stays cold.
func (s *Scaler) coolEarly(ctx context.Context, at AgentType, missing int64) (freed int64, err error) {
	_, err = s.store.WaitWithAgentLock(ctx, at.ID, scalerLockTimeout, func(ctx context.Context) error {
		a, ok, checkErr := s.idleLocked(ctx, at)
		if !ok || a.inGrace() {
			return checkErr
		}
		left := len(a.instances)
		for _, inst := range slices.Backward(a.instances) {
			if freed >= missing {
				break
			}
			if removeErr := s.removeInstance(ctx, inst.ID); removeErr != nil {
				return removeErr
			}
			freed += a.size
			left--
			s.logger.Info(ctx, "removed the instance of an idle agent early",
				logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "instance", Value: inst.ID},
				logging.Field{Key: "reason", Value: "a run or a sandbox waits for host memory and the agent holds no run"},
				logging.Field{Key: "idle_seconds", Value: int64(time.Since(a.since).Seconds())})
		}
		if left == 0 {
			s.early.Store(at.ID, a.since)
		}
		return nil
	})
	return freed, err
}
