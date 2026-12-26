package servicehealth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func TestCheck(t *testing.T) {
	release := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /up/health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /waits/health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	mux.HandleFunc("GET /hangs/health", func(http.ResponseWriter, *http.Request) { <-release })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	defer close(release)

	c := NewClient(200*time.Millisecond, logging.NewLoggerWithOutput(io.Discard))
	for _, tc := range []struct {
		name, url string
		want      error
	}{
		{"ready", srv.URL + "/up", nil},
		{"not ready", srv.URL + "/waits", ErrNotReady},
		{"too slow", srv.URL + "/hangs", ErrNoAnswer},
		{"refused", "http://127.0.0.1:1", ErrNoAnswer},
	} {
		if err := c.Check(context.Background(), tc.url); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
}
