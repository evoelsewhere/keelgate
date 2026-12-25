package sessionmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
)

// prompts are the texts of the prompts the agent got, in order.
func (a *fakeACPAgent) prompts() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var texts []string
	for _, m := range a.recv {
		if m.Method != "session/prompt" {
			continue
		}
		var p struct {
			Prompt []struct {
				Text string `json:"text"`
			} `json:"prompt"`
		}
		_ = json.Unmarshal(m.Params, &p)
		texts = append(texts, p.Prompt[0].Text)
	}
	return texts
}

// loopNotifier records what a person reads of a pause, and when the run goes idle.
type loopNotifier struct {
	failingNotifier
	idle chan struct{}
}

func (n *loopNotifier) IdleRun(context.Context, string) error {
	n.idle <- struct{}{}
	return nil
}

func (n *loopNotifier) recorded() (loops int, stops []string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, e := range n.runErrors {
		if e.Code == events.RunErrorLoopDetected {
			loops++
		}
	}
	return loops, slices.Clone(n.stops)
}

// startLoopSession hosts a run whose agent takes a message only between turns. Its turns end when they are cancelled.
func startLoopSession(t *testing.T) (*Registry, *fakeACPAgent, *loopNotifier) {
	t.Helper()
	n := &loopNotifier{idle: make(chan struct{}, 16)}
	reg, _ := newTestRegistry(t, n)
	setGuardrails(reg, Guardrails{RepeatedCallWarn: 2, RepeatedCallPause: 3})
	a := newFakeACPAgent(t)
	a.onRequest["session/prompt"] = func(a *fakeACPAgent, id, _ json.RawMessage) {
		turn := a.count("session/prompt")
		for a.count("session/cancel") < turn {
			time.Sleep(time.Millisecond)
		}
		a.respond(id, map[string]any{"stopReason": "cancelled"})
	}
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: newACPRunner(testACPConfig(a, &fakeACPProfile{}))}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close(context.Background(), "run-1") })
	return reg, a, n
}

func sendTo(t *testing.T, reg *Registry, text string) {
	t.Helper()
	if err := reg.Send(t.Context(), "run-1", "", text); err != nil {
		t.Fatalf("Send(%q): %v", text, err)
	}
}

// loop makes the agent repeat one call until the guard pauses the run.
func (a *fakeACPAgent) loop(turn string) {
	for i := range 3 {
		a.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": fmt.Sprintf("%s-%d", turn, i), "title": "look", "status": "in_progress", "rawInput": map[string]any{"at": 1}})
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// A message that waits when the guard pauses a run is the person's answer to the pause: the agent gets it, with the
// reason of the stop. The guard's own warning is not such a message.
func TestLoopPause_TheMessageThatWaitsReachesTheAgent(t *testing.T) {
	reg, a, n := startLoopSession(t)
	sendTo(t, reg, "one")
	a.waitMethod("session/prompt")
	sendTo(t, reg, "two")
	a.loop("t1")
	eventually(t, "the next turn", func() bool { return len(a.prompts()) == 2 })
	got := a.prompts()[1]
	if !strings.HasSuffix(got, "\n\ntwo") || !strings.Contains(got, "stopped because you made the same look call 3 times in a row") {
		t.Errorf("the turn after the pause starts with %q, want the reason and the message", got)
	}
	<-n.idle // the end of the paused turn
	if loops, stops := n.recorded(); loops != 0 || !slices.Equal(stops, []string{turnStoppedByGuardrail}) {
		t.Errorf("run asks for a message %d times, stops %v; want the guard's stop alone", loops, stops)
	}

	// The agent loops again. Nothing waits now, so the run stays paused.
	a.loop("t2")
	<-n.idle
	if loops, stops := n.recorded(); loops != 1 || len(stops) != 2 {
		t.Errorf("run asks for a message %d times, stops %v; want one and two", loops, stops)
	}
	time.Sleep(50 * time.Millisecond)
	if got := a.prompts(); len(got) != 2 {
		t.Errorf("prompts = %q, want no turn that nobody asked for", got)
	}
	// The next message is told of the last stop, which the message that waited was not.
	sendTo(t, reg, "three")
	eventually(t, "the third turn", func() bool { return len(a.prompts()) == 3 })
	if got := a.prompts()[2]; !strings.HasSuffix(got, "three") || !strings.HasPrefix(got, "[Acme: the user stopped") {
		t.Errorf("third prompt = %q", got)
	}
}

// Several messages keep their order, each in its turn, and each pause needs a message of its own to go on.
func TestLoopPause_EachMessageGivesOneTurnInOrder(t *testing.T) {
	reg, a, n := startLoopSession(t)
	for i, text := range []string{"one", "two", "three"} {
		sendTo(t, reg, text)
		if i == 0 {
			a.waitMethod("session/prompt")
		}
	}
	for turn := 1; turn <= 3; turn++ {
		eventually(t, "a turn", func() bool { return len(a.prompts()) == turn })
		a.loop(fmt.Sprintf("t%d", turn))
		<-n.idle
	}
	time.Sleep(50 * time.Millisecond)
	got := a.prompts()
	if len(got) != 3 || got[0] != "one" || !strings.HasSuffix(got[1], "\n\ntwo") || !strings.HasSuffix(got[2], "\n\nthree") {
		t.Errorf("prompts = %q, want each message once and in order", got)
	}
	if loops, _ := n.recorded(); loops != 1 {
		t.Errorf("run asks for a message %d times, want once, after the last message", loops)
	}
}

// startTwoTurnACP starts a runner whose first turn ends with a cancel, and any later one at once.
func startTwoTurnACP(t *testing.T) (*acpRunner, *fakeACPAgent) {
	t.Helper()
	a := newFakeACPAgent(t)
	a.onRequest["session/prompt"] = func(a *fakeACPAgent, id, _ json.RawMessage) {
		if a.count("session/prompt") == 1 {
			a.text("working")
			a.waitMethod("session/cancel")
			a.respond(id, map[string]any{"stopReason": "cancelled"})
			return
		}
		a.respond(id, map[string]any{"stopReason": "end_turn"})
	}
	return startACP(t, a, &fakeACPProfile{}, nil), a
}

func TestACPRunner_PauseDropsThePlatformsOwnPrompt(t *testing.T) {
	r, a := startTwoTurnACP(t)
	prompt(t, r, "one")
	ev := nextACPEvent(t, r)
	if err := r.Prompt(t.Context(), "warning"); err != nil {
		t.Fatal(err)
	}
	if goesOn, err := r.Pause(ev, "note "); goesOn || err != nil {
		t.Errorf("Pause = %v, %v; want a stop with nothing to go on with", goesOn, err)
	}
	eventsUntilStop(t, r)
	noACPEvent(t, r, 50*time.Millisecond)
	if got := a.prompts(); !slices.Equal(got, []string{"one"}) || r.TurnPending() {
		t.Errorf("prompts = %q, pending %v; want no turn after the pause", got, r.TurnPending())
	}
}

// A person's Stop after the pause drops the messages that the pause kept.
func TestACPRunner_StopAfterPauseDropsWhatWaits(t *testing.T) {
	a := newFakeACPAgent(t)
	release := make(chan struct{})
	a.onRequest["session/prompt"] = func(a *fakeACPAgent, id, _ json.RawMessage) {
		a.text("working")
		<-release
		a.respond(id, map[string]any{"stopReason": "cancelled"})
	}
	r := startACP(t, a, &fakeACPProfile{}, nil)
	prompt(t, r, "one")
	ev := nextACPEvent(t, r)
	prompt(t, r, "two")
	if goesOn, err := r.Pause(ev, ""); !goesOn || err != nil {
		t.Fatalf("Pause = %v, %v; want it to go on with the message", goesOn, err)
	}
	if err := r.Interrupt(); err != nil {
		t.Fatal(err)
	}
	close(release)
	eventsUntilStop(t, r)
	noACPEvent(t, r, 50*time.Millisecond)
	if got := a.prompts(); !slices.Equal(got, []string{"one"}) {
		t.Errorf("prompts = %q, want what waited dropped", got)
	}
}

// The guard can read a call of a turn that is over. The turn that a person's message started meanwhile goes on.
func TestACPRunner_PauseOfAnEarlierTurnLeavesTheNextAlone(t *testing.T) {
	a := newFakeACPAgent(t)
	release := make(chan struct{})
	a.onRequest["session/prompt"] = func(a *fakeACPAgent, id, _ json.RawMessage) {
		a.text("working")
		if a.count("session/prompt") == 2 {
			<-release
		}
		a.respond(id, map[string]any{"stopReason": "end_turn"})
	}
	r := startACP(t, a, &fakeACPProfile{}, nil)
	prompt(t, r, "one")
	old := eventsUntilStop(t, r)[0]
	eventually(t, "the end of the first turn", func() bool { return !r.TurnPending() })
	prompt(t, r, "two")
	nextACPEvent(t, r)
	if goesOn, err := r.Pause(old, ""); goesOn || !errors.Is(err, ErrNoPromptInFlight) {
		t.Errorf("Pause = %v, %v; want ErrNoPromptInFlight", goesOn, err)
	}
	close(release)
	eventsUntilStop(t, r)
	if n := a.count("session/cancel"); n != 0 {
		t.Errorf("the turn of the message was cancelled %d times", n)
	}
}

// A message that arrives in the moment of the pause reaches the agent once, on either side of the pause.
func TestACPRunner_AMessageInTheMomentOfThePauseIsNotLost(t *testing.T) {
	for range 25 {
		r, a := startTwoTurnACP(t)
		prompt(t, r, "one")
		ev := nextACPEvent(t, r)
		var both sync.WaitGroup
		both.Go(func() { _, _ = r.Pause(ev, "") })
		both.Go(func() { _ = r.Send(t.Context(), "two") })
		both.Wait()
		eventually(t, "the message", func() bool { return len(a.prompts()) == 2 && !r.TurnPending() })
		if got := a.prompts(); !slices.Equal(got, []string{"one", "two"}) {
			t.Fatalf("prompts = %q, want the message once", got)
		}
		_ = r.Close()
	}
}
