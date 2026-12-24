package agents

import (
	"context"
	"fmt"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// importedTables are the tables an import from a repository takes rows of, by kind, with the column of the slug and the
// condition of a live row.
var importedTables = map[string]struct{ table, slug, live string }{
	declarative.KindEnvironments: {"environments", "name", "TRUE"},
	declarative.KindAgents:       {"agent_types", "slug", "deleted_at IS NULL"},
}

// TakeOverRow makes the API-built row of the kind and slug a declared one with the UID.
func (r *PostgresRepository) TakeOverRow(ctx context.Context, kind, tenantID, slug, uid string) error {
	t := importedTables[kind]
	tag, err := r.pool.Exec(ctx, `UPDATE `+t.table+` SET source = 'declared', resource_uid = $3, resource_generation = 0, updated_at = now()
		WHERE tenant_id = $1 AND `+t.slug+` = $2 AND source = 'api' AND `+t.live, tenantID, slug, uid)
	if err != nil {
		return fmt.Errorf("take over a row of %s: %w", t.table, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

// ReleaseRows makes the row with the UID API-built, or with what declarative.RepositoryUIDs returns, every row of that
// import. A UID is never taken for the start of a longer one.
func (r *PostgresRepository) ReleaseRows(ctx context.Context, kind, tenantID, uids string) error {
	t := importedTables[kind]
	_, err := r.pool.Exec(ctx, `UPDATE `+t.table+` SET source = 'api', resource_uid = NULL, resource_generation = 0, repository = NULL, updated_at = now()
		WHERE tenant_id = $1 AND source = 'declared' AND (resource_uid = $2 OR right($2, 1) = ':' AND starts_with(resource_uid, $2)) AND `+t.live, tenantID, uids)
	if err != nil {
		return fmt.Errorf("release the rows of %s: %w", t.table, err)
	}
	return nil
}
