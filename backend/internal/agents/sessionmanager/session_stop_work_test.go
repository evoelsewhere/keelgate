package sessionmanager

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
)

type busyRunner struct {
	*workRunner
	turn   atomic.Bool
	cut    func()
	closed atomic.Bool
	// atClose is what the agent still does while it closes, before its events end.
	atClose func()
	closing sync.Once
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
	r.closing.Do(func() {
		if r.atClose != nil {
			r.atClose()
		}
	})
	return r.workRunner.Close()
}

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
	report := sync.OnceFunc(func() { close(reported) })
	var cut sync.WaitGroup
	t.Cleanup(func() {
		report()
		cut.Wait()
	})
	r.cut = func() {
		cut.Go(func() {
			<-reported
			r.events <- ev(t, EventTypeTurnStopped, TurnStoppedPayload{Reason: "user"})
			pushEvent(t, r.scriptRunner, EventTypeMessageStop)
		})
	}
	pushEvent(t, r.scriptRunner, EventTypeTextDelta)

	if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	sent := make(chan string)
	go func() {
		if err := reg.Send(context.Background(), "run-1", "", "hello"); err != nil {
			t.Errorf("Send: %v", err)
		}
		sent <- strings.Join(r.resume.sentTexts(), "|")
	}()
	time.Sleep(20 * time.Millisecond)
	report()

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
	reg.turnCancelWait = 20 * time.Millisecond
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

func TestStop_KeepsTheAgentWhenItsWorkEndsWithTheTurn(t *testing.T) {
	for name, endsLater := range map[string]bool{"before Stop returns": false, "after Stop returns": true} {
		t.Run(name, func(t *testing.T) {
			reg, n, r := startBusy(t, 1)
			r.turn.Store(true)
			end := func() {
				r.work.Store(0)
				r.events <- ev(t, EventTypeTurnStopped, TurnStoppedPayload{Reason: "user"})
				pushEvent(t, r.scriptRunner, EventTypeMessageStop)
			}
			if !endsLater {
				r.cut = end
			}
			pushEvent(t, r.scriptRunner, EventTypeTextDelta)

			if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
				t.Fatalf("Interrupt: %v", err)
			}
			if endsLater {
				end()
			}
			waitFor(t, "the run to go idle", func() bool { return wentIdle(n) })

			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := reg.Send(ctx, "run-1", "", "hello"); err != nil {
				t.Fatalf("Send: %v", err)
			}
			texts := r.sentTexts()
			if len(texts) != 1 || !strings.HasPrefix(texts[0], stopNote(testBrand.ProductName())) {
				t.Errorf("the same agent got %q, want the message after the stop note", texts)
			}
			if r.closed.Load() {
				t.Error("the agent process ended with no work left to end")
			}
		})
	}
}

func wantResumed(t *testing.T, n *stateNotifier, r *busyRunner) {
	t.Helper()
	waitFor(t, "the agent to be resumed", func() bool { return r.resume.started.Load() == 1 })
	if completesWithin(n, 100*time.Millisecond) {
		t.Fatal("the run ended")
	}
}

func TestStop_WhatAClosingAgentStillReportsDoesNotUndoIt(t *testing.T) {
	for name, tc := range map[string]struct {
		midTurn bool
		last    []Event
	}{
		"its turn ends only then": {midTurn: true, last: []Event{
			ev(t, EventTypeTurnStopped, TurnStoppedPayload{Reason: "user"}),
			ev(t, EventTypeMessageStop, nil),
		}},
		"its task ends by itself just then": {last: []Event{ev(t, EventTypeToolResult, ToolResultPayload{ToolUseID: "t1"})}},
	} {
		t.Run(name, func(t *testing.T) {
			reg, n, r := startBusy(t, 1)
			reg.turnCancelWait = 20 * time.Millisecond
			r.atClose = func() {
				r.work.Store(0)
				for _, e := range tc.last {
					r.events <- e
				}
			}
			if tc.midTurn {
				r.turn.Store(true)
				pushEvent(t, r.scriptRunner, EventTypeTextDelta)
			} else {
				endTurn(t, r.scriptRunner)
				waitFor(t, "the turn held", func() bool { _, evs := n.snapshot(); return len(evs) == 2 })
			}

			if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
				t.Fatalf("Interrupt: %v", err)
			}

			wantResumed(t, n, r)
			sendAfterStop(t, reg, r)
			if got := stopReasons(n); !slices.Equal(got, []string{"user"}) {
				t.Errorf("recorded stops = %q, want one of the user", got)
			}
			_, evs := n.snapshot()
			if !slices.ContainsFunc(evs, func(e Event) bool { return e.Type == tc.last[len(tc.last)-1].Type }) {
				t.Error("what the agent reported while it closed was not recorded")
			}
		})
	}
}

// lateSender holds a message back until held is closed, as one on its way at the moment of a stop can be.
type lateSender struct {
	*busyRunner
	held, taken chan struct{}
}

func (r lateSender) RecordText() <-chan struct{} { return r.held }

func (r lateSender) Send(ctx context.Context, text string) error {
	defer close(r.taken)
	return r.busyRunner.Send(ctx, text)
}

func TestStop_AMessageOnItsWayDoesNotFailTheRun(t *testing.T) {
	reg, n := newRegistryFor(t, time.Hour)
	busy := &busyRunner{workRunner: newWorkRunner()}
	busy.resume = newScriptRunner()
	busy.work.Store(1)
	r := lateSender{busyRunner: busy, held: make(chan struct{}), taken: make(chan struct{})}
	busy.atClose = func() {
		close(r.held)
		<-r.taken
	}
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close(context.Background(), "run-1") })
	endTurn(t, r.scriptRunner)
	waitFor(t, "the turn held", func() bool { _, evs := n.snapshot(); return len(evs) == 2 })
	var sending sync.WaitGroup
	sending.Go(func() {
		if err := reg.Send(context.Background(), "run-1", "", "on the way"); err != nil {
			t.Errorf("Send: %v", err)
		}
	})
	// The message has found the session, and waits in RecordText.
	time.Sleep(20 * time.Millisecond)

	if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}

	sending.Wait()
	wantResumed(t, n, busy)
	if sent := sendAfterStop(t, reg, busy); !strings.Contains(sent, "background tasks") {
		t.Errorf("the resumed agent got %q, want to learn that the stop ended its tasks", sent)
	}
}

// exhaustNotifier counts a run ended for its budget as completed too.
type exhaustNotifier struct{ *stateNotifier }

func (n exhaustNotifier) ExhaustRun(_ context.Context, _ string, from string) error {
	n.completed <- from
	return nil
}

func TestStop_DoesNotResumeARunThatHasEndedAnotherWay(t *testing.T) {
	for name, arrange := range map[string]func(*testing.T, *Registry, *busyRunner){
		"its budget ran out": func(t *testing.T, _ *Registry, r *busyRunner) {
			r.atClose = func() {
				r.events <- ev(t, EventTypeRunError, RunErrorPayload{Code: events.RunErrorBudgetExhausted})
			}
		},
		"its stopped turn errored in a run nobody watches": func(t *testing.T, reg *Registry, r *busyRunner) {
			reg.SetTriggered("run-1", true)
			r.turn.Store(true)
			r.cut = func() {
				r.events <- ev(t, EventTypeRunError, RunErrorPayload{Code: "agent_error"})
				pushEvent(t, r.scriptRunner, EventTypeMessageStop)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			reg, n, r := startBusy(t, 1)
			reg.notifier = exhaustNotifier{n}
			arrange(t, reg, r)

			if err := reg.Interrupt(context.Background(), "run-1"); err != nil {
				t.Fatalf("Interrupt: %v", err)
			}

			if !completesWithin(n, time.Second) {
				t.Fatal("the run did not end")
			}
			if r.resume.started.Load() != 0 {
				t.Error("the agent was resumed")
			}
		})
	}
}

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
