package registry

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// personClaims are the claims of a signed-in person.
func personClaims(id, tenant string) *token.PlatformClaims {
	claims := &token.PlatformClaims{Keelgate: token.KeelgateClaims{TenantID: tenant, PrincipalType: token.PrincipalTypeHuman}}
	claims.Subject = id
	return claims
}

// consoleRow is a row as the console creates it.
func consoleRow(name, sealed string) Stored {
	row := providerRow(name, "https://one.test/v1")
	row.UID, row.Repository = "console:"+uuid.NewString(), ""
	row.Source, row.Preset, row.Enabled, row.SealedAPIKey = inferencegw.ProviderSourceAPI, inferencegw.PresetCompatible, true, sealed
	return row
}

// outbox returns the types and envelopes of the events of a provider, in order.
func outbox(t *testing.T, pool *pgxpool.Pool, name string) (types []events.Type, envelopes string) {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT type, envelope::text FROM event_outbox WHERE envelope->>'subject' = $1 ORDER BY id`, "providers/"+name)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var typ, envelope string
		if err := rows.Scan(&typ, &envelope); err != nil {
			t.Fatal(err)
		}
		types = append(types, events.Type(typ))
		envelopes += envelope + "\n"
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return types, envelopes
}

func TestPostgres_ConsoleRows(t *testing.T) {
	store, pool := testStore(t)
	actor := Actor{ID: "user-1", TenantID: "tenant-" + uuid.NewString()[:8]}
	ctx := token.WithClaims(context.Background(), personClaims(actor.ID, actor.TenantID))
	name := "test-" + uuid.NewString()[:8]
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM inference_providers WHERE name = $1`, name)
		_, _ = pool.Exec(ctx, `DELETE FROM event_outbox WHERE tenant_id = $1`, actor.TenantID)
	})

	created, err := store.Create(ctx, actor, consoleRow(name, "keelgate-sealed:v1:first"))
	if err != nil {
		t.Fatal(err)
	}
	if created.Generation != 1 || created.CredentialUpdatedAt == nil || created.Source != "api" || !created.Enabled {
		t.Errorf("created = %+v", created)
	}
	if _, err := store.Create(ctx, actor, consoleRow(name, "")); !errors.Is(err, inferencegw.ErrProviderExists) {
		t.Errorf("a second create = %v", err)
	}

	// The declared paths leave the row alone.
	if _, err := store.Upsert(ctx, providerRow(name, "https://declared.test/v1")); !errors.Is(err, ErrHeldByConsole) {
		t.Errorf("a declared upsert over a console row = %v", err)
	}
	if existed, err := store.Delete(ctx, name); err != nil || existed {
		t.Errorf("a declared delete of a console row = %v, %v", existed, err)
	}
	applier := NewApplier(store, nil)
	declared, err := applier.List(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(declared, func(d declarative.Declared) bool { return d.Name == name }) {
		t.Error("a prune would see the console row")
	}
	spec, _ := json.Marshal(providerRow(name, "https://declared.test/v1").Provider.Spec)
	result, err := applier.Apply(ctx, declarative.Item{Name: name, UID: "file-uid", Generation: 1, Spec: spec})
	if err != nil || result.Outcome != declarative.OutcomeNameConflict {
		t.Errorf("apply over a console row = %+v, %v", result, err)
	}

	version, _ := store.Version(ctx)
	keep := func(st Stored) (Change, error) { return Change{Spec: st.Provider.Spec, Enabled: st.Enabled}, nil }
	same, err := store.Update(ctx, actor, name, 1, keep)
	if err != nil || same.Generation != 1 {
		t.Errorf("a change of nothing = %+v, %v", same, err)
	}
	if v, _ := store.Version(ctx); v != version {
		t.Error("a change of nothing moved the version")
	}
	if _, err := store.Update(ctx, actor, name, 7, keep); !errors.Is(err, inferencegw.ErrProviderVersion) {
		t.Errorf("a stale version = %v", err)
	}
	rotated, err := store.Update(ctx, actor, name, 0, func(st Stored) (Change, error) {
		return Change{Spec: st.Provider.Spec, Enabled: false, SealedAPIKey: "keelgate-sealed:v1:second"}, nil
	})
	if err != nil || rotated.Generation != 2 || rotated.Enabled || rotated.SealedAPIKey != "keelgate-sealed:v1:second" ||
		!rotated.CredentialUpdatedAt.After(*created.CredentialUpdatedAt) {
		t.Errorf("rotated = %+v, %v", rotated, err)
	}
	if v, _ := store.Version(ctx); v == version {
		t.Error("a change did not move the version")
	}

	// A virtual model that routes to it, disabled, holds the delete.
	model := uuid.NewString()
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM virtual_models WHERE id = $1`, model) })
	for _, q := range []string{
		`INSERT INTO virtual_models (id, family, name, display_name, strategy, enabled) VALUES ('` + model + `', 'fam', '` + name + `', 'M', 'priority', false)`,
		`INSERT INTO virtual_model_routes (id, virtual_model_id, provider, model_id, enabled) VALUES ('` + uuid.NewString() + `', '` + model + `', 'compatible:` + name + `', 'm', false)`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	var inUse *inferencegw.ProviderInUseError
	if err := store.Remove(ctx, actor, name); !errors.As(err, &inUse) || !slices.Equal(inUse.VirtualModels, []string{"fam/" + name}) {
		t.Errorf("remove a used provider = %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM virtual_models WHERE id = $1`, model); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove(ctx, actor, name); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, name); !errors.Is(err, inferencegw.ErrProviderNotFound) {
		t.Errorf("get a removed provider = %v", err)
	}

	types, envelopes := outbox(t, pool, name)
	want := []events.Type{events.ProviderCreated, events.ProviderUpdated, events.ProviderDeleted}
	if !slices.Equal(types, want) {
		t.Errorf("events = %v, want %v", types, want)
	}
	if strings.Contains(envelopes, "keelgate-sealed") {
		t.Error("an event carries the sealed key")
	}
	for _, field := range []string{`"credential_updated_at"`, `"enabled"`, actor.ID} {
		if !strings.Contains(envelopes, field) {
			t.Errorf("events lack %s: %s", field, envelopes)
		}
	}
}

func TestPostgres_ConsoleWritesRefuseDeclaredRows(t *testing.T) {
	store, pool := testStore(t)
	ctx := context.Background()
	name := "test-" + uuid.NewString()[:8]
	t.Cleanup(func() { _, _ = store.Delete(ctx, name) })
	if _, err := store.Upsert(ctx, providerRow(name, "https://a.test/v1")); err != nil {
		t.Fatal(err)
	}
	actor := Actor{ID: "user-1", TenantID: "tenant-declared"}
	_, err := store.Update(ctx, actor, name, 1, func(Stored) (Change, error) { return Change{Spec: ip.Spec{}}, nil })
	if !errors.Is(err, declarative.ErrManagedByResource) {
		t.Errorf("update = %v", err)
	}
	if err := store.Remove(ctx, actor, name); !errors.Is(err, declarative.ErrManagedByResource) {
		t.Errorf("remove = %v", err)
	}
	if _, err := store.Create(ctx, actor, consoleRow(name, "")); !errors.Is(err, inferencegw.ErrProviderExists) {
		t.Errorf("create over a declared row = %v", err)
	}
	if types, _ := outbox(t, pool, name); len(types) != 0 {
		t.Errorf("events of refused writes: %v", types)
	}
}
