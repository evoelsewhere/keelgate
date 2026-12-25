package inferencegw

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
)

func getStartedBy(usage *mockInferenceUsageRepository, query string) *httptest.ResponseRecorder {
	logger := logging.NewLoggerWithOutput(io.Discard)
	c := &Controller{svc: &Service{usage: usage, logger: logger}, logger: logger}
	req := httptest.NewRequest(http.MethodGet, "/analytics/started-by"+query, nil)
	req = req.WithContext(token.WithClaims(req.Context(), makeClaims("t1", "admin-1", token.PrincipalTypeHuman, "")))
	w := httptest.NewRecorder()
	c.handleAnalyticsStartedBy(w, req)
	return w
}

// The read takes its tenant from the token and its window from days.
func TestHandleAnalyticsStartedBy(t *testing.T) {
	usage := &mockInferenceUsageRepository{}
	if w := getStartedBy(usage, "?days=7&tenant_id=t2"); w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	if usage.startedByTenant != "t1" {
		t.Errorf("tenant = %q, want the token's", usage.startedByTenant)
	}
	if want := usagewindow.Day(time.Now().UTC(), -6); !usage.startedBySince.Equal(want) {
		t.Errorf("window starts %s, want %s: 7 days with today", usage.startedBySince, want)
	}

	if w := getStartedBy(&mockInferenceUsageRepository{}, ""); strings.TrimSpace(w.Body.String()) != `{"people":[]}` {
		t.Errorf("empty read = %s, want an empty list", w.Body)
	}
	if w := getStartedBy(&mockInferenceUsageRepository{}, "?days=365"); w.Code != http.StatusBadRequest {
		t.Errorf("days=365 status = %d, want 400", w.Code)
	}
}
