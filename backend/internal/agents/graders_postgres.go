package agents

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

const graderColumns = `g.id, g.tenant_id, g.name, g.agent_type_id, a.slug, g.description, g.min_pass_rate, g.current_version, g.resource_uid, g.resource_generation, COALESCE(g.repository, ''), g.origin, g.version, g.created_by, g.updated_by`

// GetGraderByName returns a tenant's Grader by name.
func (r *PostgresRepository) GetGraderByName(ctx context.Context, tenantID, name string) (*Grader, error) {
	var g Grader
	var minPassRate *int16
	err := r.pool.QueryRow(ctx, `SELECT `+graderColumns+` FROM graders g JOIN agent_types a ON a.id = g.agent_type_id
		WHERE g.tenant_id = $1 AND g.name = $2`, tenantID, name).Scan(
		&g.ID, &g.TenantID, &g.Name, &g.AgentTypeID, &g.AgentSlug, &g.Description, &minPassRate, &g.CurrentVersion, &g.ResourceUID, &g.ResourceGeneration, &g.Repository,
		&g.Origin, &g.Version, &g.CreatedBy, &g.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get grader: %w", err)
	}
	if minPassRate != nil {
		g.MinPassRate = new(int(*minPassRate))
	}
	return &g, nil
}

// PutGrader stores the version spec once and upserts the Grader of a file by tenant and name. A recreated
// resource takes over the row and keeps its id. It returns the stored Grader and records a created
// or updated event in the same transaction. A name the console holds is ErrGraderNameHeld.
func (r *PostgresRepository) PutGrader(ctx context.Context, g Grader, versionSpec []byte) (*Grader, error) {
	return r.writeGrader(ctx, g, versionSpec, func(ctx context.Context) (pgconn.CommandTag, error) {
		return r.pool.Exec(ctx, `
			INSERT INTO graders (id, tenant_id, name, agent_type_id, description, min_pass_rate, current_version, resource_uid, resource_generation, repository)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, ''))
			ON CONFLICT (tenant_id, name) DO UPDATE SET
				agent_type_id = EXCLUDED.agent_type_id, description = EXCLUDED.description, min_pass_rate = EXCLUDED.min_pass_rate,
				current_version = EXCLUDED.current_version, resource_uid = EXCLUDED.resource_uid,
				resource_generation = EXCLUDED.resource_generation, repository = EXCLUDED.repository,
				version = graders.version + 1, updated_at = now()
			WHERE graders.origin = ''`,
			uuid.NewString(), g.TenantID, g.Name, g.AgentTypeID, g.Description, g.MinPassRate, g.CurrentVersion, g.ResourceUID, g.ResourceGeneration, g.Repository)
	})
}

// InsertConsoleGrader adds a Grader of the console as PutGrader does. A held name is ErrGraderNameHeld.
func (r *PostgresRepository) InsertConsoleGrader(ctx context.Context, g Grader, versionSpec []byte) (*Grader, error) {
	return r.writeGrader(ctx, g, versionSpec, func(ctx context.Context) (pgconn.CommandTag, error) {
		return r.pool.Exec(ctx, `
			INSERT INTO graders (id, tenant_id, name, agent_type_id, description, min_pass_rate, current_version,
				resource_uid, resource_generation, origin, created_by, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 0, 'console', $9, $9)
			ON CONFLICT (tenant_id, name) DO NOTHING`,
			uuid.NewString(), g.TenantID, g.Name, g.AgentTypeID, g.Description, g.MinPassRate, g.CurrentVersion, g.ResourceUID, g.CreatedBy)
	})
}

// UpdateConsoleGrader replaces the content of a Grader of the console that is still at g.Version. Another version is
// errGraderVersion.
func (r *PostgresRepository) UpdateConsoleGrader(ctx context.Context, g Grader, versionSpec []byte) (*Grader, error) {
	out, err := r.writeGrader(ctx, g, versionSpec, func(ctx context.Context) (pgconn.CommandTag, error) {
		return r.pool.Exec(ctx, `
			UPDATE graders SET description = $5, min_pass_rate = $6, current_version = $7, updated_by = $8,
				version = version + 1, updated_at = now()
			WHERE tenant_id = $1 AND name = $2 AND agent_type_id = $3 AND origin = 'console' AND version = $4`,
			g.TenantID, g.Name, g.AgentTypeID, g.Version, g.Description, g.MinPassRate, g.CurrentVersion, g.UpdatedBy)
	})
	if errors.Is(err, ErrGraderNameHeld) {
		return nil, errGraderVersion
	}
	return out, err
}

// writeGrader stores the version spec once, writes the row with write, queues the regrade of a new version and records
// the event, in one transaction. A write that touches no row is ErrGraderNameHeld.
func (r *PostgresRepository) writeGrader(ctx context.Context, g Grader, versionSpec []byte,
	write func(ctx context.Context) (pgconn.CommandTag, error),
) (*Grader, error) {
	var out *Grader
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		before, err := r.GetGraderByName(ctx, g.TenantID, g.Name)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if _, err = r.pool.Exec(ctx, `INSERT INTO grader_versions (version, spec) VALUES ($1, $2::jsonb) ON CONFLICT (version) DO NOTHING`,
			g.CurrentVersion, versionSpec); err != nil {
			return fmt.Errorf("insert grader version: %w", err)
		}
		tag, err := write(ctx)
		if err != nil {
			return fmt.Errorf("write grader: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrGraderNameHeld
		}
		if out, err = r.GetGraderByName(ctx, g.TenantID, g.Name); err != nil {
			return err
		}
		if before != nil && before.CurrentVersion != out.CurrentVersion {
			if err := r.regradeOnNewVersion(ctx, out.ID, before.CurrentVersion, out.CurrentVersion); err != nil {
				return err
			}
		}
		if before == nil {
			return events.Publish(ctx, r.pool, graderEvent(events.GraderCreated, *out, nil))
		}
		changed := events.Changed(newGraderEntity(*before), newGraderEntity(*out))
		if len(changed) == 0 {
			return nil
		}
		return events.Publish(ctx, r.pool, graderEvent(events.GraderUpdated, *out, changed))
	})
	return out, err
}

// regradeOnNewVersion queues the regrade of a Grader that moved from one version to another.
func (r *PostgresRepository) regradeOnNewVersion(ctx context.Context, graderID, from, to string) error {
	fromSpec, err := r.graderVersionSpec(ctx, from)
	if err != nil {
		return err
	}
	toSpec, err := r.graderVersionSpec(ctx, to)
	if err != nil {
		return err
	}
	return r.enqueueRegrade(ctx, graderID, from, to, fromSpec, toSpec)
}

// DeleteGrader deletes a tenant's Grader of a file and records a deleted event. Its versions stay. A
// missing Grader is no error and records nothing, and one of the console stays.
func (r *PostgresRepository) DeleteGrader(ctx context.Context, tenantID, name string) error {
	return r.deleteGrader(ctx, tenantID, name, "")
}

// DeleteConsoleGrader deletes a tenant's Grader of the console.
func (r *PostgresRepository) DeleteConsoleGrader(ctx context.Context, tenantID, name string) error {
	return r.deleteGrader(ctx, tenantID, name, originConsole)
}

func (r *PostgresRepository) deleteGrader(ctx context.Context, tenantID, name, origin string) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		before, err := r.GetGraderByName(ctx, tenantID, name)
		if errors.Is(err, ErrNotFound) || (err == nil && before.Origin != origin) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := r.pool.Exec(ctx, `DELETE FROM graders WHERE id = $1`, before.ID); err != nil {
			return fmt.Errorf("delete grader: %w", err)
		}
		return events.Publish(ctx, r.pool, graderEvent(events.GraderDeleted, *before, nil))
	})
}

// deleteConsoleGradersOfAgent deletes the console's Graders of a deleted agent: nothing can change them any more, and
// they would hold their names and their models' place in the grading grant.
func (r *PostgresRepository) deleteConsoleGradersOfAgent(ctx context.Context, tenantID, agentTypeID string) error {
	rows, err := r.pool.Query(ctx, `SELECT name FROM graders WHERE tenant_id = $1 AND agent_type_id = $2 AND origin = 'console'`,
		tenantID, agentTypeID)
	if err != nil {
		return fmt.Errorf("query the graders of an agent: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("scan the graders of an agent: %w", err)
	}
	for _, name := range names {
		if err := r.DeleteConsoleGrader(ctx, tenantID, name); err != nil {
			return err
		}
	}
	return nil
}

// graderTenants lists the tenants that have Graders.
func (r *PostgresRepository) graderTenants(ctx context.Context) ([]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT DISTINCT tenant_id FROM graders`)
	if err != nil {
		return nil, fmt.Errorf("query grader tenants: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ListDeclaredGraders returns the name and resource UID of a tenant's Graders of files.
func (r *PostgresRepository) ListDeclaredGraders(ctx context.Context, tenantID string) ([]declarative.Declared, error) {
	return r.listDeclared(ctx, `SELECT name, resource_uid FROM graders WHERE tenant_id = $1 AND origin = '' ORDER BY name`, tenantID)
}
