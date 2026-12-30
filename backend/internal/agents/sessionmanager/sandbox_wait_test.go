package sessionmanager

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	smclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// waitNotifier is a failingNotifier that also counts heartbeats and records how the run idled and ended.
type waitNotifier struct {
	failingNotifier
	beats, idles atomic.Int32
	ends         chan string
}

func newWaitNotifier(failures int, failWith error) *waitNotifier {
	return &waitNotifier{failingNotifier: failingNotifier{failures: failures, failWith: failWith}, ends: make(chan string, 4)}
}

func (n *waitNotifier) Notify(ctx context.Context, runID string, ev Event) error {
	if ev.Type == EventTypeWorkHeartbeat {
		n.beats.Add(1)
	}
	return n.failingNotifier.Notify(ctx, runID, ev)
}
func (n *waitNotifier) IdleRun(context.Context, string) error { n.idles.Add(1); return nil }
func (n *waitNotifier) CompleteRun(_ context.Context, _ string, from string, failed bool) error {
	end := from + " completed"
	if failed {
		end = from + " failed"
	}
	n.ends <- end
	return nil
}

// serve lets every later provision succeed.
func (n *waitNotifier) serve() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.failures = 0
}

func (n *waitNotifier) errorsRecorded() []RunErrorPayload {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.runErrors)
}

func (n *waitNotifier) endWithin(t *testing.T) string {
	t.Helper()
	select {
	case end := <-n.ends:
		return end
	case <-time.After(2 * time.Second):
		t.Fatal("the end of the run was not reported")
		return ""
	}
}

var (
	errNoRoom = &unschedulableError{reason: "host memory budget exhausted"}
	errAway   = errors.Join(errUnanswered, errors.New("connection refused"))
)

// startWaiting starts a session whose provisions meet n, with a budget of 60 ms.
func startWaiting(t *testing.T, n *waitNotifier, triggered bool) (*Registry, *scriptRunner) {
	t.Helper()
	reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), n, time.Minute, testBrand)
	g := fastGuardrails()
	g.SandboxProvisionBudget = 60 * time.Millisecond
	setGuardrails(reg, g)
	r := newScriptRunner()
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r, Triggered: triggered}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reg.Close(context.Background(), "run-1") })
	return reg, r
}

func TestHTTPNotifier_ProvisionSandbox_TellsNoAnswerFromARefusal(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		unanswered bool
	}{
		{"the proxy cannot reach the service", 503, `{"code":"service_unavailable","message":"upstream call failed"}`, true},
		{"a gateway error without a body", 502, ``, true},
		{"the service failed", 500, `{"code":"internal_error","message":"failed to provision sandbox"}`, false},
		{"the image is not validated yet", 503, `{"code":"` + smclient.ErrCodeSandboxImagePending + `","message":"sandbox image not validated yet"}`, false},
		{"the container is not ready", 503, `{"code":"sandbox_not_ready","message":"status exited"}`, false},
		{"the run is gone", 404, `{"code":"resource_not_found","message":"run not found"}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			_, err := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard)).ProvisionSandbox(context.Background(), "run-1", "", false)
			if err == nil || errors.Is(err, errUnanswered) != tt.unanswered {
				t.Errorf("err = %v, want unanswered %v", err, tt.unanswered)
			}
		})
	}
}

func TestHTTPNotifier_ProvisionSandbox_ALostConnectionIsNoAnswer(t *testing.T) {
	hang := make(chan struct{})
	servers := map[string]struct {
		handler    http.HandlerFunc
		unanswered bool
	}{
		"cut during the request": {func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
		}, true},
		"hangs past the attempt": {func(http.ResponseWriter, *http.Request) { <-hang }, false},
	}
	for name, tt := range servers {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(tt.handler)
			defer srv.Close()
			if name == "hangs past the attempt" {
				defer close(hang)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			_, err := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard)).ProvisionSandbox(ctx, "run-1", "", false)
			if err == nil || errors.Is(err, errUnanswered) != tt.unanswered {
				t.Errorf("err = %v, want unanswered %v", err, tt.unanswered)
			}
		})
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + listener.Addr().String()
	_ = listener.Close()
	if _, err := NewHTTPNotifier(url, logging.NewLoggerWithOutput(io.Discard)).ProvisionSandbox(context.Background(), "run-1", "", false); !errors.Is(err, errUnanswered) {
		t.Errorf("refused connection: err = %v, want errUnanswered", err)
	}
}

// A keelgate-agents that restarts uses up no attempt, and the run says what it waits for.
func TestProvisionSandbox_WaitsForKeelgateAgentsToComeBack(t *testing.T) {
	n := &failingNotifier{failures: 20, failWith: errAway}
	reg, _ := newTestRegistry(t, n)
	setGuardrails(reg, fastGuardrails())
	hostSession(reg, "run-1")

	if _, err := reg.ProvisionSandbox(context.Background(), "run-1", "", false); err != nil {
		t.Fatalf("err = %v after %d calls, want a sandbox", err, n.calls)
	}
	waits := 0
	for _, st := range n.statuses {
		if st.Phase == SandboxPhaseProvisioning && strings.Contains(st.Message, "waiting for the platform") {
			waits++
		}
	}
	if waits != 1 || len(n.runErrors) != 0 {
		t.Errorf("%d waiting statuses and errors %v, want one and none", waits, n.runErrors)
	}
}

// Only a run that a trigger started waits past the budget, and only for the host or for an answer.
func TestProvisionSandbox_LongWaitOfATriggersRun(t *testing.T) {
	tests := []struct {
		name      string
		triggered bool
		err       error
		lost      bool
	}{
		{"trigger, no memory", true, errNoRoom, false},
		{"trigger, no answer", true, errAway, false},
		{"person, no memory", false, errNoRoom, true},
		{"person, no answer", false, errAway, true},
		{"trigger, refused", true, errors.New("status 500"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := newWaitNotifier(math.MaxInt, tt.err)
			reg, _ := startWaiting(t, n, tt.triggered)
			time.AfterFunc(300*time.Millisecond, n.serve)

			_, err := reg.ProvisionSandbox(context.Background(), "run-1", "", false)

			if errors.Is(err, ErrSandboxLost) != tt.lost || !tt.lost && err != nil {
				t.Errorf("err = %v, want lost %v", err, tt.lost)
			}
		})
	}
}

func TestProvisionSandbox_TheLongWaitEnds(t *testing.T) {
	n := newWaitNotifier(math.MaxInt, errAway)
	reg, _ := startWaiting(t, n, true)
	reg.sandboxWaitLimit = 100 * time.Millisecond

	if _, err := reg.ProvisionSandbox(context.Background(), "run-1", "", false); !errors.Is(err, ErrSandboxLost) {
		t.Fatalf("err = %v, want ErrSandboxLost", err)
	}
	if errs := n.errorsRecorded(); len(errs) != 1 || !strings.Contains(errs[0].Message, "The platform did not answer.") {
		t.Errorf("run errors = %v, want one that says why", errs)
	}
}

// keelgate-agents fails a run that is silent for 15 minutes, so a run that waits reports that it is alive.
func TestProvisionSandbox_ALongWaitIsNotSilent(t *testing.T) {
	n := newWaitNotifier(math.MaxInt, errNoRoom)
	reg, _ := startWaiting(t, n, true)
	reg.workHeartbeat = 10 * time.Millisecond
	time.AfterFunc(150*time.Millisecond, n.serve)

	if _, err := reg.ProvisionSandbox(context.Background(), "run-1", "", false); err != nil {
		t.Fatal(err)
	}
	if got := n.beats.Load(); got < 3 {
		t.Errorf("%d heartbeats during the wait, want several", got)
	}
}

// A tool call ends before the wait does. The agent hears that nothing is lost, and its next call joins the wait.
func TestAwaitSandbox_ACallEndsBeforeTheWait(t *testing.T) {
	for _, command := range []bool{false, true} {
		n := newWaitNotifier(math.MaxInt, errNoRoom)
		reg, _ := startWaiting(t, n, true)
		if command {
			reg.commandHold = 80 * time.Millisecond
		} else {
			reg.provisionHold = 80 * time.Millisecond
		}

		_, err := reg.awaitSandbox(context.Background(), "run-1", "", false, command)
		if !errors.Is(err, errSandboxPending) || !strings.Contains(err.Error(), "waiting for memory on the host") {
			t.Fatalf("command %v: err = %v, want that the sandbox is pending", command, err)
		}
		if reg.sessions["run-1"].sandboxLost.Load() || len(n.errorsRecorded()) != 0 {
			t.Errorf("command %v: the wait marked the sandbox lost", command)
		}
		n.serve()
		reg.provisionHold = time.Minute
		if _, err := reg.awaitSandbox(context.Background(), "run-1", "", false, false); err != nil {
			t.Errorf("command %v: the next call: %v", command, err)
		}
	}
}

// A shell command of a run with a person in it waits as long as it did.
func TestAwaitSandbox_ACommandOfAPersonsRunIsNotCutShort(t *testing.T) {
	n := newWaitNotifier(10, errNoRoom)
	reg, _ := startWaiting(t, n, false)
	reg.commandHold = time.Millisecond

	if _, err := reg.awaitSandbox(context.Background(), "run-1", "", false, true); err != nil {
		t.Errorf("err = %v, want the sandbox", err)
	}
}

func TestHandleProvisionSandbox_PendingIsNotLost(t *testing.T) {
	c, _ := sandboxTestController(t)
	w := httptest.NewRecorder()
	s := &session{}
	s.sandboxWait.Store(&sandboxWait{since: time.Now().Add(-time.Hour), reason: "waiting for memory on the host", long: true})

	c.writeSandboxError(context.Background(), w, "run-1", s.pendingError(), "failed")

	var body struct{ Code, Message string }
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if w.Code != http.StatusServiceUnavailable || body.Code != smclient.ErrCodeSandboxPreparing ||
		!strings.Contains(body.Message, "1h0m0s") || !strings.Contains(body.Message, "Call provision_sandbox again") {
		t.Errorf("answer %d %s", w.Code, w.Body)
	}
}

// An agent that ends its turn while its sandbox waits is woken when the sandbox is there.
func TestDrain_ATurnThatEndsDuringTheWaitGoesOn(t *testing.T) {
	n := newWaitNotifier(math.MaxInt, errNoRoom)
	reg, r := startWaiting(t, n, true)
	reg.provisionHold = 20 * time.Millisecond
	if _, err := reg.awaitSandbox(context.Background(), "run-1", "", false, false); !errors.Is(err, errSandboxPending) {
		t.Fatalf("err = %v", err)
	}
	push(r, textTurn(t))
	s := reg.sessions["run-1"]
	waitFor(t, "the turn to end", func() bool { s.waitMu.Lock(); defer s.waitMu.Unlock(); return s.turnWaits })
	if n.idles.Load() != 0 {
		t.Error("the run went idle while its sandbox was on its way")
	}

	n.serve()

	waitFor(t, "the prompt", func() bool { return len(r.sentTexts()) == 1 })
	if got := r.sentTexts()[0]; got != sandboxReadyPrompt {
		t.Errorf("prompt = %q", got)
	}
	push(r, textTurn(t))
	waitFor(t, "the run to idle", func() bool { return n.idles.Load() == 1 })
}

// A person can stop a run that waits between turns. It goes idle and is not woken.
func TestInterrupt_ARunThatWaitsForItsSandbox(t *testing.T) {
	n := newWaitNotifier(math.MaxInt, errNoRoom)
	reg, r := startWaiting(t, n, true)
	reg.provisionHold = 20 * time.Millisecond
	if _, err := reg.awaitSandbox(context.Background(), "run-1", "", false, false); !errors.Is(err, errSandboxPending) {
		t.Fatalf("err = %v", err)
	}
	push(r, textTurn(t))
	s := reg.sessions["run-1"]
	waitFor(t, "the turn to end", func() bool { s.waitMu.Lock(); defer s.waitMu.Unlock(); return s.turnWaits })

	if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
		t.Fatal(err)
	}

	waitFor(t, "the run to idle", func() bool { return n.idles.Load() == 1 })
	n.serve()
	waitFor(t, "the provision to end", func() bool { s.waitMu.Lock(); defer s.waitMu.Unlock(); return s.provisioning == 0 })
	if sent := r.sentTexts(); len(sent) != 0 {
		t.Errorf("sent %q to a stopped agent", sent)
	}
}

func TestDrain_ATurnThatEndsDuringAWaitThatFailsFailsTheRun(t *testing.T) {
	n := newWaitNotifier(math.MaxInt, errNoRoom)
	reg, r := startWaiting(t, n, true)
	reg.provisionHold, reg.sandboxWaitLimit = 20*time.Millisecond, 200*time.Millisecond
	if _, err := reg.awaitSandbox(context.Background(), "run-1", "", false, false); !errors.Is(err, errSandboxPending) {
		t.Fatalf("err = %v", err)
	}
	push(r, textTurn(t))

	if got := n.endWithin(t); got != "active failed" {
		t.Errorf("run ended %q, want active failed", got)
	}
}

// A run that lost its sandbox fails when its turn ends, unless a person is there to answer.
func TestDrain_ATurnWithoutASandbox(t *testing.T) {
	const cause = "The host has no room for it: host memory budget exhausted."
	tests := []struct {
		name      string
		triggered bool
		before    func(t *testing.T, reg *Registry, n *waitNotifier, r *scriptRunner)
		fails     bool
	}{
		{name: "trigger", triggered: true, fails: true},
		{name: "person", triggered: false},
		{name: "a person wrote to the trigger's run", triggered: true, before: func(_ *testing.T, reg *Registry, _ *waitNotifier, _ *scriptRunner) {
			reg.SetTriggered("run-1", false)
		}},
		{name: "a person stopped the turn", triggered: true, before: func(t *testing.T, _ *Registry, _ *waitNotifier, r *scriptRunner) {
			r.events <- ev(t, EventTypeTurnStopped, TurnStoppedPayload{Reason: "user"})
		}},
		{name: "replaced later", triggered: true, before: func(t *testing.T, reg *Registry, n *waitNotifier, _ *scriptRunner) {
			n.serve()
			if err := reg.Send(context.Background(), "run-1", "", "try again"); err != nil {
				t.Fatal(err)
			}
			if _, err := reg.ProvisionSandbox(context.Background(), "run-1", "", false); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "the sandbox before a failed replacement still answers", triggered: true, before: func(t *testing.T, reg *Registry, _ *waitNotifier, _ *scriptRunner) {
			writeEndpoint(t, reg.workspaces, "run-1", startSandbox(t, "cached-token"))
		}},
		{name: "another sandbox holds the address of the one before", triggered: true, fails: true, before: func(t *testing.T, reg *Registry, _ *waitNotifier, _ *scriptRunner) {
			writeEndpoint(t, reg.workspaces, "run-1", startSandbox(t, "another-runs-token"))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := newWaitNotifier(math.MaxInt, errNoRoom)
			reg, r := startWaiting(t, n, tt.triggered)
			reg.sandboxWaitLimit = 60 * time.Millisecond
			if _, err := reg.ProvisionSandbox(context.Background(), "run-1", "", false); !errors.Is(err, ErrSandboxLost) {
				t.Fatalf("err = %v, want ErrSandboxLost", err)
			}
			if tt.before != nil {
				tt.before(t, reg, n, r)
			}
			push(r, textTurn(t))

			if !tt.fails {
				waitFor(t, "the run to idle", func() bool { return n.idles.Load() == 1 })
				return
			}
			if got := n.endWithin(t); got != "active failed" {
				t.Errorf("run ended %q, want active failed", got)
			}
			errs := n.errorsRecorded()
			if len(errs) == 0 {
				t.Fatal("the run failed without a reason")
			}
			last := errs[len(errs)-1]
			if last.Code != events.RunErrorSandboxLost || !last.Ended || !strings.Contains(last.Message, cause) {
				t.Errorf("reason = %+v, want one that ends the run and names %q", last, cause)
			}
		})
	}
}

// A loop guard's stop is no person's: nobody is there to answer.
func TestNoteStop_TellsAPersonsStopFromTheGuards(t *testing.T) {
	for _, guard := range []bool{false, true} {
		s := &session{}
		s.guardStopped.Store(guard)
		s.noteStop(EventTypeTurnStopped)
		if s.personStopped.Load() == guard {
			t.Errorf("guard %v: personStopped = %v", guard, s.personStopped.Load())
		}
	}
}

func TestCodexConfig_ProvisionOutlastsTheRuntimeServer(t *testing.T) {
	if codexToolTimeoutSecs <= 720 || !strings.Contains(codexRuntimeMCPTOML(CodexRunnerConfig{}), "tool_timeout_sec = 780\n") {
		t.Error("Codex ends a provision_sandbox call before keelgate-runtime-mcp does")
	}
}
