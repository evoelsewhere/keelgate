package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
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

const sandboxImageColumns = `tenant_id, namespace, name, resource_uid, repository, generation, spec, status,
	origin, version, created_by, updated_by, sealed_credentials, registry_host, download_error, download_failed_at`

func scanSandboxImage(row pgx.CollectableRow) (sandboximages.Record, error) {
	var r sandboximages.Record
	err := row.Scan(&r.TenantID, &r.Namespace, &r.Name, &r.UID, &r.Repository, &r.Generation, &r.Spec, &r.Status,
		&r.Origin, &r.Version, &r.CreatedBy, &r.UpdatedBy, &r.SealedCredentials, &r.RegistryHost, &r.DownloadError, &r.DownloadFailedAt)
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

// Put inserts the image of a file or replaces the one of its tenant and name.
func (s *SandboxImageStore) Put(ctx context.Context, r sandboximages.Record) error {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO sandbox_images (tenant_id, namespace, name, resource_uid, repository, generation, spec, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (tenant_id, name) DO UPDATE SET
			namespace = EXCLUDED.namespace, resource_uid = EXCLUDED.resource_uid, repository = EXCLUDED.repository,
			generation = EXCLUDED.generation, spec = EXCLUDED.spec, status = EXCLUDED.status, updated_at = now()
		WHERE sandbox_images.origin = ''`,
		r.TenantID, r.Namespace, r.Name, r.UID, r.Repository, r.Generation, r.Spec, r.Status)
	if err != nil {
		return fmt.Errorf("put sandbox image: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return sandboximages.ErrNameHeld
	}
	return nil
}

// Delete removes the image of a file. A missing one is not an error.
func (s *SandboxImageStore) Delete(ctx context.Context, tenantID, name string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM sandbox_images WHERE tenant_id = $1 AND name = $2 AND origin = ''`, tenantID, name); err != nil {
		return fmt.Errorf("delete sandbox image: %w", err)
	}
	return nil
}

// InsertConsole adds an image of the console and records its creation. A held name is errImageNameTaken.
func (s *SandboxImageStore) InsertConsole(ctx context.Context, r sandboximages.Record) error {
	return storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		_, err := s.pool.Exec(ctx, `
			INSERT INTO sandbox_images (tenant_id, namespace, name, resource_uid, spec, status, origin, version,
				created_by, updated_by, sealed_credentials, registry_host)
			VALUES ($1, $2, $3, $4, $5, $6, 'console', 1, $7, $7, $8, $9)`,
			r.TenantID, r.Namespace, r.Name, r.UID, r.Spec, r.Status, r.CreatedBy, r.SealedCredentials, r.RegistryHost)
		if isUniqueViolation(err) {
			return errImageNameTaken
		}
		if err != nil {
			return fmt.Errorf("insert sandbox image: %w", err)
		}
		return events.Publish(ctx, s.pool, sandboxImageEvent(events.SandboxImageCreated, r, nil))
	})
}

// lockConsole reads the image of the console under a row lock of the transaction in ctx.
func (s *SandboxImageStore) lockConsole(ctx context.Context, tenantID, name string) (sandboximages.Record, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+sandboxImageColumns+` FROM sandbox_images
		WHERE tenant_id = $1 AND name = $2 AND origin = 'console' FOR UPDATE`, tenantID, name)
	if err != nil {
		return sandboximages.Record{}, fmt.Errorf("lock sandbox image: %w", err)
	}
	r, err := pgx.CollectExactlyOneRow(rows, scanSandboxImage)
	if errors.Is(err, pgx.ErrNoRows) {
		return sandboximages.Record{}, ErrNotFound
	}
	if err != nil {
		return sandboximages.Record{}, fmt.Errorf("scan sandbox image: %w", err)
	}
	return r, nil
}

// UpdateConsole writes r over the image of the console of its tenant and name when that is still at r.Version, and
// returns it at its new version. A write that changes nothing an event carries records none. rotated reports new
// credentials.
func (s *SandboxImageStore) UpdateConsole(ctx context.Context, r sandboximages.Record, rotated bool) (sandboximages.Record, error) {
	err := storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		before, err := s.lockConsole(ctx, r.TenantID, r.Name)
		if err != nil {
			return err
		}
		if before.Version != r.Version {
			return errImageVersion
		}
		r.Version++
		if _, err = s.pool.Exec(ctx, `
			UPDATE sandbox_images SET spec = $3, status = $4, version = $5, updated_by = $6, sealed_credentials = $7,
				registry_host = $8, updated_at = now(),
				download_error = CASE WHEN status->>'digest' = $4::jsonb->>'digest' THEN download_error ELSE '' END,
				download_failed_at = CASE WHEN status->>'digest' = $4::jsonb->>'digest' THEN download_failed_at END
			WHERE tenant_id = $1 AND name = $2`,
			r.TenantID, r.Name, r.Spec, r.Status, r.Version, r.UpdatedBy, r.SealedCredentials, r.RegistryHost); err != nil {
			return fmt.Errorf("update sandbox image: %w", err)
		}
		changed := events.Changed(newSandboxImagePayload(before), newSandboxImagePayload(r))
		if rotated {
			changed = append(changed, changedCredential)
			slices.Sort(changed)
		}
		if len(changed) == 0 {
			return nil
		}
		return events.Publish(ctx, s.pool, sandboxImageEvent(events.SandboxImageUpdated, r, changed))
	})
	return r, err
}

// DeleteConsole deletes the image of the console unless an environment of the tenant uses it. The row lock keeps an
// environment from taking the image meanwhile: its write locks the row too.
func (s *SandboxImageStore) DeleteConsole(ctx context.Context, tenantID, name string) error {
	return storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		before, err := s.lockConsole(ctx, tenantID, name)
		if err != nil {
			return err
		}
		rows, err := s.pool.Query(ctx, `SELECT name FROM environments WHERE tenant_id = $1 AND sandbox_image = $2 ORDER BY name`, tenantID, name)
		if err != nil {
			return fmt.Errorf("query the environments of a sandbox image: %w", err)
		}
		used, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return fmt.Errorf("scan the environments of a sandbox image: %w", err)
		}
		if len(used) > 0 {
			return &imageInUseError{Environments: used}
		}
		if _, err = s.pool.Exec(ctx, `DELETE FROM sandbox_images WHERE tenant_id = $1 AND name = $2`, tenantID, name); err != nil {
			return fmt.Errorf("delete sandbox image: %w", err)
		}
		return events.Publish(ctx, s.pool, sandboxImageEvent(events.SandboxImageDeleted, before, nil))
	})
}

// SetDownload records why the last download of an image of the console failed, or clears it with "". It does not
// change the version: the person did not change the image. A replaced reference keeps its own state.
func (s *SandboxImageStore) SetDownload(ctx context.Context, tenantID, name, digest, problem string) error {
	if _, err := s.pool.Exec(ctx, `
		UPDATE sandbox_images SET download_error = $4::text,
			download_failed_at = CASE WHEN $4::text = '' THEN NULL ELSE now() END
		WHERE tenant_id = $1 AND name = $2 AND origin = 'console' AND status->>'digest' = $3`,
		tenantID, name, digest, problem); err != nil {
		return fmt.Errorf("record the download of a sandbox image: %w", err)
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
