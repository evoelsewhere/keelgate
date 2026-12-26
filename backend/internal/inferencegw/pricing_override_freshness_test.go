package inferencegw

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// pricingEpoch is the last_synced_at of a row that was never synced, which
// SetOverride writes and ClearOverride deletes. Postgres calls it 'epoch'.
var pricingEpoch = time.Unix(0, 0).UTC()

// storedPricingRepo is the model_pricing table in memory: SetOverride and
// ClearOverride change the rows LoadAll returns, as the Postgres repository
// does. The bug in #166 lives between those two halves, so the test needs both
// to move together.
type storedPricingRepo struct {
	mockPricingCatalogRepository
	rows map[string]PricingCatalogEntry
}

func newStoredPricingRepo(rows ...PricingCatalogEntry) *storedPricingRepo {
	r := &storedPricingRepo{rows: map[string]PricingCatalogEntry{}}
	for _, e := range rows {
		r.rows[string(e.Provider)+"/"+e.ModelID] = e
	}
	return r
}

func (r *storedPricingRepo) SetOverride(_ context.Context, provider ProviderName, modelID string, change PricingOverrideChange) error {
	e := r.rows[string(provider)+"/"+modelID]
	e.Provider, e.ModelID = provider, modelID
	if change.Input.Set {
		e.OverrideInput = change.Input.Value
	}
	if change.Output.Set {
		e.OverrideOutput = change.Output.Value
	}
	if change.CacheRead.Set {
		e.OverrideCacheRead = change.CacheRead.Value
	}
	if change.CacheWrite.Set {
		e.OverrideCacheWrite = change.CacheWrite.Value
	}
	r.rows[string(provider)+"/"+modelID] = e
	return nil
}

func (r *storedPricingRepo) ClearOverride(_ context.Context, provider ProviderName, modelID string) error {
	key := string(provider) + "/" + modelID
	e, ok := r.rows[key]
	if !ok {
		return ErrModelPricingNotFound
	}
	// As in Postgres: a row that was never synced has no price of its own once
	// its overrides are gone, so it is deleted rather than left at zero.
	if e.LastSyncedAt.Equal(pricingEpoch) {
		delete(r.rows, key)
		return nil
	}
	e.OverrideInput, e.OverrideOutput, e.OverrideCacheRead, e.OverrideCacheWrite = nil, nil, nil, nil
	r.rows[key] = e
	return nil
}

func (r *storedPricingRepo) LoadAll(_ context.Context) ([]PricingCatalogEntry, error) {
	out := make([]PricingCatalogEntry, 0, len(r.rows))
	for _, e := range r.rows {
		out = append(out, e)
	}
	return out, nil
}

// pricedWorld is a gateway as it runs: the admin API writes prices, requests
// are billed from the cache, and the background reload is an hour away.
type pricedWorld struct {
	cache  *DatabasePricingCache
	svc    *Service
	repo   *storedPricingRepo
	logger logging.Logger
}

func newPricedWorld(t *testing.T, rows ...PricingCatalogEntry) *pricedWorld {
	t.Helper()
	logger := logging.NewLoggerWithOutput(io.Discard)
	repo := newStoredPricingRepo(rows...)
	// An hour, as the Compose bundle sets it: the timer cannot be what makes
	// the price appear.
	cache := NewDatabasePricingCache(repo, time.Hour, logger)
	if err := cache.Refresh(context.Background()); err != nil {
		t.Fatalf("seed the price cache: %v", err)
	}
	return &pricedWorld{
		cache:  cache,
		svc:    NewService(&stubEvaluator{}, buildTestRouter(nil), cache, nil, nil, logger),
		repo:   repo,
		logger: logger,
	}
}

// controller is the admin API as the binary builds it: the catalog controller
// wired to the very cache requests are billed from.
func (w *pricedWorld) controller() *CatalogController {
	return (&CatalogController{pricingCatalog: w.repo, logger: w.logger}).WithPrices(w.cache)
}

func (w *pricedWorld) adminSetsPrice(t *testing.T, provider, modelID, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, "/pricing/"+provider+"/"+modelID+"/override", strings.NewReader(body))
	req.SetPathValue("provider", provider)
	req.SetPathValue("modelId", modelID)
	rec := httptest.NewRecorder()
	w.controller().handleSetPricingOverride(rec, req)
	return rec
}

func (w *pricedWorld) adminClearsPrice(t *testing.T, provider, modelID string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodDelete, "/pricing/"+provider+"/"+modelID+"/override", nil)
	req.SetPathValue("provider", provider)
	req.SetPathValue("modelId", modelID)
	rec := httptest.NewRecorder()
	w.controller().handleClearPricingOverride(rec, req)
	return rec
}

// The bug of #166: a model that had no price is given one, and the request
// path — /v1/models and what a request is billed — still knows nothing about
// it until the hourly reload.
func TestSavedOverridePricesTheNextRequest(t *testing.T) {
	t.Parallel()
	w := newPricedWorld(t)

	if _, ok := w.cache.Price(ProviderName("compatible:x"), "gpt-4o"); ok {
		t.Fatal("the model has a price before an admin set one")
	}

	rec := w.adminSetsPrice(t, "compatible:x", "gpt-4o", `{"input_cost_per_1m":1.5,"output_cost_per_1m":6}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("PUT override: status = %d, want 204; body %s", rec.Code, rec.Body.String())
	}

	rp := w.svc.resolvePricing(ProviderName("compatible:x"), "gpt-4o")
	if rp.priceUnknown {
		t.Fatal("a request is still billed as price-unknown a moment after the price was saved")
	}
	if rp.inputCostPer1M != 1.5 || rp.outputCostPer1M != 6 {
		t.Errorf("billed price = %v in / %v out, want 1.5 / 6", rp.inputCostPer1M, rp.outputCostPer1M)
	}
	if got := rp.estimatedCostUSD(1_000_000, 1_000_000, 0, 0); got != 7.5 {
		t.Errorf("a 1M in + 1M out request costs %v, want 7.5", got)
	}
}

// A raised or cleared price must not keep billing the old, lower one.
func TestClearedOverrideStopsPricingTheNextRequest(t *testing.T) {
	t.Parallel()
	input, output := 1.5, 6.0
	w := newPricedWorld(t, PricingCatalogEntry{
		Provider: ProviderName("compatible:x"), ModelID: "gpt-4o", LastSyncedAt: pricingEpoch,
		OverrideInput: &input, OverrideOutput: &output,
	})

	if rp := w.svc.resolvePricing(ProviderName("compatible:x"), "gpt-4o"); rp.priceUnknown {
		t.Fatal("the stored override is not priced to begin with")
	}

	rec := w.adminClearsPrice(t, "compatible:x", "gpt-4o")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE override: status = %d, want 204; body %s", rec.Code, rec.Body.String())
	}

	if rp := w.svc.resolvePricing(ProviderName("compatible:x"), "gpt-4o"); !rp.priceUnknown {
		t.Errorf("a request is still billed %v in / %v out after the price was cleared", rp.inputCostPer1M, rp.outputCostPer1M)
	}
}

// The row is stored before the reload is attempted, so a reload that fails is a
// warning and never turns a saved price into an error the admin has to retry.
func TestOverrideIsSavedEvenWhenTheReloadFails(t *testing.T) {
	t.Parallel()
	repo := newStoredPricingRepo()
	cache := &countingRefresher{err: errors.New("database is away")}
	c := (&CatalogController{pricingCatalog: repo, logger: logging.NewLoggerWithOutput(io.Discard)}).WithPrices(cache)

	req := httptest.NewRequest(http.MethodPut, "/pricing/compatible:x/gpt-4o/override",
		strings.NewReader(`{"input_cost_per_1m":1.5,"output_cost_per_1m":6}`))
	req.SetPathValue("provider", "compatible:x")
	req.SetPathValue("modelId", "gpt-4o")
	rec := httptest.NewRecorder()
	c.handleSetPricingOverride(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body %s", rec.Code, rec.Body.String())
	}
	if cache.calls != 1 {
		t.Errorf("price reloads = %d, want 1", cache.calls)
	}
	stored, err := repo.LoadAll(context.Background())
	if err != nil || len(stored) != 1 || stored[0].OverrideInput == nil || *stored[0].OverrideInput != 1.5 {
		t.Errorf("stored rows = %+v (err %v), want the override of 1.5 in", stored, err)
	}
}

// A refused write changed no row, so there is nothing to reload for.
func TestRefusedOverrideDoesNotReloadPrices(t *testing.T) {
	t.Parallel()
	cache := &countingRefresher{}
	c := (&CatalogController{
		pricingCatalog: &mockPricingCatalogRepository{setOverrideErr: errTestInternal},
		logger:         logging.NewLoggerWithOutput(io.Discard),
	}).WithPrices(cache)

	req := httptest.NewRequest(http.MethodPut, "/pricing/compatible:x/gpt-4o/override", strings.NewReader(`{"input_cost_per_1m":1}`))
	req.SetPathValue("provider", "compatible:x")
	req.SetPathValue("modelId", "gpt-4o")
	rec := httptest.NewRecorder()
	c.handleSetPricingOverride(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if cache.calls != 0 {
		t.Errorf("price reloads = %d, want 0: the write failed, no row changed", cache.calls)
	}
}
