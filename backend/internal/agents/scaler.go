package agents

import (
	"context"
	"errors"
	"math"
	"slices"
	"sync"
	"time"

	"go.opentelemetry.io/otel/trace"
	"golang.org/x/sync/errgroup"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// scalerInterval is how often the scaler checks each agent, independent of the claim tick.
const scalerInterval = 5 * time.Second

// unreadLimit is how long after its bind an instance may give no memory reading and still count as starting.
const unreadLimit = time.Minute

// scalerLockTimeout bounds the scaler's wait for the agent lock. An agent it times out on is skipped for the pass.
const scalerLockTimeout = 2 * time.Second

// errScaleAgent is the span status of a scaler pass that failed for one agent.
var errScaleAgent = errors.New("scale agent")

// scalerStore is the storage the scaler reads. The run counts it decides from are read under placement's
// agent lock.
type scalerStore interface {
	ListActiveAgentTypes(ctx context.Context) ([]AgentType, error)
	GetAgentType(ctx context.Context, id string) (*AgentType, error)
	WaitWithAgentLock(ctx context.Context, agentTypeID string, timeout time.Duration, fn func(ctx context.Context) error) (bool, error)
	AgentRunCounts(ctx context.Context, agentTypeID string) (AgentRunCounts, error)
	StartingRunsPerInstance(ctx context.Context, agentTypeID string, assignedSince time.Time) (map[string]int, error)
	ActiveRunsPerInstance(ctx context.Context, agentTypeID string) (map[string]int, error)
	// LastRunCompletedAt is the completion time of the agent's latest completed run, zero when it has none.
	LastRunCompletedAt(ctx context.Context, agentTypeID string) (time.Time, error)
	// FinishedRuns are the idle runs that may end before their idle timeout, the longest idle first. A run that a person
	// stopped is among them once it was idle since before stoppedBefore, and one whose trigger set its own timeout since
	// before ownTimeoutBefore.
	FinishedRuns(ctx context.Context, idleBefore, stoppedBefore, ownTimeoutBefore time.Time) ([]Run, error)
	// AgentsShortOfPlaces are the agents whose due runs wait only for one of the agent's own runs to end, by agent ID.
	AgentsShortOfPlaces(ctx context.Context) (map[string]agentShortage, error)
}

// runEnder ends runs for the scaler.
type runEnder interface {
	// EndFinishedRun ends a run that finished its work before its idle timeout. It reports false for a run that is no
	// longer idle.
	EndFinishedRun(ctx context.Context, run Run) (bool, error)
	// EndRunsOutOfMemory ends the runs of an instance whose container ran out of memory.
	EndRunsOutOfMemory(ctx context.Context, instanceID string) error
}

// scalerRuntime is the instance access the scaler needs.
type scalerRuntime interface {
	// Instances reads the registry and the engine, which keep no cache that can lag.
	Instances(ctx context.Context, at AgentType) (agentInstances, error)
	// BindInstance binds a pool instance to the agent and returns its ID. RemoveInstance drains and removes an instance.
	BindInstance(ctx context.Context, at AgentType, busy bool) (string, error)
	RemoveInstance(ctx context.Context, id string) error
	// MarkBusy marks a live instance busy, and ClearBusy clears the mark.
	MarkBusy(ctx context.Context, id string) (bool, error)
	ClearBusy(ctx context.Context, id string) error
	// Shrink and Grow set an instance's memory reservation to the warm or the full size.
	Shrink(ctx context.Context, id string) error
	Grow(ctx context.Context, id string) error
	// SizePool sets the tenant pool's size from the number of agents that wait for a pool instance.
	SizePool(ctx context.Context, tenantID string, waits int32) error
	// Repair retries failed removals and attaches missing control containers.
	Repair(ctx context.Context) error
	// MemoryShortage is how many bytes of the host memory budget must become free for the first waiting run or
	// sandbox, for the first two, and so on.
	MemoryShortage(ctx context.Context) ([]int64, error)
	// NoteQueuedRun makes a run that waits for one more instance of its agent count as waiting for memory.
	NoteQueuedRun(ctx context.Context, at AgentType) error
	// SandboxMemory is the memory each run's sandbox holds of that budget, by run ID.
	SandboxMemory(ctx context.Context) (map[string]int64, error)
}

// ScalerConfig holds the scaler's settings.
type ScalerConfig struct {
	// MinReplicas is the floor of every agent's instances, and MaxReplicas their ceiling.
	MinReplicas int32
	MaxReplicas int32
	// PlacementWatermark, StartingRunAllowances and StartingRunWindow are placement's values.
	PlacementWatermark    float64
	StartingRunAllowances StartingRunAllowances
	StartingRunWindow     time.Duration
	// Concurrency is how many agents one pass checks at once. Each check may hold a Postgres connection.
	Concurrency int
	// WarmAfter is how long an agent stays idle before its instances shrink to the warm size. Zero keeps them full.
	WarmAfter time.Duration
	// ColdAfter is how long an agent with no pending, starting, active or idle run keeps its instances. Zero keeps
	// every agent at its floor.
	ColdAfter time.Duration
}

// Scaler binds and removes each agent's instances from its runs and instance memory, and rolls the instances a pool
// template or agent config change left behind. Under memory pressure it lets idle agents go cold early and ends the
// runs that finished their work (reclaimMemory). It ends those too when a run waits for their place (freePlaces).
type Scaler struct {
	store   scalerStore
	runtime scalerRuntime
	sm      scalerSessionManager
	runs    runEnder
	cfg     ScalerConfig
	logger  logging.Logger
	// refused holds the instances whose shrink the engine refused for good.
	refused sync.Map
	// stalled counts, per agent ID, the passes in a row in which a roll changed no instance.
	stalled sync.Map
	// early holds, per agent ID, the idle-since time of each agent that went cold early. It stays cold while that
	// time stands.
	early sync.Map
	// waits counts, per tenant ID, the agents in this pass with a pending run and no bound instance.
	// unsized holds the tenants with an agent whose check failed this pass, whose pool is left as it is.
	waitsMu sync.Mutex
	waits   map[string]int32
	unsized map[string]bool
}

// rollStallPasses is how many passes in a row a roll may change no instance before the scaler logs a warning.
const rollStallPasses = 5

// scalerSessionManager reads an instance's memory and its bound check.
type scalerSessionManager interface {
	memoryReader
	boundChecker
}

// NewScaler builds a scaler. Start runs it.
func NewScaler(store scalerStore, runtime scalerRuntime, sm scalerSessionManager, runs runEnder, cfg ScalerConfig, logger logging.Logger) *Scaler {
	return &Scaler{store: store, runtime: runtime, sm: sm, runs: runs, cfg: cfg, logger: logger}
}

// Start checks every active agent each scalerInterval until ctx ends. The caller has reconciled the runtime with the
// registry before it starts the scaler.
func (s *Scaler) Start(ctx context.Context) {
	ticker := time.NewTicker(scalerInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		s.pass(ctx)
	}
}

// pass checks every active agent, up to cfg.Concurrency at once, and returns when all are checked.
// Start runs one pass at a time.
func (s *Scaler) pass(ctx context.Context) {
	if err := s.runtime.Repair(ctx); err != nil {
		s.logger.Warn(ctx, "repair the runtime failed", logging.Field{Key: "error", Value: err.Error()})
	}
	ats, err := s.store.ListActiveAgentTypes(ctx)
	if err != nil {
		s.logger.Error(ctx, "list agents to scale failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	// The roll stall counts of agents that are gone are dropped.
	listed := make(map[string]bool, len(ats))
	for _, at := range ats {
		listed[at.ID] = true
	}
	s.stalled.Range(func(id, _ any) bool {
		if !listed[id.(string)] {
			s.stalled.Delete(id)
		}
		return true
	})
	waits := make(map[string]int32)
	for _, at := range ats {
		waits[at.TenantID] = 0
	}
	s.waitsMu.Lock()
	s.waits, s.unsized = waits, map[string]bool{}
	s.waitsMu.Unlock()
	s.early.Range(func(id, _ any) bool {
		if !listed[id.(string)] {
			s.early.Delete(id)
		}
		return true
	})
	// First, so that the checks below see the instances that went.
	s.freePlaces(ctx)
	s.reclaimMemory(ctx, ats)
	var g errgroup.Group
	g.SetLimit(max(s.cfg.Concurrency, 1))
	for _, at := range ats {
		g.Go(func() error {
			s.scaleAgent(ctx, at)
			return nil
		})
	}
	_ = g.Wait() // scaleAgent logs its own failures and returns none.
	s.waitsMu.Lock()
	defer s.waitsMu.Unlock()
	for tenantID, n := range s.waits {
		// A failed check may have missed a cold wait, so the pool would shrink under a run about to bind.
		if s.unsized[tenantID] {
			continue
		}
		if err := s.runtime.SizePool(ctx, tenantID, n); err != nil {
			s.logger.Warn(ctx, "size tenant pool failed",
				logging.Field{Key: "tenant_id", Value: tenantID}, logging.Field{Key: "error", Value: err.Error()})
		}
	}
}

// noteColdWait counts an agent with a pending run and no bound instance toward its tenant pool's size.
func (s *Scaler) noteColdWait(tenantID string) {
	s.waitsMu.Lock()
	defer s.waitsMu.Unlock()
	if s.waits != nil {
		s.waits[tenantID]++
	}
}

// scaleAgent reads instance memory with no lock held, then decides and scales under the agent lock.
// A pass that waits past scalerLockTimeout for the lock skips the agent for this pass.
func (s *Scaler) scaleAgent(ctx context.Context, at AgentType) {
	ctx, span := agentsTracer.Start(observability.WithTenant(ctx, at.TenantID), "agents.Scaler.scaleAgent",
		trace.WithAttributes(observability.AgentIDKey.String(at.ID)))
	defer span.End()

	err := s.scale(ctx, at)
	switch {
	case err == nil:
	case errors.Is(err, errNoPoolInstance):
		// The pool refills within seconds, and the next pass binds again.
		s.logger.Debug(ctx, "no pool instance to bind for the agent",
			logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "error", Value: err.Error()})
	default:
		s.waitsMu.Lock()
		if s.unsized != nil {
			s.unsized[at.TenantID] = true
		}
		s.waitsMu.Unlock()
		observability.RecordFailure(span, err, errScaleAgent)
		s.logger.Warn(ctx, "scale agent failed",
			logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "error", Value: err.Error()})
	}
}

func (s *Scaler) scale(ctx context.Context, at AgentType) error {
	insts, err := s.runtime.Instances(ctx, at)
	if err != nil {
		return err
	}
	// The cold wakes are counted with no agent lock. An agent whose instance read failed is not counted.
	if len(insts.Live) == 0 {
		counts, countErr := s.store.AgentRunCounts(ctx, at.ID)
		if countErr != nil {
			return countErr
		}
		if counts.Pending > 0 {
			s.noteColdWait(at.TenantID)
		}
	}
	// An instance whose container exited or is gone holds its registry row and its volume until it is removed.
	for _, id := range insts.Finished {
		// The runs end while the container can still say why it stopped.
		if slices.Contains(insts.OutOfMemory, id) {
			if endErr := s.runs.EndRunsOutOfMemory(ctx, id); endErr != nil {
				return endErr
			}
		}
		if removeErr := s.removeInstance(ctx, id); removeErr != nil {
			return removeErr
		}
	}
	// An agent whose framework is not supported starts no run, so nothing is kept for one. Its instances still go down.
	allowance, err := s.cfg.StartingRunAllowances.For(at.Framework)
	if err != nil && !errors.Is(err, ErrNoStartingRunAllowance) {
		return err
	}
	config := agentConfigHash(at)
	// The memory reads and the bound checks of a roll run before the agent lock.
	readings := readMemory(ctx, s.sm, s.logger, readable(insts.Live))
	var bound map[string]bool
	if insts.rolling(config) {
		bound = readInstances(ctx, readable(insts.current(config)), func(ctx context.Context, inst agentInstance) (bool, error) {
			return s.sm.Bound(ctx, sessionmanager.TargetAt(inst.IP))
		})
	}
	ran, err := s.store.WaitWithAgentLock(ctx, at.ID, scalerLockTimeout, func(ctx context.Context) error {
		return s.scaleLocked(ctx, at, insts, config, readings, bound, allowance)
	})
	if err == nil && !ran {
		s.logger.Debug(ctx, "scaler skipped agent for this pass",
			logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "reason", Value: "agent lock wait timed out"})
	}
	return err
}

// scaleLocked runs under the agent lock: it re-reads the agent and re-counts the runs, then takes one roll
// step or moves the agent's instances toward demand. A pass that would bind or remove an instance reads the instances
// again, since a run's start can bind one between the first read and the lock.
// DeleteAgentType moves the agent to deleting and removes its instances under the same lock, so an agent that is
// no longer active is left alone.
func (s *Scaler) scaleLocked(ctx context.Context, at AgentType, insts agentInstances, config string,
	readings map[string]sessionmanager.Memory, bound map[string]bool, allowance int64) error {
	if active, err := s.stillActive(ctx, at.ID); !active || err != nil {
		return err
	}
	counts, err := s.store.AgentRunCounts(ctx, at.ID)
	if err != nil {
		return err
	}
	starting, err := s.store.StartingRunsPerInstance(ctx, at.ID, time.Now().Add(-s.cfg.StartingRunWindow))
	if err != nil {
		return err
	}
	occupied, err := s.occupiedInstances(ctx, at, insts.Live)
	if err != nil {
		return err
	}
	// An agent that has an instance again is not cold.
	if len(insts.Live) > 0 {
		s.early.Delete(at.ID)
	}
	floor, err := s.floor(ctx, at, counts)
	if err != nil {
		return err
	}
	in := scaleInput{
		insts: insts.Live, floor: floor, total: at.MaxConcurrentRuns, maxInstances: int(s.cfg.MaxReplicas),
		now: time.Now(), counts: counts, rolling: insts.rolling(config), readings: readings, starting: starting, occupied: occupied,
		memoryMax: memoryMax(insts.Live, readings, insts.MemoryLimitBytes), allowance: allowance, watermark: s.cfg.PlacementWatermark,
	}
	if !in.rolling && desiredInstances(in) == len(in.insts) {
		s.stalled.Delete(at.ID)
		return s.settleResidency(ctx, at, insts.Live, counts, occupied)
	}
	live, err := s.runtime.Instances(ctx, at)
	if err != nil {
		return err
	}
	in.insts, in.rolling = live.Live, live.rolling(config)
	if !in.rolling {
		s.stalled.Delete(at.ID)
	} else {
		rolled, err := s.roll(ctx, at, live, config, bound, occupied)
		s.noteRoll(ctx, at, rolled)
		if rolled || err != nil {
			return err
		}
	}
	return s.moveToDemand(ctx, at, in)
}

// moveToDemand binds the instances desiredInstances adds or removes the one it drops. A cold agent's pending run is left
// to its start, which binds a pool instance and sends the "waking agent" event.
func (s *Scaler) moveToDemand(ctx context.Context, at AgentType, in scaleInput) error {
	want := desiredInstances(in)
	switch {
	case want > len(in.insts) && len(in.insts) == 0 && in.counts.Pending > 0:
		return nil
	case want > len(in.insts):
		return s.bindInstances(ctx, at, want-len(in.insts), in)
	}
	return s.removeEmptyInstance(ctx, at, in)
}

// stillActive re-reads the agent and reports whether it is still active. A deleted agent is not.
func (s *Scaler) stillActive(ctx context.Context, id string) (bool, error) {
	current, err := s.store.GetAgentType(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return current.State == AgentTypeStateActive, nil
}

// occupiedInstances counts the runs on each of the agent's instances. It clears the busy mark of each instance that holds
// no pending, starting, active, idle or completing run, and sets the mark on an instance that holds a run without it.
// Placement sets the mark under the same agent lock. A failed
// write is logged and does not stop the pass.
func (s *Scaler) occupiedInstances(ctx context.Context, at AgentType, insts []agentInstance) (map[string]int, error) {
	occupied, err := s.store.ActiveRunsPerInstance(ctx, at.ID)
	if err != nil {
		return nil, err
	}
	for _, inst := range insts {
		switch held := occupied[inst.ID] > 0; {
		case inst.Busy && !held:
			err = s.runtime.ClearBusy(ctx, inst.ID)
		case !inst.Busy && held:
			_, err = s.runtime.MarkBusy(ctx, inst.ID)
		default:
			continue
		}
		if err != nil {
			s.logger.Warn(ctx, "set the busy mark of an agent instance failed",
				logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "instance", Value: inst.ID},
				logging.Field{Key: "error", Value: err.Error()})
		}
	}
	return occupied, nil
}

// removeInstance drains and removes an instance and forgets its refused shrink.
func (s *Scaler) removeInstance(ctx context.Context, id string) error {
	if err := s.runtime.RemoveInstance(ctx, id); err != nil {
		return err
	}
	s.refused.Delete(id)
	return nil
}

// bindInstances binds n pool instances to the agent.
func (s *Scaler) bindInstances(ctx context.Context, at AgentType, n int, in scaleInput) error {
	for range n {
		id, err := s.runtime.BindInstance(ctx, at, false)
		if id == "" {
			if in.counts.Pending > 0 {
				err = errors.Join(err, s.runtime.NoteQueuedRun(ctx, at))
			}
			return err
		}
		s.logger.Info(ctx, "bound agent instance",
			logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "instance", Value: id},
			logging.Field{Key: "pending", Value: in.counts.Pending}, logging.Field{Key: "starting", Value: in.counts.Starting},
			logging.Field{Key: "active", Value: in.counts.Active}, logging.Field{Key: "instances", Value: len(in.insts)})
		if err != nil {
			return err
		}
	}
	return nil
}

// removeEmptyInstance removes the instance scaleDownCandidate picks, if any.
func (s *Scaler) removeEmptyInstance(ctx context.Context, at AgentType, in scaleInput) error {
	victim, ok := scaleDownCandidate(in)
	if !ok || desiredInstances(in) >= len(in.insts) {
		return nil
	}
	if err := s.removeInstance(ctx, victim.ID); err != nil {
		return err
	}
	s.logger.Info(ctx, "removed empty agent instance",
		logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "instance", Value: victim.ID},
		logging.Field{Key: "instances", Value: len(in.insts)})
	return nil
}

// noteRoll counts the passes in a row in which the agent's roll changed no instance, and logs a warning every
// rollStallPasses such passes.
func (s *Scaler) noteRoll(ctx context.Context, at AgentType, rolled bool) {
	if rolled {
		s.stalled.Delete(at.ID)
		return
	}
	n := 1
	if v, ok := s.stalled.Load(at.ID); ok {
		n = v.(int) + 1
	}
	s.stalled.Store(at.ID, n)
	if n%rollStallPasses == 0 {
		s.logger.Warn(ctx, "agent roll made no progress; its current instances are not ready or do not pass the bound check",
			logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "passes", Value: n})
	}
}

// roll takes one step of moving the agent's instances to the pool's current template and the agent's current
// framework and model. It binds a current instance while the
// current instances are fewer than the old ones. It removes one old instance with the drain, an empty one first,
// once the current instances that are Ready and serve the agent are at least the old ones. At maxInstances it removes
// an old instance once one current instance serves the agent. It reports whether it changed an instance.
func (s *Scaler) roll(ctx context.Context, at AgentType, insts agentInstances, config string,
	bound map[string]bool, occupied map[string]int) (bool, error) {
	current, old := insts.current(config), insts.old(config)
	serving := 0
	for _, inst := range current {
		if inst.Ready && bound[inst.ID] {
			serving++
		}
	}
	atCeiling := len(insts.Live) >= int(s.cfg.MaxReplicas)
	if serving >= len(old) || (atCeiling && serving > 0) {
		victim := old[0]
		if i := slices.IndexFunc(old, func(inst agentInstance) bool { return occupied[inst.ID] == 0 }); i >= 0 {
			victim = old[i]
		}
		if err := s.removeInstance(ctx, victim.ID); err != nil {
			return true, err
		}
		s.logger.Info(ctx, "removed agent instance on an old pool template or agent config",
			logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "instance", Value: victim.ID},
			logging.Field{Key: "runs", Value: occupied[victim.ID]})
		return true, nil
	}
	if len(current) >= len(old) || (atCeiling && len(current) > 0) {
		return false, nil
	}
	id, err := s.runtime.BindInstance(ctx, at, false)
	if errors.Is(err, errHostFull) {
		// The old instances hold the memory their replacements need, so an empty one goes first.
		i := slices.IndexFunc(old, func(inst agentInstance) bool { return occupied[inst.ID] == 0 })
		if i < 0 {
			return false, nil
		}
		s.logger.Info(ctx, "removed an empty agent instance on an old pool template or agent config to free host memory",
			logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "instance", Value: old[i].ID})
		return true, s.removeInstance(ctx, old[i].ID)
	}
	if id != "" {
		s.logger.Info(ctx, "bound agent instance on the current pool template and agent config",
			logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "instance", Value: id})
	}
	return true, err
}

// settleResidency grows a warm instance that holds a run, and shrinks the other Ready instances once the agent has
// been idle for WarmAfter. A run placed
// with no grow gets its instance grown here. With the warm tier off, every warm instance grows.
func (s *Scaler) settleResidency(ctx context.Context, at AgentType, insts []agentInstance,
	counts AgentRunCounts, occupied map[string]int) error {
	if counts.Starting+counts.Active > 0 || s.cfg.WarmAfter <= 0 {
		return s.growHeld(ctx, insts, occupied)
	}
	hot := slices.DeleteFunc(slices.Clone(insts), func(inst agentInstance) bool {
		_, refused := s.refused.Load(inst.ID)
		return !inst.Ready || inst.Warm || refused
	})
	if counts.Pending > 0 || len(hot) == 0 {
		return nil
	}
	idleSince, err := s.idleSince(ctx, at)
	if err != nil {
		return err
	}
	if time.Since(idleSince) < s.cfg.WarmAfter {
		return nil
	}
	return s.shrink(ctx, at, hot)
}

// idleSince is when the agent's latest run ended, or when it was activated if that is later.
func (s *Scaler) idleSince(ctx context.Context, at AgentType) (time.Time, error) {
	last, err := s.store.LastRunCompletedAt(ctx, at.ID)
	if err != nil {
		return time.Time{}, err
	}
	if last.After(at.ActivatedAt) {
		return last, nil
	}
	return at.ActivatedAt, nil
}

// floor is the agent's floor of instances: MinReplicas, at least 1, while the agent is warm, and 0 once it has had
// no pending, starting, active or idle run for ColdAfter.
// An agent that went cold early has floor 0 until a run of it appears or ends. A cold agent's next run binds a pool
// instance.
func (s *Scaler) floor(ctx context.Context, at AgentType, counts AgentRunCounts) (int, error) {
	warm := int(max(s.cfg.MinReplicas, 1))
	if s.cfg.ColdAfter <= 0 || counts.Pending+counts.Starting+counts.Active > 0 {
		s.early.Delete(at.ID)
		return warm, nil
	}
	idleSince, err := s.idleSince(ctx, at)
	if err != nil {
		return 0, err
	}
	if since, ok := s.early.Load(at.ID); ok {
		if !idleSince.After(since.(time.Time)) {
			return 0, nil
		}
		s.early.Delete(at.ID)
	}
	if time.Since(idleSince) < s.cfg.ColdAfter {
		return warm, nil
	}
	return 0, nil
}

// growHeld grows each warm instance that holds a run, or every warm instance with the warm tier off.
func (s *Scaler) growHeld(ctx context.Context, insts []agentInstance, occupied map[string]int) error {
	for _, inst := range insts {
		if !inst.Warm || occupied[inst.ID] == 0 && s.cfg.WarmAfter > 0 {
			continue
		}
		if err := s.runtime.Grow(ctx, inst.ID); err != nil {
			return err
		}
	}
	return nil
}

// shrink sets each of the agent's hot instances to the warm reservation. An instance whose shrink the engine refuses
// for good is logged once and left at full size.
func (s *Scaler) shrink(ctx context.Context, at AgentType, hot []agentInstance) error {
	for _, inst := range hot {
		err := s.runtime.Shrink(ctx, inst.ID)
		switch {
		case err == nil:
			s.logger.Info(ctx, "shrank idle agent instance to warm",
				logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "instance", Value: inst.ID})
		case resizeRefused(err):
			// The engine cannot change a container's memory reservation. The instance stays at full size and is not tried again.
			s.refused.Store(inst.ID, struct{}{})
			s.logger.Warn(ctx, "agent instance cannot be resized; it stays at full size",
				logging.Field{Key: "agent_type_id", Value: at.ID}, logging.Field{Key: "instance", Value: inst.ID},
				logging.Field{Key: "error", Value: err.Error()})
		default:
			return err
		}
	}
	return nil
}

// scaleInput is what one scaling decision reads.
type scaleInput struct {
	// insts holds the agent's live instances, oldest first. A draining instance does not count.
	insts                      []agentInstance
	floor, total, maxInstances int
	counts                     AgentRunCounts
	// rolling holds scale-down while a roll is under way.
	rolling            bool
	readings           map[string]sessionmanager.Memory
	starting, occupied map[string]int
	now                time.Time
	memoryMax          int64
	allowance          int64
	watermark          float64
}

// desiredInstances raises the instances to the floor, adds the instances the startable pending runs need in one step when
// no Ready instance has room, or removes one instance when scaleDownCandidate finds one. It never adds instances past the
// agent's total or maxInstances, other than to reach the floor.
func desiredInstances(in scaleInput) int {
	live := len(in.insts)
	if live < in.floor {
		return in.floor
	}
	ceiling := min(in.total, in.maxInstances)
	// Runs over the agent's total cannot start, so they need no instance.
	startable := min(in.counts.Pending, in.total-in.counts.Active-in.counts.Starting)
	// Instances above the ceiling, after it was lowered, are never needed for a waiting run. An instance at the
	// ceiling is kept while runs wait, or it would be removed and added again.
	if startable > 0 && live <= ceiling {
		if live == ceiling {
			return live
		}
		if _, ok := firstWithRoom(in.insts, in.readings, in.starting, in.allowance, in.watermark); ok {
			return live
		}
		add := instancesFor(startable, in.allowance, in.watermark, in.memoryMax) - countComingUp(in)
		return max(live, min(live+add, ceiling))
	}
	if _, ok := scaleDownCandidate(in); ok {
		return live - 1
	}
	return live
}

// countComingUp counts the instances that will have room for a waiting run: the ones that are not Ready, and the Ready
// ones with no memory reading that are still starting and can take one more run at the allowance. Placement does not use
// such an instance until it answers, but another instance would not help the run sooner.
//
// An instance that gives no reading for unreadLimit after its bind counts as full, so it gets a replacement. Two or more
// such instances mean the reads fail everywhere, so they get no further ones.
func countComingUp(in scaleInput) int {
	up, silent := 0, 0
	for _, inst := range in.insts {
		if !inst.Ready {
			up++
			continue
		}
		_, read := in.readings[inst.ID]
		// A run past its start shows that the instance served, so its missing reading means load.
		started := in.occupied[inst.ID] > in.starting[inst.ID]
		empty := sessionmanager.Memory{LimitBytes: in.memoryMax}
		if read || started || !hasRoom(empty, in.starting[inst.ID], in.allowance, in.watermark) {
			continue
		}
		if in.now.Sub(inst.BoundAt) < unreadLimit {
			up++
		} else {
			silent++
		}
	}
	return up + max(0, silent-1)
}

// countReady counts the Ready instances.
func countReady(insts []agentInstance) int {
	n := 0
	for _, inst := range insts {
		if inst.Ready {
			n++
		}
	}
	return n
}

// scaleDownCandidate returns the newest empty instance when no roll is under way and removing it keeps the floor
// of instances and, when it is Ready, the floor of Ready instances. An empty instance that never got Ready costs no Ready
// instance and is removed.
func scaleDownCandidate(in scaleInput) (agentInstance, bool) {
	if in.rolling || len(in.insts)-1 < in.floor {
		return agentInstance{}, false
	}
	for _, inst := range slices.Backward(in.insts) {
		if in.occupied[inst.ID] > 0 {
			continue
		}
		if !inst.Ready || countReady(in.insts)-1 >= in.floor {
			return inst, true
		}
		return agentInstance{}, false
	}
	return agentInstance{}, false
}

// instancesFor is ceil(runs × allowance ÷ (watermark × memory.max)): the instances that runs fill to the watermark.
func instancesFor(runs int, allowance int64, watermark float64, memoryMax int64) int {
	perInstance := watermark * float64(memoryMax)
	if perInstance <= 0 {
		return 1
	}
	return int(math.Ceil(float64(runs) * float64(allowance) / perInstance))
}

// memoryMax is a Ready instance's reported memory.max, else the configured session-manager memory limit.
func memoryMax(insts []agentInstance, readings map[string]sessionmanager.Memory, limit int64) int64 {
	for _, inst := range insts {
		if m, ok := readings[inst.ID]; ok && m.LimitBytes > 0 {
			return m.LimitBytes
		}
	}
	return limit
}
