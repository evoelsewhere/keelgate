package triggers

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// ClaimMessage takes the trigger's right to say key. One statement decides, so of two workers with the same thing to say
// one gets it.
func (r *postgresRepository) ClaimMessage(ctx context.Context, tenantID, triggerID, key, deliveryID string, window time.Duration) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO trigger_messages AS m (trigger_id, key, tenant_id, delivery_id) VALUES ($1, $2, $3, $4)
		ON CONFLICT (trigger_id, key) DO UPDATE SET delivery_id = EXCLUDED.delivery_id, said_at = now()
		WHERE m.delivery_id = EXCLUDED.delivery_id OR m.said_at <= now() - make_interval(secs => $5)`,
		triggerID, key, tenantID, deliveryID, window.Seconds())
	if err != nil {
		return false, fmt.Errorf("claim message: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// ReleaseMessage gives the right back, unless another delivery holds it by now.
func (r *postgresRepository) ReleaseMessage(ctx context.Context, triggerID, key, deliveryID string) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM trigger_messages WHERE trigger_id = $1 AND key = $2 AND delivery_id = $3`,
		triggerID, key, deliveryID); err != nil {
		return fmt.Errorf("release message: %w", err)
	}
	return nil
}

// PruneMessages forgets what was said longer ago than olderThan.
func (r *postgresRepository) PruneMessages(ctx context.Context, olderThan time.Duration) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM trigger_messages WHERE said_at < now() - make_interval(secs => $1)`, olderThan.Seconds())
	if err != nil {
		return 0, fmt.Errorf("prune messages: %w", err)
	}
	return tag.RowsAffected(), nil
}

// messageColumns are the message and message_secret columns of a trigger, both NULL for one that starts agents.
func messageColumns(t *Trigger) (target []byte, sealed *string, err error) {
	if t.Message == nil {
		return nil, nil, nil
	}
	stored := *t.Message
	stored.SigningKey = "" // It is told once and stored sealed only.
	if target, err = json.Marshal(stored); err != nil {
		return nil, nil, fmt.Errorf("marshal message target: %w", err)
	}
	if stored.sealed != "" {
		sealed = &stored.sealed
	}
	return target, sealed, nil
}

// readMessage sets t's message target from its columns.
func readMessage(t *Trigger, target []byte, sealed *string) error {
	if len(target) == 0 {
		return nil
	}
	t.Message = &MessageTarget{}
	if err := json.Unmarshal(target, t.Message); err != nil {
		return fmt.Errorf("unmarshal message target: %w", err)
	}
	t.Message.sealed = deref(sealed)
	return nil
}
