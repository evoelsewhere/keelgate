package agents

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// SandboxImageStore keeps the sandbox images the tenants declare. It implements sandboximages.Store.
type SandboxImageStore struct {
	pool *storage.Pool
}

var _ sandboximages.Store = (*SandboxImageStore)(nil)

// NewSandboxImageStore creates a store backed by the given pool.
func NewSandboxImageStore(pool *storage.Pool) *SandboxImageStore {
	return &SandboxImageStore{pool: pool}
}

const sandboxImageColumns = `tenant_id, namespace, name, resource_uid, repository, generation, spec, status`

func scanSandboxImage(row pgx.CollectableRow) (sandboximages.Record, error) {
	var r sandboximages.Record
	err := row.Scan(&r.TenantID, &r.Namespace, &r.Name, &r.UID, &r.Repository, &r.Generation, &r.Spec, &r.Status)
	return r, err
}

// Get returns the tenant's image, or nil when it declares none of that name.
func (s *SandboxImageStore) Get(ctx context.Context, tenantID, name string) (*sandboximages.Record, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+sandboxImageColumns+` FROM sandbox_images WHERE tenant_id = $1 AND name = $2`, tenantID, name)
	if err != nil {
		return nil, fmt.Errorf("query sandbox image: %w", err)
	}
	r, err := pgx.CollectExactlyOneRow(rows, scanSandboxImage)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scan sandbox image: %w", err)
	}
	return &r, nil
}

// Put inserts the image or replaces the one of its tenant and name.
func (s *SandboxImageStore) Put(ctx context.Context, r sandboximages.Record) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO sandbox_images (`+sandboxImageColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (tenant_id, name) DO UPDATE SET
			namespace = EXCLUDED.namespace, resource_uid = EXCLUDED.resource_uid, repository = EXCLUDED.repository,
			generation = EXCLUDED.generation, spec = EXCLUDED.spec, status = EXCLUDED.status, updated_at = now()`,
		r.TenantID, r.Namespace, r.Name, r.UID, r.Repository, r.Generation, r.Spec, r.Status)
	if err != nil {
		return fmt.Errorf("put sandbox image: %w", err)
	}
	return nil
}

// Delete removes the image. A missing one is not an error.
func (s *SandboxImageStore) Delete(ctx context.Context, tenantID, name string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM sandbox_images WHERE tenant_id = $1 AND name = $2`, tenantID, name); err != nil {
		return fmt.Errorf("delete sandbox image: %w", err)
	}
	return nil
}

// List returns the tenant's images by name.
func (s *SandboxImageStore) List(ctx context.Context, tenantID string) ([]sandboximages.Record, error) {
	return s.query(ctx, `WHERE tenant_id = $1 ORDER BY name`, tenantID)
}

// ListWarm returns the images of every tenant that ask to be on the host before a sandbox starts.
func (s *SandboxImageStore) ListWarm(ctx context.Context) ([]sandboximages.Record, error) {
	return s.query(ctx, `WHERE spec->>'warm' = 'true' ORDER BY tenant_id, name`)
}

func (s *SandboxImageStore) query(ctx context.Context, where string, args ...any) ([]sandboximages.Record, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+sandboxImageColumns+` FROM sandbox_images `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("query sandbox images: %w", err)
	}
	recs, err := pgx.CollectRows(rows, scanSandboxImage)
	if err != nil {
		return nil, fmt.Errorf("scan sandbox images: %w", err)
	}
	return recs, nil
}
