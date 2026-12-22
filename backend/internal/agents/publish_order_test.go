package agents

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// slowFirstAppend returns from the append of a tool_use only when hold is closed.
type slowFirstAppend struct {
	*mockRepository
	stored chan struct{}
	hold   chan struct{}
}

func (r *slowFirstAppend) AppendRunEvent(ctx context.Context, e RunEvent) (int64, error) {
	n, err := r.mockRepository.AppendRunEvent(ctx, e)
	if e.EventType == "tool_use" {
		close(r.stored)
		<-r.hold
	}
	return n, err
}

func TestRecordedEventsReachAStreamInSequenceOrder(t *testing.T) {
	later := map[string]func(*RunService){
		"a pushed event": func(s *RunService) {
			_ = s.PublishEvent(context.Background(), "run-1", PushedEvent{Type: "tool_result", Payload: json.RawMessage(`{}`)})
		},
		"a message": func(s *RunService) {
			s.emitMessage(context.Background(), "run-1", eventHumanMessage, map[string]string{"content": "hi"})
		},
		"a state": func(s *RunService) {
			_ = recordRunState(context.Background(), s.repo, s.pubsub, "run-1", RunStateIdle, nil)
		},
	}
	for name, publish := range later {
		t.Run(name, func(t *testing.T) {
			svc, repo, _, _ := newTestService(t)
			slow := &slowFirstAppend{mockRepository: repo, stored: make(chan struct{}), hold: make(chan struct{})}
			svc.run.repo = slow
			ch, cancel := svc.run.SubscribeRun("run-1")
			defer cancel()

			go func() {
				_ = svc.run.PublishEvent(context.Background(), "run-1", PushedEvent{Type: "tool_use", Payload: json.RawMessage(`{}`)})
			}()
			<-slow.stored
			go publish(svc.run)
			time.Sleep(100 * time.Millisecond)
			close(slow.hold)

			first, second := <-ch, <-ch
			if first.SequenceNo > second.SequenceNo {
				t.Errorf("the stream got %d (%s) before %d (%s)", first.SequenceNo, first.Type, second.SequenceNo, second.Type)
			}
		})
	}
}

func TestLockRun_OneRunDoesNotWaitForAnotherAndNoLockStays(t *testing.T) {
	ps := NewPubSub()
	unlock := ps.LockRun("run-1")
	other := make(chan struct{})
	go func() { ps.LockRun("run-2")(); close(other) }()
	select {
	case <-other:
	case <-time.After(time.Second):
		t.Fatal("a second run waited for the first")
	}
	same := make(chan struct{})
	go func() { ps.LockRun("run-1")(); close(same) }()
	select {
	case <-same:
		t.Fatal("the run's lock was taken twice")
	case <-time.After(50 * time.Millisecond):
	}
	unlock()
	<-same
	ps.locksMu.Lock()
	defer ps.locksMu.Unlock()
	if len(ps.locks) != 0 {
		t.Errorf("%d locks stay", len(ps.locks))
	}
}
