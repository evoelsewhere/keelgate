package agents

import (
	"context"
	"errors"
	"fmt"
	"time"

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

// factoryMonthCost is what the runs of the factory's agents have cost since the month began, in UTC, with the grading of them.
// $1 is the tenant and $2 the factory. An agent brings what it cost to the factory it is in now, and the hidden agent that tries
// versions of one counts with it. The usage of a grading call names no run, so its cost is read from the grade or the result.
const factoryMonthCost = `
	WITH held AS (
	    SELECT id FROM agent_types WHERE tenant_id = $1 AND ` + factoryOfRow + ` = $2
	), own AS (
	    SELECT id FROM agent_types WHERE tenant_id = $1 AND COALESCE(trial_of, id) IN (SELECT id FROM held)
	), month AS (
	    SELECT date_trunc('month', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS began
	)
	SELECT (COALESCE((
	           SELECT sum(u.estimated_cost_usd) FROM inference_usage u JOIN runs r ON r.id = u.run_id AND r.tenant_id = u.tenant_id
	           WHERE  u.tenant_id = $1 AND u.created_at >= (SELECT began FROM month) AND r.agent_type_id IN (SELECT id FROM own)), 0)
	      + COALESCE((
	           SELECT sum(g.cost_usd) FROM grades g
	           WHERE  g.tenant_id = $1 AND g.graded_at >= (SELECT began FROM month) AND g.cost_usd > 0 AND g.agent_type_id IN (SELECT id FROM own)), 0)
	      + COALESCE((
	           SELECT sum(e.questions_usd) FROM eval_trials t JOIN eval_results e ON e.trial_id = t.id
	           WHERE  t.tenant_id = $1 AND t.agent_type_id IN (SELECT id FROM own) AND e.ended_at >= (SELECT began FROM month)), 0))::float8`

// FactoryMonthCost returns what the runs of the factory have cost in this calendar month. The usage belongs to the inference
// gateway; a cross-service read at query time is allowed by the database migrations ADR.
func (s *RepositoryImportStore) FactoryMonthCost(ctx context.Context, tenantID, factoryID string) (float64, error) {
	var usd float64
	if err := s.pool.QueryRow(ctx, factoryMonthCost, tenantID, factoryID).Scan(&usd); err != nil {
		return 0, fmt.Errorf("read what a factory cost: %w", err)
	}
	return usd, nil
}

// monthCostFor is how long FactoryAtBudget goes by a cost it read. Each start and message asks, and the sum reads all usage of
// the tenant in the month.
const monthCostFor = 10 * time.Second

type monthCost struct {
	usd  float64
	read time.Time
}

// recentMonthCost is FactoryMonthCost, at most monthCostFor old.
func (s *RepositoryImportStore) recentMonthCost(ctx context.Context, tenantID, factoryID string) (float64, error) {
	key := tenantID + "/" + factoryID
	if kept, ok := s.monthCosts.Load(key); ok && time.Since(kept.(monthCost).read) < monthCostFor {
		return kept.(monthCost).usd, nil
	}
	now := time.Now()
	usd, err := s.FactoryMonthCost(ctx, tenantID, factoryID)
	if err == nil {
		s.monthCosts.Store(key, monthCost{usd: usd, read: now})
	}
	return usd, err
}

// FactoryAtBudget returns a *FactoryBudgetError when the factory has a monthly limit that its runs have reached. A month can end
// above the limit by what the runs at work still cost, and by what starts within monthCostFor of reaching it.
func (s *RepositoryImportStore) FactoryAtBudget(ctx context.Context, tenantID, factoryID string) error {
	limit, err := s.FactoryLimit(ctx, tenantID, factoryID)
	if err != nil || limit == nil || limit.MonthlyUSD <= 0 {
		return err
	}
	cost, err := s.recentMonthCost(ctx, tenantID, factoryID)
	if err != nil {
		return err
	}
	if cost >= limit.MonthlyUSD {
		return &FactoryBudgetError{LimitUSD: limit.MonthlyUSD}
	}
	return nil
}
