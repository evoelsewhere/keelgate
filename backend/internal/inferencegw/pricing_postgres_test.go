package inferencegw

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// testPricingRepo connects to KEELGATE_TEST_DB_URL and removes the rows a test
// writes under its random provider name.
func testPricingRepo(t *testing.T) (*PostgresPricingCatalogRepository, ProviderName) {
	t.Helper()
	dsn := os.Getenv("KEELGATE_TEST_DB_URL")
	if dsn == "" {
		t.Skip("set KEELGATE_TEST_DB_URL to run pricing catalog Postgres integration tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Skipf("database unreachable: %v", err)
	}
	provider := ProviderName("compatible:test-" + uuid.NewString()[:8])
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM model_pricing WHERE provider = $1`, string(provider))
		pool.Close()
	})
	return NewPostgresPricingCatalogRepository(pool), provider
}

// setTo is a change that sets a price of v.
func setTo(v float64) PriceChange { return PriceChange{Set: true, Value: &v} }

func TestPostgres_SetOverrideCreatesAndUpdatesRow(t *testing.T) {
	repo, provider := testPricingRepo(t)
	ctx := context.Background()
	in, out, newOut := 3.0, 15.0, 12.5

	if err := repo.SetOverride(ctx, provider, "vendor/model", PricingOverrideChange{Input: setTo(in), Output: setTo(out)}); err != nil {
		t.Fatalf("set override with no synced row: %v", err)
	}
	if err := repo.SetOverride(ctx, provider, "vendor/model", PricingOverrideChange{Output: setTo(newOut)}); err != nil {
		t.Fatalf("update override: %v", err)
	}

	entries, err := repo.LoadAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Provider != provider {
			continue
		}
		if e.OverrideInput == nil || *e.OverrideInput != in {
			t.Errorf("input override = %v, want %v kept", e.OverrideInput, in)
		}
		if e.OverrideOutput == nil || *e.OverrideOutput != newOut {
			t.Errorf("output override = %v, want %v", e.OverrideOutput, newOut)
		}
		if e.LastSyncedAt.Year() != 1970 {
			t.Errorf("last_synced_at = %v, want the epoch for an override-only row", e.LastSyncedAt)
		}
		return
	}
	t.Fatal("override-only row not found")
}

// A regional profile's row would shadow the base model's row, so it must end up
// with an input and an output price: a new row, or an override-only row a clear
// left empty. Updating a row that already has both, and any non-regional ID,
// keep accepting a partial override.
func TestPostgres_SetOverrideRegionalRowNeedsInputAndOutput(t *testing.T) {
	repo, compatible := testPricingRepo(t)
	ctx := context.Background()
	bedrock := ProviderName("bedrock:test-" + uuid.NewString()[:8])
	t.Cleanup(func() {
		_, _ = repo.pool.Exec(ctx, `DELETE FROM model_pricing WHERE provider = $1`, string(bedrock))
	})
	in, out := 9.0, 45.0

	if err := repo.SetOverride(ctx, bedrock, "us.anthropic.claude-haiku-4-5", PricingOverrideChange{Input: setTo(in)}); !errors.Is(err, ErrIncompleteOverride) {
		t.Fatalf("input-only override of a new regional row: err = %v, want ErrIncompleteOverride", err)
	}
	if err := repo.SetOverride(ctx, bedrock, "us.anthropic.claude-haiku-4-5", PricingOverrideChange{Input: setTo(in), Output: setTo(out)}); err != nil {
		t.Fatalf("input and output on a new regional row: %v", err)
	}
	if err := repo.SetOverride(ctx, bedrock, "us.anthropic.claude-haiku-4-5", PricingOverrideChange{Output: setTo(in)}); err != nil {
		t.Errorf("partial override of an existing regional row: %v", err)
	}
	if err := repo.SetOverride(ctx, bedrock, "anthropic.claude-haiku-4-5", PricingOverrideChange{Input: setTo(in)}); err != nil {
		t.Errorf("partial override of a base row: %v", err)
	}

	// Clearing an override-only row deletes it: with no price left it would only
	// shadow the prices the route falls back to. A partial update is then
	// refused again, as for any new regional row.
	if err := repo.ClearOverride(ctx, bedrock, "us.anthropic.claude-haiku-4-5"); err != nil {
		t.Fatalf("clear override: %v", err)
	}
	if err := repo.ClearOverride(ctx, bedrock, "us.anthropic.claude-haiku-4-5"); !errors.Is(err, ErrModelPricingNotFound) {
		t.Errorf("second clear of a deleted override-only row: err = %v, want ErrModelPricingNotFound", err)
	}
	if err := repo.SetOverride(ctx, bedrock, "us.anthropic.claude-haiku-4-5", PricingOverrideChange{Input: setTo(in)}); !errors.Is(err, ErrIncompleteOverride) {
		t.Errorf("input-only override after the row was deleted: err = %v, want ErrIncompleteOverride", err)
	}
	if err := repo.SetOverride(ctx, bedrock, "us.anthropic.claude-haiku-4-5", PricingOverrideChange{Input: setTo(in), Output: setTo(out)}); err != nil {
		t.Errorf("input and output after the row was deleted: %v", err)
	}

	// A synced row keeps its synced prices when its override is cleared.
	if err := repo.UpsertSynced(ctx, []ModelPriceEntry{{Provider: bedrock, ModelID: "ap.anthropic.claude-haiku-4-5", InputCostPer1M: 1.1, OutputCostPer1M: 5.5}}); err != nil {
		t.Fatalf("upsert synced: %v", err)
	}
	if err := repo.SetOverride(ctx, bedrock, "ap.anthropic.claude-haiku-4-5", PricingOverrideChange{Input: setTo(in)}); err != nil {
		t.Fatalf("partial override of a synced regional row: %v", err)
	}
	if err := repo.ClearOverride(ctx, bedrock, "ap.anthropic.claude-haiku-4-5"); err != nil {
		t.Fatalf("clear override of a synced row: %v", err)
	}
	entries, err := repo.LoadAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var kept *PricingCatalogEntry
	for i := range entries {
		if entries[i].Provider == bedrock && entries[i].ModelID == "ap.anthropic.claude-haiku-4-5" {
			kept = &entries[i]
		}
	}
	if kept == nil || kept.SyncedInput != 1.1 || kept.HasOverride() {
		t.Errorf("synced row after clear = %+v, want it kept with synced input 1.1 and no override", kept)
	}

	// An explicit 0 is a price: a row overridden to free is complete.
	zero := 0.0
	if err := repo.SetOverride(ctx, bedrock, "eu.anthropic.claude-haiku-4-5", PricingOverrideChange{Input: setTo(zero), Output: setTo(zero)}); err != nil {
		t.Fatalf("free override on a new regional row: %v", err)
	}
	if err := repo.SetOverride(ctx, bedrock, "eu.anthropic.claude-haiku-4-5", PricingOverrideChange{Input: setTo(in)}); err != nil {
		t.Errorf("partial update of a row overridden to free: %v", err)
	}
	if err := repo.SetOverride(ctx, compatible, "vendor/model", PricingOverrideChange{Input: setTo(in)}); err != nil {
		t.Errorf("partial override of a non-Bedrock row: %v", err)
	}
}

// Null clears one price, and a price left out of the request stays. With the
// last price the row is as ClearOverride leaves it.
func TestPostgres_SetOverrideNullClearsOnePrice(t *testing.T) {
	repo, compatible := testPricingRepo(t)
	ctx := context.Background()
	c := &CatalogController{pricingCatalog: repo, logger: logging.NewLoggerWithOutput(io.Discard)}
	id := "anthropic.test-" + uuid.NewString()[:8]
	t.Cleanup(func() {
		_, _ = repo.pool.Exec(ctx, `DELETE FROM model_pricing WHERE model_id LIKE '%' || $1`, id)
	})
	synced := func(modelID string, in, out float64) {
		t.Helper()
		if err := repo.UpsertSynced(ctx, []ModelPriceEntry{{Provider: ProviderBedrock, ModelID: modelID, InputCostPer1M: in, OutputCostPer1M: out}}); err != nil {
			t.Fatalf("upsert synced: %v", err)
		}
	}
	synced(id, 3, 15)
	synced("eu."+id, 3, 15)

	const free = `{"input_cost_per_1m":0,"output_cost_per_1m":0}`
	for _, tc := range []struct {
		name     string
		provider ProviderName
		modelID  string
		puts     []string
		code     int
		want     string // the row, or empty for none
	}{
		{"one of two", ProviderBedrock, id, []string{`{"input_cost_per_1m":9,"output_cost_per_1m":45}`, `{"input_cost_per_1m":null}`}, 204, "input 3 output 45 own true"},
		{"one, setting the other", ProviderBedrock, id, []string{`{"input_cost_per_1m":null,"output_cost_per_1m":50,"cache_read_cost_per_1m":1}`}, 204, "input 3 output 50 own true"},
		{"the last one of a synced model", ProviderBedrock, id, []string{`{"output_cost_per_1m":null,"cache_read_cost_per_1m":null}`}, 204, "input 3 output 15 own false"},
		{"one of a synced regional profile", ProviderBedrock, "eu." + id, []string{`{"input_cost_per_1m":9}`, `{"input_cost_per_1m":null}`}, 204, "input 3 output 15 own false"},
		{"one that a regional profile needs", ProviderBedrock, "us." + id, []string{free, `{"input_cost_per_1m":null}`}, 400, "input 0 output 0 own true"},
		{"both of a regional profile", ProviderBedrock, "us." + id, []string{`{"input_cost_per_1m":null,"output_cost_per_1m":null}`}, 204, ""},
		{"the last one of a model with own prices only", compatible, "vendor/model", []string{`{"input_cost_per_1m":1}`, `{"input_cost_per_1m":null}`}, 204, ""},
		{"one of a model without a row", compatible, "vendor/model", []string{`{"input_cost_per_1m":null}`}, 204, ""},
	} {
		named := string(tc.provider)
		if tc.provider == ProviderBedrock {
			named = "bedrock:test" // a resource of the type, whose rows the resources share
		}
		var code int
		for _, body := range tc.puts {
			w := doPricingRequest(t, http.MethodPut, c.handleSetPricingOverride, named, tc.modelID, json.RawMessage(body))
			code = w.Code
		}
		if code != tc.code {
			t.Errorf("%s: status %d, want %d", tc.name, code, tc.code)
		}
		entries, err := repo.LoadAll(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, e := range entries {
			if e.Provider == tc.provider && e.ModelID == tc.modelID {
				got = fmt.Sprintf("input %g output %g own %t", e.EffectiveInput(), e.EffectiveOutput(), e.HasOverride())
			}
		}
		if got != tc.want {
			t.Errorf("%s: row = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Rows are inserted out of order: without an ORDER BY, LoadAll returns them in
// storage order, which changes whenever the sync rewrites rows.
func TestPostgres_LoadAllReturnsRowsInPrimaryKeyOrder(t *testing.T) {
	repo, provider := testPricingRepo(t)
	ctx := context.Background()
	price := 1.0
	for _, id := range []string{"vendor/c", "vendor/a", "vendor/b"} {
		if err := repo.SetOverride(ctx, provider, id, PricingOverrideChange{Input: setTo(price)}); err != nil {
			t.Fatalf("set override %s: %v", id, err)
		}
	}

	entries, err := repo.LoadAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		if e.Provider == provider {
			got = append(got, e.ModelID)
		}
	}
	if want := []string{"vendor/a", "vendor/b", "vendor/c"}; !slices.Equal(got, want) {
		t.Errorf("LoadAll order = %v, want %v", got, want)
	}
}

func TestPostgres_DiscoveredPricesKeepOverrides(t *testing.T) {
	repo, provider := testPricingRepo(t)
	ctx := context.Background()
	override := 1.0
	discover := func(in, out float64) {
		NewDiscoveredPrices(repo, noopRefresher{}, logging.NewLoggerWithOutput(io.Discard)).Record(ctx, provider, []ProviderModel{
			{Provider: provider, ModelID: "vendor/model", Price: &ModelPriceEntry{InputCostPer1M: in, OutputCostPer1M: out}},
		})
	}

	discover(3, 15)
	if err := repo.SetOverride(ctx, provider, "vendor/model", PricingOverrideChange{Input: setTo(override)}); err != nil {
		t.Fatal(err)
	}
	discover(4, 16)

	rows := providerRows(t, repo, provider)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v, want exactly one", rows)
	}
	e := rows["vendor/model"]
	if e.SyncedInput != 4 || e.SyncedOutput != 16 {
		t.Errorf("synced = %v in, %v out, want the second discovery's 4 and 16", e.SyncedInput, e.SyncedOutput)
	}
	if e.EffectiveInput() != override || e.EffectiveOutput() != 16 {
		t.Errorf("effective = %v in, %v out, want the override and the synced output", e.EffectiveInput(), e.EffectiveOutput())
	}
}

func TestPostgres_ReplaceSyncedDropsUnlistedPrices(t *testing.T) {
	repo, provider := testPricingRepo(t)
	ctx := context.Background()
	price := func(id string) ModelPriceEntry {
		return ModelPriceEntry{Provider: provider, ModelID: id, InputCostPer1M: 2, OutputCostPer1M: 8}
	}
	if err := repo.ReplaceSynced(ctx, provider, []ModelPriceEntry{price("kept"), price("gone"), price("overridden")}); err != nil {
		t.Fatal(err)
	}
	override := 5.0
	if err := repo.SetOverride(ctx, provider, "overridden", PricingOverrideChange{Input: setTo(override)}); err != nil {
		t.Fatal(err)
	}

	if err := repo.ReplaceSynced(ctx, provider, []ModelPriceEntry{price("kept")}); err != nil {
		t.Fatal(err)
	}

	rows := providerRows(t, repo, provider)
	if _, ok := rows["gone"]; ok || len(rows) != 2 {
		t.Fatalf("rows = %v, want kept and overridden only", rows)
	}
	o := rows["overridden"]
	if o.EffectiveInput() != override || o.SyncedOutput != 0 || o.LastSyncedAt.Year() != 1970 {
		t.Errorf("overridden row = %+v, want its override kept and its synced prices cleared", o)
	}
}

func TestPostgres_PriceTiersAreSyncedAndDropped(t *testing.T) {
	repo, provider := testPricingRepo(t)
	ctx := context.Background()
	tiers := []PriceTier{{AbovePromptTokens: 32000, InputCostPer1M: 3, OutputCostPer1M: 9, CacheReadCostPer1M: 0.3}, {AbovePromptTokens: 256000, InputCostPer1M: 4, OutputCostPer1M: 12}}
	entry := func(id string, tiers []PriceTier) ModelPriceEntry {
		return ModelPriceEntry{Provider: provider, ModelID: id, InputCostPer1M: 2, OutputCostPer1M: 8, PriceTiers: tiers}
	}
	sync := func(entries ...ModelPriceEntry) map[string]PricingCatalogEntry {
		t.Helper()
		if err := repo.ReplaceSynced(ctx, provider, entries); err != nil {
			t.Fatal(err)
		}
		return providerRows(t, repo, provider)
	}

	rows := sync(entry("tiered", tiers), entry("flat", nil), entry("unlisted", tiers))
	if !slices.Equal(rows["tiered"].SyncedPriceTiers, tiers) || rows["flat"].SyncedPriceTiers != nil {
		t.Fatalf("tiers = %+v and %+v, want those synced and none", rows["tiered"].SyncedPriceTiers, rows["flat"].SyncedPriceTiers)
	}
	if err := repo.SetOverride(ctx, provider, "unlisted", PricingOverrideChange{Input: setTo(5)}); err != nil {
		t.Fatal(err)
	}
	rows = sync(entry("tiered", nil), entry("flat", tiers[:1]))
	if rows["tiered"].SyncedPriceTiers != nil || len(rows["flat"].SyncedPriceTiers) != 1 || rows["unlisted"].SyncedPriceTiers != nil {
		t.Errorf("rows = %+v, want the tiers of the last sync only", rows)
	}
}

func TestPostgres_ReplaceSyncedIsAllOrNothing(t *testing.T) {
	repo, provider := testPricingRepo(t)
	ctx := context.Background()
	// NUMERIC(10,6) holds at most 9999.999999, so the second entry fails.
	err := repo.ReplaceSynced(ctx, provider, []ModelPriceEntry{
		{Provider: provider, ModelID: "first", InputCostPer1M: 1},
		{Provider: provider, ModelID: "second", InputCostPer1M: 1e6},
	})
	if err == nil {
		t.Fatal("want an overflow error")
	}
	if rows := providerRows(t, repo, provider); len(rows) != 0 {
		t.Errorf("rows = %v, want none after a failed batch", rows)
	}
}

func TestPostgres_ReplaceSyncedWithNoEntries(t *testing.T) {
	repo, provider := testPricingRepo(t)
	ctx := context.Background()
	if err := repo.ReplaceSynced(ctx, provider, []ModelPriceEntry{
		{Provider: provider, ModelID: "plain", InputCostPer1M: 2},
		{Provider: provider, ModelID: "overridden", InputCostPer1M: 2},
	}); err != nil {
		t.Fatal(err)
	}
	override := 5.0
	if err := repo.SetOverride(ctx, provider, "overridden", PricingOverrideChange{Input: setTo(override)}); err != nil {
		t.Fatal(err)
	}

	if err := repo.ReplaceSynced(ctx, provider, nil); err != nil {
		t.Fatal(err)
	}

	rows := providerRows(t, repo, provider)
	if len(rows) != 1 || rows["overridden"].EffectiveInput() != override || rows["overridden"].SyncedInput != 0 {
		t.Errorf("rows = %+v, want only the override-only row", rows)
	}
}

// providerRows returns the pricing rows of provider by model id.
func providerRows(t *testing.T, repo *PostgresPricingCatalogRepository, provider ProviderName) map[string]PricingCatalogEntry {
	t.Helper()
	entries, err := repo.LoadAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]PricingCatalogEntry{}
	for _, e := range entries {
		if e.Provider == provider {
			if _, dup := rows[e.ModelID]; dup {
				t.Fatalf("duplicate row for %s", e.ModelID)
			}
			rows[e.ModelID] = e
		}
	}
	return rows
}

type noopRefresher struct{}

func (noopRefresher) Refresh(context.Context) error { return nil }

// A row without efforts stays distinct from a model that takes none.
func TestPostgres_PricingReasoningEfforts(t *testing.T) {
	repo, provider := testPricingRepo(t)
	ctx := context.Background()
	in := 1.0
	if err := repo.ReplaceSynced(ctx, provider, []ModelPriceEntry{
		{Provider: provider, ModelID: "thinks", ReasoningEfforts: []Effort{"low", "high"}},
		{Provider: provider, ModelID: "plain", ReasoningEfforts: []Effort{}},
		{Provider: provider, ModelID: "undescribed"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetOverride(ctx, provider, "overridden", PricingOverrideChange{Input: setTo(in), Output: setTo(in)}); err != nil {
		t.Fatal(err)
	}
	entries, err := repo.LoadAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]Effort{}
	for _, e := range entries {
		if e.Provider == provider {
			got[e.ModelID] = e.ReasoningEfforts
		}
	}
	if !slices.Equal(got["thinks"], []Effort{"low", "high"}) {
		t.Errorf("thinks = %#v", got["thinks"])
	}
	if got["plain"] == nil || len(got["plain"]) != 0 {
		t.Errorf("plain = %#v, want empty and not nil", got["plain"])
	}
	if got["undescribed"] != nil || got["overridden"] != nil {
		t.Errorf("undescribed = %#v, overridden = %#v, want nil", got["undescribed"], got["overridden"])
	}
}

// The fingerprint the other gateway replicas poll: it holds still while nothing
// changes and moves on every write, including one that leaves the row count
// alone and one that removes a row.
func TestPostgres_VersionFollowsEveryPriceWrite(t *testing.T) {
	repo, provider := testPricingRepo(t)
	ctx := context.Background()

	version := func(t *testing.T) string {
		t.Helper()
		v, err := repo.Version(ctx)
		if err != nil {
			t.Fatalf("version: %v", err)
		}
		return v
	}

	// Twice with nothing written between: a poll must not look like a change.
	before := version(t)
	if again := version(t); again != before {
		t.Fatalf("version = %q then %q with no write between", before, again)
	}

	price := 3.0
	if err := repo.SetOverride(ctx, provider, "vendor/model", PricingOverrideChange{Input: setTo(price)}); err != nil {
		t.Fatalf("set override: %v", err)
	}
	created := version(t)
	if created == before {
		t.Error("the version did not move when a price was set")
	}

	raised := 4.0
	if err := repo.SetOverride(ctx, provider, "vendor/model", PricingOverrideChange{Input: setTo(raised)}); err != nil {
		t.Fatalf("raise override: %v", err)
	}
	updated := version(t)
	if updated == created {
		t.Error("the version did not move when a price was changed, though the row count stayed")
	}

	if err := repo.ClearOverride(ctx, provider, "vendor/model"); err != nil {
		t.Fatalf("clear override: %v", err)
	}
	if cleared := version(t); cleared == updated {
		t.Error("the version did not move when the last price of a model was cleared and its row deleted")
	}
}

// The clear an admin usually makes is on a row the price sync wrote, which
// ClearOverride updates rather than deletes: the fingerprint must move for that
// too, though the row count stays.
func TestPostgres_VersionFollowsTheClearOfAnOverrideOnASyncedRow(t *testing.T) {
	repo, provider := testPricingRepo(t)
	ctx := context.Background()

	synced := "synced/model"
	if err := repo.UpsertSynced(ctx, []ModelPriceEntry{{Provider: provider, ModelID: synced, InputCostPer1M: 2, OutputCostPer1M: 8}}); err != nil {
		t.Fatalf("sync a price: %v", err)
	}
	overridden := 5.0
	if err := repo.SetOverride(ctx, provider, synced, PricingOverrideChange{Input: setTo(overridden)}); err != nil {
		t.Fatalf("override a synced price: %v", err)
	}
	beforeClear, err := repo.Version(ctx)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if err := repo.ClearOverride(ctx, provider, synced); err != nil {
		t.Fatalf("clear the override on a synced row: %v", err)
	}
	afterClear, err := repo.Version(ctx)
	if err != nil {
		t.Fatalf("version after the clear: %v", err)
	}
	if afterClear == beforeClear {
		t.Errorf("version = %q before and after an override on a synced row was cleared, though the row was updated", beforeClear)
	}
}

// The fingerprint is the same in a session set to another time zone, so a
// replica whose pool mixed zones would still hold still between writes.
func TestPostgres_VersionDoesNotMoveWithTheSessionTimeZone(t *testing.T) {
	repo, _ := testPricingRepo(t)
	ctx := context.Background()

	inOtherZone, err := pgxpool.ParseConfig(os.Getenv("KEELGATE_TEST_DB_URL"))
	if err != nil {
		t.Fatalf("parse the test database url: %v", err)
	}
	inOtherZone.ConnConfig.RuntimeParams["TimeZone"] = "Asia/Ho_Chi_Minh"
	pool, err := pgxpool.NewWithConfig(ctx, inOtherZone)
	if err != nil {
		t.Fatalf("connect in another time zone: %v", err)
	}
	t.Cleanup(pool.Close)

	inUTC, err := repo.Version(ctx)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	elsewhere, err := NewPostgresPricingCatalogRepository(pool).Version(ctx)
	if err != nil {
		t.Fatalf("version in Asia/Ho_Chi_Minh: %v", err)
	}
	if elsewhere != inUTC {
		t.Errorf("version = %q in Asia/Ho_Chi_Minh, %q in the zone of the test connection: a poll would read the difference as a change", elsewhere, inUTC)
	}
}
