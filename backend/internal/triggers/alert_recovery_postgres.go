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

// openAlertRunsSQL is the runs that messages of the alert of p started and that
// still take a message. p is a row with a trigger_id, a coalesce_key and a delivery_id.
const openAlertRunsSQL = `
	SELECT ru.id
	FROM   trigger_delivery_keys k
	JOIN   trigger_delivery_runs dr ON dr.delivery_id = k.delivery_id AND dr.trigger_id = k.trigger_id AND dr.status = 'dispatched'
	JOIN   runs ru ON ru.id = dr.run_id AND ru.state IN ('pending', 'starting', 'active', 'idle')
	WHERE  k.trigger_id = p.trigger_id AND k.coalesce_key = p.coalesce_key AND k.delivery_id <> p.delivery_id`

// alertMessagesOfSQL is every row of the queue that is a message of the alert of
// p, claimed or not. p is a row with a trigger_id and a coalesce_key.
const alertMessagesOfSQL = `
	c.trigger_id = p.trigger_id AND c.coalesce_key = p.coalesce_key AND c.alert_starts IS NOT NULL`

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

// TakeInAlertMessages is PendingQueue.TakeInAlertMessages. The row is what is
// added to, not the caller's copy of it (claimedRow).
func (r *postgresRepository) TakeInAlertMessages(ctx context.Context, p PendingDelivery) (waiting PendingDelivery, settled []*DeliveryRun, err error) {
	err = storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		back := alertReturner{tx: tx}
		row, claimed, rowErr := back.claimedRow(ctx, p)
		if rowErr != nil {
			return rowErr
		}
		if !claimed {
			return ErrPendingNotClaimed
		}
		var takeErr error
		waiting, settled, takeErr = back.takeIn(ctx, row, reasonAlertToldAtOnce)
		return takeErr
	})
	if err != nil {
		return p, nil, err
	}
	return waiting, settled, nil
}

// lockWaitingAlert locks the unclaimed messages of p's alert, newest first. The
// caller holds the lock on the trigger, as EnqueueAlert takes it first.
func lockWaitingAlert(ctx context.Context, tx pgx.Tx, p PendingDelivery) ([]PendingDelivery, error) {
	rows, err := tx.Query(ctx, `
		SELECT `+pendingColumns+` FROM trigger_pending_deliveries
		WHERE  trigger_id = $1 AND coalesce_key = $2 AND alert_starts IS NOT NULL AND claimed_at IS NULL
		ORDER  BY enqueued_at DESC
		FOR UPDATE
	`, p.TriggerID, p.CoalesceKey)
	if err != nil {
		return nil, fmt.Errorf("find the waiting messages of an alert: %w", err)
	}
	defer rows.Close()
	return scanPending(rows)
}

// alertReturner puts claimed messages of an alert back in the queue, together
// with what arrived of each alert while a worker held it.
type alertReturner struct {
	tx pgx.Tx
	// triggers is the trigger of each fire named by id, read once under lock.
	triggers map[string]Trigger
}

// takeIn adds the unclaimed messages of p's alert to p, a fire the queue holds
// as claimed, newest first, and writes what p became. recoveryReason is the reason
// recorded on a recovery that is put together with the fire. It answers with the
// row as the table then holds it, which is what the dispatch goes on with.
func (a *alertReturner) takeIn(ctx context.Context, p PendingDelivery, recoveryReason string) (waiting PendingDelivery, settled []*DeliveryRun, err error) {
	if p.AlertStarts == nil {
		return p, nil, nil
	}
	t, err := a.lockTrigger(ctx, p.TriggerID, p.TenantID)
	if err != nil {
		return p, nil, err
	}
	arrived, err := lockWaitingAlert(ctx, a.tx, p)
	if err != nil || len(arrived) == 0 {
		return p, nil, err
	}
	before := p.DeliveryID
	waiting, settled = takeInAlert(t, p, arrived, recoveryReason)
	fields, err := json.Marshal(waiting.Fields)
	if err != nil {
		return PendingDelivery{}, nil, fmt.Errorf("marshal alert fields: %w", err)
	}
	rows, err := a.tx.Query(ctx, `
		UPDATE trigger_pending_deliveries
		SET    delivery_id = $2, fields = $3, alert_starts = $4, enqueued_at = CASE WHEN $5 THEN enqueued_at ELSE now() END
		WHERE  id = $1 AND claimed_at IS NOT NULL
		RETURNING `+pendingColumns+`
	`, p.ID, waiting.DeliveryID, fields, waiting.AlertStarts, waiting.DeliveryID == before)
	if err != nil {
		return PendingDelivery{}, nil, fmt.Errorf("add the messages of an alert to one of its alert: %w", err)
	}
	written, err := scanPending(rows)
	// A scan that failed early leaves the result open, and the delete below needs the connection.
	rows.Close()
	if err != nil {
		return PendingDelivery{}, nil, err
	}
	if len(written) != 1 {
		return PendingDelivery{}, nil, ErrPendingNotClaimed
	}
	if _, err := a.tx.Exec(ctx, `DELETE FROM trigger_pending_deliveries WHERE id = ANY($1) AND claimed_at IS NULL`, pendingIDs(arrived)); err != nil {
		return PendingDelivery{}, nil, fmt.Errorf("remove the messages taken into one of their alert: %w", err)
	}
	return written[0], settled, nil
}

// returnClaimed puts a claimed fire back, claimable again after delay, with the
// reason of its wait on its delivery. A message of an alert first takes in what
// waits of its alert, and the outcome of each message that no longer waits is
// returned for the caller to record. A fire that is not claimed is left alone,
// or refused with ErrPendingNotClaimed when requireClaimed says the caller holds it.
//
// p names the fire. What is put back is the row as the queue holds it, which may
// be further on than the caller's copy: a fire that took in a newer message of its
// alert carries that message's delivery, and its outcome is already recorded, so
// writing the older copy back would lose the message for good.
func (a *alertReturner) returnClaimed(ctx context.Context, p PendingDelivery, delay time.Duration, reason *string, holds int16, requireClaimed bool) (settled []*DeliveryRun, err error) {
	row, claimed, err := a.claimedRow(ctx, p)
	if err != nil {
		return nil, err
	}
	if !claimed {
		if requireClaimed {
			return nil, ErrPendingNotClaimed
		}
		return nil, nil
	}
	before := row.DeliveryID
	waiting, settled, err := a.takeIn(ctx, row, reasonAlertToldLater)
	if err != nil {
		return nil, err
	}
	if _, err := a.tx.Exec(ctx, returnPendingSQL, []string{row.ID}, delay.Seconds()); err != nil {
		return nil, fmt.Errorf("return pending deliveries: %w", err)
	}
	if holds > 0 {
		if _, err := a.tx.Exec(ctx, `UPDATE trigger_pending_deliveries SET hold_count = hold_count + $2 WHERE id = $1`, row.ID, holds); err != nil {
			return nil, fmt.Errorf("count the hold of a fire: %w", err)
		}
	}
	if reason != nil {
		for _, id := range []string{before, waiting.DeliveryID} {
			if _, err := a.tx.Exec(ctx, `UPDATE trigger_deliveries SET reason = $2 WHERE id = $1`, id, *reason); err != nil {
				return nil, fmt.Errorf("record hold reason: %w", err)
			}
		}
	}
	return settled, nil
}

// claimedRow is the fire that p names as the queue holds it, and whether a
// worker still claims it. It is what every write to a claimed fire starts from:
// the copy the caller has may be older than the row, as a message of an alert
// takes in what arrives of its alert while it is being dispatched.
//
// A message of an alert locks its trigger first and its row second, the order
// EnqueueAlert takes them in: in the other order an admission and this write could
// each hold what the other asks for. A fire that is a message of an alert was one
// from the moment it was admitted, so the caller's copy says so as truly as the
// row does, however old that copy is.
func (a *alertReturner) claimedRow(ctx context.Context, p PendingDelivery) (row PendingDelivery, claimed bool, err error) {
	if p.AlertStarts != nil {
		if _, err = a.lockTrigger(ctx, p.TriggerID, p.TenantID); err != nil {
			return PendingDelivery{}, false, err
		}
	}
	rows, err := a.tx.Query(ctx, `
		SELECT `+pendingColumns+` FROM trigger_pending_deliveries WHERE id = $1 AND claimed_at IS NOT NULL FOR UPDATE
	`, p.ID)
	if err != nil {
		return PendingDelivery{}, false, fmt.Errorf("read the claim of a fire: %w", err)
	}
	defer rows.Close()
	found, err := scanPending(rows)
	if err != nil {
		return PendingDelivery{}, false, err
	}
	if len(found) == 0 {
		return PendingDelivery{}, false, nil
	}
	return found[0], true, nil
}

// lockTrigger reads what placing a message of an alert needs of its trigger, under
// the trigger's lock: the name an outcome carries, and what the trigger does
// when an alert is over. Once per transaction.
func (a *alertReturner) lockTrigger(ctx context.Context, triggerID, tenantID string) (Trigger, error) {
	if a.triggers == nil {
		a.triggers = map[string]Trigger{}
	}
	if t, ok := a.triggers[triggerID]; ok {
		return t, nil
	}
	t := Trigger{ID: triggerID, TenantID: tenantID}
	var kindConfig []byte
	err := a.tx.QueryRow(ctx, `SELECT name, kind, kind_config FROM triggers WHERE id = $1 FOR UPDATE`, triggerID).Scan(&t.Name, &t.Kind, &kindConfig)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return t, fmt.Errorf("lock trigger to return the message of an alert: %w", err)
	}
	if err == nil {
		if err := decodeKindConfig(&t, kindConfig); err != nil {
			return t, err
		}
	}
	a.triggers[triggerID] = t
	return t, nil
}

func pendingIDs(waiting []PendingDelivery) []string {
	ids := make([]string, len(waiting))
	for i, w := range waiting {
		ids[i] = w.ID
	}
	return ids
}

func (r *postgresRepository) AlertKnown(ctx context.Context, triggerID, key string) (known bool, err error) {
	if err = r.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM trigger_delivery_keys WHERE trigger_id = $1 AND coalesce_key = $2)
	`, triggerID, key).Scan(&known); err != nil {
		return false, fmt.Errorf("look up an alert: %w", err)
	}
	return known, nil
}

// EnqueueAlert locks the trigger first, as EnqueueCoalescing does, so that two
// messages of one alert cannot both find that none waits. A message that a
// worker is dispatching is no one that waits: it is put together with what waits
// once it goes back to the queue, or with the run it starts (takeInAlert).
func (r *postgresRepository) EnqueueAlert(ctx context.Context, p *PendingDelivery, place func(waiting *PendingDelivery, running bool) alertPlace) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		var lockedID string
		if err := tx.QueryRow(ctx, `SELECT id FROM triggers WHERE id = $1 FOR UPDATE`, p.TriggerID).Scan(&lockedID); err != nil {
			return fmt.Errorf("lock trigger for an alert: %w", err)
		}
		rows, err := tx.Query(ctx, `
			SELECT `+pendingColumns+` FROM trigger_pending_deliveries
			WHERE  trigger_id = $1 AND coalesce_key = $2 AND alert_starts IS NOT NULL AND claimed_at IS NULL
			ORDER  BY enqueued_at DESC
			LIMIT  1
			FOR UPDATE
		`, p.TriggerID, p.CoalesceKey)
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
			           WHERE  `+alertMessagesOfSQL+` AND c.alert_starts AND c.claimed_at IS NOT NULL)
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
				SET    delivery_id = $2, fields = $3, alert_starts = $4, trace_parent = $5, enqueued_at = now(),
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
