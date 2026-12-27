package agents

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

var _ factoryStore = (*RepositoryImportStore)(nil)

// factoryOfRow is the factory that a row of agent_types or triggers names: the import of its resource_uid, else its
// factory_id, else "".
const factoryOfRow = `CASE WHEN resource_uid LIKE '` + declarative.RepositoryUIDPrefix + `%' THEN split_part(resource_uid, ':', 2) ELSE COALESCE(factory_id, '') END`

// ListFactories returns the tenant's factories that no repository holds, without their members.
func (s *RepositoryImportStore) ListFactories(ctx context.Context, tenantID string) ([]Factory, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, tenant_id, name, description, flow, created_at FROM factories WHERE tenant_id = $1`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("query factories: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Factory, error) {
		var f Factory
		scanErr := row.Scan(&f.ID, &f.TenantID, &f.Name, &f.Description, &f.Flow, &f.CreatedAt)
		return f, scanErr
	})
	if err != nil {
		return nil, fmt.Errorf("scan factories: %w", err)
	}
	return out, nil
}

// FactoryMembers returns the tenant's agents and triggers with the factory each row names. The hidden agents of comparisons
// belong to no factory.
func (s *RepositoryImportStore) FactoryMembers(ctx context.Context, tenantID string) ([]memberAgent, []memberTrigger, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, slug, `+factoryOfRow+` FROM agent_types
		WHERE tenant_id = $1 AND deleted_at IS NULL AND trial_of IS NULL ORDER BY slug`, tenantID)
	if err != nil {
		return nil, nil, fmt.Errorf("query the agents of factories: %w", err)
	}
	agents, err := pgx.CollectRows(rows, pgx.RowToStructByPos[memberAgent])
	if err != nil {
		return nil, nil, fmt.Errorf("scan the agents of factories: %w", err)
	}
	rows, err = s.pool.Query(ctx, `SELECT id, name, `+factoryOfRow+`,
			CASE WHEN agent_type_id IS NOT NULL THEN ARRAY[agent_type_id]
			     ELSE ARRAY(SELECT c.agent_type_id FROM trigger_route_candidates c WHERE c.trigger_id = triggers.id) END
		FROM triggers WHERE tenant_id = $1 ORDER BY name`, tenantID)
	if err != nil {
		return nil, nil, fmt.Errorf("query the triggers of factories: %w", err)
	}
	triggers, err := pgx.CollectRows(rows, pgx.RowToStructByPos[memberTrigger])
	if err != nil {
		return nil, nil, fmt.Errorf("scan the triggers of factories: %w", err)
	}
	return agents, triggers, nil
}

// InsertFactory adds a factory that no repository holds.
func (s *RepositoryImportStore) InsertFactory(ctx context.Context, f Factory, createdBy string) error {
	return storage.WithTransaction(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO factories (id, tenant_id, name, description, flow, created_by, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			f.ID, f.TenantID, f.Name, f.Description, f.Flow, createdBy, f.CreatedAt); err != nil {
			return fmt.Errorf("insert factory: %w", err)
		}
		return events.Publish(ctx, s.pool, factoryEvent(events.FactoryCreated, f.TenantID, f.ID, f.Name, nil))
	})
}

// KeepFactory stores the factory of an import that is about to go, so that its agents and triggers stay together. A
// disconnect that is tried again writes the same row.
func (s *RepositoryImportStore) KeepFactory(ctx context.Context, i *RepositoryImport) error {
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO factories (id, tenant_id, name, description, flow, created_by, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, description = EXCLUDED.description, flow = EXCLUDED.flow, updated_at = now()`,
		i.ID, i.TenantID, i.Name, i.Description, i.Flow, i.ApprovedBy.ID, i.CreatedAt); err != nil {
		return fmt.Errorf("keep the factory of an import: %w", err)
	}
	return nil
}

// UpdateFactory writes the name and the description.
func (s *RepositoryImportStore) UpdateFactory(ctx context.Context, f Factory) error {
	return storage.WithTransaction(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		var name, description string
		err := tx.QueryRow(ctx, `SELECT name, description FROM factories WHERE tenant_id = $1 AND id::text = $2 FOR UPDATE`, f.TenantID, f.ID).Scan(&name, &description)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read factory: %w", err)
		}
		if _, err = tx.Exec(ctx, `UPDATE factories SET name = $3, description = $4, updated_at = now() WHERE tenant_id = $1 AND id::text = $2`,
			f.TenantID, f.ID, f.Name, f.Description); err != nil {
			return fmt.Errorf("update factory: %w", err)
		}
		var changed []string
		if f.Description != description {
			changed = append(changed, "description")
		}
		if f.Name != name {
			changed = append(changed, "name")
		}
		if changed == nil {
			return nil
		}
		return events.Publish(ctx, s.pool, factoryEvent(events.FactoryUpdated, f.TenantID, f.ID, f.Name, changed))
	})
}

// DeleteFactory deletes the factory and lets its agents go to General, or is errFactoryHoldsAgents when it has some and
// release is not set.
func (s *RepositoryImportStore) DeleteFactory(ctx context.Context, tenantID, id string, release bool) error {
	return storage.WithTransaction(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		// An agent that joins at the same moment locks the row too, so it is seen here or finds the factory gone.
		var name string
		err := tx.QueryRow(ctx, `SELECT name FROM factories WHERE tenant_id = $1 AND id::text = $2 FOR UPDATE`, tenantID, id).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock factory: %w", err)
		}
		var held int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM agent_types WHERE tenant_id = $1 AND factory_id = $2 AND deleted_at IS NULL AND trial_of IS NULL
			AND resource_uid IS NULL`, tenantID, id).Scan(&held); err != nil {
			return fmt.Errorf("count the agents of a factory: %w", err)
		}
		if held > 0 && !release {
			return errFactoryHoldsAgents
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_types SET factory_id = NULL WHERE tenant_id = $1 AND factory_id = $2`, tenantID, id); err != nil {
			return fmt.Errorf("release the agents of a factory: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM factories WHERE tenant_id = $1 AND id::text = $2`, tenantID, id); err != nil {
			return fmt.Errorf("delete factory: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM factory_exports WHERE tenant_id = $1 AND factory_id::text = $2`, tenantID, id); err != nil {
			return fmt.Errorf("delete the export of a factory: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM factory_limits WHERE tenant_id = $1 AND factory_id = $2`, tenantID, id); err != nil {
			return fmt.Errorf("delete the limit of a factory: %w", err)
		}
		return events.Publish(ctx, s.pool, factoryEvent(events.FactoryDeleted, tenantID, id, name, nil))
	})
}

// holdFactory keeps the factory from being deleted until the transaction ends, or is ErrUnknownFactory when it is not one that
// an agent can be put in. General needs no row.
func holdFactory(ctx context.Context, tx pgx.Tx, tenantID, id string) error {
	if id == "" {
		return nil
	}
	var found int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM factories f WHERE tenant_id = $1 AND id::text = $2
		AND NOT EXISTS (SELECT 1 FROM repository_imports i WHERE i.id = f.id) FOR SHARE) held`, tenantID, id).Scan(&found); err != nil {
		return fmt.Errorf("hold factory: %w", err)
	}
	if found == 0 {
		return ErrUnknownFactory
	}
	return nil
}

// FactoryScopes returns the factories of every tenant, those of repositories included, with the slugs of their live agents.
func (s *RepositoryImportStore) FactoryScopes(ctx context.Context) ([]FactoryScope, error) {
	rows, err := s.pool.Query(ctx, `SELECT f.id::text, ARRAY(SELECT slug FROM (SELECT slug, `+factoryOfRow+` AS factory FROM agent_types
			WHERE tenant_id = f.tenant_id AND deleted_at IS NULL AND trial_of IS NULL) a WHERE a.factory = f.id::text ORDER BY slug)
		FROM (SELECT id, tenant_id FROM factories UNION SELECT id, tenant_id FROM repository_imports) f ORDER BY 1`)
	if err != nil {
		return nil, fmt.Errorf("query the scopes of factories: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[FactoryScope])
	if err != nil {
		return nil, fmt.Errorf("scan the scopes of factories: %w", err)
	}
	return out, nil
}
