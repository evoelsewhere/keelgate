package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

const (
	// recordBatchRuns is the most runs one transaction takes.
	recordBatchRuns = 50
	// recordBatchRows ends a batch after the run that reaches it. A run is never split.
	recordBatchRows = 5000
)

// DeleteRunRecords deletes the records of up to recordBatchRuns runs, the longest ended first, each with its mark, in one
// transaction. It does nothing while another replica deletes, and when the setting is off, unreadable or out of bounds.
func (r *PostgresRepository) DeleteRunRecords(ctx context.Context, operatorDays *int) (recordBatch, error) {
	var out recordBatch
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		out = recordBatch{}
		var locked bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('keelgate_run_records'))`).Scan(&locked); err != nil {
			return fmt.Errorf("take the lock of run records: %w", err)
		}
		if !locked {
			return nil
		}
		days, err := runRecordDays(ctx, tx, operatorDays)
		if err != nil || days == 0 {
			return err
		}
		ids, err := expiredRunRecords(ctx, tx, days)
		if err != nil {
			return err
		}
		out.Days = days
		for _, id := range ids {
			rows, err := deleteRunRecord(ctx, tx, id, days)
			if err != nil {
				return err
			}
			out.Runs++
			if out.Rows += rows; out.Rows >= recordBatchRows {
				break
			}
		}
		out.More = len(ids) == recordBatchRuns || out.Runs < len(ids)
		return nil
	})
	if err != nil {
		return recordBatch{}, err
	}
	return out, nil
}

// runRecordDays is for how many days records are kept, 0 for good. The table of the console's value belongs to identity.
// The row stays locked until the batch ends, so nothing more is deleted once a change of the setting was answered.
func runRecordDays(ctx context.Context, tx pgx.Tx, operatorDays *int) (int, error) {
	days := 0
	if operatorDays != nil {
		days = *operatorDays
	} else {
		var saved json.RawMessage
		err := tx.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = $1 FOR SHARE`, platformsettings.KeyRunRecordDays).Scan(&saved)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && saved == nil {
			return 0, nil
		}
		if err == nil {
			err = json.Unmarshal(saved, &days)
		}
		if err != nil {
			return 0, fmt.Errorf("read for how many days run records are kept: %w", err)
		}
	}
	return days, platformsettings.CheckRunRecordDays(days)
}

// expiredRunRecords locks the ended runs whose record is older than days, less those that something unfinished still reads:
// a grade, the folder or the result of an eval, the second attempt of a trigger's delivery, and a person who decides on the
// memory the run proposed. The table of the waiting deliveries belongs to keelgate-triggers.
func expiredRunRecords(ctx context.Context, tx pgx.Tx, days int) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT r.id FROM runs r
		WHERE  r.completed_at IS NOT NULL AND r.record_deleted_at IS NULL
		AND    r.completed_at < now() - make_interval(days => $1) AND r.state NOT IN (`+occupancySQLList()+`)
		AND    NOT EXISTS (SELECT 1 FROM grade_jobs j WHERE j.run_id = r.id)
		AND    NOT EXISTS (SELECT 1 FROM eval_cases c WHERE c.seal_run_id = r.id AND c.seal_state IN ('waiting', 'running'))
		AND    NOT EXISTS (SELECT 1 FROM eval_results e WHERE e.run_id = r.id AND e.state IN ('running', 'checking'))
		AND    NOT EXISTS (SELECT 1 FROM trigger_pending_deliveries p WHERE p.fields->>'$lost_run' = r.id)
		AND    NOT EXISTS (SELECT 1 FROM memories m WHERE m.run_id = r.id AND m.state = 'proposed' AND m.created_at > $2)
		ORDER  BY r.completed_at LIMIT $3
		FOR UPDATE OF r SKIP LOCKED`, days, time.Now().Add(-proposalWaits), recordBatchRuns)
	if err != nil {
		return nil, fmt.Errorf("query the runs whose record is old: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read the runs whose record is old: %w", err)
	}
	return ids, nil
}

// deleteRunRecord deletes the messages of a run and its events but keptRunEvents, and marks the run.
func deleteRunRecord(ctx context.Context, tx pgx.Tx, runID string, days int) (int64, error) {
	messages, err := tx.Exec(ctx, `DELETE FROM run_messages WHERE run_id = $1`, runID)
	if err != nil {
		return 0, fmt.Errorf("delete the messages of a run: %w", err)
	}
	recorded, err := tx.Exec(ctx, `DELETE FROM run_events WHERE run_id = $1 AND event_type <> ALL($2)`, runID, keptRunEvents)
	if err != nil {
		return 0, fmt.Errorf("delete the events of a run: %w", err)
	}
	if _, err = tx.Exec(ctx, `UPDATE runs SET record_deleted_at = now(), record_kept_days = $2 WHERE id = $1`, runID, days); err != nil {
		return 0, fmt.Errorf("mark a run whose record was deleted: %w", err)
	}
	return messages.RowsAffected() + recorded.RowsAffected(), nil
}
