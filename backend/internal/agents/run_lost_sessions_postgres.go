package agents

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// IdleRunsSince returns the runs of every tenant that are on an instance and idle since before the given time.
func (r *PostgresRepository) IdleRunsSince(ctx context.Context, before time.Time) ([]Run, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+runColumns+`
		FROM runs r JOIN agent_types at ON at.id = r.agent_type_id
		WHERE r.state = 'idle' AND r.deleted_at IS NULL AND r.instance_id <> '' AND r.updated_at < $1
		ORDER BY r.updated_at, r.id`, before)
	if err != nil {
		return nil, fmt.Errorf("query idle runs: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Run, error) {
		run, scanErr := scanRun(row)
		if scanErr != nil {
			return Run{}, scanErr
		}
		return *run, nil
	})
}
