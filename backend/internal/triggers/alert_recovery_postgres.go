package triggers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// openAlertRunsSQL is the runs that messages of the alert of p started or joined
// and that still take a message. p is a row with a trigger_id, a coalesce_key and a delivery_id.
const openAlertRunsSQL = `
	SELECT ru.id
	FROM   trigger_delivery_keys k
	JOIN   trigger_delivery_runs dr ON dr.delivery_id = k.delivery_id AND dr.trigger_id = k.trigger_id AND dr.status IN ('dispatched', 'joined')
	JOIN   runs ru ON ru.id = dr.run_id AND ru.state IN ('pending', 'starting', 'active', 'idle')
	WHERE  k.trigger_id = p.trigger_id AND k.coalesce_key = p.coalesce_key AND k.delivery_id <> p.delivery_id`

// tellsSQL is whether the queued row p is a message for an open run or that an
// alert is over. It starts nothing, so it needs no slot and is no backlog.
const tellsSQL = `(p.alert_starts IS NOT NULL AND (NOT p.alert_starts OR EXISTS (` + openAlertRunsSQL + `)))`

func (r *postgresRepository) OpenAlertRuns(ctx context.Context, triggerID, key, deliveryID string) ([]string, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT o.id FROM (VALUES ($1::text, $2::text, $3::text)) AS p (trigger_id, coalesce_key, delivery_id)
		CROSS JOIN LATERAL (`+openAlertRunsSQL+`) o
		GROUP BY o.id ORDER BY o.id
	`, triggerID, key, deliveryID)
	if err != nil {
		return nil, fmt.Errorf("find the open runs of an alert: %w", err)
	}
	runs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read the open runs of an alert: %w", err)
	}
	return runs, nil
}

// waitingAlertSQL is the message of the alert $2 of the trigger $1 that waits.
const waitingAlertSQL = `
	SELECT ` + pendingColumns + ` FROM trigger_pending_deliveries
	WHERE  trigger_id = $1 AND coalesce_key = $2 AND alert_starts IS NOT NULL AND claimed_at IS NULL
	ORDER  BY enqueued_at DESC
	LIMIT  1`

func (r *postgresRepository) WaitingAlert(ctx context.Context, triggerID, key string) (*PendingDelivery, error) {
	rows, err := r.pool.Query(ctx, waitingAlertSQL, triggerID, key)
	if err != nil {
		return nil, fmt.Errorf("find the waiting message of an alert: %w", err)
	}
	defer rows.Close()
	found, err := scanPending(rows)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func (r *postgresRepository) AlertKnown(ctx context.Context, triggerID, key string) (known bool, err error) {
	if err = r.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM trigger_delivery_keys WHERE trigger_id = $1 AND coalesce_key = $2)
	`, triggerID, key).Scan(&known); err != nil {
		return false, fmt.Errorf("look up an alert: %w", err)
	}
	return known, nil
}

func (r *postgresRepository) AlertOngoing(ctx context.Context, triggerID, key string) (ongoing bool, err error) {
	if err = r.pool.QueryRow(ctx, `
		SELECT EXISTS (`+openAlertRunsSQL+`) OR EXISTS (
		           SELECT 1 FROM trigger_pending_deliveries c
		           WHERE  c.trigger_id = p.trigger_id AND c.coalesce_key = p.coalesce_key AND c.alert_starts)
		FROM   (VALUES ($1::text, $2::text, '')) AS p (trigger_id, coalesce_key, delivery_id)
	`, triggerID, key).Scan(&ongoing); err != nil {
		return false, fmt.Errorf("look up what an alert started: %w", err)
	}
	return ongoing, nil
}

func (r *postgresRepository) ArrivedWithin(ctx context.Context, deliveryID string, d time.Duration) (arrived bool, err error) {
	if err = r.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM trigger_deliveries
		               WHERE  (id = $1 OR redelivery_of = $1) AND fired_by IS NULL
		                 AND  received_at > now() - make_interval(secs => $2))
	`, deliveryID, d.Seconds()).Scan(&arrived); err != nil {
		return false, fmt.Errorf("look up the last arrival of a delivery: %w", err)
	}
	return arrived, nil
}

// EnqueueAlert locks the trigger first, as EnqueueCoalescing does, so that two
// messages of one alert cannot both find that none waits. The alert keeps its
// place in the queue, however often it repeats.
func (r *postgresRepository) EnqueueAlert(ctx context.Context, p *PendingDelivery, place func(waiting *PendingDelivery, running bool) alertPlace) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		var lockedID string
		if err := tx.QueryRow(ctx, `SELECT id FROM triggers WHERE id = $1 FOR UPDATE`, p.TriggerID).Scan(&lockedID); err != nil {
			return fmt.Errorf("lock trigger for an alert: %w", err)
		}
		rows, err := tx.Query(ctx, waitingAlertSQL+` FOR UPDATE`, p.TriggerID, p.CoalesceKey)
		if err != nil {
			return fmt.Errorf("find the waiting message of an alert: %w", err)
		}
		found, err := scanPending(rows)
		rows.Close()
		if err != nil {
			return err
		}
		var running bool
		if err = tx.QueryRow(ctx, `
			SELECT EXISTS (`+openAlertRunsSQL+`) OR EXISTS (
			           SELECT 1 FROM trigger_pending_deliveries c
			           WHERE  c.trigger_id = p.trigger_id AND c.coalesce_key = p.coalesce_key
			             AND  c.alert_starts AND c.claimed_at IS NOT NULL)
			FROM   (VALUES ($1::text, $2::text, $3::text)) AS p (trigger_id, coalesce_key, delivery_id)
		`, p.TriggerID, p.CoalesceKey, p.DeliveryID).Scan(&running); err != nil {
			return fmt.Errorf("find a run of an alert: %w", err)
		}

		var waiting *PendingDelivery
		if len(found) > 0 {
			waiting = &found[0]
		}
		at := place(waiting, running)
		fields, err := json.Marshal(at.row.Fields)
		if err != nil {
			return fmt.Errorf("marshal alert fields: %w", err)
		}
		if waiting != nil {
			var tag pgconn.CommandTag
			tag, err = tx.Exec(ctx, `
				UPDATE trigger_pending_deliveries
				SET    delivery_id = $2, fields = $3, alert_starts = $4, trace_parent = $5, repeated_at = now(),
				       dispatch_after = CASE WHEN $6 THEN dispatch_after ELSE now() + make_interval(secs => $7) END
				WHERE  id = $1 AND claimed_at IS NULL
			`, waiting.ID, at.row.DeliveryID, fields, at.row.AlertStarts, storage.NullIfZero(at.row.TraceParent), at.keep, at.delay.Seconds())
			if err != nil {
				return fmt.Errorf("replace the waiting message of an alert: %w", err)
			}
			if tag.RowsAffected() == 0 {
				return errors.New("the waiting message of an alert was claimed while it was locked")
			}
			return nil
		}
		if _, err = tx.Exec(ctx, `
			INSERT INTO trigger_pending_deliveries
				(id, tenant_id, trigger_id, delivery_id, fields, coalesce_key, alert_starts, dispatch_after, trace_parent)
			VALUES ($1, $2, $3, $4, $5, $6, $7, now() + make_interval(secs => $8), $9)
		`, p.ID, p.TenantID, p.TriggerID, p.DeliveryID, fields, p.CoalesceKey, p.AlertStarts, at.delay.Seconds(), storage.NullIfZero(p.TraceParent)); err != nil {
			return fmt.Errorf("enqueue the message of an alert: %w", err)
		}
		return nil
	})
}
