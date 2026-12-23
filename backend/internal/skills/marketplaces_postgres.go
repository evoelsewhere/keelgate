package skills

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

const marketplaceColumns = `id, tenant_id, slug, origin, owner, repo, ref, integration, created_at, updated_at`

// uniqueViolation is the Postgres error code of a broken unique constraint.
const uniqueViolation = "23505"

// MarketplacePostgres stores console Marketplaces in skill_marketplaces. Every
// write records its event in the same transaction.
type MarketplacePostgres struct {
	pool *storage.Pool
}

// NewMarketplacePostgres returns the Marketplace repository on pool.
func NewMarketplacePostgres(pool *storage.Pool) *MarketplacePostgres {
	return &MarketplacePostgres{pool: pool}
}

// AllMarketplaces returns every tenant's console Marketplaces, oldest first.
func (r *MarketplacePostgres) AllMarketplaces(ctx context.Context) ([]ConsoleMarketplace, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+marketplaceColumns+` FROM skill_marketplaces ORDER BY created_at, slug`)
	if err != nil {
		return nil, fmt.Errorf("query skill marketplaces: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ConsoleMarketplace])
	if err != nil {
		return nil, fmt.Errorf("read skill marketplaces: %w", err)
	}
	return out, nil
}

// GetMarketplace returns the tenant's Marketplace with slug, or
// ErrMarketplaceNotFound.
func (r *MarketplacePostgres) GetMarketplace(ctx context.Context, tenantID, slug string) (*ConsoleMarketplace, error) {
	return r.get(ctx, `SELECT `+marketplaceColumns+` FROM skill_marketplaces WHERE tenant_id = $1 AND slug = $2`, tenantID, slug)
}

// CreateMarketplace stores m. A taken slug or repository returns
// ErrMarketplaceExists.
func (r *MarketplacePostgres) CreateMarketplace(ctx context.Context, m ConsoleMarketplace) (*ConsoleMarketplace, error) {
	var out *ConsoleMarketplace
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		// A conflict inserts nothing, which leaves an enclosing transaction usable.
		created, err := r.get(ctx, `
			INSERT INTO skill_marketplaces (id, tenant_id, slug, origin, owner, repo, ref, integration)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT DO NOTHING
			RETURNING `+marketplaceColumns,
			uuid.NewString(), m.TenantID, m.Slug, m.Origin, m.Owner, m.Repo, m.Ref, m.Integration)
		if errors.Is(err, ErrMarketplaceNotFound) {
			return fmt.Errorf("%w: the slug or repository is taken", ErrMarketplaceExists)
		}
		if err != nil {
			return err
		}
		out = created
		return events.Publish(ctx, r.pool, marketplaceEvent(events.SkillMarketplaceCreated, *created, nil))
	})
	return out, err
}

// UpdateMarketplace writes the fields of m. A row written since readAt returns
// ErrMarketplaceChanged.
func (r *MarketplacePostgres) UpdateMarketplace(ctx context.Context, m ConsoleMarketplace, readAt time.Time) (*ConsoleMarketplace, error) {
	var out *ConsoleMarketplace
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		before, err := r.lock(ctx, m.TenantID, m.Slug)
		if err != nil {
			return err
		}
		if !before.UpdatedAt.Equal(readAt) {
			return ErrMarketplaceChanged
		}
		changed := events.Changed(marketplaceEntity(*before), marketplaceEntity(m))
		if len(changed) == 0 {
			out = before
			return nil
		}
		updated, err := r.get(ctx, `
			UPDATE skill_marketplaces SET origin = $2, owner = $3, repo = $4, ref = $5, integration = $6, updated_at = now()
			WHERE id = $1 RETURNING `+marketplaceColumns,
			before.ID, m.Origin, m.Owner, m.Repo, m.Ref, m.Integration)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
			return fmt.Errorf("%w: the repository is taken", ErrMarketplaceExists)
		}
		if err != nil {
			return err
		}
		out = updated
		return events.Publish(ctx, r.pool, marketplaceEvent(events.SkillMarketplaceUpdated, *updated, changed))
	})
	return out, err
}

// DeleteMarketplace deletes the tenant's Marketplace with slug.
func (r *MarketplacePostgres) DeleteMarketplace(ctx context.Context, tenantID, slug string) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		before, err := r.lock(ctx, tenantID, slug)
		if err != nil {
			return err
		}
		if _, err := r.pool.Exec(ctx, `DELETE FROM skill_marketplaces WHERE id = $1`, before.ID); err != nil {
			return fmt.Errorf("delete skill marketplace: %w", err)
		}
		return events.Publish(ctx, r.pool, marketplaceEvent(events.SkillMarketplaceDeleted, *before, nil))
	})
}

func (r *MarketplacePostgres) lock(ctx context.Context, tenantID, slug string) (*ConsoleMarketplace, error) {
	return r.get(ctx, `SELECT `+marketplaceColumns+` FROM skill_marketplaces WHERE tenant_id = $1 AND slug = $2 FOR UPDATE`, tenantID, slug)
}

// get reads the one row of query, or ErrMarketplaceNotFound.
func (r *MarketplacePostgres) get(ctx context.Context, query string, args ...any) (*ConsoleMarketplace, error) {
	var m ConsoleMarketplace
	err := r.pool.QueryRow(ctx, query, args...).Scan(&m.ID, &m.TenantID, &m.Slug, &m.Origin, &m.Owner, &m.Repo, &m.Ref, &m.Integration, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrMarketplaceNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan skill marketplace: %w", err)
	}
	return &m, nil
}

func marketplaceEvent(t events.Type, m ConsoleMarketplace, changed []string) events.Event {
	return events.Event{Type: t, Tenant: m.TenantID, Subject: "marketplaces/" + m.Slug, Entity: marketplaceEntity(m), Changed: changed}
}

func marketplaceEntity(m ConsoleMarketplace) events.SkillMarketplacePayload {
	return events.SkillMarketplacePayload{
		ID: m.ID, Slug: m.Slug, Origin: m.Origin, Repository: m.Owner + "/" + m.Repo, Ref: m.Ref, Integration: m.Integration,
	}
}
