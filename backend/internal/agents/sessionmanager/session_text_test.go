package sessionmanager

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// orderNotifier records the types of the events in the order their pushes end.
type orderNotifier struct {
	*gatedNotifier
	mu  sync.Mutex
	got []EventType
}

func (n *orderNotifier) Notify(ctx context.Context, runID string, ev Event) error {
	err := n.gatedNotifier.Notify(ctx, runID, ev)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.got = append(n.got, ev.Type)
	return err
}

func (n *orderNotifier) pushed() []EventType {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.got)
}

// midParagraph returns a session whose drain is held in a push, with a piece queued behind it and the text of
// that paragraph not yet recorded.
func midParagraph(t *testing.T) (*Registry, *scriptRunner, *orderNotifier) {
	t.Helper()
	n := &orderNotifier{gatedNotifier: newGatedNotifier()}
	n.eventGate = make(chan struct{})
	reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), t.TempDir(), n, time.Minute, testBrand)
	r := newScriptRunner()
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatal(err)
	}
	pushEvent(t, r, EventTypeToolProgress)
	<-n.entered
	pushEvent(t, r, EventTypeTextDelta)
	r.mu.Lock()
	r.partial = "so far"
	r.mu.Unlock()
	return reg, r, n
}

// The recorded text of a paragraph a message interrupts follows its pieces, and the message follows it.
func TestSend_RecordsTheTextBehindItsPiecesAndBeforeTheMessage(t *testing.T) {
	reg, r, n := midParagraph(t)
	defer func() { _ = reg.Close(context.Background(), "run-1") }()

	sent := make(chan error, 1)
	go func() { sent <- reg.Send(context.Background(), "run-1", "", "hello") }()
	time.Sleep(50 * time.Millisecond)
	if got := r.sentTexts(); len(got) != 0 {
		t.Errorf("the agent got %q before the recorded text was pushed", got)
	}
	close(n.eventGate)
	if err := answer(t, sent, "the message"); err != nil {
		t.Fatal(err)
	}

	want := []EventType{EventTypeToolProgress, EventTypeTextDelta, EventTypeTextBlock}
	if got := n.pushed(); !slices.Equal(got, want) {
		t.Errorf("pushed %v, want %v", got, want)
	}
}

func TestSend_DoesNotOutliveItsContextWhileAPushIsStuck(t *testing.T) {
	reg, r, n := midParagraph(t)
	defer func() {
		close(n.eventGate)
		_ = reg.Close(context.Background(), "run-1")
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	sent := make(chan error, 1)
	go func() { sent <- reg.Send(ctx, "run-1", "", "hello") }()

	if err := answer(t, sent, "a message while a push is stuck"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Send = %v, want the context's end", err)
	}
	if got := r.sentTexts(); len(got) != 0 {
		t.Errorf("the agent got %q", got)
	}
}
