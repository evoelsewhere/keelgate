package inferencegw

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

type countingPriceRefresh struct {
	calls int
	err   error
}

func (c *countingPriceRefresh) Refresh(context.Context) error {
	c.calls++
	return c.err
}

func newOverrideController(repo *mockPricingCatalogRepository, cache issuePriceRefresh) *CatalogController {
	c := &CatalogController{
		pricingCatalog: repo,
		logger:         logging.NewLoggerWithOutput(io.Discard),
	}
	if cache != nil {
		c = c.WithPriceRefresh(cache)
	}
	return c
}

func overrideRequest(method, body string, h http.HandlerFunc) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/pricing/compatible:x/gpt-4o/override", strings.NewReader(body))
	req.SetPathValue("provider", "compatible:x")
	req.SetPathValue("modelId", "gpt-4o")
	w := httptest.NewRecorder()
	h(w, req)
	return w
}

// A saved override must be billable at once; before this the row changed and no
// reload happened, so requests kept using the old price for up to the interval.
func TestSetPricingOverrideReloadsPrices(t *testing.T) {
	repo := &mockPricingCatalogRepository{}
	cache := &countingPriceRefresh{}

	w := overrideRequest(http.MethodPut, `{"input_cost_per_1m":1.5,"output_cost_per_1m":6}`,
		newOverrideController(repo, cache).handleSetPricingOverride)

	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body %s", w.Code, w.Body.String())
	}
	if cache.calls != 1 {
		t.Fatalf("price reloads = %d, want 1", cache.calls)
	}
}

func TestClearPricingOverrideReloadsPrices(t *testing.T) {
	repo := &mockPricingCatalogRepository{}
	cache := &countingPriceRefresh{}

	w := overrideRequest(http.MethodDelete, "", newOverrideController(repo, cache).handleClearPricingOverride)

	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body %s", w.Code, w.Body.String())
	}
	if cache.calls != 1 {
		t.Fatalf("price reloads = %d, want 1", cache.calls)
	}
}

// A failed override leaves the stored prices alone, so nothing should reload.
func TestFailedOverrideDoesNotReloadPrices(t *testing.T) {
	repo := &mockPricingCatalogRepository{setOverrideErr: errors.New("boom")}
	cache := &countingPriceRefresh{}

	w := overrideRequest(http.MethodPut, `{"input_cost_per_1m":1}`, newOverrideController(repo, cache).handleSetPricingOverride)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if cache.calls != 0 {
		t.Fatalf("price reloads = %d, want 0", cache.calls)
	}
}

// The override is already stored, so a failed reload warns and still answers 204.
func TestOverrideSucceedsWhenReloadFails(t *testing.T) {
	repo := &mockPricingCatalogRepository{}
	cache := &countingPriceRefresh{err: errors.New("db down")}

	w := overrideRequest(http.MethodPut, `{"input_cost_per_1m":1}`, newOverrideController(repo, cache).handleSetPricingOverride)

	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body %s", w.Code, w.Body.String())
	}
}

// A controller built without a cache keeps working, as the revocation tests build one with nils.
func TestOverrideWithoutPriceCacheStillSucceeds(t *testing.T) {
	repo := &mockPricingCatalogRepository{}

	w := overrideRequest(http.MethodPut, `{"input_cost_per_1m":1}`, newOverrideController(repo, nil).handleSetPricingOverride)

	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body %s", w.Code, w.Body.String())
	}
}
