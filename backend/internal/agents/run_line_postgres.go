package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// lineAtSQL is since when the run of the alias stands in line.
func lineAtSQL(alias string) string {
	return "COALESCE(" + alias + ".line_at, " + alias + ".created_at)"
}

// setWaitSQL sets what a run waits for from the parameter wait, and since when from now when that changed. It stands in the
// update that releases a run's claim.
func setWaitSQL(wait, now string) string {
	return fmt.Sprintf(`wait_for = %[1]s::jsonb,
		       waiting_since = CASE WHEN wait_for->>'reason' = %[1]s::jsonb->>'reason' THEN waiting_since ELSE %[2]s END`, wait, now)
}

// RunsAhead lists the runs of every tenant that stand before runID in line and wait for host memory, first in line first. A
// run whose agent is at its limit cannot take memory, and one that no attempt confirmed lately may not be there to take it.
func (r *PostgresRepository) RunsAhead(ctx context.Context, runID string) ([]runAhead, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT a.id, a.tenant_id, a.agent_type_id, COALESCE((a.wait_for->>'needed')::bigint, 0),
		       COALESCE((a.wait_for->>'sandbox')::bigint, 0), COALESCE((a.wait_for->>'free')::bigint, 0), a.waiting_since
		FROM   runs me
		JOIN   runs a ON (`+lineAtSQL("a")+`, a.id) < (`+lineAtSQL("me")+`, me.id)
		JOIN   agent_types at ON at.id = a.agent_type_id
		WHERE  me.id = $1 AND a.state = 'pending' AND a.deleted_at IS NULL AND a.wait_for->>'reason' = $2 AND a.updated_at > $3
		AND    (SELECT COUNT(*) FROM runs o WHERE o.agent_type_id = a.agent_type_id AND o.state IN (`+liveRunSQLList()+`)) < at.max_concurrent_runs
		ORDER  BY `+lineAtSQL("a")+`, a.id`, runID, string(WaitMemory), time.Now().UTC().Add(-waitStandsFor))
	if err != nil {
		return nil, fmt.Errorf("query the runs ahead: %w", err)
	}
	ahead, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (runAhead, error) {
		var a runAhead
		scanErr := row.Scan(&a.ID, &a.TenantID, &a.AgentTypeID, &a.Needed, &a.Sandbox, &a.Free, &a.Since)
		return a, scanErr
	})
	if err != nil {
		return nil, fmt.Errorf("read the runs ahead: %w", err)
	}
	return ahead, nil
}

// RunLine reads the tenant's queued runs in line, and what holds the host's memory.
func (r *PostgresRepository) RunLine(ctx context.Context, tenantID string) (line, error) {
	var l line
	rows, err := r.pool.Query(ctx, `
		SELECT `+runColumns+`, `+lineAtSQL("r")+`, r.not_before, r.wait_for, r.waiting_since, r.start_failures, r.claimed_at IS NOT NULL, at.max_concurrent_runs, COALESCE(w.n, 0)
		FROM   runs r JOIN agent_types at ON at.id = r.agent_type_id
		LEFT   JOIN (SELECT agent_type_id, COUNT(*) AS n FROM runs WHERE tenant_id = $1 AND state IN (`+liveRunSQLList()+`)
		             GROUP BY agent_type_id) w ON w.agent_type_id = r.agent_type_id
		WHERE  r.tenant_id = $1 AND r.state = 'pending' AND r.not_before IS NOT NULL AND r.deleted_at IS NULL
		ORDER  BY `+lineAtSQL("r")+`, r.id`, tenantID)
	if err != nil {
		return line{}, fmt.Errorf("query the queued runs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var q lineRun
		var failures int
		run, scanErr := scanRun(rows, &q.LineAt, &q.NotBefore, &q.Wait, &q.WaitingSince, &failures, &q.Claimed, &q.MaxRuns, &q.AtWork)
		if scanErr != nil {
			return line{}, scanErr
		}
		q.Run, q.StartFailures = *run, failures
		l.runs = append(l.runs, q)
	}
	if err = rows.Err(); err != nil {
		return line{}, fmt.Errorf("read the queued runs: %w", err)
	}
	if len(l.runs) == 0 {
		return l, nil
	}
	if l.pause, err = r.runPause(ctx); err != nil {
		return line{}, err
	}
	err = r.memoryHolders(ctx, tenantID, &l)
	return l, err
}

// runPause returns the pause of new runs that is on, or nil. The table belongs to identity.
func (r *PostgresRepository) runPause(ctx context.Context) (*linePause, error) {
	var p linePause
	err := r.pool.QueryRow(ctx, `SELECT reason, ends_at FROM run_pause WHERE ends_at > now()`).Scan(&p.Reason, &p.EndsAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the pause of new runs: %w", err)
	}
	return &p, nil
}

// PauseEnd is when the last pause of new runs ended or will end, zero without one.
func (r *PostgresRepository) PauseEnd(ctx context.Context) (time.Time, error) {
	var end time.Time
	err := r.pool.QueryRow(ctx, `SELECT ends_at FROM run_pause`).Scan(&end)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, fmt.Errorf("read the end of the pause of new runs: %w", err)
	}
	return end, nil
}

// memoryHolders reads which agents hold host memory with a container, a sandbox or a service, those with the most first,
// and whether other tenants hold some or wait for it.
func (r *PostgresRepository) memoryHolders(ctx context.Context, tenantID string, l *line) error {
	rows, err := r.pool.Query(ctx, `
		SELECT at.id, at.slug, at.name FROM runtime_instances i JOIN agent_types at ON at.id = i.agent_type_id
		WHERE  i.tenant_id = $1 AND i.state <> 'lost'
		GROUP  BY at.id, at.slug, at.name ORDER BY COUNT(*) DESC, at.name, at.id`, tenantID)
	if err != nil {
		return fmt.Errorf("query what holds the host's memory: %w", err)
	}
	if l.holders, err = pgx.CollectRows(rows, pgx.RowToStructByPos[RunAgentRef]); err != nil {
		return fmt.Errorf("read what holds the host's memory: %w", err)
	}
	var from *time.Time
	err = r.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM runtime_instances WHERE tenant_id <> $1 AND agent_type_id IS NOT NULL AND state <> 'lost'),
		       (SELECT MIN(`+lineAtSQL("runs")+`) FROM runs WHERE tenant_id <> $1 AND state = 'pending' AND deleted_at IS NULL
		        AND wait_for->>'reason' = $2 AND updated_at > $3)`,
		tenantID, string(WaitMemory), time.Now().UTC().Add(-waitStandsFor)).Scan(&l.othersHold, &from)
	if err != nil {
		return fmt.Errorf("query the other work on the host: %w", err)
	}
	if from != nil {
		l.othersWaitFrom = *from
	}
	return nil
}

// lineLockKey keys the advisory lock under which a tenant's line changes its order.
func lineLockKey(tenantID string) string { return "run-line/" + tenantID }

// MoveRunToFront moves a queued run to the front of its tenant's line (moveToFront) and records agents.run.moved.v1. It
// reports false when the run had nobody to pass, and returns ErrRunNotQueued for a run that has left the queue. Moves of one
// tenant follow each other, so of two at once both count.
func (r *PostgresRepository) MoveRunToFront(ctx context.Context, tenantID, runID string) (bool, error) {
	moved := false
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, lineLockKey(tenantID)); err != nil {
			return fmt.Errorf("take the lock of the line: %w", err)
		}
		rows, err := tx.Query(ctx, `
			SELECT r.id, `+lineAtSQL("r")+`, r.not_before, r.times_passed, COALESCE(r.wait_for->>'reason' = $2, false)
			FROM   runs r
			WHERE  r.tenant_id = $1 AND r.state = 'pending' AND r.not_before IS NOT NULL AND r.deleted_at IS NULL
			ORDER  BY `+lineAtSQL("r")+`, r.id`, tenantID, string(WaitRetry))
		if err != nil {
			return fmt.Errorf("query the line: %w", err)
		}
		places, err := pgx.CollectRows(rows, pgx.RowToStructByPos[linePlace])
		if err != nil {
			return fmt.Errorf("read the line: %w", err)
		}
		if !slices.ContainsFunc(places, func(p linePlace) bool { return p.ID == runID }) {
			return ErrRunNotQueued
		}
		changed := moveToFront(places, runID)
		if len(changed) == 0 {
			return nil
		}
		for _, p := range changed {
			// The run itself goes first. A run that left the queue in between keeps its place empty.
			tag, updateErr := tx.Exec(ctx, `
				UPDATE runs SET line_at = $2, times_passed = $3, not_before = CASE WHEN claimed_at IS NULL THEN $4 ELSE not_before END
				WHERE  id = $1 AND state = 'pending' AND deleted_at IS NULL`, p.ID, p.LineAt, p.Passed, p.NotBefore)
			if updateErr != nil {
				return fmt.Errorf("move the run %s in line: %w", p.ID, updateErr)
			}
			if p.ID == runID && tag.RowsAffected() == 0 {
				return ErrRunNotQueued
			}
		}
		run, err := r.GetRun(ctx, runID)
		if err != nil {
			return err
		}
		moved = true
		return events.Publish(ctx, r.pool, runEvent(events.RunMoved, *run, newRunEntity(*run)))
	})
	return moved && err == nil, err
}
