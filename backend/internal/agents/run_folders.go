package agents

import (
	"context"
	"slices"
	"sync"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// sweepRunFolders deletes the folders that ended runs left on the workspace volumes of the agents' instances. Nothing
// else does before the whole volume goes with its instance, and an agent that is seldom without work keeps it for long.
//
// The folders of a run go only when the run ended, no container belongs to it any more and its instance has no session
// for it. An ended run never works again, so it does not matter how old these answers are, how many processes ask, or
// whether one stops in between. What cannot be told, or fails, waits for the next pass.
func (s *RunService) sweepRunFolders(ctx context.Context) {
	left := s.leftRunFolders(ctx)
	if len(left) == 0 {
		return
	}
	var ids []string
	for _, runs := range left {
		ids = append(ids, runs...)
	}
	ended, err := s.repo.EndedRuns(ctx, ids)
	if err == nil && len(ended) > 0 {
		var busy map[string]bool
		busy, err = s.runtime.RunsWithContainer(ctx)
		ended = slices.DeleteFunc(ended, func(id string) bool { return busy[id] })
	}
	if err != nil {
		s.logger.Warn(ctx, "looking up the runs that left folders failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	for instance, runs := range left {
		runs = slices.DeleteFunc(runs, func(id string) bool { return !slices.Contains(ended, id) })
		if err := s.deleteRunFolders(ctx, instance, runs); err != nil {
			s.logger.Warn(ctx, "deleting the folders of ended runs failed",
				logging.Field{Key: "instance", Value: instance}, logging.Field{Key: "error", Value: err.Error()})
		}
	}
}

// leftRunFolders returns, for each instance, the runs that left folders on it. An instance that does not answer, or that
// is from a release without the question, is left out.
func (s *RunService) leftRunFolders(ctx context.Context) map[string][]string {
	instances, err := s.repo.HostInstances(ctx)
	if err != nil {
		s.logger.Warn(ctx, "listing the instances of agents failed", logging.Field{Key: "error", Value: err.Error()})
		return nil
	}
	var (
		mu    sync.Mutex
		asked sync.WaitGroup
		left  = map[string][]string{}
	)
	for _, id := range instances {
		asked.Go(func() {
			askCtx, cancel := context.WithTimeout(ctx, reapCloseTimeout)
			defer cancel()
			target, askErr := s.instanceTarget(askCtx, id)
			var runs []string
			if askErr == nil {
				runs, askErr = s.sm.RunFolders(askCtx, target)
			}
			if askErr != nil {
				s.logger.Debug(ctx, "reading the run folders of an instance failed",
					logging.Field{Key: "instance", Value: id}, logging.Field{Key: "error", Value: askErr.Error()})
				return
			}
			if len(runs) > 0 {
				mu.Lock()
				defer mu.Unlock()
				left[id] = runs
			}
		})
	}
	asked.Wait()
	return left
}

// deleteRunFolders has the instance delete the folders of the runs, up to the first that fails.
func (s *RunService) deleteRunFolders(ctx context.Context, instance string, runs []string) error {
	if len(runs) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, reapCloseTimeout)
	defer cancel()
	target, err := s.instanceTarget(ctx, instance)
	if err != nil {
		return err
	}
	for _, id := range runs {
		if err = s.sm.DeleteRunFolders(ctx, target, id); err != nil {
			return err
		}
	}
	return nil
}
