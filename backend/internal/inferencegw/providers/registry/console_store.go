package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// Actor is the person who makes a change in the console.
type Actor struct {
	ID string
	// TenantID is where the event of the change is recorded. Providers belong
	// to the platform, so it is the tenant of the person.
	TenantID string
}

// The writes of console rows. Each records its event in its transaction.

// Create inserts a console row. A name any row holds returns
// inferencegw.ErrProviderExists.
func (s *PostgresStore) Create(ctx context.Context, actor Actor, st Stored) (Stored, error) {
	spec, err := json.Marshal(st.Provider.Spec)
	if err != nil {
		return Stored{}, fmt.Errorf("encode the spec of inference provider %q: %w", st.Provider.Name, err)
	}
	var out Stored
	err = storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		out, err = scanStored(s.pool.QueryRow(ctx, `
			INSERT INTO inference_providers (name, provider_type, spec, resource_uid, generation, source, preset,
				enabled, sealed_api_key, credential_updated_at, created_by, updated_by)
			VALUES ($1, $2, $3, $4, 1, 'api', $5, $6, $7, CASE WHEN $7 <> '' THEN now() END, $8, $8)
			ON CONFLICT (name) DO NOTHING
			RETURNING `+providerColumns,
			st.Provider.Name, string(st.Provider.Spec.Type), spec, st.UID, st.Preset, st.Enabled, st.SealedAPIKey, actor.ID))
		if errors.Is(err, pgx.ErrNoRows) {
			return inferencegw.ErrProviderExists
		}
		if err != nil {
			return err
		}
		return events.Publish(ctx, s.pool, providerEvent(events.ProviderCreated, actor, out, nil))
	})
	if err != nil {
		return Stored{}, err
	}
	return out, nil
}

// Change is what an Update writes.
type Change struct {
	Spec    ip.Spec
	Enabled bool
	// SealedAPIKey is a new key. Empty keeps the stored one.
	SealedAPIKey string
}

// Update locks the console row of name, lets decide say what it becomes and
// writes it. version, when not zero, must be the row's. A change that changes
// nothing writes nothing and records no event.
func (s *PostgresStore) Update(ctx context.Context, actor Actor, name string, version int64, decide func(Stored) (Change, error)) (Stored, error) {
	var out Stored
	err := storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		before, err := s.lockConsoleRow(ctx, name)
		if err != nil {
			return err
		}
		if version != 0 && version != before.Generation {
			return inferencegw.ErrProviderVersion
		}
		change, err := decide(before)
		if err != nil {
			return err
		}
		after := before
		after.Provider.Spec, after.Enabled = change.Spec, change.Enabled
		if change.SealedAPIKey == "" && unchanged(before, after) {
			out = before
			return nil
		}
		spec, err := json.Marshal(change.Spec)
		if err != nil {
			return fmt.Errorf("encode the spec of inference provider %q: %w", name, err)
		}
		// The status is cleared: the next build writes it afresh.
		out, err = scanStored(s.pool.QueryRow(ctx, `
			UPDATE inference_providers SET spec = $2, enabled = $3,
				sealed_api_key = CASE WHEN $4 <> '' THEN $4 ELSE sealed_api_key END,
				credential_updated_at = CASE WHEN $4 <> '' THEN now() ELSE credential_updated_at END,
				generation = generation + 1, phase = '', status_reason = '', status_message = '',
				updated_by = $5, updated_at = now()
			WHERE name = $1
			RETURNING `+providerColumns,
			name, spec, change.Enabled, change.SealedAPIKey, actor.ID))
		if err != nil {
			return err
		}
		changed := changedFields(before, out)
		return events.Publish(ctx, s.pool, providerEvent(events.ProviderUpdated, actor, out, changed))
	})
	if err != nil {
		return Stored{}, err
	}
	return out, nil
}

// unchanged reports whether after says nothing before does not. It reads the
// whole spec, since the event payload leaves out the header values.
func unchanged(before, after Stored) bool {
	a, errA := json.Marshal(before.Provider.Spec)
	b, errB := json.Marshal(after.Provider.Spec)
	return errA == nil && errB == nil && sameSpec(a, b) && before.Enabled == after.Enabled
}

// changedFields names the fields of the event payload a change touched. A new
// header value shows as a change of header_names, which holds no value.
func changedFields(before, after Stored) []string {
	changed := events.Changed(providerEntity(before), providerEntity(after))
	if !maps.Equal(headersOf(before), headersOf(after)) && !slices.Contains(changed, "header_names") {
		changed = append(changed, "header_names")
		slices.Sort(changed)
	}
	return changed
}

func headersOf(st Stored) map[string]string {
	if c := st.Provider.Spec.Compatible; c != nil {
		return headerMap(c.Headers)
	}
	return nil
}

// Remove deletes the console row of name, unless a virtual model routes to it,
// declared or not, enabled or not.
func (s *PostgresStore) Remove(ctx context.Context, actor Actor, name string) error {
	return storage.WithTransaction(ctx, s.pool, func(ctx context.Context, _ pgx.Tx) error {
		before, err := s.lockConsoleRow(ctx, name)
		if err != nil {
			return err
		}
		models, err := s.routedModels(ctx, before.Provider.ProviderName())
		if err != nil {
			return err
		}
		if len(models) > 0 {
			return &inferencegw.ProviderInUseError{VirtualModels: models}
		}
		if _, err := s.pool.Exec(ctx, `DELETE FROM inference_providers WHERE name = $1`, name); err != nil {
			return fmt.Errorf("delete inference provider %q: %w", name, err)
		}
		return events.Publish(ctx, s.pool, providerEvent(events.ProviderDeleted, actor, before, nil))
	})
}

// lockConsoleRow reads the row of name for a write of the context transaction.
// A declared row returns declarative.ErrManagedByResource.
func (s *PostgresStore) lockConsoleRow(ctx context.Context, name string) (Stored, error) {
	st, err := scanStored(s.pool.QueryRow(ctx, `SELECT `+providerColumns+` FROM inference_providers WHERE name = $1 FOR UPDATE`, name))
	if errors.Is(err, pgx.ErrNoRows) {
		return Stored{}, inferencegw.ErrProviderNotFound
	}
	if err != nil {
		return Stored{}, err
	}
	if !st.fromConsole() {
		return Stored{}, declarative.ErrManagedByResource
	}
	return st, nil
}

// Get returns the row of name, or inferencegw.ErrProviderNotFound.
func (s *PostgresStore) Get(ctx context.Context, name string) (Stored, error) {
	st, err := scanStored(s.pool.QueryRow(ctx, `SELECT `+providerColumns+` FROM inference_providers WHERE name = $1`, name))
	if errors.Is(err, pgx.ErrNoRows) {
		return Stored{}, inferencegw.ErrProviderNotFound
	}
	return st, err
}

// routedModels lists, as family/name, the virtual models with a route to provider.
func (s *PostgresStore) routedModels(ctx context.Context, provider string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT vm.family || '/' || vm.name
		FROM virtual_model_routes rt JOIN virtual_models vm ON vm.id = rt.virtual_model_id
		WHERE rt.provider = $1 ORDER BY 1`, provider)
	if err != nil {
		return nil, fmt.Errorf("list the virtual models of %s: %w", provider, err)
	}
	models, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("list the virtual models of %s: %w", provider, err)
	}
	return models, nil
}

func providerEvent(t events.Type, actor Actor, st Stored, changed []string) events.Event {
	return events.Event{Type: t, Tenant: actor.TenantID, Subject: "providers/" + st.Provider.Name,
		Entity: providerEntity(st), Changed: changed, Version: st.Generation}
}

// providerEntity is the event payload of a console row. It has no credential.
func providerEntity(st Stored) events.InferenceProviderPayload {
	p := events.InferenceProviderPayload{
		Name: st.Provider.Name, DisplayName: st.Provider.Spec.DisplayName, Preset: st.Preset,
		APIs: []string{}, Models: append([]string{}, st.Provider.Spec.Models...), Enabled: st.Enabled,
		CredentialUpdatedAt: st.CredentialUpdatedAt,
	}
	if c := st.Provider.Spec.Compatible; c != nil {
		p.BaseURL = c.BaseURL
		p.DecisionModels = append([]string(nil), c.DecisionModels...)
		for _, a := range c.APIs {
			p.APIs = append(p.APIs, string(a))
		}
		slices.Sort(p.APIs)
		for _, h := range c.Headers {
			p.HeaderNames = append(p.HeaderNames, h.Name)
		}
	}
	if b := st.Provider.Spec.Bedrock; b != nil {
		p.Region, p.AssumeRoleARN, p.ExternalID = b.Region, b.AssumeRoleARN, b.ExternalID
	}
	if v := st.Provider.Spec.VertexAI; v != nil {
		p.ProjectID, p.Location, p.AnthropicLocation = v.ProjectID, v.Location, v.AnthropicLocation
	}
	if a := st.Provider.Spec.Azure; a != nil {
		p.BaseURL, p.AnthropicEndpoint, p.APIVersion = a.Endpoint, a.AnthropicEndpoint, a.APIVersion
	}
	return p
}
