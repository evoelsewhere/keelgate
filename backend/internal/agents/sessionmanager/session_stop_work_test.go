package sessionmanager

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// busyRunner is a workRunner that stops a turn as the ACP runner does: without one it answers ErrNoPromptInFlight,
// and with one its process lives on while cut plays what the harness then reports.
type busyRunner struct {
	*workRunner
	turn atomic.Bool
	cut  func()
	// closed is set once the agent process has ended.
	closed atomic.Bool
}

func (r *busyRunner) Interrupt() error {
	if !r.turn.Swap(false) {
		return ErrNoPromptInFlight
	}
	if r.cut != nil {
		r.cut()
	}
	return nil
}

func (r *busyRunner) Close() error {
	r.closed.Store(true)
	return r.workRunner.Close()
}

// startBusy is a run with tasks background tasks running.
func startBusy(t *testing.T, tasks int64) (*Registry, *stateNotifier, *busyRunner) {
	t.Helper()
	reg, n := newRegistryFor(t, time.Hour)
	r := &busyRunner{workRunner: newWorkRunner()}
	r.resume = newScriptRunner()
	r.work.Store(tasks)
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close(context.Background(), "run-1") })
	return reg, n, r
}

// stopReasons are the reasons of the turn_stopped events recorded.
func stopReasons(n *stateNotifier) []string {
	_, evs := n.snapshot()
	var reasons []string
	for _, ev := range evs {
		var p TurnStoppedPayload
		if ev.Type == EventTypeTurnStopped && json.Unmarshal(ev.Payload, &p) == nil {
			reasons = append(reasons, p.Reason)
		}
	}
	return reasons
}

// sendAfterStop sends a message and returns what the resumed agent got of it.
func sendAfterStop(t *testing.T, reg *Registry, r *busyRunner) string {
	t.Helper()
	if err := reg.Send(context.Background(), "run-1", "", "hello"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	sent := r.resume.sentTexts()
	if len(sent) != 1 || !strings.HasSuffix(sent[0], "hello") {
		t.Fatalf("the resumed agent got %q, want the message", sent)
	}
	return sent[0]
}

func TestStop_EndsBackgroundWorkThatHoldsTheRun(t *testing.T) {
	reg, n, r := startBusy(t, 1)
	endTurn(t, r.scriptRunner)
	waitFor(t, "the turn held", func() bool { _, evs := n.snapshot(); return len(evs) == 2 })

	if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}

	waitFor(t, "the run to go idle", func() bool { return wentIdle(n) })
	if !r.closed.Load() {
		t.Error("the agent process still runs with its tasks")
	}
	if got := stopReasons(n); !slices.Equal(got, []string{"user"}) {
		t.Errorf("recorded stops = %q, want one of the user", got)
	}
	sent := sendAfterStop(t, reg, r)
	if !strings.Contains(sent, "pressed Stop") || !strings.Contains(sent, "background tasks") {
		t.Errorf("the resumed agent got %q, want to learn that the stop ended its tasks", sent)
	}
	if strings.Contains(sent, stopNote(testBrand.ProductName())) {
		t.Errorf("the resumed agent got %q, which says a turn was cut that had ended", sent)
	}
}

func TestStop_MidTurnEndsTheBackgroundWorkToo(t *testing.T) {
	reg, n, r := startBusy(t, 1)
	r.turn.Store(true)
	reported := make(chan struct{})
	// The harness reports the end of the cut turn a moment after the stop.
	r.cut = func() {
		go func() {
			<-reported
			r.events <- ev(t, EventTypeTurnStopped, TurnStoppedPayload{Reason: "user"})
			pushEvent(t, r.scriptRunner, EventTypeMessageStop)
		}()
	}
	pushEvent(t, r.scriptRunner, EventTypeTextDelta)

	if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	// A message sent before the turn has ended is for the agent that takes the stopped one's place.
	sent := make(chan string)
	go func() {
		if err := reg.Send(context.Background(), "run-1", "", "hello"); err != nil {
			t.Errorf("Send: %v", err)
		}
		sent <- strings.Join(r.resume.sentTexts(), "|")
	}()
	time.Sleep(20 * time.Millisecond)
	close(reported)

	select {
	case got := <-sent:
		if !strings.HasSuffix(got, "hello") {
			t.Errorf("the resumed agent got %q, want the message", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the message was never delivered")
	}
	if !r.closed.Load() {
		t.Error("the agent process still runs with its tasks")
	}
	if got := stopReasons(n); !slices.Equal(got, []string{"user"}) {
		t.Errorf("recorded stops = %q, want the one of the cut turn", got)
	}
	if texts := r.sentTexts(); len(texts) != 0 {
		t.Errorf("the stopped agent got %q after the stop", texts)
	}
}

func TestStop_EndsAnAgentWhoseTurnDoesNotEnd(t *testing.T) {
	reg, n, r := startBusy(t, 1)
	reg.stopTurnWait = 20 * time.Millisecond
	r.turn.Store(true)
	pushEvent(t, r.scriptRunner, EventTypeTextDelta)

	if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}

	waitFor(t, "the run to go idle", func() bool { return wentIdle(n) })
	if !r.closed.Load() {
		t.Error("the agent process still runs with its tasks")
	}
	sendAfterStop(t, reg, r)
}

// A subagent that the turn waits for counts as work under Evo, and ends with the turn. The agent process then stays.
func TestStop_KeepsTheAgentWhenItsWorkEndsWithTheTurn(t *testing.T) {
	reg, n, r := startBusy(t, 1)
	r.turn.Store(true)
	r.cut = func() {
		r.work.Store(0)
		r.events <- ev(t, EventTypeTurnStopped, TurnStoppedPayload{Reason: "user"})
		pushEvent(t, r.scriptRunner, EventTypeMessageStop)
	}
	pushEvent(t, r.scriptRunner, EventTypeTextDelta)

	if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	waitFor(t, "the run to go idle", func() bool { return wentIdle(n) })

	if err := reg.Send(context.Background(), "run-1", "", "hello"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	texts := r.sentTexts()
	if len(texts) != 1 || !strings.HasPrefix(texts[0], stopNote(testBrand.ProductName())) {
		t.Errorf("the same agent got %q, want the message after the stop note", texts)
	}
	if r.closed.Load() {
		t.Error("the agent process ended with no work left to end")
	}
}

// The resumed harness reports the tasks that ended with the old process in a turn that says nothing. Asked to continue
// after an empty turn, the agent would start them again.
func TestStop_TheResumedAgentIsNotAskedToGoOn(t *testing.T) {
	for name, endTasks := range map[string]func(*testing.T) (*stateNotifier, *scriptRunner){
		"a stop": func(t *testing.T) (*stateNotifier, *scriptRunner) {
			reg, n, r := startBusy(t, 1)
			endTurn(t, r.scriptRunner)
			waitFor(t, "the turn held", func() bool { _, evs := n.snapshot(); return len(evs) == 2 })
			if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
				t.Fatalf("Interrupt: %v", err)
			}
			return n, r.resume
		},
		"the limit of background work": func(t *testing.T) (*stateNotifier, *scriptRunner) {
			_, n, r := heldByWork(t, true, 20*time.Millisecond)
			return n, r.resume
		},
	} {
		t.Run(name, func(t *testing.T) {
			n, resumed := endTasks(t)
			waitFor(t, "the run to go idle", func() bool { return wentIdle(n) })

			resumed.events <- ev(t, EventTypeMessageComplete, MessageCompletePayload{})
			pushEvent(t, resumed, EventTypeMessageStop)

			waitFor(t, "the run to go idle again", func() bool {
				calls, _ := n.snapshot()
				return slices.Equal(calls, []string{"idle", "active", "idle"})
			})
			if texts := resumed.sentTexts(); len(texts) != 0 {
				t.Errorf("the resumed agent was asked %q", texts)
			}
		})
	}
}
