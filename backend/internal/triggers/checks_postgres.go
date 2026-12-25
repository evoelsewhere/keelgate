package triggers

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// SettleCheck replaces the outcome a delivery's run started with, once.
func (r *postgresRepository) SettleCheck(ctx context.Context, run checkedRun, status, reason string) (bool, error) {
	changed := false
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		tag, err := r.pool.Exec(ctx, `
			UPDATE trigger_delivery_runs SET status = $5, error = $6
			WHERE  tenant_id = $1 AND trigger_id = $2 AND delivery_id = $3 AND run_id = $4 AND status = $7`,
			run.TenantID, run.TriggerID, run.DeliveryID, run.RunID, status, reason, RunStatusDispatched)
		if err != nil {
			return fmt.Errorf("settle a command's outcome: %w", err)
		}
		if tag.RowsAffected() == 0 {
			// Settled before, or its dispatcher died before it wrote the start. A delivery that is gone gets no row.
			if tag, err = r.pool.Exec(ctx, `
				INSERT INTO trigger_delivery_runs (id, tenant_id, delivery_id, trigger_id, trigger_name, run_id, status, error, received_at)
				SELECT $8, $1, d.id, $2, $7, $4, $5, $6, d.received_at FROM trigger_deliveries d
				WHERE  d.id = $3 AND d.tenant_id = $1
				  AND  NOT EXISTS (SELECT 1 FROM trigger_delivery_runs o WHERE o.delivery_id = $3 AND o.trigger_id = $2 AND o.run_id = $4)`,
				run.TenantID, run.TriggerID, run.DeliveryID, run.RunID, status, reason, storage.NullIfZero(run.TriggerName), newID()); err != nil {
				return fmt.Errorf("write a command's outcome: %w", err)
			}
		}
		if changed = tag.RowsAffected() > 0; !changed {
			return nil
		}
		// The run of a check without work is deleted, so the delivery names it no more.
		if _, err = r.pool.Exec(ctx, `
			UPDATE trigger_deliveries SET reason = $3, run_id = CASE WHEN $4 THEN NULL ELSE run_id END
			WHERE  id = $1 AND tenant_id = $2`, run.DeliveryID, run.TenantID, reason, status == RunStatusNoWork); err != nil {
			return fmt.Errorf("write a command's reason: %w", err)
		}
		return r.DeriveDeliveryStatus(ctx, run.DeliveryID)
	})
	return changed, err
}
