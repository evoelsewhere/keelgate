package sessionmanager

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// workRunner is a scriptRunner that reports work in flight, as the Claude
// runner does while subagents or background commands run.
type workRunner struct {
	*scriptRunner
	work    atomic.Int64
	changed chan struct{}
}

func newWorkRunner() *workRunner {
	return &workRunner{scriptRunner: newScriptRunner(), changed: make(chan struct{}, 1)}
}

// setWork reports a new count, as the CLI's background_tasks_changed does.
func (r *workRunner) setWork(n int64) {
	r.work.Store(n)
	select {
	case r.changed <- struct{}{}:
	default:
	}
}

func (r *workRunner) WorkChanged() <-chan struct{} { return r.changed }

func (r *workRunner) InFlightWork() int { return int(r.work.Load()) }

func newRegistryFor(t *testing.T, fallback time.Duration) (*Registry, *stateNotifier) {
	t.Helper()
	n := newStateNotifier()
	return NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), n, fallback, testBrand), n
}

func completesWithin(n *stateNotifier, d time.Duration) bool {
	select {
	case <-n.completed:
		return true
	case <-time.After(d):
		return false
	}
}

func endTurn(t *testing.T, r *scriptRunner) {
	t.Helper()
	pushEvent(t, r, EventTypeTextDelta)
	pushEvent(t, r, EventTypeMessageStop)
}

func TestCreate_IdleTimeoutSelection(t *testing.T) {
	tests := []struct {
		name string
		cfg  time.Duration
		want time.Duration
	}{
		{name: "the run's timeout wins", cfg: 7 * time.Second, want: 7 * time.Second},
		{name: "unset takes the registry's", cfg: 0, want: time.Minute},
		{name: "negative takes the registry's", cfg: -time.Second, want: time.Minute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg, _ := newRegistryFor(t, time.Minute)
			if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: newScriptRunner(), IdleTimeout: tt.cfg}); err != nil {
				t.Fatalf("Create: %v", err)
			}
			t.Cleanup(func() { _ = reg.Close(context.Background(), "run-1") })
			reg.mu.RLock()
			got := time.Duration(reg.sessions["run-1"].idleTimeout.Load())
			reg.mu.RUnlock()
			if got != tt.want {
				t.Errorf("idle timeout = %s, want %s", got, tt.want)
			}
		})
	}
}

// A trigger run with no further input completes after its own, shorter timeout,
// not the registry's.
func TestDrain_RunTimeoutClosesIdleSession(t *testing.T) {
	reg, n := newRegistryFor(t, time.Hour)
	r := newScriptRunner()
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r, IdleTimeout: 50 * time.Millisecond}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	endTurn(t, r)
	if !completesWithin(n, time.Second) {
		t.Fatal("the session did not close after the run's idle timeout")
	}
}

func TestDrain_RegistryTimeoutAppliesWhenRunHasNone(t *testing.T) {
	reg, n := newRegistryFor(t, 50*time.Millisecond)
	r := newScriptRunner()
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	endTurn(t, r)
	if !completesWithin(n, time.Second) {
		t.Fatal("the session did not close after the registry's idle timeout")
	}
}

// A person's message to a trigger run switches it to the manual timeout: the
// session that would have closed after the short one now outlives it.
func TestSetIdleTimeout_SwitchesToTheManualTimeout(t *testing.T) {
	reg, n := newRegistryFor(t, time.Hour)
	r := newScriptRunner()
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r, IdleTimeout: 80 * time.Millisecond}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close(context.Background(), "run-1") })

	if err := reg.SetIdleTimeout("run-1", time.Hour); err != nil {
		t.Fatalf("SetIdleTimeout: %v", err)
	}
	if err := reg.Send(context.Background(), "run-1", "", "also check X"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	endTurn(t, r)
	if completesWithin(n, 300*time.Millisecond) {
		t.Fatal("the session closed under the trigger timeout after a person messaged it")
	}
}

func TestSetIdleTimeout_UnknownSession(t *testing.T) {
	reg, _ := newRegistryFor(t, time.Minute)
	if err := reg.SetIdleTimeout("nope", time.Second); err != ErrSessionNotFound {
		t.Errorf("SetIdleTimeout = %v, want ErrSessionNotFound", err)
	}
}

// The switched timeout survives an interrupt, which replaces the session.
func TestInterrupt_ResumedSessionKeepsSwitchedTimeout(t *testing.T) {
	reg, n := newRegistryFor(t, time.Hour)
	r := newScriptRunner()
	r.resume = newScriptRunner()
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r, IdleTimeout: time.Hour}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := reg.SetIdleTimeout("run-1", 50*time.Millisecond); err != nil {
		t.Fatalf("SetIdleTimeout: %v", err)
	}
	pushEvent(t, r, EventTypeTextDelta)
	if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	if !completesWithin(n, time.Second) {
		t.Fatal("the resumed session did not close under the switched timeout")
	}
}

// The agent ends its turn while subagents or background tasks run. The run stays
// active until they end, however short the timeout.
func TestDrain_WorkInFlightKeepsRunActive(t *testing.T) {
	reg, n := newRegistryFor(t, 40*time.Millisecond)
	r := newWorkRunner()
	r.work.Store(2)
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close(context.Background(), "run-1") })

	endTurn(t, r.scriptRunner)
	if completesWithin(n, 250*time.Millisecond) {
		t.Fatal("the session closed while work was in flight")
	}
	if calls, _ := n.snapshot(); len(calls) != 0 {
		t.Errorf("state calls = %v, want none: the run stays active", calls)
	}

	// The work ends, the agent wakes and finishes its turn: now it is idle.
	r.setWork(0)
	endTurn(t, r.scriptRunner)
	if !completesWithin(n, time.Second) {
		t.Fatal("the session did not close once the work ended")
	}
}

// Work in flight emits nothing, so the session reports the run alive while it goes on.
func TestDrain_WorkInFlightSendsHeartbeats(t *testing.T) {
	reg, n := newRegistryFor(t, time.Second)
	reg.workHeartbeat = 10 * time.Millisecond
	r := newWorkRunner()
	r.work.Store(1)
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close(context.Background(), "run-1") })

	waitFor(t, "two heartbeats", func() bool {
		_, evs := n.snapshot()
		beats := 0
		for _, ev := range evs {
			if ev.Type == EventTypeWorkHeartbeat {
				beats++
			}
		}
		return beats >= 2
	})
}

// A long foreground command emits no events and no message_stop, so the session
// never goes idle however long it runs.
func TestDrain_QuietForegroundCommandNeverIdles(t *testing.T) {
	reg, n := newRegistryFor(t, 30*time.Millisecond)
	r := newScriptRunner()
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close(context.Background(), "run-1") })

	pushEvent(t, r, EventTypeToolUse)
	if completesWithin(n, 200*time.Millisecond) {
		t.Fatal("the session closed during a foreground command")
	}
	if calls, _ := n.snapshot(); len(calls) != 0 {
		t.Errorf("state calls = %v, want none", calls)
	}
}

func TestIdleTimeoutFromSecs(t *testing.T) {
	for secs, want := range map[int]time.Duration{-5: 0, 0: 0, 300: 300 * time.Second} {
		if got := idleTimeoutFromSecs(secs); got != want {
			t.Errorf("idleTimeoutFromSecs(%d) = %s, want %s", secs, got, want)
		}
	}
}

// The last task ends and the agent starts no turn: the run goes idle after the
// grace, so it does not wait for the reaper.
func TestDrain_IdleAfterWorkEndsWithNoNewTurn(t *testing.T) {
	reg, n := newRegistryFor(t, 40*time.Millisecond)
	reg.workGrace = 30 * time.Millisecond
	r := newWorkRunner()
	r.work.Store(1)
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	endTurn(t, r.scriptRunner)
	waitFor(t, "turn held", func() bool { _, evs := n.snapshot(); return len(evs) == 2 })

	r.setWork(0)
	if !completesWithin(n, time.Second) {
		t.Fatal("the session never went idle after its work ended")
	}
	if calls, _ := n.snapshot(); len(calls) == 0 || calls[0] != "idle" {
		t.Errorf("state calls = %v, want the run idled first", calls)
	}
}

// A task ends and the agent wakes to read the result: the new turn within the
// grace means the run never flaps to idle.
func TestDrain_NewTurnWithinGraceKeepsRunActive(t *testing.T) {
	reg, n := newRegistryFor(t, 40*time.Millisecond)
	reg.workGrace = 150 * time.Millisecond
	r := newWorkRunner()
	r.work.Store(1)
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close(context.Background(), "run-1") })
	endTurn(t, r.scriptRunner)
	waitFor(t, "turn held", func() bool { _, evs := n.snapshot(); return len(evs) == 2 })

	r.setWork(0)
	pushEvent(t, r.scriptRunner, EventTypeTextDelta)
	if completesWithin(n, 400*time.Millisecond) {
		t.Fatal("the session closed while the agent was working on the result")
	}
	if calls, _ := n.snapshot(); len(calls) != 0 {
		t.Errorf("state calls = %v, want none", calls)
	}
}

// The timeout moves only with a delivered message: a failed send leaves a
// trigger run on its own timeout.
func TestHandleSendMessage_PersonSwitchAppliesOnlyWhenDelivered(t *testing.T) {
	tests := []struct {
		name          string
		sendErr       error
		want          time.Duration
		wantTriggered bool
	}{
		{name: "delivered", want: 20 * time.Minute},
		{name: "send failed", sendErr: io.ErrClosedPipe, want: 5 * time.Minute, wantTriggered: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg, _ := newRegistryFor(t, time.Hour)
			r := newScriptRunner()
			r.sendErr = tt.sendErr
			if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r, IdleTimeout: 5 * time.Minute, Triggered: true}); err != nil {
				t.Fatalf("Create: %v", err)
			}
			t.Cleanup(func() { _ = reg.Close(context.Background(), "run-1") })
			ctrl := &Controller{logger: logging.NewLoggerWithOutput(io.Discard), registry: reg}

			req := httptest.NewRequest(http.MethodPost, "/session/run-1/messages", strings.NewReader(`{"content":"hi","idle_timeout_secs":1200,"from_person":true}`))
			req.SetPathValue("runID", "run-1")
			req.Header.Set("Content-Type", "application/json")
			ctrl.handleSendMessage(httptest.NewRecorder(), req)

			reg.mu.RLock()
			got := time.Duration(reg.sessions["run-1"].idleTimeout.Load())
			triggered := reg.sessions["run-1"].triggered.Load()
			reg.mu.RUnlock()
			if got != tt.want {
				t.Errorf("idle timeout = %s, want %s", got, tt.want)
			}
			if triggered != tt.wantTriggered {
				t.Errorf("triggered = %v, want %v", triggered, tt.wantTriggered)
			}
		})
	}
}

// A Monitor task runs and the agent starts turns of its own: each one ends with
// the task still running, so the run stays active however short the timeout.
func TestDrain_OwnTurnWhileMonitorRunsKeepsRunActive(t *testing.T) {
	reg, n := newRegistryFor(t, 40*time.Millisecond)
	reg.workGrace = time.Minute
	r := newWorkRunner()
	r.work.Store(1) // the Monitor
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close(context.Background(), "run-1") })

	endTurn(t, r.scriptRunner)
	waitFor(t, "turn held", func() bool { _, evs := n.snapshot(); return len(evs) == 2 })
	endTurn(t, r.scriptRunner) // a turn the agent starts itself
	if completesWithin(n, 250*time.Millisecond) {
		t.Fatal("the session closed while the Monitor ran")
	}
	if calls, _ := n.snapshot(); len(calls) != 0 {
		t.Errorf("state calls = %v, want none: the run stays active", calls)
	}
}

// gatedNotifier holds the reports the test names until it releases them.
type gatedNotifier struct {
	endingNotifier
	idleGate, eventGate chan struct{}
	entered             chan struct{}
}

func newGatedNotifier() *gatedNotifier {
	return &gatedNotifier{endingNotifier: *newEndingNotifier(), entered: make(chan struct{}, 8)}
}

func (n *gatedNotifier) IdleRun(context.Context, string) error {
	if n.idleGate != nil {
		n.entered <- struct{}{}
		<-n.idleGate
	}
	return nil
}

func (n *gatedNotifier) Notify(_ context.Context, _ string, ev Event) error {
	if n.eventGate != nil && ev.Type == EventTypeToolProgress {
		n.entered <- struct{}{}
		<-n.eventGate
	}
	return nil
}

func assertStaysOpen(t *testing.T, reg *Registry, n *gatedNotifier) {
	t.Helper()
	select {
	case end := <-n.ends:
		t.Fatalf("the session closed (%s) with a message it had taken", end)
	case <-time.After(40 * time.Millisecond):
	}
	if reg.ActiveCount() != 1 {
		t.Fatal("the session is gone")
	}
}

// A message taken while the idle time ends keeps its session.
func TestIdleTimeout_KeepsASessionThatTookAMessage(t *testing.T) {
	for range 50 {
		n := newGatedNotifier()
		n.idleGate = make(chan struct{})
		reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), n, 5*time.Millisecond, testBrand)
		r := newScriptRunner()
		if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
			t.Fatal(err)
		}
		endTurn(t, r)
		<-n.entered
		time.Sleep(10 * time.Millisecond) // the idle time ends while the drain reports
		if err := reg.Send(context.Background(), "run-1", "", "hello"); err != nil {
			t.Fatalf("Send: %v", err)
		}
		close(n.idleGate)
		assertStaysOpen(t, reg, n)
		_ = reg.Close(context.Background(), "run-1")
	}
}

// Work that ended just before a message does not arm the idle timer over the message's turn.
func TestIdleTimeout_AQueuedRearmDoesNotHideAMessage(t *testing.T) {
	n := newGatedNotifier()
	n.eventGate = make(chan struct{})
	reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), n, 20*time.Millisecond, testBrand)
	reg.workGrace = 5 * time.Millisecond
	r := newWorkRunner()
	r.work.Store(1)
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatal(err)
	}
	endTurn(t, r.scriptRunner)
	pushEvent(t, r.scriptRunner, EventTypeToolProgress)
	<-n.entered // the drain is busy
	r.setWork(0)
	time.Sleep(30 * time.Millisecond) // the rearm is queued
	if err := reg.Send(context.Background(), "run-1", "", "hello"); err != nil {
		t.Fatalf("Send: %v", err)
	}

	close(n.eventGate)

	assertStaysOpen(t, reg, n)
	_ = reg.Close(context.Background(), "run-1")
}

// A message whose turn is over by the time the drain reads its signal leaves the session idle. The drain picks among
// what is queued at random, so one round proves little.
func TestIdleTimeout_AMessageReadAfterItsTurnStillIdles(t *testing.T) {
	for i := range 60 {
		n := newGatedNotifier()
		n.eventGate = make(chan struct{})
		reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), n, 20*time.Millisecond, testBrand)
		r := newScriptRunner()
		if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
			t.Fatal(err)
		}
		pushEvent(t, r, EventTypeToolProgress)
		<-n.entered // the drain is busy
		if err := reg.Send(context.Background(), "run-1", "", "hello"); err != nil {
			t.Fatal(err)
		}
		pushEvent(t, r, EventTypeTextDelta)
		endTurn(t, r)

		close(n.eventGate)

		select {
		case <-n.ends:
		case <-time.After(300 * time.Millisecond):
			t.Fatalf("round %d: the session never closes as idle", i)
		}
	}
}

// steeredRunner takes a message while a turn runs, and that turn ends before Send returns, as when an adapter
// answers a steer only after the turn it injected the message into. pending tells whether another turn waits.
type steeredRunner struct {
	*scriptRunner
	endsTurn func()
	pending  bool
}

func (r steeredRunner) Send(ctx context.Context, text string) error {
	r.endsTurn()
	return r.scriptRunner.Send(ctx, text)
}

func (r steeredRunner) TurnPending() bool { return r.pending }

// The signal of a message comes after its turn ended. It must not stop the idle timer that end armed, unless a
// further turn waits.
func TestIdleTimeout_AMessageWhoseTurnEndedBeforeSendReturned(t *testing.T) {
	for name, pending := range map[string]bool{"no turn waits": false, "a turn waits": true} {
		t.Run(name, func(t *testing.T) {
			n := newGatedNotifier()
			n.idleGate = make(chan struct{})
			close(n.idleGate) // each idle report only says that it was made
			reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), n, 100*time.Millisecond, testBrand)
			base := newScriptRunner()
			r := steeredRunner{scriptRunner: base, pending: pending, endsTurn: func() {
				endTurn(t, base)
				<-n.entered // the drain has armed the idle timer
			}}
			if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = reg.Close(context.Background(), "run-1") }()
			pushEvent(t, base, EventTypeTextDelta)

			if err := reg.Send(context.Background(), "run-1", "", "hello"); err != nil {
				t.Fatal(err)
			}

			select {
			case <-n.ends:
				if pending {
					t.Error("the session closed with a turn waiting")
				}
			case <-time.After(500 * time.Millisecond):
				if !pending {
					t.Error("the session never closes as idle")
				}
			}
		})
	}
}
