package sessionmanager

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const testOutageLimit = 10 * time.Millisecond

// stateServer is keelgate-agents as the state reports of one run see it.
type stateServer struct {
	mu sync.Mutex
	// status answers every request when set, as while keelgate-agents is away.
	status int
	// asked counts the state reports received, and taken holds the state of each one accepted.
	asked int
	taken []string
}

func (f *stateServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var report struct {
		To string `json:"to"`
	}
	isState := strings.HasSuffix(r.URL.Path, "/state")
	if isState {
		_ = json.NewDecoder(r.Body).Decode(&report)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if isState {
		f.asked++
	}
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	if isState {
		f.taken = append(f.taken, report.To)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *stateServer) answer(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

func (f *stateServer) seen() (int, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked, slices.Clone(f.taken)
}

// outlastReports waits until the notifier has given up on every report made so far.
func outlastReports() { time.Sleep(10 * testOutageLimit) }

func startReporting(t *testing.T) (*Registry, *scriptRunner, *stateServer) {
	t.Helper()
	server := &stateServer{}
	srv := httptest.NewServer(server)
	t.Cleanup(srv.Close)
	logger := logging.NewLoggerWithOutput(io.Discard)
	notifier := NewHTTPNotifier(srv.URL, logger)
	notifier.firstWait, notifier.maxWait, notifier.outageLimit = time.Millisecond, 2*time.Millisecond, testOutageLimit
	reg := NewRegistry(logger, t.TempDir(), notifier, time.Minute, testBrand)
	reg.endReportWait = 5 * time.Millisecond
	r := newScriptRunner()
	r.resume = newScriptRunner()
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() {
		server.answer(0)
		_ = reg.Close(context.Background(), "run-1")
	})
	return reg, r, server
}

func waitForTaken(t *testing.T, server *stateServer, want ...string) {
	t.Helper()
	waitFor(t, strings.Join(want, ", ")+" to be taken", func() bool {
		_, taken := server.seen()
		return slices.Equal(taken, want)
	})
}

func TestStateReport_SentAgainUntilTaken(t *testing.T) {
	tests := []struct {
		name string
		// run makes the session report while keelgate-agents is away.
		run  func(t *testing.T, reg *Registry, r *scriptRunner, server *stateServer)
		want []string
	}{
		{
			name: "the end of a turn",
			run: func(t *testing.T, _ *Registry, r *scriptRunner, server *stateServer) {
				server.answer(http.StatusServiceUnavailable)
				endTurn(t, r)
			},
			want: []string{"idle"},
		},
		{
			name: "the start of a turn",
			run: func(t *testing.T, _ *Registry, r *scriptRunner, server *stateServer) {
				endTurn(t, r)
				waitForTaken(t, server, "idle")
				server.answer(http.StatusServiceUnavailable)
				pushEvent(t, r, EventTypeTextDelta)
			},
			want: []string{"idle", "active"},
		},
		{
			name: "a stopped turn",
			run: func(t *testing.T, reg *Registry, _ *scriptRunner, server *stateServer) {
				server.answer(http.StatusServiceUnavailable)
				if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
					t.Fatalf("Interrupt: %v", err)
				}
			},
			want: []string{"idle"},
		},
		{
			name: "a newer report replaces one not taken",
			run: func(t *testing.T, _ *Registry, r *scriptRunner, server *stateServer) {
				server.answer(http.StatusServiceUnavailable)
				endTurn(t, r)
				pushEvent(t, r, EventTypeTextDelta)
			},
			want: []string{"active"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg, r, server := startReporting(t)

			tt.run(t, reg, r, server)
			outlastReports()
			server.answer(0)

			waitForTaken(t, server, tt.want...)
			outlastReports()
			if _, taken := server.seen(); !slices.Equal(taken, tt.want) {
				t.Errorf("taken reports = %v, want %v", taken, tt.want)
			}
		})
	}
}

func TestStateReport_RefusedIsNotSentAgain(t *testing.T) {
	_, r, server := startReporting(t)
	server.answer(http.StatusConflict)

	endTurn(t, r)
	waitFor(t, "the report", func() bool { asked, _ := server.seen(); return asked > 0 })
	outlastReports()

	if asked, _ := server.seen(); asked != 1 {
		t.Errorf("state reports = %d, want 1", asked)
	}
}
