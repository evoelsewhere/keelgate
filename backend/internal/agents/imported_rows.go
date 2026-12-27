package agents

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// importedTables are the tables an import from a repository takes rows of, by kind, with the column of the slug and the
// condition of a live row.
var importedTables = map[string]struct {
	table, slug, live string
	// inFactory says that a row belongs to a factory.
	inFactory bool
}{
	declarative.KindEnvironments: {"environments", "name", "TRUE", false},
	declarative.KindAgents:       {"agent_types", "slug", "deleted_at IS NULL", true},
}

// heldRow is a row that an import may take over, as it was read. factoryID is that of an agent, "" for General.
type heldRow struct {
	id, factoryID, source, uid string
	updatedAt                  time.Time
}

func heldAgent(at AgentType) heldRow {
	return heldRow{id: at.ID, factoryID: at.FactoryID, source: at.Source, uid: at.ResourceUID, updatedAt: at.UpdatedAt}
}

func heldEnvironment(env Environment) heldRow {
	return heldRow{id: env.ID, source: env.Source, uid: env.ResourceUID, updatedAt: env.UpdatedAt}
}

// checkTakeOver holds the item to the row that a person agreed to have replaced, and an agent to the rights of the person who
// approved the import in the factory where it is now. changed reports whether the row is another one than was written into the
// repository.
func checkTakeOver(item declarative.Item, row heldRow, agent *AgentType, changed func() (bool, error)) error {
	over := item.Import.TakeOver
	written := over.State != ""
	switch {
	case over.ID != row.id:
		return declarative.TakeOverOther
	case written && agent != nil && agent.FactoryID != declarative.ImportOf(item.UID):
		return declarative.TakeOverMoved
	case agent != nil && !coversAgentWrite(item.Import.Ceiling, *agent):
		return declarative.TakeOverForeign
	case !written:
		return nil
	}
	differs, err := changed()
	if err == nil && differs {
		return declarative.TakeOverChanged
	}
	return err
}

// coversAgentWrite reports whether the scopes write the agent where it is, as Authz.checkAgentWrite asks a caller.
func coversAgentWrite(held []string, at AgentType) bool {
	i := ImportItem{Kind: declarative.KindAgents, IdentityMode: at.IdentityMode}
	return policy.AnyScopeCovers(held, i.writeScope()) || at.FactoryID != "" && policy.AnyScopeCovers(held, policy.FactoryScope(at.FactoryID, i.factoryRight()))
}

// takeOver checks that item may write the row that has its name. It makes the row the item's when the row was built
// through the API and the item's terms allow that, and reports that it did. check holds the item to the terms.
func takeOver(ctx context.Context, store importedRowStore, kind string, item declarative.Item, row heldRow, check func() error) (bool, error) {
	if row.source == declarative.SourceDeclared {
		if declarative.SameWriter(row.uid, item.UID) {
			return false, nil
		}
		return false, errHeldByAnother
	}
	if item.Import == nil || item.Import.TakeOver == nil {
		return false, errHeldByAnother
	}
	if err := check(); err != nil {
		return false, err
	}
	if err := store.TakeOverRow(ctx, kind, item.TenantID, row, item.UID); err != nil {
		return false, fmt.Errorf("take over %s %q: %w", kind, item.Name, err)
	}
	return true, nil
}

// missingRow says why an item that has no row is not made: it went into a repository and was deleted here meanwhile.
func missingRow(item declarative.Item) error {
	if item.Import != nil && item.Import.TakeOver != nil && item.Import.TakeOver.State != "" {
		return declarative.TakeOverGone
	}
	return nil
}

// refusedRow is the result of an item whose name is held, and ok false for any other error.
func refusedRow(kind, name string, err error) (res declarative.Result, ok bool) {
	if refused, is := errors.AsType[declarative.TakeOverRefused](err); is {
		return refused.Refused(), true
	}
	return nameConflictResult(kind, name), errors.Is(err, errHeldByAnother)
}

// TakeOverRow makes the API-built row a declared one with the UID. It is ErrConflict when the row is no longer the one that
// was read: somebody changed it, or moved it to another factory.
func (r *PostgresRepository) TakeOverRow(ctx context.Context, kind, tenantID string, row heldRow, uid string) error {
	t := importedTables[kind]
	args := []any{tenantID, row.id, row.updatedAt, uid}
	same := ""
	if t.inFactory {
		// A factory that is deleted lets its agents go without a change of theirs.
		same = ` AND COALESCE(factory_id, '') = $5`
		args = append(args, row.factoryID)
	}
	tag, err := r.pool.Exec(ctx, `UPDATE `+t.table+` SET source = 'declared', resource_uid = $4, resource_generation = 0, updated_at = now()
		WHERE tenant_id = $1 AND id = $2 AND updated_at = $3 AND source = 'api' AND `+t.live+same, args...)
	if err != nil {
		return fmt.Errorf("take over a row of %s: %w", t.table, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

// ReleaseRows makes the row with the UID API-built, or with what declarative.RepositoryUIDs returns, every row of that
// import. A UID is never taken for the start of a longer one. The agents of a whole import stay together: they keep the
// factory that its id names.
func (r *PostgresRepository) ReleaseRows(ctx context.Context, kind, tenantID, uids string) error {
	t := importedTables[kind]
	stay := ""
	if t.inFactory && declarative.NamesImport(uids) {
		stay = `, factory_id = split_part(resource_uid, ':', 2)`
	}
	_, err := r.pool.Exec(ctx, `UPDATE `+t.table+` SET source = 'api', resource_uid = NULL, resource_generation = 0, repository = NULL, updated_at = now()`+stay+`
		WHERE tenant_id = $1 AND source = 'declared' AND (resource_uid = $2 OR right($2, 1) = ':' AND starts_with(resource_uid, $2)) AND `+t.live, tenantID, uids)
	if err != nil {
		return fmt.Errorf("release the rows of %s: %w", t.table, err)
	}
	return nil
}
