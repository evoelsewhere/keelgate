package agents

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ticketIDSQL is the id of the ticket a run (runs as r) belongs to: its link chain, or the run itself.
const ticketIDSQL = "COALESCE(r.link_chain_id::text, r.id)"

// ticketKindsSQL are the kinds of object that make a ticket.
const ticketKindsSQL = "('issue', 'pull_request')"

// ticketRunAtSQL is when a run (runs as r) was queued or started, began to wait, or ended. A run at work takes a heartbeat in
// updated_at each minute, which would move it on the page.
func ticketRunAtSQL() string {
	return `CASE WHEN r.state = 'idle' THEN r.updated_at
	             WHEN r.state IN (` + sqlStateList(liveRunStates) + `) THEN COALESCE(r.started_at, r.created_at)
	             ELSE COALESCE(r.completed_at, r.updated_at) END`
}

// ticketPage reads the caller's runs once, folds them into tickets, sorts these and then looks from the top for the ones with
// an issue or a pull request until the page is full. OFFSET 0 keeps the planner from looking at every ticket first.
func (r *PostgresRepository) ticketPage(ctx context.Context, tenantID string, scope RunScope, filter ticketFilter, after *ticketPlace, limit int) ([]ticketPlace, error) {
	mine, args := appendScope(`
		SELECT r.id, r.link_chain_id, `+ticketIDSQL+` AS ticket, r.state, r.created_at, r.delivery_id, `+ticketRunAtSQL()+` AS at
		FROM   runs r JOIN agent_types at ON at.id = r.agent_type_id
		WHERE  r.tenant_id = $1 AND r.deleted_at IS NULL`, []any{tenantID, limit}, scope)
	if !filter.Since.IsZero() {
		args = append(args, filter.Since)
		mine += fmt.Sprintf(" AND (r.created_at >= $%d OR r.state IN (%s))", len(args), occupancySQLList())
	}
	// A chain links runs by an object they share, so it needs no other one.
	ofChain := `(SELECT true FROM runs c JOIN run_objects b ON b.run_id = c.id
		          WHERE c.tenant_id = $1 AND c.link_chain_id = o.link_chain_id AND b.kind IN ` + ticketKindsSQL + ` LIMIT 1)`
	if filter.AnyChain {
		ofChain = "true"
	}
	from := ""
	if after != nil {
		args = append(args, after.Group, after.At, after.ID)
		n := len(args)
		from = fmt.Sprintf("(o.place > $%[1]d OR (o.place = $%[1]d AND (o.at < $%[2]d OR (o.at = $%[2]d AND o.ticket > $%[3]d)))) AND", n-2, n-1, n)
	}
	rows, err := r.pool.Query(ctx, `
		WITH mine AS (`+mine+`),
		waits AS (
		    SELECT DISTINCT m.ticket FROM mine m
		    WHERE  m.state = 'idle' AND NOT EXISTS (
		        SELECT 1 FROM mine n
		        WHERE  n.ticket = m.ticket AND (n.created_at, n.id) > (m.created_at, m.id)
		          AND  (COALESCE(m.delivery_id, '') = '' OR n.delivery_id IS DISTINCT FROM m.delivery_id))),
		tickets AS (
		    SELECT m.ticket, m.link_chain_id, max(m.at) AS at,
		           CASE WHEN bool_or(w.ticket IS NOT NULL) THEN 0
		                WHEN bool_or(m.state IN (`+sqlStateList(liveRunStates)+`)) THEN 1 ELSE 2 END AS place
		    FROM   mine m LEFT JOIN waits w ON w.ticket = m.ticket
		    GROUP  BY m.ticket, m.link_chain_id)
		SELECT o.place, o.at, o.ticket
		FROM   (SELECT * FROM tickets ORDER BY place, at DESC, ticket OFFSET 0) o
		WHERE  `+from+` CASE WHEN o.link_chain_id IS NULL
		    THEN (SELECT true FROM run_objects b WHERE b.run_id = o.ticket AND b.kind IN `+ticketKindsSQL+` LIMIT 1)
		    ELSE `+ofChain+` END
		ORDER  BY o.place, o.at DESC, o.ticket
		LIMIT  $2`, args...)
	if err != nil {
		return nil, fmt.Errorf("query tickets: %w", err)
	}
	places, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ticketPlace])
	if err != nil {
		return nil, fmt.Errorf("read tickets: %w", err)
	}
	return places, nil
}

// ticketsWhere selects the runs (runs as r) of tickets by their ids. args[0] is the tenant.
func ticketsWhere(args []any, tickets []string) (string, []any) {
	// A run's id is a UUID as well, so an id names its chain or its run, whichever exists.
	chains := []string{}
	for _, t := range tickets {
		if _, err := uuid.Parse(t); err == nil {
			chains = append(chains, t)
		}
	}
	args = append(args, chains, tickets)
	return fmt.Sprintf("r.tenant_id = $1 AND (r.link_chain_id = ANY($%d::uuid[]) OR (r.id = ANY($%d) AND r.link_chain_id IS NULL))",
		len(args)-1, len(args)), args
}

func (r *PostgresRepository) ticketRuns(ctx context.Context, tenantID string, scope RunScope, tickets []string) ([]ticketRun, error) {
	where, args := ticketsWhere([]any{tenantID}, tickets)
	readable, args := appendScope("TRUE", args, scope)
	rows, err := r.pool.Query(ctx, `
		SELECT `+ticketIDSQL+`, r.id, r.state, `+ticketRunAtSQL()+`, r.created_at, COALESCE(r.delivery_id, ''), COALESCE(r.trigger_id, ''), at.id, at.slug, at.name, (`+readable+`)
		FROM   runs r JOIN agent_types at ON at.id = r.agent_type_id
		WHERE  `+where+` AND r.deleted_at IS NULL
		ORDER  BY r.created_at, r.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("query the runs of tickets: %w", err)
	}
	runs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ticketRun, error) {
		var t ticketRun
		scanErr := row.Scan(&t.Ticket, &t.ID, &t.State, &t.Since, &t.CreatedAt, &t.DeliveryID, &t.TriggerID, &t.Agent.ID, &t.Agent.Slug, &t.Agent.Name, &t.Readable)
		return t, scanErr
	})
	if err != nil {
		return nil, fmt.Errorf("read the runs of tickets: %w", err)
	}
	return runs, nil
}

// ticketObjects joins what keelgate-triggers keeps of deliveries, a read of another service's table at query time that the
// migrations ADR permits. An object no delivery told of takes its link from the run that holds it.
func (r *PostgresRepository) ticketObjects(ctx context.Context, tenantID string, tickets []string) ([]ticketObject, error) {
	where, args := ticketsWhere([]any{tenantID}, tickets)
	rows, err := r.pool.Query(ctx, `
		SELECT h.ticket, h.object_key, h.kind, h.provider, h.ref, COALESCE(t.title, ''),
		       COALESCE(NULLIF(t.url, ''), (
		           SELECT e->>'url' FROM runs s, jsonb_array_elements(s.sources) e
		           WHERE  s.id = h.run_id AND e->'object'->>'key' = h.object_key LIMIT 1), ''),
		       t.labels, t.heard_at
		FROM  (SELECT DISTINCT ON (`+ticketIDSQL+`, b.object_key) `+ticketIDSQL+` AS ticket, b.object_key, b.kind, b.provider,
		              COALESCE(b.ref, '') AS ref, b.run_id, b.created_at
		       FROM   runs r JOIN run_objects b ON b.run_id = r.id AND b.tenant_id = r.tenant_id
		       WHERE  `+where+` AND b.kind IN `+ticketKindsSQL+`
		       ORDER  BY `+ticketIDSQL+`, b.object_key, b.kind DESC, b.created_at) h
		LEFT   JOIN trigger_tickets t ON t.tenant_id = $1 AND t.object_key = h.object_key
		ORDER  BY h.created_at, h.object_key`, args...)
	if err != nil {
		return nil, fmt.Errorf("query the objects of tickets: %w", err)
	}
	objects, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ticketObject, error) {
		var o ticketObject
		var ref string
		scanErr := row.Scan(&o.Ticket, &o.Key, &o.Kind, &o.Provider, &ref, &o.Title, &o.URL, &o.Labels, &o.HeardAt)
		o.Label = ticketLabelOf(o.Key, ref)
		return o, scanErr
	})
	if err != nil {
		return nil, fmt.Errorf("read the objects of tickets: %w", err)
	}
	return objects, nil
}

// ticketLabelOf is the reference people read: ref, else the path of the key <provider>:<instance>/<path>.
func ticketLabelOf(key, ref string) string {
	if ref != "" {
		return ref
	}
	if _, path, ok := strings.Cut(key, "/"); ok {
		return path
	}
	return key
}
