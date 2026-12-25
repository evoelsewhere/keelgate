package sessionmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
)

// heldByWork is a run whose turn has ended with a task running, on a registry that ends such work after limit in a
// triggered run and after an hour in any other.
func heldByWork(t *testing.T, triggered bool, limit time.Duration) (*Registry, *stateNotifier, *workRunner) {
	t.Helper()
	reg, n := newRegistryFor(t, time.Hour)
	reg.workHeartbeat = 5 * time.Millisecond
	reg.triggeredWorkLimit, reg.workLimit = limit, time.Hour
	r := newWorkRunner()
	r.resume = newScriptRunner()
	r.work.Store(1)
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r, Triggered: triggered}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close(context.Background(), "run-1") })
	answerTurn(t, r)
	return reg, n, r
}

// answerTurn ends a turn with an answer: a triggered run is prompted again after one without.
func answerTurn(t *testing.T, r *workRunner) {
	t.Helper()
	r.events <- ev(t, EventTypeTextDelta, TextDeltaPayload{Delta: "Done."})
	pushEvent(t, r.scriptRunner, EventTypeMessageStop)
}

func workNotes(t *testing.T, n *stateNotifier) []string {
	t.Helper()
	_, evs := n.snapshot()
	var notes []string
	for _, ev := range evs {
		var p RunErrorPayload
		if ev.Type == EventTypeRunError && json.Unmarshal(ev.Payload, &p) == nil && p.Code == events.RunErrorTasksEnded {
			notes = append(notes, p.Message)
		}
	}
	return notes
}

func wentIdle(n *stateNotifier) bool {
	calls, _ := n.snapshot()
	return slices.Contains(calls, "idle")
}

func TestWorkLimit_EndsTasksThatNeverEnd(t *testing.T) {
	reg, n, r := heldByWork(t, true, 50*time.Millisecond)
	waitFor(t, "the run to go idle", func() bool { return wentIdle(n) })
	if notes := workNotes(t, n); len(notes) != 1 {
		t.Errorf("notes = %q, want one", notes)
	}
	if _, open := <-r.events; open {
		t.Error("the agent process still runs with its tasks")
	}

	// A person can go on with the run, and the agent learns that its tasks are gone.
	if err := reg.Send(context.Background(), "run-1", "", "hello"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if sent := r.resume.sentTexts(); len(sent) != 1 || !strings.HasPrefix(sent[0], tasksEndedNote(testBrand.ProductName())) || !strings.HasSuffix(sent[0], "hello") ||
		strings.Contains(sent[0], stopNote(testBrand.ProductName())) {
		t.Errorf("sent = %q, want the note on the ended tasks and the message", sent)
	}
}

func TestWorkLimit_IsLongerWithoutATrigger(t *testing.T) {
	_, n, _ := heldByWork(t, false, 20*time.Millisecond)
	time.Sleep(150 * time.Millisecond)
	if wentIdle(n) || len(workNotes(t, n)) != 0 {
		t.Error("the work of a run that no trigger started ended at the limit of a triggered one")
	}
}

// Work that reports something is not over its limit. Once it falls silent, the limit applies.
func TestWorkLimit_CountsFromTheLastActivity(t *testing.T) {
	const limit = 200 * time.Millisecond
	for name, act := range map[string]func(*testing.T, *workRunner, int){
		"a subagent's tool call": func(t *testing.T, r *workRunner, i int) {
			// The loop guard pauses a run that repeats one call.
			input := json.RawMessage(fmt.Sprintf(`{"command":"step %d"}`, i))
			r.events <- ev(t, EventTypeToolUse, ToolUsePayload{ID: "t1", Name: "Bash", Input: input, ParentToolUseID: "agent-1"})
		},
		"a progress report": func(_ *testing.T, r *workRunner, _ int) { r.setWork(1) },
	} {
		t.Run(name, func(t *testing.T) {
			_, n, r := heldByWork(t, true, limit)
			for i := range 10 {
				time.Sleep(limit / 5)
				act(t, r, i)
			}
			if wentIdle(n) {
				t.Fatal("work that still reports was ended")
			}
			waitFor(t, "the quiet work to be ended", func() bool { return wentIdle(n) })
		})
	}
}

// The turn had ended, so a run whose session cannot be resumed is over, not failed.
func TestWorkLimit_CompletesARunThatCannotResume(t *testing.T) {
	n := newEndingNotifier()
	reg, _ := newRegistryFor(t, time.Hour)
	reg.notifier = n
	reg.workHeartbeat, reg.triggeredWorkLimit = 5*time.Millisecond, 30*time.Millisecond
	r := newWorkRunner()
	r.resume = newScriptRunner()
	r.resume.startErr = errors.New("spawn failed")
	r.work.Store(1)
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r, Triggered: true}); err != nil {
		t.Fatal(err)
	}
	answerTurn(t, r)
	if end := n.end(t); end != "idle completed" {
		t.Errorf("the run ended %q, want completed", end)
	}
}
