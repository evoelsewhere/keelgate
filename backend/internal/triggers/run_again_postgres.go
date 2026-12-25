package triggers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// QueueLostRun marks the lost run and queues its delivery again in one transaction. The mark's key is the run, so one of
// two processes that read the same event queues it.
func (r *postgresRepository) QueueLostRun(ctx context.Context, lost lostRun, p *PendingDelivery, yield bool) (marked bool, newer string, _ error) {
	fields, encErr := json.Marshal(p.Fields)
	if encErr != nil {
		return false, "", fmt.Errorf("marshal pending fields: %w", encErr)
	}
	txErr := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO trigger_lost_runs (run_id, tenant_id, trigger_id, delivery_id)
			SELECT $1, d.tenant_id, $3, d.id FROM trigger_deliveries d WHERE d.id = $4 AND d.tenant_id = $2
			ON CONFLICT (run_id) DO NOTHING`, lost.RunID, lost.TenantID, lost.TriggerID, lost.DeliveryID)
		if err != nil {
			return fmt.Errorf("mark lost run: %w", err)
		}
		if marked = tag.RowsAffected() > 0; !marked {
			return nil
		}
		if yield {
			// The lock that SupersedeAndEnqueue takes, so a fire that arrives now either is seen here or replaces this one.
			if _, err := tx.Exec(ctx, `SELECT 1 FROM triggers WHERE id = $1 FOR UPDATE`, lost.TriggerID); err != nil {
				return fmt.Errorf("lock trigger: %w", err)
			}
			err := tx.QueryRow(ctx, `
				SELECT delivery_id FROM trigger_pending_deliveries
				WHERE  trigger_id = $1 AND claimed_at IS NULL
				ORDER  BY enqueued_at DESC LIMIT 1`, lost.TriggerID).Scan(&newer)
			if err == nil || !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		if _, err := tx.Exec(ctx, pendingInsertSQL, p.ID, p.TenantID, p.TriggerID, p.DeliveryID, fields, storage.NullIfZero(p.TraceParent)); err != nil {
			return fmt.Errorf("queue the delivery of a lost run: %w", err)
		}
		return nil
	})
	if txErr != nil {
		return false, "", txErr
	}
	return marked, newer, nil
}

// MoveRoutedRun names runID in place of the lost run on the delivery's routing decision, which join keys are looked up by.
func (r *postgresRepository) MoveRoutedRun(ctx context.Context, lost lostRun, runID string) error {
	if _, err := r.pool.Exec(ctx, `
		UPDATE trigger_routing_decisions SET run_id = $5
		WHERE  tenant_id = $1 AND trigger_id = $2 AND delivery_id = $3 AND run_id = $4`,
		lost.TenantID, lost.TriggerID, lost.DeliveryID, lost.RunID, runID); err != nil {
		return fmt.Errorf("name the second run on a routing decision: %w", err)
	}
	return nil
}
