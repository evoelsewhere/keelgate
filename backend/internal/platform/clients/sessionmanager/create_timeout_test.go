package sessionmanager

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// CreateSession outlasts the limit of every other call: a session takes longer to start.
func TestCreateSession_OutlastsTheCallLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(srv.Close)
	logger := logging.NewLoggerWithOutput(io.Discard)
	c := NewClient(logger, func(context.Context) (string, error) { return "t", nil })
	c.Base = httpclient.New(tracerName, logger, 20*time.Millisecond)

	if err := c.CreateSession(context.Background(), Target{URL: srv.URL}, CreateSessionRequest{RunID: "r1"}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
}
