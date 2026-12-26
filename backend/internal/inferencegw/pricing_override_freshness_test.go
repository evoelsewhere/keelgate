package inferencegw

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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
	// mu is why this double is safe to share: one test starts a gateway
	// against it while the admin API of another writes.
	mu   sync.Mutex
	rows map[string]PricingCatalogEntry
	// writes moves on every change, as updated_at does in Postgres.
	writes int
	// afterWrite runs once a write is stored, for a test that drops the admin's
	// request between the stored row and the reload that follows it.
	afterWrite func()
}

// wrote calls afterWrite, which the caller read under the lock.
func wrote(afterWrite func()) {
	if afterWrite != nil {
		afterWrite()
	}
}

func newStoredPricingRepo(rows ...PricingCatalogEntry) *storedPricingRepo {
	r := &storedPricingRepo{rows: map[string]PricingCatalogEntry{}}
	for _, e := range rows {
		r.rows[string(e.Provider)+"/"+e.ModelID] = e
	}
	return r
}

func (r *storedPricingRepo) SetOverride(_ context.Context, provider ProviderName, modelID string, change PricingOverrideChange) error {
	r.mu.Lock()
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
	r.writes++
	after := r.afterWrite
	r.mu.Unlock()
	wrote(after)
	return nil
}

func (r *storedPricingRepo) ClearOverride(_ context.Context, provider ProviderName, modelID string) error {
	r.mu.Lock()
	key := string(provider) + "/" + modelID
	e, ok := r.rows[key]
	if !ok {
		r.mu.Unlock()
		return ErrModelPricingNotFound
	}
	// As ClearOverride does in Postgres: an override-only row is deleted.
	if e.LastSyncedAt.Equal(pricingEpoch) {
		delete(r.rows, key)
		r.writes++
		after := r.afterWrite
		r.mu.Unlock()
		wrote(after)
		return nil
	}
	e.OverrideInput, e.OverrideOutput, e.OverrideCacheRead, e.OverrideCacheWrite = nil, nil, nil, nil
	r.rows[key] = e
	r.writes++
	after := r.afterWrite
	r.mu.Unlock()
	wrote(after)
	return nil
}

// Version is the fingerprint the caches poll: how many rows there are and how
// many times the table has been written. It refuses a caller whose context is
// done, as the Postgres repository does.
func (r *storedPricingRepo) Version(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return fmt.Sprintf("%d/%d", len(r.rows), r.writes), nil
}

func (r *storedPricingRepo) LoadAll(ctx context.Context) ([]PricingCatalogEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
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
	return newPricedWorldOn(t, newStoredPricingRepo(rows...), logging.NewLoggerWithOutput(io.Discard))
}

// newPricedWorldOn is a gateway whose prices live in a repository another
// gateway may be reading too.
func newPricedWorldOn(t *testing.T, repo *storedPricingRepo, logger logging.Logger) *pricedWorld {
	t.Helper()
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

func (w *pricedWorld) adminSetsPrice(t *testing.T, ctx context.Context, provider, modelID, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, "/pricing/"+provider+"/"+modelID+"/override", strings.NewReader(body)).WithContext(ctx)
	req.SetPathValue("provider", provider)
	req.SetPathValue("modelId", modelID)
	rec := httptest.NewRecorder()
	w.controller().handleSetPricingOverride(rec, req)
	return rec
}

func (w *pricedWorld) adminClearsPrice(t *testing.T, ctx context.Context, provider, modelID string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodDelete, "/pricing/"+provider+"/"+modelID+"/override", nil).WithContext(ctx)
	req.SetPathValue("provider", provider)
	req.SetPathValue("modelId", modelID)
	rec := httptest.NewRecorder()
	w.controller().handleClearPricingOverride(rec, req)
	return rec
}

// A price an admin saved counts for the next request, both in what /v1/models
// shows and in what the request is billed (#166).
func TestSavedOverridePricesTheNextRequest(t *testing.T) {
	t.Parallel()
	w := newPricedWorld(t)

	if _, ok := w.cache.Price(ProviderName("compatible:x"), "gpt-4o"); ok {
		t.Fatal("the model has a price before an admin set one")
	}

	rec := w.adminSetsPrice(t, t.Context(), "compatible:x", "gpt-4o", `{"input_cost_per_1m":1.5,"output_cost_per_1m":6}`)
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

	rec := w.adminClearsPrice(t, t.Context(), "compatible:x", "gpt-4o")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE override: status = %d, want 204; body %s", rec.Code, rec.Body.String())
	}

	if rp := w.svc.resolvePricing(ProviderName("compatible:x"), "gpt-4o"); !rp.priceUnknown {
		t.Errorf("a request is still billed %v in / %v out after the price was cleared", rp.inputCostPer1M, rp.outputCostPer1M)
	}
}

// The admin's request is canceled once the row is stored and before the prices
// are reloaded: a tab closed mid-save, a proxy that timed out, an HTTP/2 cancel.
// The row is committed, so this replica must bill the new price on the next
// request rather than wait for its next poll (#166).
func TestSavedOverridePricesTheNextRequestWhenTheAdminIsGone(t *testing.T) {
	t.Parallel()
	w := newPricedWorld(t)
	ctx, cancel := context.WithCancel(t.Context())
	w.repo.afterWrite = cancel

	rec := w.adminSetsPrice(t, ctx, "compatible:x", "gpt-4o", `{"input_cost_per_1m":1.5,"output_cost_per_1m":6}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("PUT override: status = %d, want 204; body %s", rec.Code, rec.Body.String())
	}

	p, ok := w.cache.Price(ProviderName("compatible:x"), "gpt-4o")
	if !ok {
		t.Fatal("the gateway that stored the row still has no price after the admin's request was canceled")
	}
	if p.InputCostPerMillion != 1.5 || p.OutputCostPerMillion != 6 {
		t.Errorf("cached price = %v in / %v out, want 1.5 / 6", p.InputCostPerMillion, p.OutputCostPerMillion)
	}
	if rp := w.svc.resolvePricing(ProviderName("compatible:x"), "gpt-4o"); rp.priceUnknown {
		t.Error("a request is still billed as price-unknown after the admin's request was canceled")
	}
}

// The same on the way down: a cleared price must stop being billed even when the
// admin's request did not live to see the answer.
func TestClearedOverrideStopsPricingWhenTheAdminIsGone(t *testing.T) {
	t.Parallel()
	input, output := 1.5, 6.0
	w := newPricedWorld(t, PricingCatalogEntry{
		Provider: ProviderName("compatible:x"), ModelID: "gpt-4o", LastSyncedAt: pricingEpoch,
		OverrideInput: &input, OverrideOutput: &output,
	})
	ctx, cancel := context.WithCancel(t.Context())
	w.repo.afterWrite = cancel

	rec := w.adminClearsPrice(t, ctx, "compatible:x", "gpt-4o")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE override: status = %d, want 204; body %s", rec.Code, rec.Body.String())
	}

	if p, ok := w.cache.Price(ProviderName("compatible:x"), "gpt-4o"); ok {
		t.Errorf("the gateway that cleared the row still bills %v in / %v out after the admin's request was canceled",
			p.InputCostPerMillion, p.OutputCostPerMillion)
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

// A second replica bills from its own cache, and the override was written
// through another one: it must not wait an hour either.
func TestAnotherGatewayPicksUpASavedPrice(t *testing.T) {
	t.Parallel()
	repo := newStoredPricingRepo()
	logger := logging.NewLoggerWithOutput(io.Discard)

	writingReplica := newPricedWorldOn(t, repo, logger)
	otherReplica := NewDatabasePricingCache(repo, time.Hour, logger)
	if err := otherReplica.Refresh(context.Background()); err != nil {
		t.Fatalf("seed the second cache: %v", err)
	}
	if _, ok := otherReplica.Price(ProviderName("compatible:x"), "gpt-4o"); ok {
		t.Fatal("the second replica knows a price nobody set")
	}

	rec := writingReplica.adminSetsPrice(t, t.Context(), "compatible:x", "gpt-4o", `{"input_cost_per_1m":1.5,"output_cost_per_1m":6}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("PUT override: status = %d, want 204; body %s", rec.Code, rec.Body.String())
	}

	otherReplica.reloadIfChanged(context.Background())

	got, ok := otherReplica.Price(ProviderName("compatible:x"), "gpt-4o")
	if !ok {
		t.Fatal("another replica still has no price a moment after the price was saved on the first")
	}
	if got.InputCostPerMillion != 1.5 || got.OutputCostPerMillion != 6 {
		t.Errorf("the second replica bills %v in / %v out, want 1.5 / 6", got.InputCostPerMillion, got.OutputCostPerMillion)
	}
}

// Start polls, so a running replica that did not serve the admin's request has
// the price a moment later without anything calling into it.
func TestARunningGatewayPicksUpAPriceSavedElsewhere(t *testing.T) {
	t.Parallel()
	repo := newStoredPricingRepo()
	logger := logging.NewLoggerWithOutput(io.Discard)

	otherReplica := NewDatabasePricingCache(repo, time.Hour, logger)
	otherReplica.poll = 5 * time.Millisecond
	ctx := t.Context()
	otherReplica.Start(ctx)

	writingReplica := newPricedWorldOn(t, repo, logger)
	if rec := writingReplica.adminSetsPrice(t, t.Context(), "compatible:x", "gpt-4o", `{"input_cost_per_1m":1.5,"output_cost_per_1m":6}`); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT override: status = %d, want 204; body %s", rec.Code, rec.Body.String())
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		if p, ok := otherReplica.Price(ProviderName("compatible:x"), "gpt-4o"); ok && p.InputCostPerMillion == 1.5 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a running gateway still has no price five seconds after another one saved it")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The three steps of #166 as the reporter ran them: a model of a compatible
// provider that publishes no price, a price set through the admin API, and
// GET /v1/models answering with it rather than with no pricing at all.
func TestModelsListShowsAPriceJustSaved(t *testing.T) {
	t.Parallel()
	provider := ProviderName("compatible:x")
	repo := newStoredPricingRepo()
	logger := logging.NewLoggerWithOutput(io.Discard)

	// The published model list of the compatible provider carries no price, as
	// a plan paid by the month does not.
	conn := &stubConnector{name: provider, models: []ProviderModel{
		{Provider: provider, ModelID: "gpt-4o", Capabilities: []ModelCapability{CapabilityChat}},
	}}
	vms := []VirtualModel{{Family: "acme", Name: "gpt-4o", Strategy: VirtualStrategyPriority, Enabled: true,
		Routes: []VirtualModelRoute{{ID: "r1", Provider: provider, ModelID: "gpt-4o", Priority: 1, Enabled: true}}}}
	router := NewRoutingEngine(map[ProviderName]ProviderConnector{provider: conn}, nil, nil)
	router.LoadVirtualCatalog(newTestSnap(vms, nil))

	// An hour, as the Compose bundle sets it: nothing but the save can make the
	// price appear in this test.
	cache := NewDatabasePricingCache(repo, time.Hour, logger)
	if err := cache.Refresh(context.Background()); err != nil {
		t.Fatalf("seed the price cache: %v", err)
	}
	svc := NewService(&stubEvaluator{allowedCandidateIDs: map[string]bool{"acme:gpt-4o": true}}, router, cache, nil, nil, logger)
	models := &Controller{svc: svc, logger: logger}
	admin := (&CatalogController{pricingCatalog: repo, logger: logger}).WithPrices(cache)

	priceOf := func() *modelObjectPricing {
		t.Helper()
		rec := listModels(t, models, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /v1/models: status = %d, want 200; body %s", rec.Code, rec.Body.String())
		}
		var resp struct {
			Data []struct {
				ID      string              `json:"id"`
				Pricing *modelObjectPricing `json:"pricing"`
			} `json:"data"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
			t.Fatalf("decode /v1/models: %v", err)
		}
		if len(resp.Data) != 1 || resp.Data[0].ID != "acme/gpt-4o" {
			t.Fatalf("models = %+v, want the one acme/gpt-4o", resp.Data)
		}
		return resp.Data[0].Pricing
	}

	if p := priceOf(); p != nil {
		t.Fatalf("pricing = %+v before any admin set a price, want none", p)
	}

	req := httptest.NewRequest(http.MethodPut, "/pricing/compatible:x/gpt-4o/override",
		strings.NewReader(`{"input_cost_per_1m":1.5,"output_cost_per_1m":6}`))
	req.SetPathValue("provider", "compatible:x")
	req.SetPathValue("modelId", "gpt-4o")
	rec := httptest.NewRecorder()
	admin.handleSetPricingOverride(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("PUT override: status = %d, want 204; body %s", rec.Code, rec.Body.String())
	}

	p := priceOf()
	if p == nil {
		t.Fatal("GET /v1/models still has no pricing for the model a moment after its price was saved")
	}
	if p.EffectiveInputCostPer1M == nil || *p.EffectiveInputCostPer1M != 1.5 ||
		p.EffectiveOutputCostPer1M == nil || *p.EffectiveOutputCostPer1M != 6 {
		t.Errorf("listed price = %+v, want 1.5 in / 6 out", p)
	}
}
