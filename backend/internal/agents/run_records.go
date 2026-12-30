package agents

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The deletion of run records. The record of a run is its messages and events. An install keeps them for good, unless its
// platform setting says for how many days after the end of a run. The run itself stays, with its first message, its
// summary, what it cost and its grades.

const (
	// recordSweepEvery is how often old records are looked for.
	recordSweepEvery = time.Hour
	// recordSweepPause is the time between two batches, which leaves the database to the runs at work.
	recordSweepPause = 250 * time.Millisecond
)

// ErrRunRecordDeleted is returned for what needs the messages and events of a run that has them no more.
var ErrRunRecordDeleted = errors.New("the messages and events of this run were deleted")

// keptRunEvents are the event types that outlive the record. They are small and hold no message and no tool call: the
// time of a ticket is read from the states, and why runs failed and the nightly tidying from the errors.
var keptRunEvents = []string{"run_state", "run_error"}

// eventRecordDeleted is the first event of the stream of a run whose record was deleted. It is stored nowhere.
const eventRecordDeleted = "record_deleted"

// recordBatch is what one batch of the sweep did.
type recordBatch struct {
	// Days is the setting it read, 0 when records are kept for good.
	Days int
	Runs int
	// Rows counts the deleted messages and events.
	Rows int64
	// More is set while there may be more to delete.
	More bool
}

// runRecordStore deletes one batch of old records. operatorDays is the value of an operator's file, nil without one, and
// then the console's value is read with each batch.
type runRecordStore interface {
	DeleteRunRecords(ctx context.Context, operatorDays *int) (recordBatch, error)
}

// RunRecordSweeper deletes the records of runs that ended longer ago than the install keeps them.
type RunRecordSweeper struct {
	store        runRecordStore
	operatorDays *int
	logger       logging.Logger
	pause        time.Duration
}

// NewRunRecordSweeper returns the sweeper. operatorDays wins over the console's value.
func NewRunRecordSweeper(store *PostgresRepository, operatorDays *int, logger logging.Logger) *RunRecordSweeper {
	return &RunRecordSweeper{store: store, operatorDays: operatorDays, logger: logger, pause: recordSweepPause}
}

// Start sweeps now and every hour until ctx ends. Every replica runs it, and a batch belongs to one of them.
func (s *RunRecordSweeper) Start(ctx context.Context) {
	ticker := time.NewTicker(recordSweepEvery)
	defer ticker.Stop()
	for {
		if err := s.sweep(ctx); err != nil && ctx.Err() == nil {
			s.logger.Error(ctx, "deleting old run records failed", logging.Field{Key: "error", Value: err.Error()})
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// sweep deletes batch after batch until none is left, the setting is off or a batch fails.
func (s *RunRecordSweeper) sweep(ctx context.Context) error {
	var runs int
	var rows int64
	for {
		b, err := s.store.DeleteRunRecords(ctx, s.operatorDays)
		runs, rows = runs+b.Runs, rows+b.Rows
		if err != nil {
			return fmt.Errorf("after %d runs: %w", runs, err)
		}
		if !b.More {
			if runs > 0 {
				s.logger.Info(ctx, "deleted the messages and events of old runs", logging.Field{Key: "runs", Value: runs},
					logging.Field{Key: "rows", Value: rows}, logging.Field{Key: "kept_days", Value: b.Days})
			}
			return nil
		}
		if err := sleepCtx(ctx, s.pause); err != nil {
			return err
		}
	}
}

// recordedEvents returns the run's events after a sequence number, and the run as it was once they were read: a record
// that was deleted in between shows on it.
func (s *RunService) recordedEvents(ctx context.Context, run *Run, after int64) ([]RunEvent, *Run, error) {
	events, err := s.repo.ListRunEvents(ctx, run.ID, after)
	if err != nil || !run.State.Terminal() || run.RecordDeletedAt != nil {
		return events, run, err
	}
	now, err := s.repo.GetRun(ctx, run.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("read the run again: %w", err)
	}
	return events, now, nil
}
