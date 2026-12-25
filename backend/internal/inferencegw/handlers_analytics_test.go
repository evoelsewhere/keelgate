package inferencegw

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// ── GET /analytics/principals/{id} ────────────────────────────────────────────
//
// Admin drill-down. Scope enforcement (platform:analytics:read) is applied
// by ScopeEnforcementMiddleware ahead of this handler and is exercised by the
// route-scope tests, not here; these tests cover path-value extraction, query
// parsing, and error propagation.

func TestHandleAnalyticsPrincipalByID(t *testing.T) {
	t.Parallel()
	usage := newMockUsageRepo()
	usage.analyticsResp = AnalyticsResponse{
		Scope:      "personal",
		PeriodDays: 30,
	}
	svc := &Service{usage: usage, logger: logging.NewLoggerWithOutput(io.Discard)}
	c := &Controller{svc: svc, logger: logging.NewLoggerWithOutput(io.Discard)}

	req := httptest.NewRequest(http.MethodGet, "/analytics/principals/target-principal?days=30&granularity=daily", nil)
	req.SetPathValue("id", "target-principal")
	req = req.WithContext(token.WithClaims(req.Context(), humanClaimsForHandler("t1", "admin-1")))
	w := httptest.NewRecorder()
	c.handleAnalyticsPrincipalByID(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", w.Code, http.StatusOK, w.Body)
	}
	var got AnalyticsResponse
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Scope != "personal" {
		t.Errorf("Scope = %q, want %q", got.Scope, "personal")
	}

	gotFilter := usage.lastAnalytics
	if gotFilter.TenantID != "t1" {
		t.Errorf("TenantID sent to repository = %q, want %q", gotFilter.TenantID, "t1")
	}
	if gotFilter.PrincipalID == nil || *gotFilter.PrincipalID != "target-principal" {
		t.Errorf("PrincipalID sent to repository = %v, want %q (the drill-down target, not the caller admin-1)", gotFilter.PrincipalID, "target-principal")
	}
}

func TestHandleAnalyticsPrincipalByID_MissingClaims(t *testing.T) {
	t.Parallel()
	svc := &Service{usage: newMockUsageRepo(), logger: logging.NewLoggerWithOutput(io.Discard)}
	c := &Controller{svc: svc, logger: logging.NewLoggerWithOutput(io.Discard)}

	req := httptest.NewRequest(http.MethodGet, "/analytics/principals/target-principal", nil)
	req.SetPathValue("id", "target-principal")
	w := httptest.NewRecorder()
	c.handleAnalyticsPrincipalByID(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d; body: %s", w.Code, http.StatusUnauthorized, w.Body)
	}
}

func TestHandleAnalyticsPrincipalByID_InvalidDays(t *testing.T) {
	t.Parallel()
	svc := &Service{usage: newMockUsageRepo(), logger: logging.NewLoggerWithOutput(io.Discard)}
	c := &Controller{svc: svc, logger: logging.NewLoggerWithOutput(io.Discard)}

	req := httptest.NewRequest(http.MethodGet, "/analytics/principals/target-principal?days=14", nil)
	req.SetPathValue("id", "target-principal")
	req = req.WithContext(token.WithClaims(req.Context(), humanClaimsForHandler("t1", "admin-1")))
	w := httptest.NewRecorder()
	c.handleAnalyticsPrincipalByID(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body: %s", w.Code, http.StatusBadRequest, w.Body)
	}
}

// Every analytics read takes the reader's time zone, refuses one it does not
// know and counts UTC days without one.
func TestAnalyticsHandlers_TimeZone(t *testing.T) {
	t.Parallel()
	usage := newMockUsageRepo()
	logger := logging.NewLoggerWithOutput(io.Discard)
	c := &Controller{svc: &Service{usage: usage, logger: logger}, logger: logger}
	for name, handler := range map[string]http.HandlerFunc{
		"me": c.handleAnalyticsMe, "tenant": c.handleAnalytics, "one principal": c.handleAnalyticsPrincipalByID,
		"principals": c.handleAnalyticsPrincipals, "started by": c.handleAnalyticsStartedBy,
	} {
		for query, want := range map[string]int{
			"": http.StatusOK, "?time_zone=Asia/Ho_Chi_Minh": http.StatusOK, "?time_zone=Mars/Olympus": http.StatusBadRequest,
		} {
			req := httptest.NewRequest(http.MethodGet, "/analytics"+query, nil)
			req.SetPathValue("id", "someone")
			w := httptest.NewRecorder()
			handler(w, req.WithContext(token.WithClaims(req.Context(), humanClaimsForHandler("t1", "admin-1"))))
			if w.Code != want {
				t.Errorf("%s%s = %d, want %d", name, query, w.Code, want)
			}
		}
	}
	for query, want := range map[string]string{"": "UTC", "?time_zone=Asia/Ho_Chi_Minh": "Asia/Ho_Chi_Minh"} {
		q := httptest.NewRequest(http.MethodGet, "/analytics"+query, nil).URL.Query()
		if f, _, err := parseAnalyticsFilter(q); err != nil || f.Location.String() != want {
			t.Errorf("zone of %q = %v, %v; want %s", query, f.Location, err, want)
		}
	}
}
