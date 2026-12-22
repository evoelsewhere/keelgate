package sessionmanager

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// A bind changes nothing in the instance, so an instance that serves the route answers 200. That the route refuses a
// caller without a token is covered with the other routes in server_auth_test.go.
func TestHandleBound(t *testing.T) {
	c := &Controller{logger: logging.NewLoggerWithOutput(io.Discard)}
	rec := httptest.NewRecorder()
	c.handleBound(rec, httptest.NewRequest(http.MethodGet, "/health/bound", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (body %s)", rec.Code, rec.Body)
	}
}
