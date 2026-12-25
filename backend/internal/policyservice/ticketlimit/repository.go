// Package ticketlimit provides the Postgres-backed store of the ticket limits:
// what all runs of one ticket may cost together before triggers start no more
// of them. keelgate-agents enforces it when it creates a run.
package ticketlimit

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// Limit is the ticket limit of a tenant.
type Limit struct {
	TenantID  string    `json:"tenant_id"`
	LimitUSD  float64   `json:"limit_usd"`
	UpdatedAt time.Time `json:"updated_at"`
	// Source is "declared" when the limit comes from the KeelgateTenant, else "api".
	Source string `json:"source"`
}

// ErrNotFound is returned when a tenant has no ticket limit.
var ErrNotFound = errors.New("ticket limit not found")

// Repository stores the ticket limits. Each write records its event.
type Repository struct{ pool *storage.Pool }

// NewRepository returns the store on pool.
func NewRepository(pool *storage.Pool) *Repository { return &Repository{pool: pool} }

const columns = `tenant_id, limit_usd::float8, updated_at, source`

func scan(row pgx.Row) (*Limit, error) {
	var l Limit
	err := row.Scan(&l.TenantID, &l.LimitUSD, &l.UpdatedAt, &l.Source)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read ticket limit: %w", err)
	}
	return &l, nil
}

// Get returns the tenant's limit, or ErrNotFound.
func (r *Repository) Get(ctx context.Context, tenantID string) (*Limit, error) {
	return scan(r.pool.QueryRow(ctx, `SELECT `+columns+` FROM policy_ticket_limits WHERE tenant_id = $1`, tenantID))
}

// Set writes the tenant's limit. source is api or declared. An api write over a declared limit returns
// declarative.ErrManagedByResource.
func (r *Repository) Set(ctx context.Context, tenantID string, limitUSD float64, source string) (*Limit, error) {
	var after *Limit
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		// FOR UPDATE locks no row on a first write. The lock makes one of two concurrent first writes the creator.
		if _, err := r.pool.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('policy_ticket_limits/' || $1))`, tenantID); err != nil {
			return fmt.Errorf("lock ticket limit: %w", err)
		}
		before, err := r.Get(ctx, tenantID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		after, err = scan(r.pool.QueryRow(ctx, `
			INSERT INTO policy_ticket_limits (tenant_id, limit_usd, updated_at, source) VALUES ($1, $2, now(), $3)
			ON CONFLICT (tenant_id) DO UPDATE
			SET limit_usd = EXCLUDED.limit_usd, updated_at = EXCLUDED.updated_at, source = EXCLUDED.source
			WHERE policy_ticket_limits.source = 'api' OR EXCLUDED.source = 'declared'
			RETURNING `+columns, tenantID, limitUSD, source))
		if errors.Is(err, ErrNotFound) {
			return declarative.ErrManagedByResource
		}
		if err != nil {
			return err
		}
		if before == nil {
			return r.publish(ctx, events.TicketLimitCreated, after, nil)
		}
		if changed := events.Changed(entity(before), entity(after)); len(changed) > 0 {
			return r.publish(ctx, events.TicketLimitUpdated, after, changed)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return after, nil
}

// Delete removes the tenant's limit of source, or returns ErrNotFound.
func (r *Repository) Delete(ctx context.Context, tenantID, source string) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		deleted, err := scan(r.pool.QueryRow(ctx,
			`DELETE FROM policy_ticket_limits WHERE tenant_id = $1 AND source = $2 RETURNING `+columns, tenantID, source))
		if err != nil {
			return err
		}
		return r.publish(ctx, events.TicketLimitDeleted, deleted, nil)
	})
}

// ListDeclared returns every declared limit.
func (r *Repository) ListDeclared(ctx context.Context) ([]*Limit, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+columns+` FROM policy_ticket_limits WHERE source = 'declared'`)
	if err != nil {
		return nil, fmt.Errorf("list declared ticket limits: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*Limit, error) { return scan(row) })
	if err != nil {
		return nil, fmt.Errorf("list declared ticket limits: %w", err)
	}
	return out, nil
}

func entity(l *Limit) events.TicketLimitPayload {
	return events.TicketLimitPayload{LimitUSD: l.LimitUSD, Source: l.Source}
}

func (r *Repository) publish(ctx context.Context, typ events.Type, l *Limit, changed []string) error {
	return events.Publish(ctx, r.pool, events.Event{
		Type: typ, Tenant: l.TenantID, Subject: "ticket_limits/" + l.TenantID, Entity: entity(l), Changed: changed,
	})
}
