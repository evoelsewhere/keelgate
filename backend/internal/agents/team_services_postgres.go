package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// TeamServiceStore keeps the services of the tenants' own.
type TeamServiceStore struct {
	pool *storage.Pool
}

var _ teamServiceStore = (*TeamServiceStore)(nil)

// NewTeamServiceStore creates a store backed by the given pool.
func NewTeamServiceStore(pool *storage.Pool) *TeamServiceStore { return &TeamServiceStore{pool: pool} }

const teamServiceColumns = `tenant_id, name, spec, digest, version, created_by, updated_by, sealed_credentials,
	registry_host, download_error, download_failed_at`

func scanTeamService(row pgx.CollectableRow) (TeamServiceRecord, error) {
	var r TeamServiceRecord
	err := row.Scan(&r.TenantID, &r.Name, &r.Spec, &r.Digest, &r.Version, &r.CreatedBy, &r.UpdatedBy, &r.SealedCredentials,
		&r.RegistryHost, &r.DownloadError, &r.DownloadFailedAt)
	return r, err
}

// GetTeamService returns the tenant's service, or nil when it has none of that name.
func (s *TeamServiceStore) GetTeamService(ctx context.Context, tenantID, name string) (*TeamServiceRecord, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+teamServiceColumns+` FROM team_services WHERE tenant_id = $1 AND name = $2`, tenantID, name)
	if err != nil {
		return nil, fmt.Errorf("query service: %w", err)
	}
	r, err := pgx.CollectExactlyOneRow(rows, scanTeamService)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scan service: %w", err)
	}
	return &r, nil
}

// ListTeamServices returns the tenant's services by name.
func (s *TeamServiceStore) ListTeamServices(ctx context.Context, tenantID string) ([]TeamServiceRecord, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+teamServiceColumns+` FROM team_services WHERE tenant_id = $1 ORDER BY name`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("query services: %w", err)
	}
	recs, err := pgx.CollectRows(rows, scanTeamService)
	if err != nil {
		return nil, fmt.Errorf("scan services: %w", err)
	}
	return recs, nil
}

// InsertTeamService adds a service and records its creation. A held name is errServiceNameTaken.
func (s *TeamServiceStore) InsertTeamService(ctx context.Context, r TeamServiceRecord) error {
	return storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		_, err := s.pool.Exec(ctx, `
			INSERT INTO team_services (tenant_id, name, spec, digest, version, created_by, updated_by, sealed_credentials, registry_host)
			VALUES ($1, $2, $3, $4, 1, $5, $5, $6, $7)`,
			r.TenantID, r.Name, r.Spec, r.Digest, r.CreatedBy, r.SealedCredentials, r.RegistryHost)
		if isUniqueViolation(err) {
			return errServiceNameTaken
		}
		if err != nil {
			return fmt.Errorf("insert service: %w", err)
		}
		return events.Publish(ctx, s.pool, sandboxServiceEvent(events.SandboxServiceCreated, r, nil))
	})
}

// lock reads the service under a row lock of the transaction in ctx.
func (s *TeamServiceStore) lock(ctx context.Context, tenantID, name string) (TeamServiceRecord, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+teamServiceColumns+` FROM team_services WHERE tenant_id = $1 AND name = $2 FOR UPDATE`, tenantID, name)
	if err != nil {
		return TeamServiceRecord{}, fmt.Errorf("lock service: %w", err)
	}
	r, err := pgx.CollectExactlyOneRow(rows, scanTeamService)
	if errors.Is(err, pgx.ErrNoRows) {
		return TeamServiceRecord{}, ErrNotFound
	}
	if err != nil {
		return TeamServiceRecord{}, fmt.Errorf("scan service: %w", err)
	}
	return r, nil
}

// UpdateTeamService writes r over the service of its tenant and name when that is still at r.Version, and returns it
// at its new version. A write that changes nothing records no event. rotated reports new credentials.
func (s *TeamServiceStore) UpdateTeamService(ctx context.Context, r TeamServiceRecord, rotated bool) (TeamServiceRecord, error) {
	err := storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		before, err := s.lock(ctx, r.TenantID, r.Name)
		if err != nil {
			return err
		}
		if before.Version != r.Version {
			return errServiceVersion
		}
		changed := events.Changed(newSandboxServicePayload(before), newSandboxServicePayload(r))
		changed = append(changed, events.Changed(before.Spec, r.Spec)...)
		if rotated {
			changed = append(changed, changedCredential)
		}
		slices.Sort(changed)
		changed = slices.Compact(changed)
		if len(changed) == 0 {
			return nil
		}
		r.Version++
		if _, err = s.pool.Exec(ctx, `
			UPDATE team_services SET spec = $3, digest = $4, version = $5, updated_by = $6, sealed_credentials = $7,
				registry_host = $8, updated_at = now(),
				download_error = CASE WHEN digest = $4 THEN download_error ELSE '' END,
				download_failed_at = CASE WHEN digest = $4 THEN download_failed_at END
			WHERE tenant_id = $1 AND name = $2`,
			r.TenantID, r.Name, r.Spec, r.Digest, r.Version, r.UpdatedBy, r.SealedCredentials, r.RegistryHost); err != nil {
			return fmt.Errorf("update service: %w", err)
		}
		return events.Publish(ctx, s.pool, sandboxServiceEvent(events.SandboxServiceUpdated, r, changed))
	})
	return r, err
}

// DeleteTeamService deletes the service unless an environment of the tenant names it. The row lock keeps an
// environment from taking the service meanwhile: its write locks the row too.
func (s *TeamServiceStore) DeleteTeamService(ctx context.Context, tenantID, name string) error {
	return storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		before, err := s.lock(ctx, tenantID, name)
		if err != nil {
			return err
		}
		used, err := serviceUsers(ctx, s.pool, tenantID, name)
		if err != nil {
			return err
		}
		if len(used) > 0 {
			return &serviceInUseError{Environments: used}
		}
		if _, err = s.pool.Exec(ctx, `DELETE FROM team_services WHERE tenant_id = $1 AND name = $2`, tenantID, name); err != nil {
			return fmt.Errorf("delete service: %w", err)
		}
		return events.Publish(ctx, s.pool, sandboxServiceEvent(events.SandboxServiceDeleted, before, nil))
	})
}

// serviceUsers names the environments of the tenant that name the service.
func serviceUsers(ctx context.Context, pool *storage.Pool, tenantID, name string) ([]string, error) {
	rows, err := pool.Query(ctx, `SELECT name FROM environments
		WHERE tenant_id = $1 AND software @> jsonb_build_array(jsonb_build_object('name', 'custom/' || $2::text)) ORDER BY name`, tenantID, name)
	if err != nil {
		return nil, fmt.Errorf("query the environments of a service: %w", err)
	}
	used, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("scan the environments of a service: %w", err)
	}
	return used, nil
}

// SetServiceDownload records why the last download of a service's image failed, or clears it with "". It does not
// change the version: the person did not change the service.
func (s *TeamServiceStore) SetServiceDownload(ctx context.Context, tenantID, name, digest, problem string) error {
	if _, err := s.pool.Exec(ctx, `
		UPDATE team_services SET download_error = $4::text,
			download_failed_at = CASE WHEN $4::text = '' THEN NULL ELSE now() END
		WHERE tenant_id = $1 AND name = $2 AND digest = $3`, tenantID, name, digest, problem); err != nil {
		return fmt.Errorf("record the download of a service: %w", err)
	}
	return nil
}
