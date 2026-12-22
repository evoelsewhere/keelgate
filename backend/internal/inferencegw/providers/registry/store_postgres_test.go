package registry

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"

	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
)

// Postgres tests of the provider store. They run only when KEELGATE_TEST_DB_URL
// points at a database with the inference-gateway migrations applied
// (make test-postgres); otherwise they skip.
func testStore(t *testing.T) (*PostgresStore, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("KEELGATE_TEST_DB_URL")
	if dsn == "" {
		t.Skip("set KEELGATE_TEST_DB_URL to run the inference provider Postgres tests")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := pool.Ping(context.Background()); err != nil {
		pool.Close()
		t.Skipf("database unreachable: %v", err)
	}
	t.Cleanup(pool.Close)
	return NewPostgresStore(storage.NewPool(pool)), pool
}

func providerRow(name, baseURL string) Stored {
	return Stored{
		Provider: ip.InferenceProvider{ObjectMeta: dv1.ObjectMeta{Name: name, Namespace: dv1.SystemNamespace}, Spec: ip.Spec{
			Type: ip.TypeCompatible, Compatible: &ip.Compatible{BaseURL: baseURL, APIs: []ip.API{ip.APIChatCompletions}},
		}},
		UID: "uid-" + name, Generation: 1, Repository: "github.com/a/b",
	}
}

func TestPostgres_StoreUpsertListStatusDelete(t *testing.T) {
	store, _ := testStore(t)
	ctx := context.Background()
	name := "test-" + uuid.NewString()[:8]
	t.Cleanup(func() { _, _ = store.Delete(ctx, name) })

	v0, err := store.Version(ctx)
	if err != nil {
		t.Fatal(err)
	}
	row := providerRow(name, "https://one.test/v1")
	if changed, err := store.Upsert(ctx, row); err != nil || !changed {
		t.Fatalf("first upsert = %v, %v", changed, err)
	}
	if v1, _ := store.Version(ctx); v1 == v0 {
		t.Error("the version did not move after an insert")
	}
	if changed, err := store.Upsert(ctx, row); err != nil || changed {
		t.Errorf("an identical upsert = %v, %v, want unchanged", changed, err)
	}

	find := func() *Stored {
		all, err := store.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for i := range all {
			if all[i].Provider.Name == name {
				return &all[i]
			}
		}
		t.Fatalf("provider %s is not listed", name)
		return nil
	}
	got := find()
	if got.UID != row.UID || got.Repository != "github.com/a/b" || got.Provider.Spec.Compatible.BaseURL != "https://one.test/v1" || got.Provider.Status.Phase != "" {
		t.Errorf("listed = %+v", got)
	}

	status := ip.Status{Phase: ip.PhaseReady, ProviderName: "compatible:" + name, ObservedGeneration: 1}
	dv1.SetCondition(&status.Conditions, dv1.Condition{Type: conditionLoaded, Status: dv1.ConditionTrue, Reason: reasonLoaded, Message: "ok", ObservedGeneration: 1})
	if err := store.SetStatus(ctx, name, status); err != nil {
		t.Fatal(err)
	}
	got = find()
	if got.Provider.Status.Phase != ip.PhaseReady || dv1.FindCondition(got.Provider.Status.Conditions, conditionLoaded).Reason != reasonLoaded {
		t.Errorf("status = %+v", got.Provider.Status)
	}
	vStatus, _ := store.Version(ctx)
	if err := store.SetStatus(ctx, name, status); err != nil {
		t.Fatal(err)
	}
	if v, _ := store.Version(ctx); v != vStatus {
		t.Error("a status write moved the version, which would reload every replica")
	}

	// An identical upsert keeps the status; a new spec clears it.
	if _, err := store.Upsert(ctx, row); err != nil {
		t.Fatal(err)
	}
	if find().Provider.Status.Phase != ip.PhaseReady {
		t.Error("an unchanged upsert cleared the status")
	}
	changedRow := providerRow(name, "https://two.test/v1")
	if changed, err := store.Upsert(ctx, changedRow); err != nil || !changed {
		t.Fatalf("a new spec = %v, %v", changed, err)
	}
	if got := find(); got.Provider.Status.Phase != "" || got.Provider.Spec.Compatible.BaseURL != "https://two.test/v1" {
		t.Errorf("after a new spec = %+v", got)
	}

	if existed, err := store.Delete(ctx, name); err != nil || !existed {
		t.Errorf("delete = %v, %v", existed, err)
	}
	if existed, err := store.Delete(ctx, name); err != nil || existed {
		t.Errorf("deleting again = %v, %v", existed, err)
	}
}

func TestPostgres_UIDIsUnique(t *testing.T) {
	store, _ := testStore(t)
	ctx := context.Background()
	a, b := "test-"+uuid.NewString()[:8], "test-"+uuid.NewString()[:8]
	t.Cleanup(func() { _, _ = store.Delete(ctx, a); _, _ = store.Delete(ctx, b) })
	if _, err := store.Upsert(ctx, providerRow(a, "https://a.test/v1")); err != nil {
		t.Fatal(err)
	}
	clash := providerRow(b, "https://b.test/v1")
	clash.UID = "uid-" + a
	if _, err := store.Upsert(ctx, clash); err == nil {
		t.Error("two providers share one resource uid")
	}
}
