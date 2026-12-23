package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// The rows of the resources created in the console and of the setups that are
// not finished. See docs/adr/2026-12-23-console-setup.md, section 5.

// consoleResource is one row of console_resources.
type consoleResource struct {
	ID, TenantID, Kind, Name string
	Spec                     json.RawMessage
	// Details is what the API of the kind keeps and the spec has no field for.
	Details consoleApp
	// Sealed maps a credential field to its value, sealed for secretbox.ConsoleCredentialPlace.
	Sealed              map[string]string
	Version             int64
	CredentialUpdatedAt time.Time
	CreatedBy           string
	UpdatedBy           string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// consoleApp is the GitHub App of a setup or an integration. It has no credential.
type consoleApp struct {
	AppID     int64  `json:"app_id"`
	Slug      string `json:"slug"`
	Owner     string `json:"owner"`
	OwnerType string `json:"owner_type"`
	ClientID  string `json:"client_id"`
}

// integrationSetup is one row of integration_setups.
type integrationSetup struct {
	ID, TenantID, PrincipalID string
	Name, Organization        string
	StateHash                 string
	// App is nil until the code was exchanged.
	App       *consoleApp
	Sealed    map[string]string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// errSetupNameTaken is a second live setup of one name in a tenant.
var errSetupNameTaken = errors.New("a setup of this name exists")

// errResourceNameTaken is a second console resource of one kind and name.
var errResourceNameTaken = errors.New("a console resource of this name exists")

// ConsoleStore keeps the console resources and integration setups in Postgres.
// Each write of a resource records its event in its transaction.
type ConsoleStore struct{ pool *storage.Pool }

// NewConsoleStore returns the store on pool.
func NewConsoleStore(pool *storage.Pool) *ConsoleStore { return &ConsoleStore{pool: pool} }

const resourceColumns = `id::text, tenant_id, kind, name, spec, details, sealed_credentials, version,
	credential_updated_at, created_by, updated_by, created_at, updated_at`

func scanResource(row pgx.Row) (consoleResource, error) {
	var r consoleResource
	var spec, details, sealed []byte
	if err := row.Scan(&r.ID, &r.TenantID, &r.Kind, &r.Name, &spec, &details, &sealed, &r.Version,
		&r.CredentialUpdatedAt, &r.CreatedBy, &r.UpdatedBy, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return consoleResource{}, err
	}
	r.Spec = spec
	if err := json.Unmarshal(details, &r.Details); err != nil {
		return consoleResource{}, fmt.Errorf("decode the details of console resource %s: %w", r.ID, err)
	}
	if err := json.Unmarshal(sealed, &r.Sealed); err != nil {
		return consoleResource{}, fmt.Errorf("decode the sealed credentials of console resource %s: %w", r.ID, err)
	}
	return r, nil
}

func (s *ConsoleStore) resources(ctx context.Context, where string, args ...any) ([]consoleResource, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+resourceColumns+` FROM console_resources `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("list console resources: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (consoleResource, error) { return scanResource(row) })
	if err != nil {
		return nil, fmt.Errorf("list console resources: %w", err)
	}
	return out, nil
}

// AllResources returns every console resource of every tenant.
func (s *ConsoleStore) AllResources(ctx context.Context) ([]consoleResource, error) {
	return s.resources(ctx, `ORDER BY tenant_id, kind, name`)
}

// ListIntegrations returns the tenant's console integrations by name.
func (s *ConsoleStore) ListIntegrations(ctx context.Context, tenantID string) ([]consoleResource, error) {
	return s.resources(ctx, `WHERE tenant_id = $1 AND kind = $2 ORDER BY name`, tenantID, v1.KindIntegration)
}

// GetIntegration returns the tenant's console integration of name, or ErrIntegrationNotFound.
func (s *ConsoleStore) GetIntegration(ctx context.Context, tenantID, name string) (consoleResource, error) {
	return s.integrationRow(ctx, `name = $3`, tenantID, name)
}

// IntegrationByID returns the tenant's console integration with id, or ErrIntegrationNotFound.
func (s *ConsoleStore) IntegrationByID(ctx context.Context, tenantID, id string) (consoleResource, error) {
	return s.integrationRow(ctx, `id = $3`, tenantID, id)
}

func (s *ConsoleStore) integrationRow(ctx context.Context, cond, tenantID, value string) (consoleResource, error) {
	r, err := scanResource(s.pool.QueryRow(ctx,
		`SELECT `+resourceColumns+` FROM console_resources WHERE tenant_id = $1 AND kind = $2 AND `+cond,
		tenantID, v1.KindIntegration, value))
	if errors.Is(err, pgx.ErrNoRows) {
		return consoleResource{}, ErrIntegrationNotFound
	}
	if err != nil {
		return consoleResource{}, fmt.Errorf("read console integration: %w", err)
	}
	return r, nil
}

const setupColumns = `id::text, tenant_id, principal_id, name, organization, state_hash, app, sealed_credentials, expires_at, created_at`

func scanSetup(row pgx.Row) (integrationSetup, error) {
	var st integrationSetup
	var app, sealed []byte
	err := row.Scan(&st.ID, &st.TenantID, &st.PrincipalID, &st.Name, &st.Organization, &st.StateHash, &app, &sealed, &st.ExpiresAt, &st.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return integrationSetup{}, ErrSetupNotFound
	}
	if err != nil {
		return integrationSetup{}, fmt.Errorf("read integration setup: %w", err)
	}
	if app != nil {
		if err := json.Unmarshal(app, &st.App); err != nil {
			return integrationSetup{}, fmt.Errorf("decode the app of integration setup %s: %w", st.ID, err)
		}
	}
	if sealed != nil {
		if err := json.Unmarshal(sealed, &st.Sealed); err != nil {
			return integrationSetup{}, fmt.Errorf("decode the sealed credentials of integration setup %s: %w", st.ID, err)
		}
	}
	return st, nil
}

// DeleteExpiredSetups deletes the expired setups of tenantID, or of every
// tenant when tenantID is empty, with their credentials.
func (s *ConsoleStore) DeleteExpiredSetups(ctx context.Context, tenantID string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM integration_setups WHERE expires_at <= now() AND ($1 = '' OR tenant_id = $1)`, tenantID); err != nil {
		return fmt.Errorf("delete expired integration setups: %w", err)
	}
	return nil
}

// ListSetups returns the tenant's live setups, oldest first.
func (s *ConsoleStore) ListSetups(ctx context.Context, tenantID string) ([]integrationSetup, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+setupColumns+` FROM integration_setups
		WHERE tenant_id = $1 AND expires_at > now() ORDER BY created_at, id`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list integration setups: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (integrationSetup, error) { return scanSetup(row) })
	if err != nil {
		return nil, fmt.Errorf("list integration setups: %w", err)
	}
	return out, nil
}

// GetSetup returns a live setup of the tenant, or ErrSetupNotFound.
func (s *ConsoleStore) GetSetup(ctx context.Context, tenantID, id string) (integrationSetup, error) {
	return scanSetup(s.pool.QueryRow(ctx, `SELECT `+setupColumns+` FROM integration_setups
		WHERE tenant_id = $1 AND id = $2 AND expires_at > now()`, tenantID, id))
}

// InsertSetup stores a new setup. A name a setup of the tenant holds returns errSetupNameTaken.
func (s *ConsoleStore) InsertSetup(ctx context.Context, st integrationSetup) (integrationSetup, error) {
	out, err := scanSetup(s.pool.QueryRow(ctx, `
		INSERT INTO integration_setups (id, tenant_id, principal_id, name, organization, state_hash, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (tenant_id, name) DO NOTHING
		RETURNING `+setupColumns,
		st.ID, st.TenantID, st.PrincipalID, st.Name, st.Organization, st.StateHash, st.ExpiresAt))
	if errors.Is(err, ErrSetupNotFound) {
		return integrationSetup{}, errSetupNameTaken
	}
	return out, err
}

// ClaimSetup marks the state of a setup used, in one statement, so that of two
// calls with one state only one gets the setup.
func (s *ConsoleStore) ClaimSetup(ctx context.Context, stateHash, tenantID, principalID string) (integrationSetup, error) {
	if stateHash == "" {
		return integrationSetup{}, ErrSetupNotFound
	}
	return scanSetup(s.pool.QueryRow(ctx, `
		UPDATE integration_setups SET state_hash = ''
		WHERE state_hash = $1 AND tenant_id = $2 AND principal_id = $3 AND expires_at > now()
		RETURNING `+setupColumns, stateHash, tenantID, principalID))
}

// CompleteSetup stores the App of a claimed setup and its sealed credentials.
func (s *ConsoleStore) CompleteSetup(ctx context.Context, tenantID, id string, app consoleApp, sealed map[string]string, expires time.Time) error {
	appJSON, err := json.Marshal(app)
	if err != nil {
		return fmt.Errorf("encode the app of integration setup %s: %w", id, err)
	}
	sealedJSON, err := json.Marshal(sealed)
	if err != nil {
		return fmt.Errorf("encode the sealed credentials of integration setup %s: %w", id, err)
	}
	tag, err := s.pool.Exec(ctx, `UPDATE integration_setups SET app = $3, sealed_credentials = $4, expires_at = $5
		WHERE tenant_id = $1 AND id = $2`, tenantID, id, appJSON, sealedJSON, expires)
	if err != nil {
		return fmt.Errorf("complete integration setup %s: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrSetupNotFound
	}
	return nil
}

// DeleteSetup deletes a live setup of the tenant. A setup that has no App yet
// is deleted only for the person who started it.
func (s *ConsoleStore) DeleteSetup(ctx context.Context, tenantID, id, principalID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM integration_setups
		WHERE tenant_id = $1 AND id = $2 AND expires_at > now() AND (app IS NOT NULL OR principal_id = $3)`, tenantID, id, principalID)
	if err != nil {
		return fmt.Errorf("delete integration setup %s: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrSetupNotFound
	}
	return nil
}

// CreateFromSetup turns a setup into a console integration in one
// transaction. The setup row is locked, so that two finishes create one row:
// the second finds no setup. The writes of one tenant's integrations are
// serialized, so that build sees every integration it must not clash with.
func (s *ConsoleStore) CreateFromSetup(ctx context.Context, tenantID, id string,
	build func(ctx context.Context, st integrationSetup, others []consoleResource) (consoleResource, error),
) (consoleResource, error) {
	var out consoleResource
	err := storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		if _, err := s.pool.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "console-integrations/"+tenantID); err != nil {
			return fmt.Errorf("lock the integrations of the tenant: %w", err)
		}
		st, err := scanSetup(s.pool.QueryRow(ctx, `SELECT `+setupColumns+` FROM integration_setups
			WHERE tenant_id = $1 AND id = $2 AND expires_at > now() FOR UPDATE`, tenantID, id))
		if err != nil {
			return err
		}
		others, err := s.ListIntegrations(ctx, tenantID)
		if err != nil {
			return err
		}
		r, err := build(ctx, st, others)
		if err != nil {
			return err
		}
		details, sealed, err := encodeResource(r)
		if err != nil {
			return err
		}
		out, err = scanResource(s.pool.QueryRow(ctx, `
			INSERT INTO console_resources (id, tenant_id, kind, name, spec, details, sealed_credentials,
				credential_updated_at, created_by, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, now(), $8, $8)
			RETURNING `+resourceColumns,
			r.ID, r.TenantID, r.Kind, r.Name, []byte(r.Spec), details, sealed, r.CreatedBy))
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return errResourceNameTaken
		}
		if err != nil {
			return fmt.Errorf("insert console integration: %w", err)
		}
		if _, err = s.pool.Exec(ctx, `DELETE FROM integration_setups WHERE id = $1`, id); err != nil {
			return fmt.Errorf("delete integration setup %s: %w", id, err)
		}
		return events.Publish(ctx, s.pool, integrationEvent(events.IntegrationCreated, out, nil))
	})
	if err != nil {
		return consoleResource{}, err
	}
	return out, nil
}

// UpdateIntegration locks the row of name and writes what decide makes of it.
// decide also names the changed fields; none writes nothing and records no
// event. version must be the row's.
func (s *ConsoleStore) UpdateIntegration(ctx context.Context, tenantID, name string, version int64,
	decide func(consoleResource) (consoleResource, []string, error),
) (consoleResource, error) {
	var out consoleResource
	err := storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		before, err := s.integrationRow(ctx, `name = $3 FOR UPDATE`, tenantID, name)
		if err != nil {
			return err
		}
		if version != before.Version {
			return ErrIntegrationVersion
		}
		after, changed, err := decide(before)
		if err != nil {
			return err
		}
		if len(changed) == 0 {
			out = before
			return nil
		}
		details, sealed, err := encodeResource(after)
		if err != nil {
			return err
		}
		out, err = scanResource(s.pool.QueryRow(ctx, `
			UPDATE console_resources SET spec = $2, details = $3, sealed_credentials = $4, updated_by = $5,
				credential_updated_at = CASE WHEN $6 THEN now() ELSE credential_updated_at END,
				version = version + 1, updated_at = now()
			WHERE id = $1
			RETURNING `+resourceColumns,
			before.ID, []byte(after.Spec), details, sealed, after.UpdatedBy, slices.Contains(changed, changedCredential)))
		if err != nil {
			return fmt.Errorf("update console integration: %w", err)
		}
		return events.Publish(ctx, s.pool, integrationEvent(events.IntegrationUpdated, out, changed))
	})
	if err != nil {
		return consoleResource{}, err
	}
	return out, nil
}

// DeleteIntegration deletes the row of name and its credentials.
func (s *ConsoleStore) DeleteIntegration(ctx context.Context, tenantID, name string) error {
	return storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		before, err := s.integrationRow(ctx, `name = $3 FOR UPDATE`, tenantID, name)
		if err != nil {
			return err
		}
		if _, err = s.pool.Exec(ctx, `DELETE FROM console_resources WHERE id = $1`, before.ID); err != nil {
			return fmt.Errorf("delete console integration: %w", err)
		}
		return events.Publish(ctx, s.pool, integrationEvent(events.IntegrationDeleted, before, nil))
	})
}

func encodeResource(r consoleResource) (details, sealed []byte, err error) {
	if details, err = json.Marshal(r.Details); err != nil {
		return nil, nil, fmt.Errorf("encode the details of console resource %s: %w", r.ID, err)
	}
	if sealed, err = json.Marshal(r.Sealed); err != nil {
		return nil, nil, fmt.Errorf("encode the sealed credentials of console resource %s: %w", r.ID, err)
	}
	return details, sealed, nil
}

// integrationEvent is the event of a change of a console integration. Its payload has no credential.
func integrationEvent(t events.Type, r consoleResource, changed []string) events.Event {
	// A spec this service wrote always decodes; a payload without a display name is still an event.
	var spec v1.IntegrationSpec
	_ = json.Unmarshal(r.Spec, &spec)
	return events.Event{Type: t, Tenant: r.TenantID, Subject: "integrations/" + r.Name,
		Entity:  events.IntegrationPayload{Name: r.Name, Provider: spec.Provider, DisplayName: spec.DisplayName},
		Changed: changed, Version: r.Version}
}
