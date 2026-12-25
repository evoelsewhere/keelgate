package agents

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// The ticket limit: what all runs of one link chain may cost together before triggers start no more of them.

// TicketLimitError refuses a start by a trigger for a ticket at its limit. It names the limit and not the cost, as
// whoever reads it may not see every run of the ticket.
type TicketLimitError struct{ LimitUSD float64 }

func (e *TicketLimitError) Error() string {
	return fmt.Sprintf("the runs of this ticket have reached its limit of $%.2f, those at work included; "+
		"a person can still start a run, or raise the limit and deliver this again", e.LimitUSD)
}

// errTicketUnknown refuses a start for now: there is a limit, and the ticket of the run could not be found.
var errTicketUnknown = errors.New("the ticket of the run could not be found, so its limit cannot be checked")

// ticketAtLimit reports whether the runs of the chain besides runID cost limit or more. $1 is the tenant, $2 the chain,
// $3 the run and $4 the limit.
//
// A run that is about to work or at work counts with at least the average of the ticket's ended runs, or of all of its
// runs while none has ended. So one that has just started holds a place, and of two starts at once for the last cent
// the second is refused. A run that waits for a person's message counts with what it cost.
const ticketAtLimit = `
	WITH run_cost AS (
	    SELECT r.state IN ('pending', 'starting', 'active', 'completing') AS working,
	           r.state IN ('completed', 'failed', 'budget_exhausted', 'terminated') AS ended,
	           COALESCE((SELECT sum(u.estimated_cost_usd) FROM inference_usage u WHERE u.run_id = r.id AND u.tenant_id = r.tenant_id), 0) AS usd
	    FROM   runs r
	    WHERE  r.tenant_id = $1 AND r.link_chain_id = $2::uuid AND r.id <> $3
	), usual AS (
	    SELECT COALESCE(avg(usd) FILTER (WHERE ended), avg(usd), 0) AS usd FROM run_cost WHERE usd > 0
	)
	SELECT COALESCE(sum(CASE WHEN c.working THEN greatest(c.usd, usual.usd) ELSE c.usd END), 0) >= $4::numeric
	FROM   run_cost c, usual`

// refuseOverTicketLimit returns a *TicketLimitError when a trigger starts run and the other runs of its link chain have
// reached the tenant's ticket limit. The caller has linked the run, linkErr being the link's error, and holds the
// tenant lock, so that starts of a tenant are decided one after the other. The limit and the usage belong to other
// services; a cross-service read at query time is allowed by the database migrations ADR.
func (r *PostgresRepository) refuseOverTicketLimit(ctx context.Context, run Run, linkErr error) error {
	if run.StartedBy == nil {
		return nil
	}
	var limit float64
	err := r.pool.QueryRow(ctx, `SELECT limit_usd::float8 FROM policy_ticket_limits WHERE tenant_id = $1`, run.TenantID).Scan(&limit)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the ticket limit: %w", err)
	}
	if linkErr != nil {
		return fmt.Errorf("%w: %w", errTicketUnknown, linkErr)
	}
	var chain *string
	if err := r.pool.QueryRow(ctx, `SELECT link_chain_id::text FROM runs WHERE id = $1 AND tenant_id = $2`, run.ID, run.TenantID).Scan(&chain); err != nil {
		return fmt.Errorf("read the ticket of the run: %w", err)
	}
	if chain == nil {
		// No other run works on what this one is about.
		return nil
	}
	var reached bool
	if err := r.pool.QueryRow(ctx, ticketAtLimit, run.TenantID, *chain, run.ID, limit).Scan(&reached); err != nil {
		return fmt.Errorf("read what the ticket cost: %w", err)
	}
	if reached {
		return &TicketLimitError{LimitUSD: limit}
	}
	return nil
}
