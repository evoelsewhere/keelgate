package sessionmanager

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// stubRunner is a minimal Runner that can be configured to return an error
// from Close() and signals when its event channel has been drained.
type stubRunner struct {
	events   chan Event
	closeErr error
	closed   chan struct{}
}

func newStubRunner(closeErr error) *stubRunner {
	return &stubRunner{
		events:   make(chan Event),
		closeErr: closeErr,
		closed:   make(chan struct{}),
	}
}

func (r *stubRunner) Start(_ context.Context, _ string) error             { return nil }
func (r *stubRunner) Send(_ context.Context, _ string) error              { return nil }
func (r *stubRunner) SendToolResult(_ context.Context, _, _ string) error { return nil }
func (r *stubRunner) Events() <-chan Event                                { return r.events }
func (r *stubRunner) Interrupt() error                                    { return nil }
func (r *stubRunner) SessionID() string                                   { return "" }
func (r *stubRunner) RecordText() <-chan struct{}                         { return nil }
func (r *stubRunner) NewResumeRunner() Runner                             { return nil }
func (r *stubRunner) Close() error {
	select {
	case <-r.closed:
	default:
		close(r.closed)
		close(r.events)
	}
	return r.closeErr
}

// completionNotifier records whether CompleteRun was called.
type completionNotifier struct {
	NoopNotifier
	done chan struct{}
}

func (n *completionNotifier) CompleteRun(_ context.Context, _ string, _ string, _ bool) error {
	select {
	case <-n.done:
	default:
		close(n.done)
	}
	return nil
}

// TestClose_RunnerErrorStillDrainsGoroutine verifies that when runner.Close()
// returns a non-nil error, Registry.Close() still waits for the drain goroutine
// to finish before returning (i.e. completeDrain fires CompleteRun, no goroutine
// leak).
func TestClose_RunnerErrorStillDrainsGoroutine(t *testing.T) {
	closeErr := errors.New("subprocess exited non-zero")
	runner := newStubRunner(closeErr)

	notifier := &completionNotifier{done: make(chan struct{})}
	reg, _ := newTestRegistry(t, notifier)

	cfg := SessionConfig{
		RunID:  "run-err",
		Runner: runner,
	}
	if err := reg.Create(context.Background(), cfg); err != nil {
		t.Fatalf("Create: %v", err)
	}

	err := reg.Close(context.Background(), "run-err")
	if !errors.Is(err, closeErr) {
		t.Fatalf("Close returned %v, want %v", err, closeErr)
	}

	// After Close returns, completeDrain must have already run. We verify by
	// checking that CompleteRun was called — with a short timeout to guard
	// against a regression that re-introduces the goroutine leak.
	select {
	case <-notifier.done:
		// Drain goroutine completed as expected.
	case <-time.After(2 * time.Second):
		t.Fatal("drain goroutine did not complete after Close returned an error (goroutine leak)")
	}
}

// exitedRunner is a runner whose adapter has exited on its own: its event
// stream is already closed, and Close records that it was called.
type exitedRunner struct {
	stubRunner
}

func (r *exitedRunner) Close() error {
	select {
	case <-r.closed:
	default:
		close(r.closed)
	}
	return nil
}

// A session whose adapter exits on its own, such as a killed harness, still
// closes its runner.
func TestDrain_ClosesRunnerWhenAdapterExits(t *testing.T) {
	runner := &exitedRunner{stubRunner: *newStubRunner(nil)}
	close(runner.events)

	notifier := &completionNotifier{done: make(chan struct{})}
	reg, _ := newTestRegistry(t, notifier)
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-exited", Runner: runner}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	select {
	case <-runner.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("runner was not closed after its adapter exited")
	}
}

// endingNotifier records how each run was reported to have ended.
type endingNotifier struct {
	NoopNotifier
	ends chan string
}

func newEndingNotifier() *endingNotifier { return &endingNotifier{ends: make(chan string, 4)} }

func (n *endingNotifier) CompleteRun(_ context.Context, _ string, from string, failed bool) error {
	if failed {
		n.ends <- from + " failed"
		return nil
	}
	n.ends <- from + " completed"
	return nil
}

func (n *endingNotifier) end(t *testing.T) string {
	t.Helper()
	select {
	case end := <-n.ends:
		return end
	case <-time.After(time.Second):
		t.Fatal("the end of the run was not reported")
		return ""
	}
}

func startStoppable(t *testing.T, survives bool) (*Registry, *scriptRunner, *endingNotifier) {
	t.Helper()
	n := newEndingNotifier()
	reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), n, time.Minute, testBrand)
	r := newScriptRunner()
	r.survives, r.resume = survives, newScriptRunner()
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	return reg, r, n
}

// A drain deadline that lands during a user stop ends the run as failed and starts no new process.
func TestCloseAll_DuringAUserStopDoesNotResume(t *testing.T) {
	reg, r, n := startStoppable(t, true)
	pushEvent(t, r, EventTypeTextDelta)
	if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
		t.Fatal(err)
	}

	reg.CloseAll(context.Background())

	if got := n.end(t); got != "active failed" {
		t.Errorf("run ended %q, want active failed", got)
	}
	if got := r.resume.started.Load(); got != 0 {
		t.Errorf("the harness was started %d times after the close", got)
	}
}

// A close that lands while the stopped session resumes still ends the run.
func TestClose_WhileAStoppedSessionResumesReportsItsEnd(t *testing.T) {
	reg, r, n := startStoppable(t, false)
	r.resume.startGate, r.resume.starting = make(chan struct{}), make(chan struct{})
	if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.resume.starting:
	case <-time.After(time.Second):
		t.Fatal("the stopped session did not resume")
	}
	closed := make(chan error, 1)
	go func() { closed <- reg.Close(context.Background(), "run-1") }()
	waitFor(t, "the close to claim the session", func() bool { return reg.ActiveCount() == 0 })

	close(r.resume.startGate)

	if got := n.end(t); got != "idle completed" {
		t.Errorf("run ended %q, want idle completed", got)
	}
	if err := answer(t, closed, "the close"); err != nil {
		t.Errorf("Close: %v", err)
	}
}

// slowCloseRunner takes its time to close, as a harness process does to exit.
type slowCloseRunner struct{ *scriptRunner }

func (r slowCloseRunner) Close() error {
	time.Sleep(200 * time.Millisecond)
	return r.scriptRunner.Close()
}

// A session that the registry no longer holds, but whose drain has not ended, has its end reported before CloseAll returns.
func TestCloseAll_WaitsForASessionThatIsEnding(t *testing.T) {
	remove := map[string]func(t *testing.T, reg *Registry, r slowCloseRunner){
		"closing as idle": func(t *testing.T, reg *Registry, r slowCloseRunner) {
			endTurn(t, r.scriptRunner)
			waitFor(t, "the idle close", func() bool { return reg.ActiveCount() == 0 })
		},
		"killed for memory": func(_ *testing.T, reg *Registry, _ slowCloseRunner) {
			s := reg.takeNewest()
			s.cancel()
			go func() { _ = s.runner.Close() }()
		},
	}
	for name, end := range remove {
		t.Run(name, func(t *testing.T) {
			n := newEndingNotifier()
			reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), n, 20*time.Millisecond, testBrand)
			r := slowCloseRunner{newScriptRunner()}
			if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
				t.Fatal(err)
			}
			end(t, reg, r)

			reg.CloseAll(context.Background())

			select {
			case <-n.ends:
			default:
				t.Fatal("CloseAll returned before the end was reported")
			}
		})
	}
}

// A close does not wait for the idle report of a stopped session, which repeats while keelgate-agents is away.
func TestClose_DuringTheIdleReportOfAStopDoesNotWaitForIt(t *testing.T) {
	n := newGatedNotifier()
	n.idleGate = make(chan struct{})
	defer close(n.idleGate)
	reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), n, time.Minute, testBrand)
	reg.closeReportWait = 50 * time.Millisecond
	r := newScriptRunner()
	r.resume = newScriptRunner()
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
		t.Fatal(err)
	}
	<-n.entered

	closed := make(chan error, 1)
	go func() { closed <- reg.Close(context.Background(), "run-1") }()

	if err := answer(t, closed, "a close while the idle report waits"); err != nil {
		t.Errorf("Close: %v", err)
	}
}
