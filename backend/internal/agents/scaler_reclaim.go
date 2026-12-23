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

// idleAgent is an agent that holds instances and no run.
type idleAgent struct {
	at    AgentType
	since time.Time
	// instances holds the live instances, oldest first, and size the memory each holds of the budget.
	instances []agentInstance
	size      int64
}

// reclaimIdle lets idle agents go cold early while waiting runs or sandboxes miss host memory: the longest idle
// first, across tenants, and no more instances than cover what is missing. It removes none when all of them would
// not be enough. An operator who keeps instances, with no cold tier or a floor above 1, gets none removed
// (docs/adr/2026-12-15-docker-runtime.md, Amendment 5).
func (s *Scaler) reclaimIdle(ctx context.Context, ats []AgentType) {
	if s.cfg.ColdAfter <= 0 || s.cfg.MinReplicas > 1 {
		return
	}
	missing, err := s.runtime.MemoryShortage(ctx)
	if err != nil {
		s.logger.Warn(ctx, "read the host memory shortage failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	if missing <= 0 {
		return
	}
	idle := s.idleAgents(ctx, ats)
	var free int64
	for _, a := range idle {
		free += int64(len(a.instances)) * a.size
	}
	if free < missing {
		s.logger.Debug(ctx, "idle agents do not hold the missing host memory",
			logging.Field{Key: "missing_bytes", Value: missing}, logging.Field{Key: "idle_bytes", Value: free})
		return
	}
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

// idleAgents returns the agents that may go cold early. An agent whose check fails is left out.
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
// holds instances and no pending, starting, active, idle or completing run, and is past earlyColdGrace.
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
	if err != nil || time.Since(since) < earlyColdGrace {
		return idleAgent{}, false, err
	}
	return idleAgent{at: at, since: since, instances: insts.Live, size: insts.MemoryLimitBytes}, true, nil
}

// coolEarly checks the agent again under its lock and removes its instances, newest first, until they cover missing.
// It returns the memory they held. An agent left with none stays cold.
func (s *Scaler) coolEarly(ctx context.Context, at AgentType, missing int64) (freed int64, err error) {
	_, err = s.store.WaitWithAgentLock(ctx, at.ID, scalerLockTimeout, func(ctx context.Context) error {
		a, ok, checkErr := s.idleLocked(ctx, at)
		if !ok {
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
