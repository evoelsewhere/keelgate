package agents

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
)

// runMsSQL is how long an ended run took in ms, as finishedRunsSQL counts it.
const runMsSQL = `GREATEST(EXTRACT(EPOCH FROM (r.completed_at - COALESCE(r.started_at, r.created_at))) * 1000, 0)`

// endedRunsSQL is the runs that ended in [$2, $3) in one of the states of RunEnds. Callers append the scope.
const endedRunsSQL = `
	FROM  runs r JOIN agent_types at ON at.id = r.agent_type_id
	WHERE r.tenant_id = $1 AND r.deleted_at IS NULL
	  AND r.completed_at >= $2 AND r.completed_at < $3
	  AND r.state IN ('completed', 'failed', 'budget_exhausted')`

// RunActivity counts the runs in scope that ended in the window by agent, bucket and state, then reads each agent's
// durations and the totals of the previous stretch.
func (r *PostgresRepository) RunActivity(ctx context.Context, tenantID string, scope RunScope, w usagewindow.Window) (RunActivity, error) {
	out := newRunActivity(w)
	query, args := appendScope(`
		SELECT r.agent_type_id, width_bucket(r.completed_at, $4::timestamptz[]) - 1, r.state, COUNT(*)`+endedRunsSQL,
		[]any{tenantID, w.Start, w.End, w.Buckets}, scope)
	rows, err := r.pool.Query(ctx, query+` GROUP BY 1, 2, 3`, args...)
	if err != nil {
		return RunActivity{}, fmt.Errorf("query ended runs: %w", err)
	}
	ended, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (endedRuns, error) {
		var e endedRuns
		scanErr := row.Scan(&e.agentTypeID, &e.bucket, &e.state, &e.count)
		return e, scanErr
	})
	if err != nil {
		return RunActivity{}, fmt.Errorf("read ended runs: %w", err)
	}

	query, args = appendScope(`
		SELECT at.id, at.slug, at.name,
		       COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY `+runMsSQL+`) FILTER (WHERE r.state <> 'budget_exhausted'), 0)`+endedRunsSQL,
		[]any{tenantID, w.Start, w.End}, scope)
	rows, err = r.pool.Query(ctx, query+` GROUP BY at.id, at.slug, at.name`, args...)
	if err != nil {
		return RunActivity{}, fmt.Errorf("query run durations by agent: %w", err)
	}
	agents, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (agentDuration, error) {
		var d agentDuration
		var p95 float64
		scanErr := row.Scan(&d.ID, &d.Slug, &d.Name, &p95)
		d.p95Ms = int64(math.Round(p95))
		return d, scanErr
	})
	if err != nil {
		return RunActivity{}, fmt.Errorf("read run durations by agent: %w", err)
	}
	out.fill(ended, agents)

	query, args = appendScope(`
		SELECT COUNT(*) FILTER (WHERE r.state = 'completed'), COUNT(*) FILTER (WHERE r.state = 'failed'),
		       COUNT(*) FILTER (WHERE r.state = 'budget_exhausted'),
		       COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY `+runMsSQL+`) FILTER (WHERE r.state <> 'budget_exhausted'), 0)`+endedRunsSQL,
		[]any{tenantID, w.PreviousStart, w.PreviousEnd}, scope)
	var median float64
	p := &out.Previous
	if err = r.pool.QueryRow(ctx, query, args...).Scan(&p.Completed, &p.Failed, &p.BudgetExhausted, &median); err != nil {
		return RunActivity{}, fmt.Errorf("count the previous runs: %w", err)
	}
	p.MedianMs = int64(math.Round(median))
	return out, nil
}

// RunFailures groups the newest failuresRead runs in scope that ended in [from, to) without completing by why and by
// agent. The limit is applied before a run's events are read.
func (r *PostgresRepository) RunFailures(ctx context.Context, tenantID string, scope RunScope, from, to time.Time) (RunFailures, error) {
	inner, args := appendScope(`
		SELECT r.id, r.state, r.completed_at, at.id AS agent_id, at.slug, at.name
		FROM   runs r JOIN agent_types at ON at.id = r.agent_type_id
		WHERE  r.tenant_id = $1 AND r.deleted_at IS NULL
		  AND  r.completed_at >= $2 AND r.completed_at < $3 AND r.state = ANY($4)`,
		[]any{tenantID, from, to, unsuccessfulStates}, scope)
	args = append(args, failuresRead, events.Enum("run_error"))
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`
		WITH ended AS MATERIALIZED (%s ORDER BY r.completed_at DESC LIMIT $%d)
		SELECT f.error, f.agent_id, f.slug, f.name, COUNT(*), MAX(f.completed_at)
		FROM   (SELECT %s AS error, ended.* FROM ended) f
		GROUP  BY 1, 2, 3, 4`, inner, len(args)-1, runErrorSQL("ended", len(args))), args...)
	if err != nil {
		return RunFailures{}, fmt.Errorf("query failed runs: %w", err)
	}
	failed, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (failedRuns, error) {
		var f failedRuns
		scanErr := row.Scan(&f.error, &f.agent.ID, &f.agent.Slug, &f.agent.Name, &f.count, &f.lastAt)
		return f, scanErr
	})
	if err != nil {
		return RunFailures{}, fmt.Errorf("read failed runs: %w", err)
	}
	return newRunFailures(from, to, failed), nil
}
