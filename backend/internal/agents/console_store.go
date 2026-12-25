package agents

import (
	"cmp"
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
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// The rows of the resources created in the console and of the setups that are
// not finished.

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

// consoleApp is what a setup or an integration knows of its outside account: the
// GitHub App, or what the check of another provider's form answered. It has no
// credential.
type consoleApp struct {
	AppID     int64  `json:"app_id"`
	Slug      string `json:"slug"`
	Owner     string `json:"owner"`
	OwnerType string `json:"owner_type"`
	ClientID  string `json:"client_id"`

	// Account is the Slack team id, GitLab group path, Plane workspace slug or Atlassian site.
	Account     string `json:"account,omitempty"`
	AccountName string `json:"account_name,omitempty"`
	CloudID     string `json:"cloud_id,omitempty"`
	// Address is the origin of a self-hosted system.
	Address string `json:"address,omitempty"`
	// CommentAccount is the login of the GitHub account whose token posts comments, or "".
	CommentAccount string `json:"comment_account,omitempty"`
	// Warnings are what the last check of the token found missing.
	Warnings []integrations.CheckWarning `json:"warnings,omitempty"`
}

// label is the account's name, which is the display name when none is typed.
func (a consoleApp) label() string { return cmp.Or(a.AccountName, a.Account, a.Owner) }

// integrationSetup is one row of integration_setups.
type integrationSetup struct {
	ID, TenantID, PrincipalID string
	Provider                  string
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

// ListResources returns the tenant's console resources of kind by name.
func (s *ConsoleStore) ListResources(ctx context.Context, tenantID, kind string) ([]consoleResource, error) {
	return s.resources(ctx, `WHERE tenant_id = $1 AND kind = $2 ORDER BY name`, tenantID, kind)
}

// TenantResources returns every console resource of the tenant.
func (s *ConsoleStore) TenantResources(ctx context.Context, tenantID string) ([]consoleResource, error) {
	return s.resources(ctx, `WHERE tenant_id = $1 ORDER BY kind, name`, tenantID)
}

// ResourcesOfKind returns the console resources of kind of every tenant.
func (s *ConsoleStore) ResourcesOfKind(ctx context.Context, kind string) ([]consoleResource, error) {
	return s.resources(ctx, `WHERE kind = $1 ORDER BY tenant_id, name`, kind)
}

// GetResource returns the tenant's console resource of kind and name, or ErrResourceNotFound.
func (s *ConsoleStore) GetResource(ctx context.Context, tenantID, kind, name string) (consoleResource, error) {
	return s.resourceRow(ctx, `name = $3`, tenantID, kind, name)
}

func (s *ConsoleStore) resourceRow(ctx context.Context, cond, tenantID, kind, value string) (consoleResource, error) {
	r, err := scanResource(s.pool.QueryRow(ctx,
		`SELECT `+resourceColumns+` FROM console_resources WHERE tenant_id = $1 AND kind = $2 AND `+cond,
		tenantID, kind, value))
	if errors.Is(err, pgx.ErrNoRows) {
		return consoleResource{}, ErrResourceNotFound
	}
	if err != nil {
		return consoleResource{}, fmt.Errorf("read console resource: %w", err)
	}
	return r, nil
}

// ListIntegrations returns the tenant's console integrations by name.
func (s *ConsoleStore) ListIntegrations(ctx context.Context, tenantID string) ([]consoleResource, error) {
	return s.ListResources(ctx, tenantID, v1.KindIntegration)
}

// GetIntegration returns the tenant's console integration of name, or ErrIntegrationNotFound.
func (s *ConsoleStore) GetIntegration(ctx context.Context, tenantID, name string) (consoleResource, error) {
	r, err := s.GetResource(ctx, tenantID, v1.KindIntegration, name)
	return r, integrationError(err)
}

// IntegrationByID returns the tenant's console integration with id, or ErrIntegrationNotFound.
func (s *ConsoleStore) IntegrationByID(ctx context.Context, tenantID, id string) (consoleResource, error) {
	r, err := s.resourceRow(ctx, `id = $3`, tenantID, v1.KindIntegration, id)
	return r, integrationError(err)
}

// integrationError names the errors of a resource as the integration routes do.
func integrationError(err error) error {
	switch {
	case errors.Is(err, ErrResourceNotFound):
		return ErrIntegrationNotFound
	case errors.Is(err, ErrResourceVersion):
		return ErrIntegrationVersion
	}
	return err
}

// lockTenant serializes the writes of one tenant's console resources until the
// transaction ends, so that a check of names, hosts and users holds. A save of
// an agent or environment shares the lock (lockAttachments).
func (s *ConsoleStore) lockTenant(ctx context.Context, tenantID string) error {
	if _, err := s.pool.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, consoleLockKey(tenantID)); err != nil {
		return fmt.Errorf("lock the console resources of the tenant: %w", err)
	}
	return nil
}

func consoleLockKey(tenantID string) string { return "console-items/" + tenantID }

// CreateResource inserts what build makes, in one transaction with its event.
// build runs under the tenant's lock and reads what the new resource must not
// clash with. A client id is unique in the install, so the creates of OAuth
// clients are serialized across tenants too.
func (s *ConsoleStore) CreateResource(ctx context.Context, tenantID, kind string,
	build func(ctx context.Context) (consoleResource, error),
) (consoleResource, error) {
	var out consoleResource
	err := storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		if err := s.lockTenant(ctx, tenantID); err != nil {
			return err
		}
		if kind == v1.KindOAuthClient {
			if _, err := s.pool.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('console-oauth-clients', 0))`); err != nil {
				return fmt.Errorf("lock the oauth clients: %w", err)
			}
		}
		r, err := build(ctx)
		if err != nil {
			return err
		}
		out, err = s.insert(ctx, r)
		return err
	})
	if err != nil {
		return consoleResource{}, err
	}
	return out, nil
}

// insert stores a new row and records its event. The caller holds a transaction.
func (s *ConsoleStore) insert(ctx context.Context, r consoleResource) (consoleResource, error) {
	details, sealed, err := encodeResource(r)
	if err != nil {
		return consoleResource{}, err
	}
	out, err := scanResource(s.pool.QueryRow(ctx, `
		INSERT INTO console_resources (id, tenant_id, kind, name, spec, details, sealed_credentials,
			credential_updated_at, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now(), $8, $8)
		RETURNING `+resourceColumns,
		r.ID, r.TenantID, r.Kind, r.Name, []byte(r.Spec), details, sealed, r.CreatedBy))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return consoleResource{}, errResourceNameTaken
	}
	if err != nil {
		return consoleResource{}, fmt.Errorf("insert console resource: %w", err)
	}
	return out, events.Publish(ctx, s.pool, resourceEvent(changeCreated, out, nil))
}

// UpdateResource locks the row of name and writes what decide makes of it.
// decide also names the changed fields; none writes nothing and records no
// event. version must be the row's.
func (s *ConsoleStore) UpdateResource(ctx context.Context, tenantID, kind, name string, version int64,
	decide func(ctx context.Context, before consoleResource) (consoleResource, []string, error),
) (consoleResource, error) {
	var out consoleResource
	err := storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		if err := s.lockTenant(ctx, tenantID); err != nil {
			return err
		}
		before, err := s.resourceRow(ctx, `name = $3 FOR UPDATE`, tenantID, kind, name)
		if err != nil {
			return err
		}
		if version != before.Version {
			return ErrResourceVersion
		}
		after, changed, err := decide(ctx, before)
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
			return fmt.Errorf("update console resource: %w", err)
		}
		if kind == v1.KindIntegration && slices.Contains(changed, changedCredential) {
			if err := checkAgainSoon(ctx, s.pool, out); err != nil {
				return err
			}
		}
		return events.Publish(ctx, s.pool, resourceEvent(changeUpdated, out, changed))
	})
	if err != nil {
		return consoleResource{}, err
	}
	return out, nil
}

// DeleteResource deletes the row of name and its credentials. A connection or
// MCP server that a live agent uses stays, with an *inUseError: the check and
// the delete hold the tenant's lock and the rows of the agents.
func (s *ConsoleStore) DeleteResource(ctx context.Context, tenantID, kind, name string) error {
	return storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		if err := s.lockTenant(ctx, tenantID); err != nil {
			return err
		}
		before, err := s.resourceRow(ctx, `name = $3 FOR UPDATE`, tenantID, kind, name)
		if err != nil {
			return err
		}
		users, err := s.agentsUsing(ctx, tenantID, kind, name)
		if err != nil {
			return err
		}
		if len(users) > 0 {
			return &inUseError{Agents: users}
		}
		if _, err = s.pool.Exec(ctx, `DELETE FROM console_resources WHERE id = $1`, before.ID); err != nil {
			return fmt.Errorf("delete console resource: %w", err)
		}
		return events.Publish(ctx, s.pool, resourceEvent(changeDeleted, before, nil))
	})
}

const setupColumns = `id::text, tenant_id, principal_id, provider, name, organization, state_hash, app, sealed_credentials, expires_at, created_at`

func scanSetup(row pgx.Row) (integrationSetup, error) {
	var st integrationSetup
	var app, sealed []byte
	err := row.Scan(&st.ID, &st.TenantID, &st.PrincipalID, &st.Provider, &st.Name, &st.Organization, &st.StateHash, &app, &sealed, &st.ExpiresAt, &st.CreatedAt)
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
		INSERT INTO integration_setups (id, tenant_id, principal_id, name, organization, state_hash, expires_at, provider)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (tenant_id, name) DO NOTHING
		RETURNING `+setupColumns,
		st.ID, st.TenantID, st.PrincipalID, st.Name, st.Organization, st.StateHash, st.ExpiresAt, st.Provider))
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
		if err := s.lockTenant(ctx, tenantID); err != nil {
			return err
		}
		st, err := scanSetup(s.pool.QueryRow(ctx, `SELECT `+setupColumns+` FROM integration_setups
			WHERE tenant_id = $1 AND id = $2 AND expires_at > now() FOR UPDATE`, tenantID, id))
		if err != nil {
			return err
		}
		others, err := s.TenantResources(ctx, tenantID)
		if err != nil {
			return err
		}
		r, err := build(ctx, st, others)
		if err != nil {
			return err
		}
		if out, err = s.insert(ctx, r); err != nil {
			return err
		}
		if _, err = s.pool.Exec(ctx, `DELETE FROM integration_setups WHERE id = $1`, id); err != nil {
			return fmt.Errorf("delete integration setup %s: %w", id, err)
		}
		return nil
	})
	if err != nil {
		return consoleResource{}, err
	}
	return out, nil
}

// UpdateIntegration is UpdateResource for a console integration.
func (s *ConsoleStore) UpdateIntegration(ctx context.Context, tenantID, name string, version int64,
	decide func(consoleResource) (consoleResource, []string, error),
) (consoleResource, error) {
	out, err := s.UpdateResource(ctx, tenantID, v1.KindIntegration, name, version,
		func(_ context.Context, before consoleResource) (consoleResource, []string, error) {
			return decide(before)
		})
	return out, integrationError(err)
}

// DeleteIntegration deletes the row of name and its credentials.
func (s *ConsoleStore) DeleteIntegration(ctx context.Context, tenantID, name string) error {
	return integrationError(s.DeleteResource(ctx, tenantID, v1.KindIntegration, name))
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

// The changes a console resource records an event for.
const (
	changeCreated = iota
	changeUpdated
	changeDeleted
)

// resourceEventTypes are the types of the three changes of each kind, and the
// prefix of the event's subject.
var resourceEventTypes = map[string]struct {
	subject string
	types   [3]events.Type
}{
	v1.KindIntegration: {"integrations", [3]events.Type{events.IntegrationCreated, events.IntegrationUpdated, events.IntegrationDeleted}},
	v1.KindConnection:  {"connections", [3]events.Type{events.ConnectionCreated, events.ConnectionUpdated, events.ConnectionDeleted}},
	v1.KindMCPServer:   {"mcp-servers", [3]events.Type{events.MCPServerCreated, events.MCPServerUpdated, events.MCPServerDeleted}},
	v1.KindOAuthClient: {"oauth-clients", [3]events.Type{events.OAuthClientCreated, events.OAuthClientUpdated, events.OAuthClientDeleted}},
}

// resourceEvent is the event of a change of a console resource. Its payload has no credential.
func resourceEvent(change int, r consoleResource, changed []string) events.Event {
	kind := resourceEventTypes[r.Kind]
	// A spec this service wrote always decodes; a payload with empty fields is still an event.
	var entity any
	switch r.Kind {
	case v1.KindIntegration:
		var spec v1.IntegrationSpec
		_ = json.Unmarshal(r.Spec, &spec)
		entity = events.IntegrationPayload{Name: r.Name, Provider: spec.Provider, DisplayName: spec.DisplayName}
	case v1.KindConnection:
		var spec v1.ConnectionSpec
		_ = json.Unmarshal(r.Spec, &spec)
		entity = events.ConnectionPayload{Name: r.Name, Adapter: spec.Adapter, BaseHost: spec.BaseHost, CredentialUpdatedAt: &r.CredentialUpdatedAt}
	case v1.KindMCPServer:
		var spec v1.MCPServerSpec
		_ = json.Unmarshal(r.Spec, &spec)
		entity = events.MCPServerPayload{Name: r.Name, DisplayName: spec.DisplayName, Endpoint: spec.Endpoint, CredentialUpdatedAt: &r.CredentialUpdatedAt}
	case v1.KindOAuthClient:
		var spec v1.OAuthClientSpec
		_ = json.Unmarshal(r.Spec, &spec)
		entity = events.OAuthClientPayload{Name: r.Name, ClientID: spec.ClientID, ClientName: spec.ClientName, RedirectURIs: spec.RedirectURIs}
	}
	return events.Event{Type: kind.types[change], Tenant: r.TenantID, Subject: kind.subject + "/" + r.Name,
		Entity: entity, Changed: changed, Version: r.Version}
}
