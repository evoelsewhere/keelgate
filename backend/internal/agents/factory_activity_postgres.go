package agents

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

var _ factoryRunReader = (*PostgresRepository)(nil)

// factoryRuns reads idx_runs_agent_type_id once for each agent, so a factory with many runs costs no more than limit.
func (r *PostgresRepository) factoryRuns(ctx context.Context, tenantID string, scope RunScope, agentIDs []string, since time.Time, limit int) ([]factoryRun, error) {
	readable, args := appendScope("TRUE", []any{tenantID, agentIDs, since, limit}, scope)
	rows, err := r.pool.Query(ctx, `
		SELECT r.id, `+ticketIDSQL+`, r.agent_type_id, r.trigger_id, r.trigger_kind, r.delivery_id, r.sender_provider, r.sender_name,
		       r.created_at, r.started_at, r.completed_at, r.state, (`+readable+`)
		FROM   unnest($2::text[]) a(id)
		CROSS  JOIN LATERAL (
		    SELECT * FROM runs WHERE agent_type_id = a.id AND tenant_id = $1 AND deleted_at IS NULL AND created_at >= $3
		    ORDER  BY created_at DESC LIMIT $4) r
		JOIN   agent_types at ON at.id = r.agent_type_id
		ORDER  BY r.created_at DESC, r.id DESC
		LIMIT  $4`, args...)
	if err != nil {
		return nil, fmt.Errorf("query the runs of a factory: %w", err)
	}
	runs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (factoryRun, error) {
		var f factoryRun
		var trigger, kind, delivery, provider, sender *string
		scanErr := row.Scan(&f.ID, &f.Ticket, &f.AgentID, &trigger, &kind, &delivery, &provider, &sender,
			&f.CreatedAt, &f.StartedAt, &f.CompletedAt, &f.State, &f.Readable)
		f.TriggerID, f.DeliveryID = storage.Deref(trigger), storage.Deref(delivery)
		if f.TriggerID != "" {
			by := &StartedByTrigger{TriggerKind: storage.Deref(kind), Sender: &RunSender{Provider: storage.Deref(provider), Name: storage.Deref(sender)}}
			f.HandedOver = by.handedOver()
		}
		return f, scanErr
	})
	if err != nil {
		return nil, fmt.Errorf("read the runs of a factory: %w", err)
	}
	return runs, nil
}
