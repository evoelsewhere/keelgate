package agents

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

var _ repositoryChanges = (*RepositoryImportStore)(nil)

const factoryExportColumns = `factory_id::text, tenant_id, connection, repository, branch, number, url, state, error, items, ceiling, opened_by, opened_by_name, opened_at`

func scanFactoryExport(row pgx.CollectableRow) (FactoryExport, error) {
	var e FactoryExport
	err := row.Scan(&e.FactoryID, &e.TenantID, &e.Connection, &e.Repository, &e.Branch, &e.Number, &e.URL, &e.State, &e.Error, &e.items, &e.ceiling,
		&e.OpenedBy.ID, &e.OpenedBy.Name, &e.OpenedAt)
	return e, err
}

// FactoryExportsOf returns the tenant's exports by the ids of their factories.
func (s *RepositoryImportStore) FactoryExportsOf(ctx context.Context, tenantID string) (map[string]*FactoryExport, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+factoryExportColumns+` FROM factory_exports WHERE tenant_id = $1`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("query factory exports: %w", err)
	}
	all, err := pgx.CollectRows(rows, scanFactoryExport)
	if err != nil {
		return nil, fmt.Errorf("scan factory exports: %w", err)
	}
	out := map[string]*FactoryExport{}
	for i := range all {
		out[all[i].FactoryID] = &all[i]
	}
	return out, nil
}

// PutFactoryExport adds the export of a factory that is still there, in the place of a closed one.
func (s *RepositoryImportStore) PutFactoryExport(ctx context.Context, e FactoryExport) error {
	return storage.WithTransaction(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		if err := holdFactory(ctx, tx, e.TenantID, e.FactoryID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO factory_exports (factory_id, tenant_id, connection, repository, branch, number, url, state, items, ceiling, opened_by, opened_by_name,
				opened_at, next_check_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, now() + $14::interval)
			ON CONFLICT (factory_id) DO UPDATE SET connection = EXCLUDED.connection, repository = EXCLUDED.repository, branch = EXCLUDED.branch,
				number = EXCLUDED.number, url = EXCLUDED.url, state = EXCLUDED.state, error = '', items = EXCLUDED.items, ceiling = EXCLUDED.ceiling,
				opened_by = EXCLUDED.opened_by, opened_by_name = EXCLUDED.opened_by_name, opened_at = EXCLUDED.opened_at, next_check_at = EXCLUDED.next_check_at
			WHERE factory_exports.state = 'closed'`,
			e.FactoryID, e.TenantID, e.Connection, e.Repository, e.Branch, e.Number, e.URL, e.State, e.items, e.ceiling, e.OpenedBy.ID, e.OpenedBy.Name,
			e.OpenedAt, exportCheckEvery)
		if err != nil {
			return fmt.Errorf("insert factory export: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return errExportOpen
		}
		var name string
		if err = tx.QueryRow(ctx, `SELECT name FROM factories WHERE tenant_id = $1 AND id::text = $2`, e.TenantID, e.FactoryID).Scan(&name); err != nil {
			return fmt.Errorf("read the name of a factory: %w", err)
		}
		return events.Publish(ctx, s.pool, factoryEvent(events.FactoryUpdated, e.TenantID, e.FactoryID, name, []string{"export"}))
	})
}

// DeleteFactoryExport forgets the export of a factory.
func (s *RepositoryImportStore) DeleteFactoryExport(ctx context.Context, tenantID, factoryID string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM factory_exports WHERE tenant_id = $1 AND factory_id::text = $2`, tenantID, factoryID); err != nil {
		return fmt.Errorf("delete factory export: %w", err)
	}
	return nil
}

// SetFactoryExportState writes the state and the error of an export that is still the same.
func (s *RepositoryImportStore) SetFactoryExportState(ctx context.Context, e FactoryExport) error {
	if _, err := s.pool.Exec(ctx, `UPDATE factory_exports SET state = $4, error = $5 WHERE tenant_id = $1 AND factory_id::text = $2 AND url = $3`,
		e.TenantID, e.FactoryID, e.URL, e.State, e.Error); err != nil {
		return fmt.Errorf("save factory export: %w", err)
	}
	return nil
}

// ClaimDueFactoryExports returns up to limit open exports that are due, and makes them due again after every. Two replicas never
// claim one at the same time.
func (s *RepositoryImportStore) ClaimDueFactoryExports(ctx context.Context, every time.Duration, limit int) ([]FactoryExport, error) {
	rows, err := s.pool.Query(ctx, `
		WITH due AS MATERIALIZED (
			SELECT factory_id AS due_id FROM factory_exports WHERE state = 'open' AND next_check_at <= now()
			ORDER BY next_check_at LIMIT $2 FOR UPDATE SKIP LOCKED)
		UPDATE factory_exports SET next_check_at = now() + $1::interval FROM due WHERE factory_id = due_id
		RETURNING `+factoryExportColumns, every, limit)
	if err != nil {
		return nil, fmt.Errorf("claim factory exports: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanFactoryExport)
	if err != nil {
		return nil, fmt.Errorf("scan factory exports: %w", err)
	}
	return out, nil
}

const factoryProposalColumns = `id::text, tenant_id, factory_id::text, kind, name, title, number, url, opened_by, opened_by_name, opened_at`

func scanFactoryProposal(row pgx.CollectableRow) (FactoryProposal, error) {
	var p FactoryProposal
	err := row.Scan(&p.ID, &p.TenantID, &p.FactoryID, &p.Kind, &p.Name, &p.Title, &p.Number, &p.URL, &p.OpenedBy.ID, &p.OpenedBy.Name, &p.OpenedAt)
	return p, err
}

// FactoryProposalsOf returns the tenant's open proposals by the ids of their factories, the newest first.
func (s *RepositoryImportStore) FactoryProposalsOf(ctx context.Context, tenantID string) (map[string][]FactoryProposal, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+factoryProposalColumns+` FROM factory_proposals WHERE tenant_id = $1 ORDER BY opened_at DESC, id`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("query factory proposals: %w", err)
	}
	all, err := pgx.CollectRows(rows, scanFactoryProposal)
	if err != nil {
		return nil, fmt.Errorf("scan factory proposals: %w", err)
	}
	out := map[string][]FactoryProposal{}
	for _, p := range all {
		out[p.FactoryID] = append(out[p.FactoryID], p)
	}
	return out, nil
}

// CountFactoryProposals returns how many proposals of the factory are open.
func (s *RepositoryImportStore) CountFactoryProposals(ctx context.Context, tenantID, factoryID string) (int, error) {
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM factory_proposals WHERE tenant_id = $1 AND factory_id::text = $2`, tenantID, factoryID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count factory proposals: %w", err)
	}
	return n, nil
}

// InsertFactoryProposal adds a proposal.
func (s *RepositoryImportStore) InsertFactoryProposal(ctx context.Context, p FactoryProposal) error {
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO factory_proposals (id, tenant_id, factory_id, kind, name, title, number, url, opened_by, opened_by_name, opened_at, next_check_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, now() + $12::interval)`,
		p.ID, p.TenantID, p.FactoryID, p.Kind, p.Name, p.Title, p.Number, p.URL, p.OpenedBy.ID, p.OpenedBy.Name, p.OpenedAt, proposalCheckEvery); err != nil {
		return fmt.Errorf("insert factory proposal: %w", err)
	}
	return nil
}

// DeleteFactoryProposal forgets a proposal.
func (s *RepositoryImportStore) DeleteFactoryProposal(ctx context.Context, tenantID, id string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM factory_proposals WHERE tenant_id = $1 AND id::text = $2`, tenantID, id); err != nil {
		return fmt.Errorf("delete factory proposal: %w", err)
	}
	return nil
}

// ClaimDueFactoryProposals returns up to limit proposals that are due, and makes them due again after every. Two replicas never
// claim one at the same time.
func (s *RepositoryImportStore) ClaimDueFactoryProposals(ctx context.Context, every time.Duration, limit int) ([]FactoryProposal, error) {
	rows, err := s.pool.Query(ctx, `
		WITH due AS MATERIALIZED (
			SELECT id AS due_id FROM factory_proposals WHERE next_check_at <= now() ORDER BY next_check_at LIMIT $2 FOR UPDATE SKIP LOCKED)
		UPDATE factory_proposals SET next_check_at = now() + $1::interval FROM due WHERE id = due_id
		RETURNING `+factoryProposalColumns, every, limit)
	if err != nil {
		return nil, fmt.Errorf("claim factory proposals: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanFactoryProposal)
	if err != nil {
		return nil, fmt.Errorf("scan factory proposals: %w", err)
	}
	return out, nil
}
