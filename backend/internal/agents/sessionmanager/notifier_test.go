package sessionmanager

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// ── Notify ────────────────────────────────────────────────────────────────────

func TestHTTPNotifier_Notify_2xxSucceeds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	n := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard))
	if err := n.Notify(context.Background(), "run-1", Event{Type: EventTypeTextDelta}); err != nil {
		t.Errorf("unexpected error for 204: %v", err)
	}
}

func TestHTTPNotifier_Notify_Non2xxReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("something went wrong")) //nolint:errcheck
	}))
	defer srv.Close()

	n := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard))
	err := n.Notify(context.Background(), "run-1", Event{Type: EventTypeTextDelta})
	if err == nil {
		t.Fatal("expected error for 500 response, got nil")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("error should mention status code, got: %v", err)
	}
	if !strings.Contains(err.Error(), "something went wrong") {
		t.Errorf("error should include response body, got: %v", err)
	}
}

func TestHTTPNotifier_Notify_4xxReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte("run not found")) //nolint:errcheck
	}))
	defer srv.Close()

	n := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard))
	err := n.Notify(context.Background(), "run-1", Event{Type: EventTypeTextDelta})
	if err == nil {
		t.Fatal("expected error for 404 response, got nil")
	}
}

// ── CompleteRun ───────────────────────────────────────────────────────────────

func TestHTTPNotifier_CompleteRun_2xxSucceeds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	n := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard))
	if err := n.CompleteRun(context.Background(), "run-1", "active", false); err != nil {
		t.Errorf("unexpected error for 204: %v", err)
	}
}

func TestHTTPNotifier_CompleteRun_Non2xxReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte("state conflict")) //nolint:errcheck
	}))
	defer srv.Close()

	n := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard))
	err := n.CompleteRun(context.Background(), "run-1", "active", false)
	if err == nil {
		t.Fatal("expected error for 409 response, got nil")
	}
	if !strings.Contains(err.Error(), "409") {
		t.Errorf("error should mention status code, got: %v", err)
	}
}

// ── SetSummary ────────────────────────────────────────────────────────────────

func TestHTTPNotifier_SetSummary_PostsSummaryToRunURL(t *testing.T) {
	var gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	n := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard))
	if err := n.SetSummary(context.Background(), "run-1", "Refactor the auth module"); err != nil {
		t.Fatalf("unexpected error for 204: %v", err)
	}
	if gotPath != "/internal/runs/run-1/summary" {
		t.Errorf("path = %q, want /internal/runs/run-1/summary", gotPath)
	}
	if !strings.Contains(gotBody, "Refactor the auth module") {
		t.Errorf("body should carry the summary, got: %q", gotBody)
	}
}

func TestHTTPNotifier_SetSummary_Non2xxReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("boom")) //nolint:errcheck
	}))
	defer srv.Close()

	n := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard))
	err := n.SetSummary(context.Background(), "run-1", "x")
	if err == nil {
		t.Fatal("expected error for 500 response, got nil")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("error should mention status code, got: %v", err)
	}
}

// ── ProvisionSandbox ──────────────────────────────────────────────────────────

func TestHTTPNotifier_ProvisionSandbox_OKReturnsEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"endpoint":"10.0.0.1:50051","exec_token":"tok-1"}`)) //nolint:errcheck
	}))
	defer srv.Close()

	n := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard))
	sandbox, err := n.ProvisionSandbox(context.Background(), "run-1", "", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sandbox.Endpoint != "10.0.0.1:50051" {
		t.Errorf("endpoint = %q, want 10.0.0.1:50051", sandbox.Endpoint)
	}
	if sandbox.ExecToken != "tok-1" {
		t.Errorf("exec token = %q, want tok-1", sandbox.ExecToken)
	}
}

func TestHTTPNotifier_ProvisionSandbox_Non2xxReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte("run not found")) //nolint:errcheck
	}))
	defer srv.Close()

	n := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard))
	_, err := n.ProvisionSandbox(context.Background(), "run-1", "", false)
	if err == nil {
		t.Fatal("expected error for 404 response, got nil")
	}
	if !strings.Contains(err.Error(), "404") {
		t.Errorf("error should mention status code, got: %v", err)
	}
}

// No code path passes ahead: the request carries no query, and the environment
// travels in the body.
func TestHTTPNotifier_ProvisionSandbox_NoAheadQuery(t *testing.T) {
	var gotQuery, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"endpoint":"10.0.0.5:50051","exec_token":"tok-1","canary_host":"pypi.org"}`))
	}))
	defer srv.Close()

	n := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard))
	sandbox, err := n.ProvisionSandbox(context.Background(), "run-1", "", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sandbox.CanaryHost != "pypi.org" {
		t.Errorf("canary host = %q, want the one keelgate-agents chose", sandbox.CanaryHost)
	}
	if gotQuery != "" {
		t.Errorf("query = %q, want none", gotQuery)
	}
	if gotPath != "/internal/runs/run-1/provision-sandbox" {
		t.Errorf("path = %q", gotPath)
	}
}

// GetSandbox must tell "this run has no sandbox" (404) apart from a failed
// lookup. Collapsing them tells the agent to provision a sandbox whenever
// keelgate-agents is briefly unreachable.
func TestHTTPNotifier_GetSandbox(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    int
		body      string
		wantFound bool
		wantErr   bool
	}{
		{name: "has one", status: http.StatusOK, body: `{"endpoint":"10.0.0.5:50051","exec_token":"tok-1"}`, wantFound: true},
		{name: "has none", status: http.StatusNotFound, body: `{"code":"resource_not_found"}`},
		{name: "lookup failed", status: http.StatusInternalServerError, body: `{"code":"internal_error"}`, wantErr: true},
		{name: "half an answer", status: http.StatusOK, body: `{"endpoint":"10.0.0.5:50051"}`, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gotPath string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body)) //nolint:errcheck
			}))
			defer srv.Close()

			n := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard))
			sb, found, err := n.GetSandbox(context.Background(), "run-1")

			if tc.wantErr != (err != nil) {
				t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
			}
			if found != tc.wantFound {
				t.Errorf("found = %v, want %v", found, tc.wantFound)
			}
			if tc.wantFound && sb.ExecToken != "tok-1" {
				t.Errorf("sandbox = %+v", sb)
			}
			if gotPath != "/internal/runs/run-1/sandbox" {
				t.Errorf("path = %q", gotPath)
			}
		})
	}
}

// Only keelgate-agents' own 404 means "this run has no sandbox". A stale route
// during a rolling deploy answers 404 too, and reading that as no sandbox
// tells the agent to provision one it may already have.
func TestHTTPNotifier_GetSandbox_UnlabelledNotFoundIsAnError(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "nginx style", body: "404 page not found"},
		{name: "different code", body: `{"code":"route_not_found"}`},
		{name: "empty body", body: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				w.Write([]byte(tc.body)) //nolint:errcheck
			}))
			defer srv.Close()

			n := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard))
			_, found, err := n.GetSandbox(context.Background(), "run-1")
			if err == nil {
				t.Fatal("a 404 without the resource_not_found code was read as no sandbox")
			}
			if found {
				t.Error("found = true on an error")
			}
		})
	}
}

// ── Repeats ───────────────────────────────────────────────────────────────────

// scripted answers each request with the next status, then with 204. It records the bodies it accepted.
type scripted struct {
	mu       sync.Mutex
	statuses []int
	// delay holds the first answer, past the caller's timeout.
	delay    time.Duration
	calls    int
	accepted []string
}

func (s *scripted) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.calls++
	status, delay := http.StatusNoContent, time.Duration(0)
	if len(s.statuses) > 0 {
		status, s.statuses = s.statuses[0], s.statuses[1:]
	}
	if s.calls == 1 {
		delay = s.delay
	}
	if status < 300 {
		s.accepted = append(s.accepted, string(body))
	}
	s.mu.Unlock()
	time.Sleep(delay)
	w.WriteHeader(status)
}

func (s *scripted) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// quickNotifier repeats within milliseconds.
func quickNotifier(url string) *HTTPNotifier {
	n := NewHTTPNotifier(url, logging.NewLoggerWithOutput(io.Discard))
	n.firstWait, n.maxWait, n.outageLimit = time.Millisecond, 4*time.Millisecond, time.Second
	return n
}

var reports = map[string]func(n *HTTPNotifier) error{
	"state": func(n *HTTPNotifier) error { return n.CompleteRun(context.Background(), "run-1", "active", false) },
	"event": func(n *HTTPNotifier) error {
		return n.Notify(context.Background(), "run-1", Event{Type: EventTypeMessageComplete, Payload: json.RawMessage(`{}`)})
	},
	"streamed": func(n *HTTPNotifier) error {
		return n.Notify(context.Background(), "run-1", Event{Type: EventTypeTextDelta, Payload: json.RawMessage(`{}`)})
	},
}

func TestHTTPNotifier_RepeatsWhatKeelgateAgentsDidNotTake(t *testing.T) {
	tests := []struct {
		name  string
		setup func(s *scripted)
		// repeated lists the reports that are sent again.
		repeated []string
	}{
		{name: "502", setup: func(s *scripted) { s.statuses = []int{502} }, repeated: []string{"state", "event"}},
		{name: "503", setup: func(s *scripted) { s.statuses = []int{503} }, repeated: []string{"state", "event"}},
		{name: "504", setup: func(s *scripted) { s.statuses = []int{504} }, repeated: []string{"state", "event"}},
		{name: "500", setup: func(s *scripted) { s.statuses = []int{500} }, repeated: []string{"state"}},
		{name: "a timeout after the request was sent", setup: func(s *scripted) { s.delay = 600 * time.Millisecond }, repeated: []string{"state"}},
		{name: "409", setup: func(s *scripted) { s.statuses = []int{409} }},
		{name: "404", setup: func(s *scripted) { s.statuses = []int{404} }},
	}
	for _, tt := range tests {
		for kind, report := range reports {
			t.Run(tt.name+"/"+kind, func(t *testing.T) {
				s := &scripted{}
				tt.setup(s)
				srv := httptest.NewServer(s)
				defer srv.Close()
				n := quickNotifier(srv.URL)
				n.lifecycleClient = httpclient.New(tracerName, logging.NewLoggerWithOutput(io.Discard), 300*time.Millisecond)
				n.client = n.lifecycleClient

				err := report(n)

				want := 1
				if slices.Contains(tt.repeated, kind) {
					want = 2
				}
				if got := s.count(); got != want {
					t.Errorf("requests = %d, want %d (err %v)", got, want, err)
				}
				if want == 2 && err != nil {
					t.Errorf("err = %v after the repeat", err)
				}
			})
		}
	}
}

// A refused connection is repeated until keelgate-agents listens again.
func TestHTTPNotifier_RepeatsARefusedConnection(t *testing.T) {
	for _, kind := range []string{"state", "event"} {
		t.Run(kind, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := listener.Addr().String()
			_ = listener.Close()
			s := &scripted{}
			srv := &http.Server{Addr: addr, Handler: s, ReadHeaderTimeout: time.Second}
			defer srv.Close()
			go func() {
				time.Sleep(30 * time.Millisecond)
				_ = srv.ListenAndServe()
			}()

			if err := reports[kind](quickNotifier("http://" + addr)); err != nil {
				t.Errorf("err = %v", err)
			}
			if got := s.count(); got != 1 {
				t.Errorf("requests = %d, want the one that arrived", got)
			}
		})
	}
}

func TestHTTPNotifier_KeepsEventsInOrderAcrossAnOutage(t *testing.T) {
	s := &scripted{statuses: []int{503, 503, 503}}
	srv := httptest.NewServer(s)
	defer srv.Close()
	n := quickNotifier(srv.URL)
	for _, delta := range []string{"first", "second"} {
		ev := Event{Type: EventTypeToolUse, Payload: json.RawMessage(`{"id":"` + delta + `"}`)}
		if err := n.Notify(context.Background(), "run-1", ev); err != nil {
			t.Fatalf("Notify %s: %v", delta, err)
		}
	}
	if len(s.accepted) != 2 || !strings.Contains(s.accepted[0], "first") || !strings.Contains(s.accepted[1], "second") {
		t.Errorf("accepted = %v, want first then second", s.accepted)
	}
}

// The limit belongs to the outage: once it has passed, each report is tried once until one gets through.
func TestHTTPNotifier_StopsRepeatingInALongOutage(t *testing.T) {
	down := make([]int, 1000)
	for i := range down {
		down[i] = http.StatusServiceUnavailable
	}
	s := &scripted{statuses: down}
	srv := httptest.NewServer(s)
	defer srv.Close()
	n := quickNotifier(srv.URL)
	n.outageLimit = 40 * time.Millisecond

	if err := reports["state"](n); err == nil {
		t.Fatal("want the report to give up")
	}
	before := s.count()
	if err := reports["event"](n); err == nil {
		t.Fatal("want an error while keelgate-agents is away")
	}
	if got := s.count() - before; got != 1 {
		t.Errorf("tries after the limit = %d, want 1", got)
	}

	s.mu.Lock()
	s.statuses = nil
	s.mu.Unlock()
	if err := reports["state"](n); err != nil {
		t.Fatalf("after keelgate-agents came back: %v", err)
	}
	s.mu.Lock()
	s.statuses = []int{503}
	s.mu.Unlock()
	if err := reports["event"](n); err != nil {
		t.Errorf("the next outage was not repeated: %v", err)
	}
}

// An outage counts from the start of the first try that failed. A slow try must not give later reports more time.
func TestHTTPNotifier_ASlowTryCountsForTheOutage(t *testing.T) {
	tries := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if tries++; tries == 1 {
			time.Sleep(60 * time.Millisecond)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	n := quickNotifier(srv.URL)
	n.outageLimit = 40 * time.Millisecond

	for range 2 {
		if err := reports["state"](n); err == nil {
			t.Fatal("want an error while keelgate-agents is away")
		}
	}

	if tries != 2 {
		t.Errorf("tries = %d, want one for each report", tries)
	}
}

// A close during an outage returns, and the report of the run's end still goes out.
func TestClose_DuringAnOutageReturnsAndReportsTheEnd(t *testing.T) {
	var down atomic.Bool
	down.Store(true)
	ended := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/state") {
			body, _ := io.ReadAll(r.Body)
			ended <- string(body)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), quickNotifier(srv.URL), time.Minute, testBrand)
	reg.closeReportWait = 50 * time.Millisecond
	r := newScriptRunner()
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatal(err)
	}
	pushEvent(t, r, EventTypeToolUse) // the drain waits in its report

	closed := make(chan error, 1)
	go func() { closed <- reg.Close(context.Background(), "run-1") }()
	if err := answer(t, closed, "a close during an outage"); err != nil {
		t.Errorf("Close: %v", err)
	}
	down.Store(false)

	select {
	case body := <-ended:
		if !strings.Contains(body, `"completed"`) {
			t.Errorf("end report = %s", body)
		}
	case <-time.After(time.Second):
		t.Error("the end of the run was not reported")
	}
}

// One state report that always fails ends, although other reports get through and end each outage.
func TestReport_OneThatAlwaysFailsEndsWhileOthersGetThrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "run-bad") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	n := quickNotifier(srv.URL)
	n.outageLimit = 50 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			_ = n.IdleRun(ctx, "run-good")
			time.Sleep(2 * time.Millisecond)
		}
	}()

	done := make(chan error, 1)
	go func() { done <- n.CompleteRun(ctx, "run-bad", "active", false) }()

	if err := answer(t, done, "a report that fails for 50 ms"); err == nil {
		t.Error("the report succeeded")
	}
}
