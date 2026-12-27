package agents

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// HostInstances returns the instances, of every tenant, that are bound to an agent, draining ones included.
func (r *PostgresRepository) HostInstances(ctx context.Context) ([]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT id FROM runtime_instances WHERE kind = 'agent' AND state IN ('bound', 'draining') ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("query the instances of agents: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// EndedRuns returns those of the runs that ended. One without a row is not among them.
func (r *PostgresRepository) EndedRuns(ctx context.Context, ids []string) ([]string, error) {
	var ended []string
	for _, state := range AllRunStates() {
		if state.Terminal() {
			ended = append(ended, string(state))
		}
	}
	rows, err := r.pool.Query(ctx, `SELECT id FROM runs WHERE id = ANY($1) AND state = ANY($2)`, ids, ended)
	if err != nil {
		return nil, fmt.Errorf("query ended runs: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
