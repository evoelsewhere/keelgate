package agents

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// RepositoryImportStore keeps the imports from repositories.
type RepositoryImportStore struct {
	pool *storage.Pool
	// monthCosts holds a monthCost by tenant and factory.
	monthCosts sync.Map
}

var _ repositoryImportStore = (*RepositoryImportStore)(nil)

// NewRepositoryImportStore creates a store backed by the given pool.
func NewRepositoryImportStore(pool *storage.Pool) *RepositoryImportStore {
	return &RepositoryImportStore{pool: pool}
}

const repositoryImportColumns = `id, tenant_id, name, connection, repository, branch, follow, start_disabled, ceiling, approved_by,
	approved_by_name, approved_at, commit, fingerprint, settled, items, error, checked_at, applied_at, version, created_at, description, flow`

func scanRepositoryImport(row pgx.CollectableRow) (RepositoryImport, error) {
	var i RepositoryImport
	err := row.Scan(&i.ID, &i.TenantID, &i.Name, &i.Connection, &i.Repository, &i.Branch, &i.Follow, &i.StartDisabled, &i.ceiling,
		&i.ApprovedBy.ID, &i.ApprovedBy.Name, &i.ApprovedAt, &i.Commit, &i.fingerprint, &i.Settled, &i.Items, &i.Error,
		&i.CheckedAt, &i.AppliedAt, &i.version, &i.CreatedAt, &i.Description, &i.Flow)
	return i, err
}

// InsertRepositoryImport adds an import and locks it for the lease, since whoever adds it applies it. A repository the tenant imports already is errRepositoryImported.
func (s *RepositoryImportStore) InsertRepositoryImport(ctx context.Context, i RepositoryImport, lease time.Duration) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO repository_imports (id, tenant_id, name, connection, repository, branch, follow, start_disabled, ceiling, approved_by,
			approved_by_name, approved_at, items, busy_until)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, '[]', now() + $13::interval)`,
		i.ID, i.TenantID, i.Name, i.Connection, i.Repository, i.Branch, i.Follow, i.StartDisabled, i.ceiling, i.ApprovedBy.ID, i.ApprovedBy.Name, i.ApprovedAt, lease)
	if isUniqueViolation(err) {
		return errRepositoryImported
	}
	if err != nil {
		return fmt.Errorf("insert repository import: %w", err)
	}
	return nil
}

// GetRepositoryImport returns the tenant's import, or ErrNotFound.
func (s *RepositoryImportStore) GetRepositoryImport(ctx context.Context, tenantID, id string) (*RepositoryImport, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+repositoryImportColumns+` FROM repository_imports WHERE tenant_id = $1 AND id::text = $2`, tenantID, id)
	if err != nil {
		return nil, fmt.Errorf("query repository import: %w", err)
	}
	i, err := pgx.CollectExactlyOneRow(rows, scanRepositoryImport)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan repository import: %w", err)
	}
	return &i, nil
}

// ListRepositoryImports returns the tenant's imports by name.
func (s *RepositoryImportStore) ListRepositoryImports(ctx context.Context, tenantID string) ([]RepositoryImport, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+repositoryImportColumns+` FROM repository_imports WHERE tenant_id = $1 ORDER BY name, id`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("query repository imports: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanRepositoryImport)
	if err != nil {
		return nil, fmt.Errorf("scan repository imports: %w", err)
	}
	return out, nil
}

// SaveRepositoryImport writes an import that nobody else has written since it was read, or returns ErrConflict.
func (s *RepositoryImportStore) SaveRepositoryImport(ctx context.Context, i *RepositoryImport) error {
	// A nil slice would be written as NULL.
	if i.Items == nil {
		i.Items = []ImportItem{}
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE repository_imports
		SET name = $4, follow = $5, start_disabled = $6, ceiling = $7, approved_by = $8, approved_by_name = $9, approved_at = $10,
			commit = $11, fingerprint = $12, settled = $13, items = $14, error = $15, checked_at = $16, applied_at = $17,
			description = $18, flow = $19, version = version + 1
		WHERE tenant_id = $1 AND id = $2 AND version = $3`,
		i.TenantID, i.ID, i.version, i.Name, i.Follow, i.StartDisabled, i.ceiling, i.ApprovedBy.ID, i.ApprovedBy.Name, i.ApprovedAt,
		i.Commit, i.fingerprint, i.Settled, i.Items, i.Error, i.CheckedAt, i.AppliedAt, i.Description, i.Flow)
	if err != nil {
		return fmt.Errorf("save repository import: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	i.version++
	return nil
}

// DeleteRepositoryImport forgets the import.
func (s *RepositoryImportStore) DeleteRepositoryImport(ctx context.Context, tenantID, id string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM repository_imports WHERE tenant_id = $1 AND id::text = $2`, tenantID, id); err != nil {
		return fmt.Errorf("delete repository import: %w", err)
	}
	return nil
}

// LockRepositoryImport returns the import and keeps other writers off it until UnlockRepositoryImport or the end of the
// lease. It is errImportBusy while another writer holds the import. The new version makes a late write of that writer fail.
func (s *RepositoryImportStore) LockRepositoryImport(ctx context.Context, tenantID, id string, lease time.Duration) (*RepositoryImport, error) {
	rows, err := s.pool.Query(ctx, `
		UPDATE repository_imports SET busy_until = now() + $3::interval, version = version + 1
		WHERE tenant_id = $1 AND id::text = $2 AND (busy_until IS NULL OR busy_until <= now())
		RETURNING `+repositoryImportColumns, tenantID, id, lease)
	if err != nil {
		return nil, fmt.Errorf("lock repository import: %w", err)
	}
	i, err := pgx.CollectExactlyOneRow(rows, scanRepositoryImport)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err = s.GetRepositoryImport(ctx, tenantID, id); err != nil {
			return nil, err
		}
		return nil, errImportBusy
	}
	if err != nil {
		return nil, fmt.Errorf("scan repository import: %w", err)
	}
	return &i, nil
}

// UnlockRepositoryImport ends the lease of the writer that holds the import, unless another one holds it by now.
func (s *RepositoryImportStore) UnlockRepositoryImport(ctx context.Context, i *RepositoryImport) error {
	if _, err := s.pool.Exec(ctx, `UPDATE repository_imports SET busy_until = NULL WHERE tenant_id = $1 AND id = $2 AND version = $3`,
		i.TenantID, i.ID, i.version); err != nil {
		return fmt.Errorf("unlock repository import: %w", err)
	}
	return nil
}

// ClaimDueRepositoryImports locks and returns up to limit imports that follow their branch or are unfinished, and are due, and makes them due
// again after every. Two replicas never claim one import at the same time.
func (s *RepositoryImportStore) ClaimDueRepositoryImports(ctx context.Context, every, lease time.Duration, limit int) ([]RepositoryImport, error) {
	rows, err := s.pool.Query(ctx, `
		WITH due AS MATERIALIZED (
			SELECT id AS due_id FROM repository_imports
			WHERE (follow OR NOT settled) AND next_check_at <= now() AND (busy_until IS NULL OR busy_until <= now())
			ORDER BY next_check_at LIMIT $3 FOR UPDATE SKIP LOCKED)
		UPDATE repository_imports SET next_check_at = now() + $1::interval, busy_until = now() + $2::interval, version = version + 1
		FROM due WHERE id = due_id
		RETURNING `+repositoryImportColumns, every, lease, limit)
	if err != nil {
		return nil, fmt.Errorf("claim repository imports: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanRepositoryImport)
	if err != nil {
		return nil, fmt.Errorf("scan repository imports: %w", err)
	}
	return out, nil
}
