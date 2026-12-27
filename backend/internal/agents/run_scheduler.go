package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

const (
	defaultStartBudget = 3 * time.Minute
	// defaultProvisionBudget is how long a run may wait for its agent to finish provisioning.
	defaultProvisionBudget   = 10 * time.Minute
	defaultStartPollInterval = time.Second
	// startAttemptTimeout bounds one attempt to start a claimed run, except the creation of its session, which has
	// sessionmanager.CreateSessionTimeout.
	startAttemptTimeout = 30 * time.Second
	// startFailureBudget is how many attempts may fail retryably before the run fails. Waiting for capacity is not
	// a failure. With the backoff, ten attempts span about four minutes besides the attempts themselves.
	startFailureBudget = 10
	// startBackoffCap is the longest wait between two attempts. The first wait is the poll interval.
	startBackoffCap = time.Minute
	// initialMessageAttempts is how many times the run's first message is sent before the run fails.
	initialMessageAttempts = 3
	// initialMessageWindow bounds the delivery of a run's first message once its session exists. It runs past
	// startAttemptTimeout, so a session that took long to create does not use up the time to deliver the task.
	initialMessageWindow = 60 * time.Second
	// staleRunClaimWindow outlasts an attempt, so only a dead worker's claim goes stale.
	staleRunClaimWindow = 2 * startAttemptTimeout
	// reclaimEvery is how many polls pass between stale-claim sweeps.
	reclaimEvery = 10
	// boundCheckInterval and boundCheckTimeout pace and bound the wait for an instance to serve its agent before
	// the session is created.
	boundCheckInterval = 100 * time.Millisecond
	boundCheckTimeout  = 10 * time.Second
)

// createStopGrace is how long a session creation in flight goes on once the scheduler stops. With the first
// message's window it stays under the shutdown limit of keelgate-agents. Tests shorten it.
var createStopGrace = startAttemptTimeout

// errSchedulerStopping cuts short a session creation that outlasts createStopGrace.
var errSchedulerStopping = errors.New("the run scheduler is stopping")

// Span statuses of a start attempt that returned its run to the queue or failed it.
var (
	errStartReleased = errors.New("run start released")
	errStartFailed   = errors.New("run start failed")
)

// runQueue is the run queue the scheduler and StartRun use.
type runQueue interface {
	QueueRun(ctx context.Context, runID string, notBefore time.Time) error
	ClaimPendingRuns(ctx context.Context, limit int, now time.Time) ([]Run, error)
	// ReleaseRunClaim stores what the run waits for, nil for nothing but its turn.
	ReleaseRunClaim(ctx context.Context, id string, claimedAt, notBefore time.Time, wait *RunWait) error
	ReleaseFailedStart(ctx context.Context, id string, claimedAt, notBefore time.Time, startInstance string) error
	ReclaimStaleRunClaims(ctx context.Context, cutoff time.Time) ([]string, error)
}

// StartScheduler starts pending runs until ctx ends.
// WaitScheduler waits for it to stop.
func (s *RunService) StartScheduler(ctx context.Context) {
	done := make(chan struct{})
	s.schedulerDone = done
	s.stopping = ctx.Done()
	slots := make(chan struct{}, max(s.cfg.WorkerConcurrency, 1))
	go func() {
		defer close(done)
		ticker := time.NewTicker(s.pollInterval())
		defer ticker.Stop()
		for tick := 0; ; tick++ {
			select {
			case <-ctx.Done():
				s.attempts.Wait()
				return
			case <-ticker.C:
			}
			if tick%reclaimEvery == 0 {
				s.reclaimStale(ctx)
			}
			s.pollQueue(ctx, slots)
		}
	}()
}

// WaitScheduler blocks until the scheduler and its attempts in flight have stopped, or ctx ends.
func (s *RunService) WaitScheduler(ctx context.Context) {
	if s.schedulerDone == nil {
		return
	}
	select {
	case <-s.schedulerDone:
	case <-ctx.Done():
	}
}

// pollQueue claims as many runs as slots has free and starts each in its own goroutine.
func (s *RunService) pollQueue(ctx context.Context, slots chan struct{}) {
	free := cap(slots) - len(slots)
	if free == 0 {
		return
	}
	now := time.Now()
	// A claim that commits must be read, or its runs wait out the stale window.
	runs, err := s.queue.ClaimPendingRuns(context.WithoutCancel(ctx), free, now)
	if err != nil {
		s.logger.Error(ctx, "claim pending runs failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	for _, run := range runs {
		slots <- struct{}{}
		s.attempts.Go(func() {
			defer func() { <-slots }()
			// Shutdown does not cut an attempt short. A half-made start would leave the run in starting.
			attemptCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), startAttemptTimeout)
			defer cancel()
			s.startClaimed(attemptCtx, run, now)
		})
	}
}

// reclaimStale releases claims that a dead worker left on pending runs.
func (s *RunService) reclaimStale(ctx context.Context) {
	ids, err := s.queue.ReclaimStaleRunClaims(ctx, time.Now().Add(-staleRunClaimWindow))
	if err != nil {
		s.logger.Error(ctx, "reclaim stale run claims failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	for _, id := range ids {
		s.logger.Warn(ctx, "reclaimed a run whose worker never started it", logging.Field{Key: "run_id", Value: id})
	}
}

func (s *RunService) startBudget() time.Duration {
	if s.cfg.StartBudget > 0 {
		return s.cfg.StartBudget
	}
	return defaultStartBudget
}

func (s *RunService) provisionBudget() time.Duration {
	if s.cfg.ProvisionBudget > 0 {
		return s.cfg.ProvisionBudget
	}
	return defaultProvisionBudget
}

// pollInterval is how often the scheduler claims runs and how long a released run waits.
func (s *RunService) pollInterval() time.Duration {
	if s.cfg.StartPollInterval > 0 {
		return s.cfg.StartPollInterval
	}
	return defaultStartPollInterval
}

// startClaimed makes one attempt to start a run claimed at claimedAt. It never waits for an instance.
// A wait for capacity returns the run to the queue, and so does a transient failure, which is counted. A run past
// its start, provisioning or failure budget fails.
func (s *RunService) startClaimed(ctx context.Context, run Run, claimedAt time.Time) {
	// Every attempt continues the trace of the request that started the run.
	ctx = observability.ContextWithTraceParent(ctx, run.TraceParent)
	ctx, span := agentsTracer.Start(observability.WithTenant(observability.WithRun(ctx, run.ID), run.TenantID), "agents.startClaimed",
		trace.WithAttributes(observability.AgentIDKey.String(run.AgentTypeID)),
	)
	defer span.End()

	placed, ok := s.placeRun(ctx, span, run, claimedAt)
	if !ok || s.checkFirst(ctx, span, run, claimedAt, placed) {
		return
	}
	s.startPlaced(ctx, span, run, claimedAt, placed)
}

// startPlaced starts the session of a run that has its instance, and sends it its first message.
func (s *RunService) startPlaced(ctx context.Context, span trace.Span, run Run, claimedAt time.Time, placed placement) {
	// From here the run is what matters: its model and effort stand in for the agent's. Placement above reads the
	// saved agent, since an instance serves every run of its agent and is rolled when the agent's model changes.
	agent, err := s.triedVersion(ctx, runAgent(*placed.at, run), run)
	if err != nil {
		s.chargeStart(ctx, span, run, claimedAt, RunStateStarting, err, "The version to try could not be read.")
		return
	}
	at, inst := &agent, placed.inst
	if err = s.growPlaced(ctx, placed); err != nil {
		s.chargeStart(ctx, span, run, claimedAt, RunStateStarting, fmt.Errorf("grow agent instance %s: %w", inst, err),
			"The agent instance could not be resized for the run.")
		return
	}

	// A digest is stored before the session exists, so every run that reaches the agent carries one.
	// An earlier attempt's digest is kept until this attempt's session is created.
	access := s.briefAccess(ctx, *at, run.ID)
	skills := s.resolveRunSkills(ctx, *at, run.ID, s.runRepositories(ctx, *at, run, access)...)
	digest, config := encodeAgentConfig(*at, access, runGuardrails(s.cfg.SandboxGuardrails, at.Guardrails), s.cfg.SandboxMount, s.cfg.Brand.ProductName(), skills.keys)
	s.keepAgentConfig(ctx, run, digest, config)
	if err = s.repo.InitRunAgentConfig(ctx, run.ID, digest, at.model(), at.ReasoningEffort); err != nil {
		s.chargeStart(ctx, span, run, claimedAt, RunStateStarting, err, "The run's configuration could not be recorded.")
		return
	}
	target, err := s.boundPlaced(ctx, placed)
	if err != nil {
		s.chargeStart(ctx, span, run, claimedAt, RunStateStarting, err, "The agent instance did not answer.")
		return
	}
	req := s.sessionRequest(run, *at, access)
	req.SystemPrompt += s.startMemories(ctx, *at, run, access)
	req.ModelFacts = s.factsOfModel(ctx, *at, run.ID)
	req.Skills = skills.deliver
	req.Plugins = skills.plugins
	if !at.repositoryContentOn() {
		off := false
		req.RepositoryContent = &off
	}
	req.Record = &sessionmanager.StartRecord{Digest: digest, Model: req.Model, ReasoningEffort: req.ReasoningEffort, Skills: skills.record}
	if !s.openSession(ctx, span, run, claimedAt, target, req, inst) || !s.activateStarted(ctx, span, run, claimedAt, target) {
		return
	}
	if err := s.tryInitialMessage(ctx, target, run); err != nil {
		// A run with a session and no task would sit active with zero requests.
		s.logger.Error(ctx, "initial message could not be delivered; failing the run",
			logging.Field{Key: "run_id", Value: run.ID},
			logging.Field{Key: "instance", Value: inst},
			logging.Field{Key: "error", Value: err.Error()},
		)
		s.closeSession(ctx, target, run.ID)
		s.failStart(ctx, span, err, run.ID, RunStateActive, "The agent could not take the run's first message.")
		return
	}
	s.logger.Info(ctx, "Run started",
		logging.Field{Key: "run_id", Value: run.ID},
		logging.Field{Key: "agent_type_id", Value: run.AgentTypeID},
		logging.Field{Key: "instance", Value: inst},
	)
}

// openSession creates the run's session on inst and records the configuration it runs with. It reports false
// when the attempt ends here: the run is then released, charged or failed.
func (s *RunService) openSession(ctx context.Context, span trace.Span, run Run, claimedAt time.Time, target sessionmanager.Target, req sessionmanager.CreateSessionRequest, inst string) bool {
	createCtx, cancel := s.creationContext(ctx)
	err := s.sm.CreateSession(createCtx, target, req)
	expired, stopped := createCtx.Err() != nil, errors.Is(context.Cause(createCtx), errSchedulerStopping)
	cancel()
	switch {
	case err == nil:
		s.recordAgentConfig(ctx, run.ID, *req.Record)
	case errors.Is(err, sessionmanager.ErrSessionConflict):
		// A later attempt may have landed after the first failed. An older session-manager
		// cannot report the winner, so retain only the initial digest.
		if landed, ok := errors.AsType[*sessionmanager.SessionConflict](err); ok {
			s.recordAgentConfig(ctx, run.ID, landed.Record)
		}
	case isRetryableSessionError(err) || expired:
		closed := s.closeSession(ctx, target, run.ID)
		cause := fmt.Errorf("create session on instance %s: %w", inst, err)
		// A session that may be live keeps the next attempt on its instance.
		if run.StartInstance = ""; !closed && !sessionNeverMade(err) {
			run.StartInstance = inst
		}
		if stopped && run.StartInstance == "" {
			// A shutdown is not the run's failure.
			s.releaseStart(ctx, span, run.ID, claimedAt, cause)
			return false
		}
		s.chargeStart(ctx, span, run, claimedAt, RunStateStarting, cause,
			"The agent instance did not start a session. Its skill files or its sandbox may be out of reach.")
		return false
	default:
		s.closeSession(ctx, target, run.ID)
		s.failStart(ctx, span, err, run.ID, RunStateStarting, "The agent instance refused the run.")
		return false
	}
	return true
}

// activateStarted moves a run whose session exists to active. It reports false when the attempt ends here.
func (s *RunService) activateStarted(ctx context.Context, span trace.Span, run Run, claimedAt time.Time, target sessionmanager.Target) bool {
	// The session exists now, so the attempt timeout must not strand the run in starting.
	err := s.Transition(context.WithoutCancel(ctx), run.ID, RunStateStarting, RunStateActive)
	if err == nil || s.runIsActive(ctx, run.ID) {
		return true
	}
	closed := s.closeSession(ctx, target, run.ID)
	switch {
	case errors.Is(err, ErrConflict), errors.Is(err, ErrNotFound):
		// Terminated while the session was created.
	case closed:
		s.chargeStart(ctx, span, run, claimedAt, RunStateStarting, fmt.Errorf("set run active: %w", err),
			"The run could not be set active.")
	default:
		// A retry on another instance would leave two live sessions for one run.
		s.failStart(ctx, span, err, run.ID, RunStateStarting, "The agent instance did not confirm the run.")
	}
	return false
}

// growPlaced grows the placed instance to its full memory reservation before it takes the run.
func (s *RunService) growPlaced(ctx context.Context, p placement) error {
	if s.grower == nil {
		return nil
	}
	return s.grower.Grow(ctx, p.inst)
}

// boundPlaced is boundTarget for the placed instance. It records the time from a cold wake's bind to the bound check.
func (s *RunService) boundPlaced(ctx context.Context, p placement) (sessionmanager.Target, error) {
	target, err := s.boundTarget(ctx, p.inst)
	if err == nil && !p.wokeAt.IsZero() {
		s.metrics.recordWakeBound(ctx, time.Since(p.wokeAt))
	}
	return target, err
}

// errNotBound means an instance did not serve its agent within boundCheckTimeout.
var errNotBound = errors.New("instance did not serve its agent within the bound")

// boundTarget is the session-manager target of the agent's instance id once its bound check returns 200.
func (s *RunService) boundTarget(ctx context.Context, id string) (sessionmanager.Target, error) {
	target, err := s.instanceTarget(ctx, id)
	if err != nil {
		return sessionmanager.Target{}, err
	}
	return target, waitBound(ctx, s.sm, target)
}

// boundChecker reads an instance's bound check.
type boundChecker interface {
	Bound(ctx context.Context, target sessionmanager.Target) (bool, error)
}

// waitBound polls the target's bound check every boundCheckInterval until it returns 200, up to boundCheckTimeout.
func waitBound(ctx context.Context, sm boundChecker, target sessionmanager.Target) error {
	var lastErr error
	err := pollUntil(ctx, boundCheckInterval, boundCheckTimeout, func(ctx context.Context) (bool, error) {
		bound, checkErr := sm.Bound(ctx, target)
		lastErr = checkErr
		return bound && checkErr == nil, nil
	})
	if errors.Is(err, errPollTimeout) && lastErr != nil {
		return fmt.Errorf("%w: %s: last check: %w", errNotBound, target.URL, lastErr)
	}
	if errors.Is(err, errPollTimeout) {
		return fmt.Errorf("%w: %s", errNotBound, target.URL)
	}
	return err
}

// triggeredStartBudget is the start budget of a run that a trigger started. Nobody waits in front of it or starts it again,
// so it stays queued through an outage.
const triggeredStartBudget = 24 * time.Hour

func (s *RunService) startBudgetOf(run Run) time.Duration {
	if run.StartedBy != nil {
		return max(s.startBudget(), triggeredStartBudget)
	}
	return s.startBudget()
}

// reserveSandbox keeps host memory for the sandbox of a run that a trigger started, so that runs that start together do not
// take the memory each of them needs next. A run of a person starts without it: its agent can answer before it has a
// sandbox. An agent at its total is left to placement, which waits for a run of its own to end.
func (s *RunService) reserveSandbox(ctx context.Context, run Run, at AgentType, ahead []runAhead) error {
	if run.StartedBy == nil {
		return nil
	}
	counts, err := s.placement.AgentRunCounts(ctx, at.ID)
	if err != nil {
		return err
	}
	if counts.atTotal(at.MaxConcurrentRuns) {
		return errAgentAtTotal
	}
	bytes, err := s.sandboxBytes(ctx, run, at)
	// The agent's last places belong to its runs that stand before this one and need no more memory.
	if err == nil && counts.Active+counts.Starting+sameAgentAhead(ahead, at.ID, bytes) >= at.MaxConcurrentRuns {
		return errAgentAtTotal
	}
	if err != nil {
		// The sandbox itself reports what is wrong with its environment.
		s.logger.Warn(ctx, "read the size of the run's sandbox failed; it starts without a reservation",
			logging.Field{Key: "run_id", Value: run.ID}, logging.Field{Key: "error", Value: err.Error()})
		return nil
	}
	return s.runtime.ReserveSandbox(ctx, at, run.ID, bytes, memoryAhead(ahead))
}

// placement is the instance placeRun assigned a run to. wokeAt is when the run's start bound the instance to its cold agent, zero when it did not.
type placement struct {
	at     *AgentType
	inst   string
	wokeAt time.Time
}

// placeRun checks the run's agent, picks an instance and assigns it under the claim. A run of an agent with no instance
// binds a pool instance. It reports false when the run was released, failed or taken by another worker.
func (s *RunService) placeRun(ctx context.Context, span trace.Span, run Run, claimedAt time.Time) (placement, bool) {
	at, err := s.atRepo.GetAgentType(ctx, run.AgentTypeID)
	if errors.Is(err, ErrNotFound) {
		s.failStart(ctx, span, errStartFailed, run.ID, RunStatePending, "The agent no longer exists.")
		return placement{}, false
	}
	if err != nil {
		s.chargeStart(ctx, span, run, claimedAt, RunStatePending, fmt.Errorf("get agent type: %w", err), "The run's agent could not be read.")
		return placement{}, false
	}
	// The agent can change while the run waits. Re-check what the start depends on.
	switch at.State {
	case AgentTypeStateDeleting:
		s.failStart(ctx, span, errStartFailed, run.ID, RunStatePending, "The agent is being deleted.")
		return placement{}, false
	case AgentTypeStateProvisioning:
		over, budgetErr := s.pastBudget(ctx, run.CreatedAt, s.provisionBudget())
		if budgetErr != nil {
			s.chargeStart(ctx, span, run, claimedAt, RunStatePending, budgetErr, unplacedReason)
			return placement{}, false
		}
		if over {
			s.failStart(ctx, span, errStartFailed, run.ID, RunStatePending, fmt.Sprintf("The agent did not finish provisioning within %s.", s.provisionBudget()))
			return placement{}, false
		}
		s.releaseStart(ctx, span, run.ID, claimedAt, errAgentProvisioning)
		return placement{}, false
	}
	if err = checkStoredFramework(*at); err != nil {
		s.failStart(ctx, span, err, run.ID, RunStatePending, fmt.Sprintf("The agent's framework %q is not supported. Choose another one in its settings.", at.Framework))
		return placement{}, false
	}
	if s.refusedByFactory(ctx, span, run, claimedAt, *at) {
		return placement{}, false
	}
	ahead, err := s.placement.RunsAhead(ctx, run.ID)
	if err != nil {
		s.chargeStart(ctx, span, run, claimedAt, RunStatePending, err, unplacedReason)
		return placement{}, false
	}
	if err = s.reserveSandbox(ctx, run, *at, ahead); err == nil {
		var placed placement
		if placed, err = s.assignOrWake(ctx, run, claimedAt, at, ahead); err == nil {
			return placed, true
		}
		s.runtime.ReleaseSandbox(run.ID)
	}
	s.unplaced(ctx, span, run, claimedAt, at, err)
	return placement{}, false
}

// unplaced releases or fails a run that placeRun could not place for err.
func (s *RunService) unplaced(ctx context.Context, span trace.Span, run Run, claimedAt time.Time, at *AgentType, err error) {
	switch {
	case errors.Is(err, errAgentDeleting):
		s.failStart(ctx, span, errStartFailed, run.ID, RunStatePending, "The agent is being deleted.")
		return
	case errors.Is(err, ErrConflict):
		// The run was terminated, or another worker holds it now.
		s.logger.Info(ctx, "run left the queue before its instance was assigned", logging.Field{Key: "run_id", Value: run.ID})
		return
	case !errors.Is(err, errNoReadyInstance):
		// Full instances and the agent's total keep the run queued with no time limit.
		if errors.Is(err, errNoFreeInstance) || errors.Is(err, errAgentAtTotal) {
			s.releaseStart(ctx, span, run.ID, claimedAt, err)
			return
		}
		s.chargeStart(ctx, span, run, claimedAt, RunStatePending, err, unplacedReason)
		return
	}
	if errors.Is(err, errHostFull) {
		// Other runs hold the host's memory and give it back when they end, so the run waits its turn with no time
		// limit, as for a full instance.
		s.hostFullAt.Store(time.Now().UnixNano())
		s.releaseStart(ctx, span, run.ID, claimedAt, err)
		return
	}
	// Only a run with no Ready instance is charged the start budget. Neither provisioning time nor time on a full host is
	// part of it: the runs that waited for the host get their instances one after the other once it has room.
	budgetStart := slices.MaxFunc([]time.Time{run.CreatedAt, at.ActivatedAt, time.Unix(0, s.hostFullAt.Load())}, time.Time.Compare)
	over, budgetErr := s.pastBudget(ctx, budgetStart, s.startBudgetOf(run))
	if budgetErr != nil {
		s.chargeStart(ctx, span, run, claimedAt, RunStatePending, budgetErr, unplacedReason)
		return
	}
	if over {
		waits, waitErr := s.waitsPastBudget(ctx, at)
		if waitErr != nil {
			s.chargeStart(ctx, span, run, claimedAt, RunStatePending, waitErr, unplacedReason)
			return
		}
		if !waits {
			s.failStart(ctx, span, errStartFailed, run.ID, RunStatePending, fmt.Sprintf("No agent instance could take the run within %s.", s.startBudgetOf(run)))
			return
		}
	}
	// A missing tenant network or pool, after a runtime reset for example, leaves no Ready instance. Create them only
	// then. A cold wake that waits for a pool instance, or for one another start bound, has its resources.
	waitsForInstance := errors.Is(err, errAgentCold) || errors.Is(err, errNoPoolInstance)
	if !waitsForInstance || errors.Is(err, errNoPoolTenant) {
		if provErr := withLiveAgent(ctx, s.atRepo, at.ID, s.missing.ProvisionMissing); provErr != nil {
			err = fmt.Errorf("ensure agent infrastructure: %w", provErr)
		}
	}
	s.releaseStart(ctx, span, run.ID, claimedAt, err)
}

// pastBudget reports whether more than budget passed since start. A pause of new runs is not charged: the time counts from
// its end.
func (s *RunService) pastBudget(ctx context.Context, start time.Time, budget time.Duration) (bool, error) {
	if time.Since(start) <= budget {
		return false, nil
	}
	end, err := s.placement.PauseEnd(ctx)
	if err != nil {
		return false, err
	}
	return time.Since(end) > budget, nil
}

// assignOrWake assigns the run to an instance of its agent, or binds a pool instance when the agent has none. A wake that
// finds no pool instance, or an instance another start or the scaler bound, returns errNoReadyInstance.
func (s *RunService) assignOrWake(ctx context.Context, run Run, claimedAt time.Time, at *AgentType, ahead []runAhead) (placement, error) {
	inst, err := s.assignInstance(ctx, run, claimedAt, at)
	if !errors.Is(err, errAgentCold) {
		return placement{at: at, inst: inst}, err
	}
	inst, wokeAt, err := s.wakeAgent(ctx, run, claimedAt, at, ahead)
	if errors.Is(err, errNoPoolInstance) || errors.Is(err, errAgentCold) {
		err = fmt.Errorf("%w: %w", errNoReadyInstance, err)
	}
	return placement{at: at, inst: inst, wokeAt: wokeAt}, err
}

// eventAgentWaking is the run event a start sends when it binds a pool instance to its cold agent.
const eventAgentWaking = "agent_waking"

// wakeAgent binds a pool instance to the run's cold agent and assigns the run to it under the agent lock, then
// sends the "waking agent" event. It returns the instance and when the bind was made. An agent that has an
// instance by then returns errAgentCold, and the run waits for that instance. A run with no memory kept for it waits
// behind the tenant's runs ahead of it that need the memory of an instance too.
func (s *RunService) wakeAgent(ctx context.Context, run Run, claimedAt time.Time, at *AgentType, ahead []runAhead) (string, time.Time, error) {
	var (
		inst   string
		wokeAt time.Time
	)
	err := s.placement.WithAgentLock(ctx, at.ID, func(ctx context.Context) error {
		// An agent deleted since placement read it must not get an instance its deprovision would miss.
		current, err := s.atRepo.GetAgentType(ctx, at.ID)
		if errors.Is(err, ErrNotFound) || err == nil && current.State == AgentTypeStateDeleting {
			return errAgentDeleting
		}
		if err != nil {
			return err
		}
		counts, err := s.placement.AgentRunCounts(ctx, at.ID)
		if err != nil {
			return err
		}
		if counts.atTotal(at.MaxConcurrentRuns) {
			return errAgentAtTotal
		}
		// Another start or the scaler may have bound an instance since placement read them.
		live, err := s.runtime.Instances(ctx, *at)
		if err != nil {
			return err
		}
		if len(live.Live) > 0 {
			return errAgentCold
		}
		if run.StartedBy == nil {
			if first, ok := instanceAhead(ahead, run.TenantID, live.MemoryLimitBytes); ok {
				short := &dockerruntime.ShortError{Needed: live.MemoryLimitBytes, Free: first.Free}
				return errors.Join(fmt.Errorf("%w: %w: %w", errNoPoolInstance, errHostFull, short), s.runtime.NoteQueuedRun(ctx, *at))
			}
		}
		wokeAt = time.Now()
		if inst, err = s.runtime.BindInstance(ctx, *at, true); err != nil {
			return err
		}
		return s.placement.AssignInstance(ctx, run.ID, claimedAt, inst)
	})
	if err != nil {
		return "", time.Time{}, err
	}
	s.noteWake(run.ID, wokeAt)
	payload, err := json.Marshal(map[string]string{"instance": inst})
	if err == nil {
		err = s.PublishEvent(ctx, run.ID, PushedEvent{Type: eventAgentWaking, Payload: payload})
	}
	if err != nil {
		s.logger.Warn(ctx, "send waking agent event failed",
			logging.Field{Key: "run_id", Value: run.ID}, logging.Field{Key: "error", Value: err.Error()})
	}
	s.logger.Info(ctx, "bound a pool instance to a cold agent",
		logging.Field{Key: "run_id", Value: run.ID}, logging.Field{Key: "agent_type_id", Value: at.ID},
		logging.Field{Key: "instance", Value: inst})
	return inst, wokeAt, nil
}

// firstModelEventWindow bounds how long a cold wake's start is kept for its first model event. A run may never
// produce one.
const firstModelEventWindow = 10 * time.Minute

// modelEventTypes are the pushed events a model's output produces.
var modelEventTypes = map[string]bool{"text_delta": true, "thinking_delta": true, "text_block": true, "tool_use": true}

// noteWake keeps the start of the run's cold wake for its first model event, and drops the starts older than
// firstModelEventWindow.
func (s *RunService) noteWake(runID string, wokeAt time.Time) {
	s.wakes.Range(func(k, v any) bool {
		if time.Since(v.(time.Time)) > firstModelEventWindow {
			s.wakes.Delete(k)
		}
		return true
	})
	s.wakes.Store(runID, wokeAt)
}

// noteFirstModelEvent records the time from the run's cold wake to ev when ev is the run's first model event.
func (s *RunService) noteFirstModelEvent(ctx context.Context, runID string, ev PushedEvent) {
	if !modelEventTypes[ev.Type] {
		return
	}
	if v, ok := s.wakes.LoadAndDelete(runID); ok {
		// ev.At is cut to a microsecond, so an event right after the wake can carry a time just before it.
		if d := ev.At.Sub(v.(time.Time)); d > -time.Millisecond && d <= firstModelEventWindow {
			s.metrics.recordWakeFirstModelEvent(ctx, max(d, 0))
		}
	}
}

// initialMessageBackoff is the wait before the first retry of the run's first
// message. It doubles per retry. Tests shorten it.
var initialMessageBackoff = 250 * time.Millisecond

// liveInstances tells the start budget whether the agent has an instance that is coming up or Ready.
type liveInstances interface {
	LiveInstance(ctx context.Context, at AgentType, notReadyLimit time.Duration) (bool, error)
}

// waitsPastBudget reports whether a run with no Ready instance stays queued past the start budget:
// an instance is coming up for it, or the agent is at its total.
// An instance that turned Ready since placement looked also counts.
func (s *RunService) waitsPastBudget(ctx context.Context, at *AgentType) (bool, error) {
	up, err := s.live.LiveInstance(ctx, *at, s.startBudget())
	if err != nil {
		return false, fmt.Errorf("look up agent instances: %w", err)
	}
	if up {
		return true, nil
	}
	counts, err := s.placement.AgentRunCounts(ctx, at.ID)
	if err != nil {
		return false, err
	}
	return counts.atTotal(at.MaxConcurrentRuns), nil
}

// sessionRequest is the session-manager request for a run of at, with the brief for access.
func (s *RunService) sessionRequest(run Run, at AgentType, access *EffectiveAccess) sessionmanager.CreateSessionRequest {
	req := sessionmanager.CreateSessionRequest{
		RunID:       run.ID,
		AgentTypeID: run.AgentTypeID,
		AgentSlug:   at.Slug,
		TenantID:    run.TenantID,
		Framework:   string(at.Framework),
		// One governed MCP endpoint per server the agent has tool grants on.
		MCPServers: at.MCPServers(),
		// The agent's own prompt plus the runtime-environment brief.
		SystemPrompt: s.systemPromptWithBrief(at, access, run.ID),
		Guardrails:   runGuardrails(s.cfg.SandboxGuardrails, at.Guardrails),
		// Chosen by how the run started; the session-manager arms its idle timer with it.
		IdleTimeoutSecs: s.cfg.IdleTimeouts.ForRun(run.StartedBy, at.IdleTimeoutSecs),
		Triggered:       run.StartedBy != nil,
	}
	req.Model = at.model()
	req.ReasoningEffort = string(at.ReasoningEffort)
	return req
}

// Placement errors: no Ready instance, every such instance is full, or the agent is at its total.
var (
	errNoReadyInstance = errors.New("no ready agent instance")
	errNoFreeInstance  = errors.New("no ready agent instance with memory to spare")
	errAgentAtTotal    = errors.New("agent is at its total of concurrent runs")
	// errAgentCold means the agent has no bound instance, so the start binds one.
	errAgentCold = errors.New("agent has no bound instance")
	// errAgentDeleting means the agent was deleted while its run's start bound an instance.
	errAgentDeleting = errors.New("agent is being deleted")
)

// errAgentProvisioning releases a run whose agent is still being created.
var errAgentProvisioning = errors.New("agent is still provisioning")

// placementStore is the run counts, agent lock and instance assignment that placing a run takes.
type placementStore interface {
	AgentRunCounts(ctx context.Context, agentTypeID string) (AgentRunCounts, error)
	// PauseEnd is when the last pause of new runs ended or will end, zero without one.
	PauseEnd(ctx context.Context) (time.Time, error)
	// RunsAhead lists the runs before runID in line that wait for host memory.
	RunsAhead(ctx context.Context, runID string) ([]runAhead, error)
	StartingRunsPerInstance(ctx context.Context, agentTypeID string, assignedSince time.Time) (map[string]int, error)
	// WithAgentLock runs fn holding the agent's lock. Calls made with fn's ctx join its transaction.
	WithAgentLock(ctx context.Context, agentTypeID string, fn func(ctx context.Context) error) error
	AssignInstance(ctx context.Context, runID string, claimedAt time.Time, instanceID string) error
}

// memoryReadTimeout bounds one instance memory read. An instance that does not answer in time takes no run.
const memoryReadTimeout = 2 * time.Second

// assignInstance places a claimed run on the oldest instance with memory to spare.
// Instance memory is read before
// the agent lock. A slow instance must never hold it, and the lock is taken only when an instance
// has room by that reading.
func (s *RunService) assignInstance(ctx context.Context, run Run, claimedAt time.Time, at *AgentType) (string, error) {
	insts, err := s.runtime.Instances(ctx, *at)
	if err != nil {
		return "", fmt.Errorf("list agent instances: %w", err)
	}
	if insts, err = s.startCandidates(ctx, run, insts); err != nil {
		return "", err
	}
	// During a roll the current instances take runs first, so the old instances drain.
	config := agentConfigHash(*at)
	ready := slices.Concat(readyOf(insts.current(config)), readyOf(insts.old(config)))
	if len(insts.Live) == 0 {
		return "", errAgentCold
	}
	if len(ready) == 0 {
		return "", errNoReadyInstance
	}
	allowance, err := s.cfg.StartingRunAllowances.For(at.Framework)
	if err != nil {
		return "", err
	}
	readings := readMemory(ctx, s.sm, s.logger, readable(ready))
	// A run for an agent whose instances are all full is released here. Many such runs at once would
	// otherwise queue on the agent lock. The lock re-checks.
	starting, err := s.placement.StartingRunsPerInstance(ctx, at.ID, time.Now().Add(-s.cfg.StartingRunWindow))
	if err != nil {
		return "", err
	}
	if _, ok := firstWithRoom(ready, readings, starting, allowance, s.cfg.PlacementWatermark); !ok {
		return "", errNoFreeInstance
	}
	var placed agentInstance
	err = s.placement.WithAgentLock(ctx, at.ID, func(ctx context.Context) error {
		var lockedErr error
		placed, lockedErr = s.assignLocked(ctx, run, claimedAt, at, ready, readings, allowance)
		return lockedErr
	})
	return placed.ID, err
}

// assignLocked runs under the agent lock: it re-counts the agent's runs, checks the total, and assigns the
// oldest Ready instance whose reading has room and that is still live.
func (s *RunService) assignLocked(ctx context.Context, run Run, claimedAt time.Time, at *AgentType,
	ready []agentInstance, readings map[string]sessionmanager.Memory, allowance int64) (agentInstance, error) {
	counts, err := s.placement.AgentRunCounts(ctx, at.ID)
	if err != nil {
		return agentInstance{}, err
	}
	if counts.atTotal(at.MaxConcurrentRuns) {
		return agentInstance{}, errAgentAtTotal
	}
	starting, err := s.placement.StartingRunsPerInstance(ctx, at.ID, time.Now().Add(-s.cfg.StartingRunWindow))
	if err != nil {
		return agentInstance{}, err
	}
	inst, ok := firstWithRoom(ready, readings, starting, allowance, s.cfg.PlacementWatermark)
	if !ok {
		return agentInstance{}, errNoFreeInstance
	}
	// The scaler may have removed the instance since the list was read. The busy mark keeps the scaler
	// from removing the instance under the run.
	live, err := s.runtime.MarkBusy(ctx, inst.ID)
	if err != nil {
		return agentInstance{}, err
	}
	if !live {
		return agentInstance{}, errNoFreeInstance
	}
	return inst, s.placement.AssignInstance(ctx, run.ID, claimedAt, inst.ID)
}

// instanceGrower grows a warm agent instance before a run is sent to it.
type instanceGrower interface {
	Grow(ctx context.Context, id string) error
}

// instanceTarget is the session-manager target of the bound instance id.
func (s *RunService) instanceTarget(ctx context.Context, id string) (sessionmanager.Target, error) {
	addr, err := s.runtime.InstanceAddr(ctx, id)
	if err != nil {
		return sessionmanager.Target{}, err
	}
	return sessionmanager.TargetAt(addr), nil
}

// memoryReader reads one instance's memory report.
type memoryReader interface {
	Memory(ctx context.Context, target sessionmanager.Target) (sessionmanager.Memory, error)
}

// readMemory reads the memory of each instance at once, keyed by instance ID. An instance whose read fails or
// times out is left out.
func readMemory(ctx context.Context, sm memoryReader, logger logging.Logger, insts []agentInstance) map[string]sessionmanager.Memory {
	return readInstances(ctx, insts, func(ctx context.Context, inst agentInstance) (sessionmanager.Memory, error) {
		m, err := sm.Memory(ctx, sessionmanager.TargetAt(inst.IP))
		if err != nil {
			logger.Warn(ctx, "instance memory read failed; the instance takes no run",
				logging.Field{Key: "instance", Value: inst.ID}, logging.Field{Key: "error", Value: err.Error()})
		}
		return m, err
	})
}

// readInstances calls read for each instance at once, each call bounded by memoryReadTimeout, and returns the results
// by instance ID. An instance whose read fails or times out is left out.
func readInstances[T any](ctx context.Context, insts []agentInstance, read func(ctx context.Context, inst agentInstance) (T, error)) map[string]T {
	results := make([]*T, len(insts))
	var wg sync.WaitGroup
	for i, inst := range insts {
		wg.Go(func() {
			readCtx, cancel := context.WithTimeout(ctx, memoryReadTimeout)
			defer cancel()
			if v, err := read(readCtx, inst); err == nil {
				results[i] = &v
			}
		})
	}
	wg.Wait()
	out := make(map[string]T, len(insts))
	for i, v := range results {
		if v != nil {
			out[insts[i].ID] = *v
		}
	}
	return out
}

// firstWithRoom returns the first Ready instance in instances, oldest first, whose reading has room. An instance with no
// reading takes no run. Placement and the scaler share it, so the scaler adds instances only when placement finds none.
func firstWithRoom(insts []agentInstance, readings map[string]sessionmanager.Memory, starting map[string]int, allowance int64, watermark float64) (agentInstance, bool) {
	for _, inst := range insts {
		if m, ok := readings[inst.ID]; ok && inst.Ready && hasRoom(m, starting[inst.ID], allowance, watermark) {
			return inst, true
		}
	}
	return agentInstance{}, false
}

// hasRoom reports whether an instance stays below the watermark with its starting runs and the run being
// placed counted at the allowance. An instance with no memory limit always has room.
func hasRoom(m sessionmanager.Memory, starting int, allowance int64, watermark float64) bool {
	if m.LimitBytes == 0 {
		return true
	}
	return float64(m.WorkingSetBytes+int64(starting+1)*allowance) < watermark*float64(m.LimitBytes)
}

// sessionNeverMade reports whether a failed CreateSession cannot have left a session: the instance answered with a
// refusal, or no connection to it was made.
func sessionNeverMade(err error) bool {
	if _, answered := errors.AsType[*sessionmanager.StatusError](err); answered {
		return true
	}
	if _, unresolved := errors.AsType[*net.DNSError](err); unresolved {
		return true
	}
	op, ok := errors.AsType[*net.OpError](err)
	return ok && op.Op == "dial"
}

// errStartInstanceDraining means the instance that may hold the run's session is still there and takes no run.
var errStartInstanceDraining = errors.New("the instance that may hold the run's session is draining")

// startCandidates narrows the agent's instances to the one that may hold a session of the run, while it is there.
func (s *RunService) startCandidates(ctx context.Context, run Run, insts agentInstances) (agentInstances, error) {
	if run.StartInstance == "" || slices.Contains(insts.Finished, run.StartInstance) {
		return insts, nil
	}
	for _, inst := range insts.Live {
		if inst.ID == run.StartInstance {
			insts.Live = []agentInstance{inst}
			return insts, nil
		}
	}
	// An instance that is not listed but still has an address is draining.
	_, err := s.runtime.InstanceAddr(ctx, run.StartInstance)
	switch {
	case err == nil:
		return agentInstances{}, errStartInstanceDraining
	case errors.Is(err, dockerruntime.ErrNoRecord):
		return insts, nil
	}
	return agentInstances{}, err
}

// unplacedReason is why a run that no instance could be chosen for failed.
const unplacedReason = "No agent instance could be chosen for the run."

// creationContext bounds the creation of a session. It does not end with the attempt, whose limit is shorter than a
// session start, and it ends createStopGrace after the scheduler stops.
func (s *RunService) creationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	stoppable, stop := context.WithCancelCause(context.WithoutCancel(ctx))
	bounded, cancel := context.WithTimeout(stoppable, sessionmanager.CreateSessionTimeout)
	go func(stopping <-chan struct{}) {
		select {
		case <-stopping:
		case <-bounded.Done():
			return
		}
		select {
		case <-time.After(createStopGrace):
			stop(errSchedulerStopping)
		case <-bounded.Done():
		}
	}(s.stopping)
	return bounded, func() {
		cancel()
		stop(nil)
	}
}

// startBackoff is the wait after a run's nth failed attempt.
func (s *RunService) startBackoff(failures int) time.Duration {
	wait := s.pollInterval()
	for range failures - 1 {
		if wait >= startBackoffCap {
			break
		}
		wait *= 2
	}
	return min(wait, startBackoffCap)
}

// chargeStart counts a retryable failure of a claimed run's start. The run goes back to the queue after a backoff,
// and fails from the state from with reason once the failures reach startFailureBudget.
func (s *RunService) chargeStart(ctx context.Context, span trace.Span, run Run, claimedAt time.Time, from RunState, cause error, reason string) {
	ctx = context.WithoutCancel(ctx)
	failures := run.StartFailures + 1
	if failures >= startFailureBudget {
		s.logger.Error(ctx, "run start failed too often",
			logging.Field{Key: "run_id", Value: run.ID}, logging.Field{Key: "error", Value: cause.Error()})
		s.failStart(ctx, span, cause, run.ID, from, fmt.Sprintf(
			"%s It failed %d times. Ask an administrator to check the logs of the agent services, then start the run again.",
			reason, failures))
		return
	}
	observability.RecordFailure(span, cause, errStartReleased)
	if err := s.queue.ReleaseFailedStart(ctx, run.ID, claimedAt, time.Now().Add(s.startBackoff(failures)), run.StartInstance); err != nil {
		s.logger.Warn(ctx, "release run claim failed",
			logging.Field{Key: "run_id", Value: run.ID}, logging.Field{Key: "error", Value: err.Error()})
		return
	}
	s.logger.Warn(ctx, "run start failed and will retry",
		logging.Field{Key: "run_id", Value: run.ID}, logging.Field{Key: "failures", Value: failures},
		logging.Field{Key: "error", Value: cause.Error()})
}

// releaseStart returns a claimed run to the queue to wait. It counts no failure.
func (s *RunService) releaseStart(ctx context.Context, span trace.Span, runID string, claimedAt time.Time, cause error) {
	observability.RecordFailure(span, cause, errStartReleased)
	ctx = context.WithoutCancel(ctx)
	if err := s.queue.ReleaseRunClaim(ctx, runID, claimedAt, time.Now().Add(s.pollInterval()), waitOf(cause)); err != nil {
		s.logger.Warn(ctx, "release run claim failed",
			logging.Field{Key: "run_id", Value: runID}, logging.Field{Key: "error", Value: err.Error()})
		return
	}
	s.logger.Debug(ctx, "run start will retry",
		logging.Field{Key: "run_id", Value: runID}, logging.Field{Key: "error", Value: cause.Error()})
}

// failStart records why a run could not start and fails it.
func (s *RunService) failStart(ctx context.Context, span trace.Span, err error, runID string, from RunState, reason string) {
	observability.RecordFailure(span, err, errStartFailed)
	ctx = context.WithoutCancel(ctx)
	// A run terminated meanwhile fails the transition and gets no error event.
	// The run_error follows the transition, so the failed event takes its code from ctx.
	if err := s.Transition(withFailureCode(ctx, events.RunErrorStartFailed), runID, from, RunStateFailed); err != nil {
		s.logger.Warn(ctx, "fail run after start failure failed",
			logging.Field{Key: "run_id", Value: runID}, logging.Field{Key: "error", Value: err.Error()})
		return
	}
	payload, _ := json.Marshal(map[string]string{"code": events.RunErrorStartFailed, "message": reason})
	if err := s.PublishEvent(ctx, runID, PushedEvent{Type: "run_error", Payload: payload}); err != nil {
		s.logger.Warn(ctx, "record run start failure failed",
			logging.Field{Key: "run_id", Value: runID}, logging.Field{Key: "error", Value: err.Error()})
	}
}

// closeSession removes a session the scheduler may have created on an instance and
// reports whether the instance has none for the run.
func (s *RunService) closeSession(ctx context.Context, target sessionmanager.Target, runID string) bool {
	ctx = context.WithoutCancel(ctx)
	if err := s.sm.CloseSession(ctx, target, runID); err != nil && !errors.Is(err, sessionmanager.ErrSessionNotFound) {
		s.logger.Warn(ctx, "close session after a failed start failed",
			logging.Field{Key: "run_id", Value: runID}, logging.Field{Key: "error", Value: err.Error()})
		return false
	}
	return true
}

// recordAgentConfig stores the digest, model and skills of the confirmed session. The session exists, so a failed write does not stop the start.
func (s *RunService) recordAgentConfig(ctx context.Context, runID string, record sessionmanager.StartRecord) {
	if err := s.repo.SetRunAgentConfig(context.WithoutCancel(ctx), runID, record.Digest, record.Model, effort.Level(record.ReasoningEffort), record.Skills); err != nil {
		s.logger.Warn(ctx, "set run agent config failed",
			logging.Field{Key: "run_id", Value: runID}, logging.Field{Key: "error", Value: err.Error()})
	}
}

// runIsActive reports whether a run is active. A transition can commit and still return an error.
func (s *RunService) runIsActive(ctx context.Context, runID string) bool {
	run, err := s.repo.GetRun(context.WithoutCancel(ctx), runID)
	return err == nil && run.State == RunStateActive
}
