package sessionmanager

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"
)

// heldNotifier holds the first event push until release, and fails a push whose context has ended, as an HTTP
// call does.
type heldNotifier struct {
	NoopNotifier
	held, release, ended chan struct{}
	first                sync.Once
	mu                   sync.Mutex
	taken                []EventType
}

func newHeldNotifier() *heldNotifier {
	return &heldNotifier{held: make(chan struct{}), release: make(chan struct{}), ended: make(chan struct{})}
}

func (n *heldNotifier) Notify(ctx context.Context, _ string, ev Event) error {
	n.first.Do(func() {
		close(n.held)
		select {
		case <-n.release:
		case <-ctx.Done():
		}
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.taken = append(n.taken, ev.Type)
	return nil
}

func (n *heldNotifier) CompleteRun(context.Context, string, string, bool) error {
	close(n.ended)
	return nil
}

func (n *heldNotifier) events() []EventType {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.taken)
}

// runBehindAHeldPush starts a session whose first event push is held, with two more events waiting behind it.
func runBehindAHeldPush(t *testing.T, n *heldNotifier) (*Registry, *stubRunner) {
	t.Helper()
	reg, _ := newTestRegistry(t, n)
	r := newStubRunner(nil)
	r.events = make(chan Event, 3)
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	for _, typ := range []EventType{EventTypeToolUse, EventTypeToolResult, EventTypeMessageComplete} {
		r.events <- Event{Type: typ, Payload: json.RawMessage(`{}`)}
	}
	select {
	case <-n.held:
	case <-time.After(time.Second):
		t.Fatal("no event was pushed")
	}
	return reg, r
}

// Events the agent produced before its session was closed are still recorded, whatever closed it.
func TestClose_RecordsTheEventsAlreadyProduced(t *testing.T) {
	produced := []EventType{EventTypeToolUse, EventTypeToolResult, EventTypeMessageComplete}
	failed := append(slices.Clone(produced), EventTypeRunError)
	tests := []struct {
		name  string
		close func(*Registry)
		want  []EventType
	}{
		{"close", func(reg *Registry) { _ = reg.Close(context.Background(), "run-1") }, produced},
		{"drain deadline", func(reg *Registry) { reg.CloseAll(context.Background()) }, failed},
		{"memory monitor", func(reg *Registry) {
			full := MemoryReport{WorkingSetBytes: 100, LimitBytes: 100}
			reg.relieveMemory(context.Background(), &memorySequence{reports: []MemoryReport{full}}, 0.9)
		}, failed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := newHeldNotifier()
			reg, r := runBehindAHeldPush(t, n)

			closed := make(chan struct{})
			go func() { tt.close(reg); close(closed) }()
			// Every way of closing ends the session's context before it closes the runner.
			<-r.closed
			close(n.release)

			for _, over := range []<-chan struct{}{n.ended, closed} {
				select {
				case <-over:
				case <-time.After(5 * time.Second):
					t.Fatal("the close did not end the run")
				}
			}
			if got := n.events(); !slices.Equal(got, tt.want) {
				t.Errorf("recorded %v, want %v", got, tt.want)
			}
		})
	}
}
