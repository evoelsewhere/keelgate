package inferencegw

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
)

func TestHealthWindow(t *testing.T) {
	t.Parallel()
	loc, err := usagewindow.ParseZone("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 15, 20, 0, 0, loc)
	hours := healthWindow(usagewindow.Period24h, now)
	if len(hours.Buckets) != 24 || !hours.Buckets[0].Equal(now.Add(-24*time.Hour)) || !hours.BucketEnd(23).Equal(now) {
		t.Errorf("24h = %d buckets from %v to %v, want 24 hours up to now", len(hours.Buckets), hours.Buckets[0], hours.BucketEnd(23))
	}
	days := healthWindow(usagewindow.Period7d, now)
	if len(days.Buckets) != 7 || days.Buckets[6].Hour() != 0 || days.Buckets[6].Day() != 20 {
		t.Errorf("7d = %v, want the reader's days", days.Buckets)
	}
}

// Single models are judged by their last day, however long the period is.
func TestNewModelHealth_ModelsLookBackADay(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	for _, p := range []usagewindow.Period{usagewindow.Period24h, usagewindow.Period90d} {
		if got := newModelHealth(healthWindow(p, now)); !got.ModelsFrom.Equal(now.Add(-24 * time.Hour)) {
			t.Errorf("%s: models from %v, want a day ago", p, got.ModelsFrom)
		}
	}
}

func TestModelHealth_AddFailedGroupsByStatus(t *testing.T) {
	t.Parallel()
	var h ModelHealth
	h.addFailed(UsageStatusTimeout, 5, 2, FailedCallsOfModel{"a", 4})
	h.addFailed(UsageStatusTimeout, 5, 2, FailedCallsOfModel{"b", 1})
	h.addFailed(UsageStatusPolicyDenied, 1, 1, FailedCallsOfModel{"a", 1})
	want := []FailedCalls{
		{Status: UsageStatusTimeout, Count: 5, Models: []FailedCallsOfModel{{"a", 4}, {"b", 1}}, ModelsTotal: 2},
		{Status: UsageStatusPolicyDenied, Count: 1, Models: []FailedCallsOfModel{{"a", 1}}, ModelsTotal: 1},
	}
	if !reflect.DeepEqual(h.Failures, want) {
		t.Errorf("failures = %+v, want %+v", h.Failures, want)
	}
}

func TestHandleModelHealth(t *testing.T) {
	t.Parallel()
	logger := logging.NewLoggerWithOutput(io.Discard)
	for _, tc := range []struct {
		query string
		err   error
		want  int
	}{
		{"", nil, http.StatusOK},
		{"?period=24h&time_zone=Asia/Tokyo", nil, http.StatusOK},
		{"?period=1y", nil, http.StatusBadRequest},
		{"?time_zone=Mars/Olympus", nil, http.StatusBadRequest},
		{"", errors.New("connection reset"), http.StatusInternalServerError},
	} {
		usage := newMockUsageRepo()
		usage.healthErr = tc.err
		c := &Controller{svc: &Service{usage: usage, logger: logger}, logger: logger}
		req := httptest.NewRequest(http.MethodGet, "/analytics/model-health"+tc.query, nil)
		w := httptest.NewRecorder()
		c.handleModelHealth(w, req.WithContext(token.WithClaims(req.Context(), humanClaimsForHandler("t1", "admin-1"))))
		if w.Code != tc.want {
			t.Errorf("%q = %d %s, want %d", tc.query, w.Code, w.Body.String(), tc.want)
		}
		if tc.want != http.StatusOK {
			continue
		}
		if usage.healthTenant != "t1" {
			t.Errorf("%q read the calls of %q, want those of the caller's tenant", tc.query, usage.healthTenant)
		}
		// Without a call there is no latency and no hit rate.
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body["p95_latency_ms"] != nil || body["cache_hit_rate"] != nil {
			t.Errorf("%q = %s, %v; want null figures", tc.query, w.Body.String(), err)
		}
		if !strings.Contains(w.Body.String(), `"failures":[]`) || !strings.Contains(w.Body.String(), `"models":[]`) {
			t.Errorf("%q = %s, want empty lists", tc.query, w.Body.String())
		}
	}
}

func TestHandleModelHealth_WithoutClaims(t *testing.T) {
	t.Parallel()
	logger := logging.NewLoggerWithOutput(io.Discard)
	c := &Controller{svc: &Service{usage: newMockUsageRepo(), logger: logger}, logger: logger}
	w := httptest.NewRecorder()
	c.handleModelHealth(w, httptest.NewRequest(http.MethodGet, "/analytics/model-health", nil))
	if w.Code == http.StatusOK {
		t.Errorf("a caller without a token got %s", w.Body.String())
	}
}
