package sessionmanager

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// turnOverRunner has no turn in flight when it is interrupted: the turn ended just before.
type turnOverRunner struct{ *guardRunner }

func (turnOverRunner) Pause(Event, string) (bool, error) { return false, ErrNoPromptInFlight }

func TestLoopGuard_APauseThatStopsNothingRecordsNoLoopAndMarksNoStop(t *testing.T) {
	n := &failingNotifier{}
	reg, _ := newTestRegistry(t, n)
	setGuardrails(reg, Guardrails{RepeatedCallWarn: 2, RepeatedCallPause: 3})
	runner := turnOverRunner{&guardRunner{stubRunner: newStubRunner(nil)}}
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: runner}); err != nil {
		t.Fatal(err)
	}
	in := map[string]string{"command": "gh pr view 7"}
	for _, id := range []string{"a", "b", "c"} {
		runner.events <- toolUse(t, id, "Bash", in)
	}
	stopped, err := newEvent(EventTypeTurnStopped, TurnStoppedPayload{Reason: "user"})
	if err != nil {
		t.Fatal(err)
	}
	runner.events <- stopped // a later stop, by the person
	runner.events <- toolUse(t, "d", "Read", map[string]string{"file_path": "/x"})
	_ = reg.Close(context.Background(), "run-1")

	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.runErrors) != 0 {
		t.Errorf("run errors %v, want none: no turn was stopped", n.runErrors)
	}
	if !slices.Equal(n.stops, []string{"user"}) {
		t.Errorf("stop reasons %v, want the person's", n.stops)
	}
}

func TestLoopGuard_APauseRecordsItsErrorBeforeTheStop(t *testing.T) {
	n := &orderNotifier{gatedNotifier: newGatedNotifier()}
	reg, _ := newTestRegistry(t, n)
	setGuardrails(reg, Guardrails{RepeatedCallWarn: 2, RepeatedCallPause: 3})
	runner := &guardRunner{stubRunner: newStubRunner(nil)}
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: runner}); err != nil {
		t.Fatal(err)
	}
	in := map[string]string{"command": "gh pr view 7"}
	for _, id := range []string{"a", "b", "c"} {
		runner.events <- toolUse(t, id, "Bash", in)
	}
	stopped, err := newEvent(EventTypeTurnStopped, TurnStoppedPayload{Reason: "user"})
	if err != nil {
		t.Fatal(err)
	}
	runner.events <- stopped
	runner.events <- toolUse(t, "d", "Read", map[string]string{"file_path": "/x"})
	_ = reg.Close(context.Background(), "run-1")

	got := n.pushed()
	failed, halted := slices.Index(got, EventTypeRunError), slices.Index(got, EventTypeTurnStopped)
	if failed < 0 || halted < failed {
		t.Errorf("pushed %v, want the run error before the stop", got)
	}
}

// failureNotifier records the run errors and how the run ended. gate, when set, holds the report of the end.
type failureNotifier struct {
	*endingNotifier
	mu            sync.Mutex
	failures      []RunErrorPayload
	gate, entered chan struct{}
}

func (n *failureNotifier) Notify(_ context.Context, _ string, ev Event) error {
	if ev.Type != EventTypeRunError {
		return nil
	}
	var p RunErrorPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.failures = append(n.failures, p)
	return nil
}

func (n *failureNotifier) CompleteRun(ctx context.Context, runID, from string, failed bool) error {
	if n.gate != nil {
		n.entered <- struct{}{}
		<-n.gate
	}
	return n.endingNotifier.CompleteRun(ctx, runID, from, failed)
}

// noSessionRunner is a harness that was stopped before it opened its session.
type noSessionRunner struct{ *scriptRunner }

func (noSessionRunner) SessionID() string { return "" }

func TestStop_ASessionThatCannotContinueFailsItsRun(t *testing.T) {
	runners := map[string]func(base *scriptRunner) Runner{
		"the harness does not start again": func(base *scriptRunner) Runner {
			base.resume = newScriptRunner()
			base.resume.startErr = errors.New("spawn /usr/local/bin/adapter: no such file")
			return base
		},
		"stopped before the harness had a session": func(base *scriptRunner) Runner { return noSessionRunner{base} },
	}
	for name, runner := range runners {
		t.Run(name, func(t *testing.T) {
			n := &failureNotifier{endingNotifier: newEndingNotifier()}
			reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), n, time.Minute, testBrand)
			if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: runner(newScriptRunner())}); err != nil {
				t.Fatal(err)
			}

			if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
				t.Fatal(err)
			}

			if got := n.end(t); got != "idle failed" {
				t.Errorf("run ended %q, want idle failed", got)
			}
			n.mu.Lock()
			defer n.mu.Unlock()
			want := []RunErrorPayload{{Code: events.RunErrorStartFailed, Message: cannotContinueMessage}}
			if !slices.Equal(n.failures, want) {
				t.Errorf("run errors %v, want %v", n.failures, want)
			}
		})
	}
}

// A message that waits for the resume, or arrives while the end is reported, is refused only once the run has
// ended: keelgate-agents would otherwise end it as completed for having no session.
func TestStop_AMessageIsNotRefusedBeforeTheFailedEndIsReported(t *testing.T) {
	n := &failureNotifier{endingNotifier: newEndingNotifier(), gate: make(chan struct{}), entered: make(chan struct{}, 1)}
	reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), n, time.Minute, testBrand)
	r := newScriptRunner()
	r.resume = newScriptRunner()
	r.resume.startGate, r.resume.starting = make(chan struct{}), make(chan struct{})
	r.resume.startErr = errors.New("spawn failed")
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
		t.Fatal(err)
	}
	<-r.resume.starting
	waiting := make(chan error, 1)
	go func() { waiting <- reg.Send(context.Background(), "run-1", "", "go on") }()

	close(r.resume.startGate)
	select {
	case <-n.entered:
	case <-time.After(time.Second):
		t.Fatal("the failed end was not reported")
	}
	late := make(chan error, 1)
	go func() { late <- reg.Send(context.Background(), "run-1", "", "still there?") }()
	select {
	case err := <-waiting:
		t.Fatalf("the waiting message was answered (%v) before the end was reported", err)
	case err := <-late:
		t.Fatalf("the late message was answered (%v) before the end was reported", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(n.gate)

	for what, sent := range map[string]<-chan error{"the waiting message": waiting, "the late message": late} {
		if err := answer(t, sent, what); !errors.Is(err, ErrSessionNotFound) {
			t.Errorf("%s: %v, want no session", what, err)
		}
	}
}
