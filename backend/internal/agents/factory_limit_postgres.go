package agents

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

var _ factoryLimits = (*RepositoryImportStore)(nil)

// FactoryLimit returns the limit of the factory, nil for none.
func (s *RepositoryImportStore) FactoryLimit(ctx context.Context, tenantID, factoryID string) (*policy.FactoryLimit, error) {
	var l policy.FactoryLimit
	err := s.pool.QueryRow(ctx, `SELECT allowed FROM factory_limits WHERE tenant_id = $1 AND factory_id = $2`, tenantID, factoryID).Scan(&l)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the limit of a factory: %w", err)
	}
	return &l, nil
}

// FactoryLimitsOf returns the limits of the tenant's factories by their ids.
func (s *RepositoryImportStore) FactoryLimitsOf(ctx context.Context, tenantID string) (map[string]*policy.FactoryLimit, error) {
	rows, err := s.pool.Query(ctx, `SELECT factory_id, allowed FROM factory_limits WHERE tenant_id = $1`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("query the limits of factories: %w", err)
	}
	out := map[string]*policy.FactoryLimit{}
	var id string
	var l policy.FactoryLimit
	_, err = pgx.ForEachRow(rows, []any{&id, &l}, func() error {
		one := l
		out[id], l = &one, policy.FactoryLimit{}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan the limits of factories: %w", err)
	}
	return out, nil
}

// SetFactoryLimit stores the limit of the factory, nil for none.
func (s *RepositoryImportStore) SetFactoryLimit(ctx context.Context, f Factory, limit *policy.FactoryLimit, by string) error {
	return storage.WithTransaction(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		if limit == nil {
			_, err = tx.Exec(ctx, `DELETE FROM factory_limits WHERE tenant_id = $1 AND factory_id = $2`, f.TenantID, f.ID)
		} else {
			_, err = tx.Exec(ctx, `INSERT INTO factory_limits (tenant_id, factory_id, allowed, updated_by) VALUES ($1, $2, $3, $4)
				ON CONFLICT (tenant_id, factory_id) DO UPDATE SET allowed = EXCLUDED.allowed, updated_by = EXCLUDED.updated_by, updated_at = now()`,
				f.TenantID, f.ID, limit, by)
		}
		if err != nil {
			return fmt.Errorf("write the limit of a factory: %w", err)
		}
		return events.Publish(ctx, s.pool, factoryEvent(events.FactoryUpdated, f.TenantID, f.ID, f.Name, []string{"limit"}))
	})
}

// factoryMonthCost is what the runs of the factory's agents have cost since the month began, in UTC. $1 is the tenant and $2
// the factory. An agent brings what it cost to the factory it is in now, and the hidden agent that tries versions of one counts
// with it.
const factoryMonthCost = `
	WITH own AS (
	    SELECT id FROM agent_types WHERE tenant_id = $1 AND ` + factoryOfRow + ` = $2
	)
	SELECT COALESCE(sum(u.estimated_cost_usd), 0)::float8
	FROM   inference_usage u
	JOIN   runs r ON r.id = u.run_id AND r.tenant_id = u.tenant_id
	JOIN   agent_types a ON a.id = r.agent_type_id
	WHERE  u.tenant_id = $1 AND u.created_at >= date_trunc('month', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'
	  AND  COALESCE(a.trial_of, a.id) IN (SELECT id FROM own)`

// FactoryMonthCost returns what the runs of the factory have cost in this calendar month. The usage belongs to the inference
// gateway; a cross-service read at query time is allowed by the database migrations ADR.
func (s *RepositoryImportStore) FactoryMonthCost(ctx context.Context, tenantID, factoryID string) (float64, error) {
	var usd float64
	if err := s.pool.QueryRow(ctx, factoryMonthCost, tenantID, factoryID).Scan(&usd); err != nil {
		return 0, fmt.Errorf("read what a factory cost: %w", err)
	}
	return usd, nil
}

// FactoryAtBudget returns a *FactoryBudgetError when the factory has a monthly limit that its runs have reached. What runs that
// are at work will still cost does not count, so a month can end a little above the limit.
func (s *RepositoryImportStore) FactoryAtBudget(ctx context.Context, tenantID, factoryID string) error {
	limit, err := s.FactoryLimit(ctx, tenantID, factoryID)
	if err != nil || limit == nil || limit.MonthlyUSD <= 0 {
		return err
	}
	cost, err := s.FactoryMonthCost(ctx, tenantID, factoryID)
	if err != nil {
		return err
	}
	if cost >= limit.MonthlyUSD {
		return &FactoryBudgetError{LimitUSD: limit.MonthlyUSD}
	}
	return nil
}
