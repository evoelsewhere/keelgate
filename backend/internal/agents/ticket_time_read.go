package agents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// errSpanTicketTime is the static span status for a failed read of a ticket's time.
var errSpanTicketTime = errors.New("read the time of a ticket")

// ticketTimeReader is the storage of a ticket's time. The Postgres repository implements it.
type ticketTimeReader interface {
	// ticketTimedRuns returns up to limit of the ticket's runs in scope, newest first, each with its first changes of
	// state, and whether the ticket has runs out of scope.
	ticketTimedRuns(ctx context.Context, tenantID string, scope RunScope, ticket string, limit int) (runs []timedRun, othersHidden bool, err error)
}

// SetTicketTimes installs what the time of a ticket is read from.
func (s *RunService) SetTicketTimes(r ticketTimeReader) { s.times = r }

// TicketTime returns where the time of a ticket went, over the runs the caller may read under the run list's scope. A ticket
// without one is ErrNotFound.
func (s *RunService) TicketTime(ctx context.Context, ticket string) (TicketTime, error) {
	tenantID := tenantFromContext(ctx)
	ctx, span := agentsTracer.Start(ctx, "agents.TicketTime")
	defer span.End()
	// A ticket's id is that of its link chain or of its run, and both are UUIDs.
	if _, err := uuid.Parse(ticket); err != nil {
		return TicketTime{}, ErrNotFound
	}
	scope, err := s.readableRunScope(ctx, tenantID)
	if err != nil {
		observability.RecordFailure(span, err, errSpanRunScope)
		return TicketTime{}, err
	}
	// One run past the cap says whether there are more.
	runs, othersHidden, err := s.times.ticketTimedRuns(ctx, tenantID, scope, ticket, maxTicketTimeRuns+1)
	if err != nil {
		observability.RecordFailure(span, err, errSpanTicketTime)
		return TicketTime{}, err
	}
	if len(runs) == 0 {
		return TicketTime{}, ErrNotFound
	}
	capped := len(runs) > maxTicketTimeRuns
	if capped {
		runs = runs[:maxTicketTimeRuns]
	}
	slices.Reverse(runs)
	out := timeOfTicket(runs, time.Now())
	out.TicketID, out.OthersHidden, out.Capped = ticket, othersHidden, capped
	return out, nil
}

// ticketTimedRuns picks the runs before it reads their events, so the events of runs past the limit are not read.
func (r *PostgresRepository) ticketTimedRuns(ctx context.Context, tenantID string, scope RunScope, ticket string, limit int) ([]timedRun, bool, error) {
	where, args := ticketsWhere([]any{tenantID}, []string{ticket})
	readable, args := appendScope("TRUE", args, scope)
	args = append(args, limit, maxRunStateChanges)
	runLimit, changeLimit := fmt.Sprintf("$%d", len(args)-1), fmt.Sprintf("$%d", len(args))
	rows, err := r.pool.Query(ctx, `
		WITH ticket AS (
		    SELECT r.id, r.state, COALESCE(r.rerun_of, '') AS rerun_of, r.created_at, r.started_at, r.completed_at, r.updated_at,
		           at.id AS agent_id, at.slug, at.name, (`+readable+`) AS readable
		    FROM   runs r JOIN agent_types at ON at.id = r.agent_type_id
		    WHERE  `+where+` AND r.deleted_at IS NULL),
		mine AS MATERIALIZED (
		    SELECT * FROM ticket WHERE readable ORDER BY created_at DESC, id DESC LIMIT `+runLimit+`)
		SELECT m.id, m.state, m.rerun_of, m.created_at, m.started_at, m.completed_at, m.updated_at, m.agent_id, m.slug, m.name,
		       c.states, c.times, EXISTS (SELECT 1 FROM ticket WHERE NOT readable)
		FROM   mine m
		CROSS  JOIN LATERAL (
		    SELECT COALESCE(array_agg(e.state ORDER BY e.sequence_no), '{}') AS states,
		           COALESCE(array_agg(e.created_at ORDER BY e.sequence_no), '{}') AS times
		    FROM  (SELECT COALESCE(v.payload->>'state', '') AS state, v.created_at, v.sequence_no
		           FROM   run_events v WHERE v.run_id = m.id AND v.event_type = 'run_state'
		           ORDER  BY v.sequence_no LIMIT `+changeLimit+`) e) c
		ORDER  BY m.created_at DESC, m.id DESC`, args...)
	if err != nil {
		return nil, false, fmt.Errorf("query the runs of a ticket: %w", err)
	}
	othersHidden := false
	runs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (timedRun, error) {
		var t timedRun
		var states []string
		var times []time.Time
		scanErr := row.Scan(&t.ID, &t.State, &t.RerunOf, &t.CreatedAt, &t.StartedAt, &t.CompletedAt, &t.UpdatedAt,
			&t.Agent.ID, &t.Agent.Slug, &t.Agent.Name, &states, &times, &othersHidden)
		for i, state := range states {
			t.Changes = append(t.Changes, stateChange{State: RunState(state), At: times[i]})
		}
		return t, scanErr
	})
	if err != nil {
		return nil, false, fmt.Errorf("read the runs of a ticket: %w", err)
	}
	return runs, othersHidden, nil
}

// handleTicketTime handles GET /api/v1/runs/tickets/{id}/time.
func (c *Controller) handleTicketTime(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := c.runs.TicketTime(ctx, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "ticket not found", nil), nil)
		return
	}
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to read the time of the ticket", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, t)
}
