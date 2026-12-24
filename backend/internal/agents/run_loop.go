package agents

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// A chain of agents through an outside system has no end of its own: an agent sets a label, the label's webhook
// starts an agent that sets a label. The system does not say which run caused an event, so no depth can be carried,
// but the runs share a link chain. A delivery from a spec to its merge takes about 25 runs.
const (
	maxHandedOverRuns   = 50
	handedOverRunWindow = 24 * time.Hour
)

// ErrRunLoop refuses a start that an agent's work caused, in a link chain that only agents' work has kept going. The
// delivery shows its text.
var ErrRunLoop = fmt.Errorf("agents kept starting each other, %d runs in a row within %d hours with no person or schedule in between; "+
	"the chain goes on after a run that a person or a schedule starts",
	maxHandedOverRuns, int(handedOverRunWindow.Hours()))

// refuseLoop returns ErrRunLoop when run was started by an agent's work and so were the last maxHandedOverRuns runs
// of its link chain, all within handedOverRunWindow. A run that a person or a schedule started ends the count. The
// caller has linked the run and holds the tenant lock.
func (r *PostgresRepository) refuseLoop(ctx context.Context, run Run) error {
	if !run.StartedBy.handedOver() {
		return nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT trigger_kind, sender_provider, sender_name FROM runs
		WHERE  tenant_id = $1 AND link_chain_id = (SELECT link_chain_id FROM runs WHERE id = $2) AND id <> $2
		  AND  created_at > $3
		ORDER  BY created_at DESC, id DESC
		LIMIT  $4`, run.TenantID, run.ID, time.Now().Add(-handedOverRunWindow), maxHandedOverRuns)
	if err != nil {
		return fmt.Errorf("read the runs before: %w", err)
	}
	before, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (bool, error) {
		var kind, provider, name *string
		if scanErr := row.Scan(&kind, &provider, &name); scanErr != nil {
			return false, scanErr
		}
		by := &StartedByTrigger{TriggerKind: storage.Deref(kind), Sender: &RunSender{Provider: storage.Deref(provider), Name: storage.Deref(name)}}
		return by.handedOver(), nil
	})
	if err != nil {
		return fmt.Errorf("read the runs before: %w", err)
	}
	for _, handedOver := range before {
		if !handedOver {
			return nil
		}
	}
	if len(before) < maxHandedOverRuns {
		return nil
	}
	return ErrRunLoop
}
