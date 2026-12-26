package agents

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

func (r *PostgresRepository) PutRunCheck(ctx context.Context, runID string, c storedCheck) error {
	message, err := json.Marshal(c.Message)
	if err != nil {
		return fmt.Errorf("encode the run's first message: %w", err)
	}
	if _, err = r.pool.Exec(ctx, `
		INSERT INTO run_checks (run_id, command, timeout_seconds, state, message, purpose) VALUES ($1, $2, $3, $4, $5, $6)`,
		runID, c.Command, c.TimeoutSeconds, string(c.State), message, cmp.Or(c.Purpose, checkForWork)); err != nil {
		return fmt.Errorf("store the run's command: %w", err)
	}
	return nil
}

func (r *PostgresRepository) RunCheck(ctx context.Context, runID string) (storedCheck, bool, error) {
	var c storedCheck
	var message []byte
	err := r.pool.QueryRow(ctx, `SELECT command, timeout_seconds, state, message, purpose FROM run_checks WHERE run_id = $1`, runID).
		Scan(&c.Command, &c.TimeoutSeconds, &c.State, &message, &c.Purpose)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, false, nil
	}
	if err == nil {
		err = json.Unmarshal(message, &c.Message)
	}
	if err != nil {
		return c, false, fmt.Errorf("read the run's command: %w", err)
	}
	return c, true, nil
}

func (r *PostgresRepository) BeginRunCheck(ctx context.Context, runID string) (bool, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE run_checks SET state = $2, beat_at = now() WHERE run_id = $1 AND state = $3`,
		runID, string(checkRunning), string(checkWaiting))
	if err != nil {
		return false, fmt.Errorf("begin the run's command: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (r *PostgresRepository) BeatRunCheck(ctx context.Context, runID string) error {
	if _, err := r.pool.Exec(ctx, `UPDATE run_checks SET beat_at = now() WHERE run_id = $1 AND state = $2`, runID, string(checkRunning)); err != nil {
		return fmt.Errorf("vouch for the run's command: %w", err)
	}
	return nil
}

func (r *PostgresRepository) EndRunCheck(ctx context.Context, runID string, state checkState, message string) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		tag, err := r.pool.Exec(ctx, `UPDATE run_checks SET state = $2, beat_at = now() WHERE run_id = $1 AND state = $3`,
			runID, string(state), string(checkRunning))
		if err != nil {
			return fmt.Errorf("end the run's command: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrConflict
		}
		if state != checkWork {
			return nil
		}
		if _, err = r.pool.Exec(ctx, `UPDATE runs SET initial_message = $2, updated_at = $3 WHERE id = $1`, runID, message, time.Now().UTC()); err != nil {
			return fmt.Errorf("store the run's first message: %w", err)
		}
		return nil
	})
}

func (r *PostgresRepository) EndRunWithoutWork(ctx context.Context, runID string) (*Run, error) {
	var run *Run
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		tag, err := r.pool.Exec(ctx, `
			UPDATE runs SET state = $2, completed_at = $4, deleted_at = $4, updated_at = $4
			WHERE  id = $1 AND state = $3 AND deleted_at IS NULL`,
			runID, string(RunStateCompleted), string(RunStateStarting), time.Now().UTC())
		if err != nil {
			return fmt.Errorf("end the run without work: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrConflict
		}
		if _, err = r.pool.Exec(ctx, `UPDATE run_checks SET state = $2 WHERE run_id = $1`, runID, string(checkNoWork)); err != nil {
			return fmt.Errorf("end the run's command: %w", err)
		}
		if run, err = r.GetRun(ctx, runID); err != nil {
			return err
		}
		return events.Publish(ctx, r.pool, runEvent(events.RunNoWork, *run, newRunEntity(*run), "state", "completed_at", "deleted_at"))
	})
	return run, err
}

func (r *PostgresRepository) StaleRunChecks(ctx context.Context, before time.Time) ([]string, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT c.run_id FROM run_checks c JOIN runs r ON r.id = c.run_id
		WHERE  c.state = $1 AND c.beat_at < $2 AND r.state = $3 AND r.deleted_at IS NULL`,
		string(checkRunning), before, string(RunStateStarting))
	if err != nil {
		return nil, fmt.Errorf("query stale commands: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (r *PostgresRepository) DropCheckedRuns(ctx context.Context, before time.Time) error {
	if _, err := r.pool.Exec(ctx, `
		DELETE FROM runs r USING run_checks c
		WHERE  c.run_id = r.id AND c.state = $1 AND r.completed_at < $2
		  AND  NOT EXISTS (SELECT 1 FROM runtime_instances i WHERE i.run_id = r.id AND i.kind = 'sandbox')`,
		string(checkNoWork), before); err != nil {
		return fmt.Errorf("delete runs without work: %w", err)
	}
	return nil
}
