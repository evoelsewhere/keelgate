package agents

import (
	"reflect"
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func testConsoleStore(t *testing.T) (*ConsoleStore, *PostgresRepository, string) {
	t.Helper()
	r, tenant := testEnvironmentRepo(t)
	t.Cleanup(func() {
		ctx := context.Background()
		for _, table := range []string{"console_resources", "integration_setups", "event_outbox"} {
			_, _ = r.pool.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id = $1`, tenant)
		}
	})
	return NewConsoleStore(r.pool), r, tenant
}

// A console integration taken through its life on the real tables: no row and
// no event holds a credential, and each change records its event.
func TestPostgres_ConsoleFlowNeverShowsACredential(t *testing.T) {
	store, repo, tenant := testConsoleStore(t)
	h := newConsoleHarness(t, store, tenant)
	seen, keys := runIntegrationFlow(t, h, "flow")
	assertNoCredential(t, "a response, log or span", seen, keys...)

	ctx := context.Background()
	var types []string
	rows, err := repo.pool.Query(ctx, `SELECT type FROM event_outbox WHERE tenant_id = $1 AND type LIKE 'agents.integration.%' ORDER BY id`, tenant)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var typ string
		if err := rows.Scan(&typ); err != nil {
			t.Fatal(err)
		}
		types = append(types, typ)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{"agents.integration.created.v1", "agents.integration.updated.v1", "agents.integration.updated.v1", "agents.integration.deleted.v1"}
	if !slices.Equal(types, want) {
		t.Errorf("events = %v, want %v", types, want)
	}
	var dump string
	if err := repo.pool.QueryRow(ctx, `SELECT
		COALESCE((SELECT string_agg(r::text, '') FROM console_resources r WHERE tenant_id = $1), '') ||
		COALESCE((SELECT string_agg(s::text, '') FROM integration_setups s WHERE tenant_id = $1), '') ||
		COALESCE((SELECT string_agg(e.envelope::text, '') FROM event_outbox e WHERE tenant_id = $1), '')`,
		tenant).Scan(&dump); err != nil {
		t.Fatal(err)
	}
	assertNoCredential(t, "a row or event", dump, keys...)
}

// The statements the setup service relies on: a state is claimed once, a name
// has one setup, an expired setup is gone, and two finishes make one row.
func TestPostgres_ConsoleSetupStore(t *testing.T) {
	store, _, tenant := testConsoleStore(t)
	ctx := context.Background()
	insert := func(name string, ttl time.Duration) integrationSetup {
		t.Helper()
		st, err := store.InsertSetup(ctx, integrationSetup{
			ID: uuid.NewString(), TenantID: tenant, PrincipalID: "ann", Provider: "github", Name: name,
			StateHash: hashState(uuid.NewString()), ExpiresAt: time.Now().Add(ttl),
		})
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	first := insert("github", time.Hour)
	if first.Provider != githubProvider {
		t.Errorf("provider = %q", first.Provider)
	}
	// A form's setup has no state, and two of them do not clash on the empty one.
	for _, name := range []string{"chat", "code"} {
		form := integrationSetup{ID: uuid.NewString(), TenantID: tenant, PrincipalID: "ann", Provider: "slack", Name: name,
			ExpiresAt: time.Now().Add(time.Hour)}
		if st, err := store.InsertSetup(ctx, form); err != nil || st.Provider != "slack" {
			t.Fatalf("insert %s: %+v %v", name, st, err)
		}
		if err := store.DeleteSetup(ctx, tenant, form.ID, "ann"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.InsertSetup(ctx, integrationSetup{ID: uuid.NewString(), TenantID: tenant, PrincipalID: "bob", Provider: "github", Name: "github",
		StateHash: hashState("x"), ExpiresAt: time.Now().Add(time.Hour)}); !errors.Is(err, errSetupNameTaken) {
		t.Errorf("a second setup of the name: %v", err)
	}

	for _, c := range [][3]string{{first.StateHash, "other", "ann"}, {first.StateHash, tenant, "bob"}, {"", tenant, "ann"}} {
		if _, err := store.ClaimSetup(ctx, c[0], c[1], c[2]); !errors.Is(err, ErrSetupNotFound) {
			t.Errorf("claim %v: %v", c, err)
		}
	}
	var wg sync.WaitGroup
	claims := make([]error, 4)
	for i := range claims {
		wg.Go(func() { _, claims[i] = store.ClaimSetup(ctx, first.StateHash, tenant, "ann") })
	}
	wg.Wait()
	won := 0
	for _, err := range claims {
		if err == nil {
			won++
		} else if !errors.Is(err, ErrSetupNotFound) {
			t.Errorf("claim: %v", err)
		}
	}
	if won != 1 {
		t.Errorf("%d claims of one state succeeded, want 1", won)
	}

	expired := insert("old", -time.Minute)
	if _, err := store.GetSetup(ctx, tenant, expired.ID); !errors.Is(err, ErrSetupNotFound) {
		t.Errorf("an expired setup is read: %v", err)
	}
	if err := store.DeleteExpiredSetups(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	if list, err := store.ListSetups(ctx, tenant); err != nil || len(list) != 1 {
		t.Fatalf("setups = %v, %v", list, err)
	}

	if err := store.DeleteSetup(ctx, tenant, first.ID, "bob"); !errors.Is(err, ErrSetupNotFound) {
		t.Errorf("another person cancelled a setup with no app: %v", err)
	}
	app := consoleApp{AppID: 1, Slug: "s", Owner: "acme", OwnerType: ownerOrganization, ClientID: "c"}
	if err := store.CompleteSetup(ctx, tenant, first.ID, app, map[string]string{fieldPrivateKey: "sealed"}, time.Now().Add(installTTL)); err != nil {
		t.Fatal(err)
	}
	build := func(_ context.Context, st integrationSetup, _ []consoleResource) (consoleResource, error) {
		return consoleResource{ID: st.ID, TenantID: tenant, Kind: "Integration", Name: st.Name, Spec: []byte(`{"provider":"github"}`),
			Details: *st.App, Sealed: st.Sealed, CreatedBy: "ann"}, nil
	}
	finishes := make([]error, 4)
	for i := range finishes {
		wg.Go(func() { _, finishes[i] = store.CreateFromSetup(ctx, tenant, first.ID, build) })
	}
	wg.Wait()
	won = 0
	for _, err := range finishes {
		if err == nil {
			won++
		} else if !errors.Is(err, ErrSetupNotFound) {
			t.Errorf("finish: %v", err)
		}
	}
	rows, err := store.ListIntegrations(ctx, tenant)
	if err != nil || won != 1 || len(rows) != 1 || rows[0].Version != 1 || !reflect.DeepEqual(rows[0].Details, app) {
		t.Fatalf("won %d, rows = %+v, %v", won, rows, err)
	}

	// A second row of the name is refused and leaves its setup.
	again := insert("github", time.Hour)
	if err := store.CompleteSetup(ctx, tenant, again.ID, app, map[string]string{}, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateFromSetup(ctx, tenant, again.ID, build); !errors.Is(err, errResourceNameTaken) {
		t.Errorf("a second integration of the name: %v", err)
	}
	if _, err := store.GetSetup(ctx, tenant, again.ID); err != nil {
		t.Errorf("the setup of a refused finish is gone: %v", err)
	}

	same := func(r consoleResource) (consoleResource, []string, error) { return r, nil, nil }
	if _, err := store.UpdateIntegration(ctx, tenant, "github", 2, same); !errors.Is(err, ErrIntegrationVersion) {
		t.Errorf("stale version: %v", err)
	}
	if got, err := store.UpdateIntegration(ctx, tenant, "github", 1, same); err != nil || got.Version != 1 {
		t.Errorf("a change of nothing: %d, %v", got.Version, err)
	}
	rotated, err := store.UpdateIntegration(ctx, tenant, "github", 1, func(r consoleResource) (consoleResource, []string, error) {
		return r, []string{changedCredential}, nil
	})
	if err != nil || rotated.Version != 2 || !rotated.CredentialUpdatedAt.After(rows[0].CredentialUpdatedAt) {
		t.Errorf("rotation: %+v, %v", rotated, err)
	}
	all, err := store.AllResources(ctx)
	if err != nil || !slices.ContainsFunc(all, func(r consoleResource) bool { return r.ID == first.ID }) {
		t.Errorf("all resources: %v", err)
	}
	if err := store.DeleteIntegration(ctx, tenant, "github"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetIntegration(ctx, tenant, "github"); !errors.Is(err, ErrIntegrationNotFound) {
		t.Errorf("deleted: %v", err)
	}
}
