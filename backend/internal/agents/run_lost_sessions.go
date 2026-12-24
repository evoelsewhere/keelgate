package agents

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// lostSessionAfter is how long a run is idle before its instance is asked whether it still has the run's session.
const lostSessionAfter = 2 * time.Minute

// endRunsWithoutSession ends the idle runs whose instance says it has no session for them. A session ends its own idle
// run, but its report can get lost, as when the session-manager restarts while keelgate-agents is away. An instance that
// gives no list says nothing about its runs, which are looked at again on the next pass.
func (s *RunService) endRunsWithoutSession(ctx context.Context) {
	// The runs are read before the lists: a run that was idle then has a session on its instance, or none any more.
	idle, err := s.repo.IdleRunsSince(ctx, time.Now().Add(-lostSessionAfter))
	if err != nil {
		s.logger.Error(ctx, "listing the idle runs failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	byInstance := make(map[string][]Run)
	for _, run := range idle {
		byInstance[run.InstanceID] = append(byInstance[run.InstanceID], run)
	}
	var asked sync.WaitGroup
	for id, runs := range byInstance {
		asked.Go(func() {
			live, err := s.instanceSessions(ctx, id)
			if err != nil {
				s.logger.Debug(ctx, "reading the sessions of an instance failed",
					logging.Field{Key: "instance", Value: id}, logging.Field{Key: "error", Value: err.Error()})
				return
			}
			for _, run := range runs {
				if !slices.Contains(live, run.ID) {
					s.endRunWithoutSession(ctx, run)
				}
			}
		})
	}
	asked.Wait()
}

// instanceSessions returns the runs the instance id still answers for.
func (s *RunService) instanceSessions(ctx context.Context, id string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, reapCloseTimeout)
	defer cancel()
	target, err := s.instanceTarget(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.sm.Sessions(ctx, target)
}

// endRunWithoutSession completes an idle run, as its session would have. A run that is no longer idle is left alone.
func (s *RunService) endRunWithoutSession(ctx context.Context, run Run) {
	err := s.Transition(ctx, run.ID, RunStateIdle, RunStateCompleted)
	if errors.Is(err, ErrConflict) {
		return
	}
	if err != nil {
		s.logger.Warn(ctx, "ending an idle run without a session failed",
			logging.Field{Key: "run_id", Value: run.ID}, logging.Field{Key: "error", Value: err.Error()})
		return
	}
	s.logger.Info(ctx, "ended an idle run whose session was gone",
		logging.Field{Key: "run_id", Value: run.ID}, logging.Field{Key: "instance", Value: run.InstanceID})
}
