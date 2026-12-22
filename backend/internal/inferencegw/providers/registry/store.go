package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// ErrHeldByConsole refuses a declared provider whose name a provider made in
// the console holds.
var ErrHeldByConsole = errors.New("a provider made in the console holds this name")

// Stored is one provider row and the status the gateway recorded for it.
type Stored struct {
	Provider ip.InferenceProvider
	UID      string
	// Generation is the manifest's, or the version of a console row.
	Generation int64
	Repository string

	// Source is inferencegw.ProviderSourceDeclared or ProviderSourceAPI. The
	// fields below it are set on a console row only, except Enabled.
	Source  string
	Preset  string
	Enabled bool
	// SealedAPIKey is the API key sealed for this provider, "" without one.
	SealedAPIKey        string
	CredentialUpdatedAt *time.Time
}

// fromConsole reports whether the row was made in the console.
func (s *Stored) fromConsole() bool { return s.Source == inferencegw.ProviderSourceAPI }

// Store keeps the providers. The gateway reads it to build its connectors, and
// the Applier writes the declared ones.
type Store interface {
	// List returns every provider in name order.
	List(ctx context.Context) ([]Stored, error)
	// Upsert inserts the declared provider or replaces the declared row of its
	// name. It reports whether the spec changed, so an unchanged resync does
	// not rebuild. A console row of the name returns ErrHeldByConsole.
	Upsert(ctx context.Context, s Stored) (changed bool, err error)
	// Delete removes the declared provider. A missing one is not an error, and
	// a console row is left alone. It reports whether a row was removed.
	Delete(ctx context.Context, name string) (bool, error)
	// SetStatus records the outcome of building the connector.
	SetStatus(ctx context.Context, name string, status ip.Status) error
	// Version changes whenever a provider is added, changed or removed. Other
	// gateway replicas poll it to find out they must reload.
	Version(ctx context.Context) (string, error)
}

// PostgresStore is the Store on the gateway's database.
type PostgresStore struct{ pool *storage.Pool }

// NewPostgresStore returns a Store on pool.
func NewPostgresStore(pool *storage.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

var _ Store = (*PostgresStore)(nil)

const providerColumns = `name, spec, resource_uid, generation, repository, phase, status_reason, status_message,
	observed_generation, source, preset, enabled, sealed_api_key, credential_updated_at`

// scanStored reads one row of providerColumns.
func scanStored(row pgx.Row) (Stored, error) {
	var (
		st         Stored
		raw        []byte
		phase      string
		reason, ms string
		observed   int64
	)
	if err := row.Scan(&st.Provider.Name, &raw, &st.UID, &st.Generation, &st.Repository, &phase, &reason, &ms, &observed,
		&st.Source, &st.Preset, &st.Enabled, &st.SealedAPIKey, &st.CredentialUpdatedAt); err != nil {
		return Stored{}, fmt.Errorf("scan inference provider: %w", err)
	}
	if err := json.Unmarshal(raw, &st.Provider.Spec); err != nil {
		return Stored{}, fmt.Errorf("decode the spec of inference provider %q: %w", st.Provider.Name, err)
	}
	st.Provider.Namespace = dv1.SystemNamespace
	st.Provider.Status = statusOf(phase, reason, ms, observed, st.Provider.ProviderName())
	return st, nil
}

// List implements Store.
func (s *PostgresStore) List(ctx context.Context) ([]Stored, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+providerColumns+` FROM inference_providers ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list inference providers: %w", err)
	}
	defer rows.Close()
	var out []Stored
	for rows.Next() {
		st, err := scanStored(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list inference providers: %w", err)
	}
	return out, nil
}

// statusOf rebuilds the status the gateway recorded. A provider the gateway has
// not built yet has an empty phase and no condition.
func statusOf(phase, reason, message string, observed int64, providerName string) ip.Status {
	if phase == "" {
		return ip.Status{}
	}
	cond := dv1.Condition{Type: conditionLoaded, Status: dv1.ConditionTrue, Reason: reason, Message: message, ObservedGeneration: observed}
	if phase != ip.PhaseReady {
		cond.Status = dv1.ConditionFalse
	}
	return ip.Status{Phase: phase, ProviderName: providerName, ObservedGeneration: observed, Conditions: []dv1.Condition{cond}}
}

// Upsert implements Store. A new spec clears the status, so the next build
// writes it afresh.
func (s *PostgresStore) Upsert(ctx context.Context, st Stored) (bool, error) {
	spec, err := json.Marshal(st.Provider.Spec)
	if err != nil {
		return false, fmt.Errorf("encode the spec of inference provider %q: %w", st.Provider.Name, err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin the upsert of inference provider %q: %w", st.Provider.Name, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// The row is locked for the compare, so two applies of one provider queue.
	var oldRaw []byte
	var oldUID, oldSource string
	err = tx.QueryRow(ctx, `SELECT spec, resource_uid, source FROM inference_providers WHERE name = $1 FOR UPDATE`, st.Provider.Name).Scan(&oldRaw, &oldUID, &oldSource)
	exists := !errors.Is(err, pgx.ErrNoRows)
	if err != nil && exists {
		return false, fmt.Errorf("read inference provider %q: %w", st.Provider.Name, err)
	}
	if oldSource == inferencegw.ProviderSourceAPI {
		return false, ErrHeldByConsole
	}
	changed := !exists || oldUID != st.UID || !sameSpec(oldRaw, spec)

	// A console create of the name can commit between the read and this write:
	// the source condition leaves its row alone.
	tag, err := tx.Exec(ctx, `
		INSERT INTO inference_providers (name, provider_type, spec, resource_uid, generation, repository)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (name) DO UPDATE SET provider_type = EXCLUDED.provider_type, spec = EXCLUDED.spec,
			resource_uid = EXCLUDED.resource_uid, generation = EXCLUDED.generation, repository = EXCLUDED.repository,
			phase = CASE WHEN $7 THEN '' ELSE inference_providers.phase END,
			updated_at = CASE WHEN $7 THEN now() ELSE inference_providers.updated_at END
		WHERE inference_providers.source = 'declared'`,
		st.Provider.Name, string(st.Provider.Spec.Type), spec, st.UID, st.Generation, st.Repository, changed)
	if err != nil {
		return false, fmt.Errorf("upsert inference provider %q: %w", st.Provider.Name, err)
	}
	if tag.RowsAffected() == 0 {
		return false, ErrHeldByConsole
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit inference provider %q: %w", st.Provider.Name, err)
	}
	return changed, nil
}

// sameSpec compares two encodings of a spec the way the type reads them, so
// the key order and spacing the database keeps do not count.
func sameSpec(a, b []byte) bool {
	var x, y ip.Spec
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xa, _ := json.Marshal(x)
	yb, _ := json.Marshal(y)
	return bytes.Equal(xa, yb)
}

// Delete implements Store.
func (s *PostgresStore) Delete(ctx context.Context, name string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM inference_providers WHERE name = $1 AND source = 'declared'`, name)
	if err != nil {
		return false, fmt.Errorf("delete inference provider %q: %w", name, err)
	}
	return tag.RowsAffected() > 0, nil
}

// SetStatus implements Store. It writes only a change, and never touches
// updated_at: a status write is not a change of the provider.
func (s *PostgresStore) SetStatus(ctx context.Context, name string, status ip.Status) error {
	var reason, message string
	if c := dv1.FindCondition(status.Conditions, conditionLoaded); c != nil {
		reason, message = c.Reason, c.Message
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE inference_providers SET phase = $2, status_reason = $3, status_message = $4, observed_generation = $5
		WHERE name = $1 AND (phase, status_reason, status_message, observed_generation) IS DISTINCT FROM ($2, $3, $4, $5::bigint)`,
		name, status.Phase, reason, message, status.ObservedGeneration)
	if err != nil {
		return fmt.Errorf("record the status of inference provider %q: %w", name, err)
	}
	return nil
}

// Version implements Store.
func (s *PostgresStore) Version(ctx context.Context) (string, error) {
	// The sum of generations moves on a change whose transaction started before
	// the latest one and committed after it, which max(updated_at) misses.
	var n, generations int64
	var latest *time.Time
	err := s.pool.QueryRow(ctx, `SELECT count(*), COALESCE(sum(generation), 0)::bigint, max(updated_at) FROM inference_providers`).Scan(&n, &generations, &latest)
	if errors.Is(err, pgx.ErrNoRows) {
		return "0", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the inference provider version: %w", err)
	}
	var at int64
	if latest != nil {
		at = latest.UnixNano()
	}
	return fmt.Sprintf("%d/%d@%d", n, generations, at), nil
}
