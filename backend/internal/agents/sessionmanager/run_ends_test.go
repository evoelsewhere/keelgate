package sessionmanager

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The end of a run is reported however long keelgate-agents was away, with its reason first. Until then the instance
// answers for the run.
func TestReportEnd_SurvivesALongOutage(t *testing.T) {
	var down atomic.Bool
	down.Store(true)
	taken := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		body, _ := io.ReadAll(r.Body)
		taken <- filepath.Base(r.URL.Path) + " " + string(body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	n := quickNotifier(srv.URL)
	n.outageLimit = 20 * time.Millisecond
	reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), n, time.Minute, testBrand)
	reg.reportAgainWait = 5 * time.Millisecond
	r := newScriptRunner()
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatal(err)
	}
	r.stop() // the harness exits, which fails the run
	waitFor(t, "the session to end", func() bool { return reg.ActiveCount() == 0 })
	time.Sleep(10 * n.outageLimit)
	if got := reg.RunIDs(); !slices.Equal(got, []string{"run-1"}) {
		t.Errorf("runs = %v before the end was reported, want run-1", got)
	}

	down.Store(false)

	for _, want := range []string{`events {"type":"run_error"`, `state {"from":"active","to":"failed"}`} {
		select {
		case got := <-taken:
			if !strings.HasPrefix(got, want) {
				t.Errorf("report %s, want %s", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("no report %s", want)
		}
	}
	waitFor(t, "the instance to forget the run", func() bool { return len(reg.RunIDs()) == 0 })
}

func TestHandleListSessions(t *testing.T) {
	c, _ := sandboxTestController(t)
	for _, want := range []string{`{"run_ids":[]}`, `{"run_ids":["run-1"]}`} {
		w := httptest.NewRecorder()
		c.handleListSessions(w, httptest.NewRequest(http.MethodGet, "/sessions", nil))
		if got := strings.TrimSpace(w.Body.String()); w.Code != http.StatusOK || got != want {
			t.Errorf("answer %d %s, want %s", w.Code, got, want)
		}
		hostSession(c.registry, "run-1")
	}
}
