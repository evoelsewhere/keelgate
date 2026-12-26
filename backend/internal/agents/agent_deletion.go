package agents

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

const (
	// deletionSlots is how many deletions of this process run at once. Each holds a database connection for its lock
	// and needs another one for its work, so without a bound they could take all connections and wait for each other.
	deletionSlots = 4
	// deletionLimit bounds one try to finish an interrupted deletion, so that one that hangs lets the others have a turn.
	deletionLimit = 10 * time.Minute
	// deletionRetryMost is the longest wait between two tries of a deletion that keeps failing.
	deletionRetryMost = time.Hour
)

// errDeletionRuns means that another request, or another keelgate-agents, is deleting the agent.
var errDeletionRuns = fmt.Errorf("%w: the agent is being deleted", ErrConflict)

// deletionLocker takes a lock that is lost with the process that holds it; see storage.SessionLocker.
type deletionLocker interface {
	TryLock(ctx context.Context, key string) (held context.Context, release func(), ok bool, err error)
}

// SetDeletionLocker installs the lock that a deletion holds from its first step to its last. It tells a deletion that
// runs, in any process, from one that was interrupted. Without it no interrupted deletion is finished.
func (s *AgentTypeService) SetDeletionLocker(l deletionLocker) { s.deletionLocks = l }

// deletionLockKey keys the lock of an agent's deletion. It is not agentLockKey: a deletion takes that one for some of
// its steps only.
func deletionLockKey(agentID string) string { return "agent-deletion/" + agentID }

// withDeletionLock runs fn as the only deletion of the agent, or returns errDeletionRuns. fn's ctx ends when the lock
// is lost.
func (s *AgentTypeService) withDeletionLock(ctx context.Context, agentID string, fn func(ctx context.Context) error) error {
	if s.deletionLocks == nil {
		return fn(ctx)
	}
	select {
	case s.deletionSlots <- struct{}{}:
		defer func() { <-s.deletionSlots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	held, release, ok, err := s.deletionLocks.TryLock(ctx, deletionLockKey(agentID))
	if err != nil {
		return fmt.Errorf("take the deletion lock: %w", err)
	}
	if !ok {
		return errDeletionRuns
	}
	defer release()
	return fn(held)
}

// deletionSteps deletes the agent, or goes on with a deletion that was interrupted: each step can be repeated. The
// caller holds the deletion lock.
func (s *AgentTypeService) deletionSteps(ctx context.Context, span trace.Span, id string) error {
	// Read again: the agent can have been deleted, or have become active, before the lock was taken.
	at, err := s.repo.GetAgentType(ctx, id)
	if err != nil {
		observability.RecordFailure(span, err, errSpanGetAgentType)
		return fmt.Errorf("get agent type: %w", err)
	}

	// Skip the move when the agent is in deleting already, as after an interrupted deletion.
	// Also accept provisioning state — partially-created agent types must be deletable.
	// The move and the deprovision each hold the agent lock. A scaler pass or a cold wake binds an instance only
	// under that lock after it reads the agent as active, so the deprovision's instance list sees every instance bound
	// before the move, and no instance is bound after it.
	if at.State != AgentTypeStateDeleting {
		fromState := AgentTypeStateActive
		if at.State == AgentTypeStateProvisioning {
			fromState = AgentTypeStateProvisioning
		}
		err = s.repo.WithAgentLock(ctx, id, func(ctx context.Context) error {
			return s.repo.SetAgentTypeState(ctx, id, fromState, AgentTypeStateDeleting)
		})
		if err != nil {
			observability.RecordFailure(span, err, errSpanSetAgentTypeDeleting)
			return fmt.Errorf("set agent type deleting: %w", err)
		}
	}

	// The grant lock keeps every grant write away while the grant is removed. One that comes later reads deleting.
	err = s.repo.WithAgentLock(ctx, id, func(ctx context.Context) error {
		return s.repo.WithGrantLock(ctx, id, func(ctx context.Context) error {
			return s.runtime.DeprovisionAgentType(ctx, *at)
		})
	})
	if err != nil {
		observability.RecordFailure(span, err, errSpanDeprovisionRuntime)
		return fmt.Errorf("deprovision agent type: %w", err)
	}

	// Runs and their history stay. Unfinished runs end here. The run_error follows, so the failed event takes its code from ctx.
	cancelled, err := s.runRepo.CancelRunsByAgentType(withFailureCode(ctx, events.RunErrorAgentDeleted), id)
	if err != nil {
		observability.RecordFailure(span, err, errSpanCancelRunsForAgentType)
		return fmt.Errorf("cancel runs for agent type: %w", err)
	}
	for _, run := range cancelled {
		s.cleanupCancelledRun(ctx, run)
	}

	if err = s.endEvals(ctx, span, id); err != nil {
		return err
	}
	if err = s.repo.SoftDeleteAgentType(ctx, id); err != nil {
		observability.RecordFailure(span, err, errSpanSoftDeleteAgentType)
		return fmt.Errorf("soft delete agent type: %w", err)
	}
	s.dropSetups(ctx, *at)
	if s.hook != nil {
		s.hook()
	}
	return nil
}

// endEvals ends the comparison of an agent that is deleted, and deletes the hidden agent that tried its versions. Nobody
// could stop them afterwards.
func (s *AgentTypeService) endEvals(ctx context.Context, span trace.Span, id string) error {
	if s.gates == nil {
		return nil
	}
	if err := s.gates.EndEvalsOf(ctx, id); err != nil {
		return err
	}
	trial, err := s.gates.GetTrialAgent(ctx, id)
	if err == nil {
		err = s.deletionSteps(ctx, span, trial.ID)
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("delete the trial agent: %w", err)
	}
	return nil
}

// deletionRetries spaces the tries of the deletions that keep failing, so that they neither fill the log nor keep the
// others waiting. A restart forgets it, and each is tried again at once.
type deletionRetries struct {
	mu     sync.Mutex
	failed map[string]deletionRetry
}

type deletionRetry struct {
	tries int
	next  time.Time
}

// due returns the agents whose deletion is to be tried now, and forgets those that are not among them any more.
func (r *deletionRetries) due(deleting []AgentType, now time.Time) []AgentType {
	r.mu.Lock()
	defer r.mu.Unlock()
	var due []AgentType
	left := make(map[string]deletionRetry, len(r.failed))
	for _, at := range deleting {
		retry, failed := r.failed[at.ID]
		if failed {
			left[at.ID] = retry
		}
		if !failed || !now.Before(retry.next) {
			due = append(due, at)
		}
	}
	r.failed = left
	return due
}

// fail notes a failed try and returns how many there were and the wait before the next: twice as long each time.
func (r *deletionRetries) fail(agentID string, now time.Time) (tries int, wait time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	tries = r.failed[agentID].tries + 1
	wait = deletionRetryMost
	// Beyond that the doubled interval is above the longest wait.
	if tries < 7 {
		wait = min(grantSyncInterval<<tries, deletionRetryMost)
	}
	r.failed[agentID] = deletionRetry{tries: tries, next: now.Add(wait)}
	return tries, wait
}

// finishDeletions finishes, in the background, the deletions that a restart or a failed step interrupted. The next
// pass does not wait for them, and starts none while they run.
func (s *AgentTypeService) finishDeletions(ctx context.Context, lister grantSyncLister) {
	if s.deletionLocks == nil {
		return
	}
	deleting, err := lister.ListDeletingAgentTypes(ctx)
	if err != nil {
		s.logger.Error(ctx, "list agent types in deleting failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	if !s.finishing.TryLock() {
		return
	}
	due := s.deletionRetries.due(deleting, time.Now())
	if len(due) == 0 {
		s.finishing.Unlock()
		return
	}
	go func() {
		defer s.finishing.Unlock()
		for _, at := range due {
			if ctx.Err() != nil {
				return // The next process goes on.
			}
			s.finishDeletion(ctx, at)
		}
	}()
}

// finishDeletion goes on with the deletion of an agent in deleting, unless one runs.
func (s *AgentTypeService) finishDeletion(ctx context.Context, at AgentType) {
	ctx, cancel := context.WithTimeout(observability.WithTenant(ctx, at.TenantID), deletionLimit)
	defer cancel()
	ctx, span := agentsTracer.Start(ctx, "agents.finishDeletion",
		trace.WithAttributes(observability.AgentIDKey.String(at.ID), observability.AgentSlugKey.String(at.Slug)))
	defer span.End()

	err := s.withDeletionLock(ctx, at.ID, func(ctx context.Context) error { return s.deletionSteps(ctx, span, at.ID) })
	switch {
	case errors.Is(err, errDeletionRuns), errors.Is(err, ErrNotFound):
		// A request deletes the agent, or has done so since the list was read.
	case err != nil:
		tries, wait := s.deletionRetries.fail(at.ID, time.Now())
		s.logger.Warn(ctx, "finish an interrupted agent deletion failed",
			logging.Field{Key: "agent_type_id", Value: at.ID},
			logging.Field{Key: "tries", Value: tries},
			logging.Field{Key: "next_try_in", Value: wait.String()},
			logging.Field{Key: "error", Value: err.Error()},
		)
	default:
		s.logger.Info(ctx, "Interrupted agent deletion finished",
			logging.Field{Key: "agent_type_id", Value: at.ID},
			logging.Field{Key: "slug", Value: at.Slug},
		)
	}
}
