package agents

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
)

func TestPublishEvent_WorkInFlightKeepsAnActiveRunFresh(t *testing.T) {
	for _, tc := range []struct {
		event     string
		delivered int
	}{
		{"tool_progress", 1},
		// Only the run's row needs it.
		{"work_heartbeat", 0},
	} {
		t.Run(tc.event, func(t *testing.T) {
			f, repo, _, _ := schedulerService(t)
			seedRun(t, repo, Run{ID: "r1", TenantID: "t1", AgentTypeID: "at-1", State: RunStateActive})
			repo.runs["r1"].UpdatedAt = time.Now().Add(-time.Hour)
			live, unsubscribe := f.run.SubscribeRun("r1")
			defer unsubscribe()

			if err := f.run.PublishEvent(context.Background(), "r1", PushedEvent{Type: tc.event}); err != nil {
				t.Fatalf("PublishEvent: %v", err)
			}

			if age := time.Since(repo.runs["r1"].UpdatedAt); age > time.Minute {
				t.Errorf("the run was last updated %s ago, want now", age)
			}
			if len(live) != tc.delivered || len(repo.events["r1"]) != 0 {
				t.Errorf("delivered = %d, stored = %d, want %d and 0", len(live), len(repo.events["r1"]), tc.delivered)
			}
		})
	}
}

func TestReapStaleRuns_ClosesTheSessionOfAReapedRun(t *testing.T) {
	f, repo, _, sm := schedulerService(t)
	seedRun(t, repo, Run{ID: "r1", TenantID: "t1", AgentTypeID: "at-1", State: RunStateActive, InstanceID: testInstanceID(0)})
	repo.runs["r1"].UpdatedAt = time.Now().Add(-time.Hour)

	f.run.reapStale(context.Background(), 30*time.Minute, 15*time.Minute, 24*time.Hour)

	if repo.runs["r1"].State != RunStateFailed {
		t.Fatalf("state = %s, want failed", repo.runs["r1"].State)
	}
	if len(sm.closedSessions) != 1 || sm.closedSessions[0] != "r1" {
		t.Errorf("closed sessions = %v, want r1", sm.closedSessions)
	}
}

// A finished run ends early with its session and sandbox. One that took a message meanwhile goes on.
func TestEndFinishedRun(t *testing.T) {
	for _, tc := range []struct {
		state RunState
		want  bool
	}{{RunStateIdle, true}, {RunStateActive, false}} {
		t.Run(string(tc.state), func(t *testing.T) {
			f, repo, rt, sm := schedulerService(t)
			seedRun(t, repo, Run{ID: "r1", TenantID: "t1", AgentTypeID: "at-1", State: tc.state, InstanceID: testInstanceID(0)})

			ended, err := f.run.EndFinishedRun(context.Background(), Run{ID: "r1", TenantID: "t1", InstanceID: testInstanceID(0)})
			if err != nil || ended != tc.want {
				t.Fatalf("EndFinishedRun = %v, %v, want %v", ended, err, tc.want)
			}
			wantState, wantCalls := tc.state, 0
			if tc.want {
				wantState, wantCalls = RunStateCompleted, 1
			}
			if repo.runs["r1"].State != wantState || len(sm.closedSessions) != wantCalls || len(rt.deletedSandboxes) != wantCalls {
				t.Errorf("state %s, closed %v, sandboxes %v", repo.runs["r1"].State, sm.closedSessions, rt.deletedSandboxes)
			}
		})
	}
}

// A person ends a run in any live state: its session and sandbox go, and the run stays in the lists.
func TestEndRun(t *testing.T) {
	for state, want := range map[RunState]RunState{
		RunStatePending: RunStateTerminated, RunStateStarting: RunStateTerminated, RunStateActive: RunStateTerminated,
		RunStateIdle: RunStateCompleted, RunStateCompleted: RunStateCompleted, RunStateFailed: RunStateFailed,
	} {
		t.Run(string(state), func(t *testing.T) {
			f, repo, rt, sm := schedulerService(t)
			run := Run{ID: "r1", TenantID: "t1", AgentTypeID: "at-1", State: state, InstanceID: testInstanceID(0)}
			if state == RunStatePending {
				run.InstanceID = ""
			}
			seedRun(t, repo, run)
			ctx := startCtx()

			if err := f.run.EndRun(ctx, "r1"); err != nil {
				t.Fatal(err)
			}
			if err := f.run.EndRun(ctx, "r1"); err != nil {
				t.Errorf("a second click = %v, want nil", err)
			}
			got := repo.runs["r1"]
			if got.State != want || got.DeletedAt != nil {
				t.Errorf("state %s, deleted_at %v, want %s and none", got.State, got.DeletedAt, want)
			}
			var closed, sandboxes int
			if !state.Terminal() {
				sandboxes = 1
				if state != RunStatePending {
					closed = 1
				}
			}
			if len(sm.closedSessions) != closed || len(rt.deletedSandboxes) != sandboxes {
				t.Errorf("closed %v and removed the sandboxes %v, want %d and %d", sm.closedSessions, rt.deletedSandboxes, closed, sandboxes)
			}
		})
	}
}

// A run that starts, or goes idle, while a person ends it ends all the same.
func TestEndRun_ChangesMeanwhile(t *testing.T) {
	f, repo, _, sm := schedulerService(t)
	seedRun(t, repo, Run{ID: "r1", TenantID: "t1", AgentTypeID: "at-1", State: RunStatePending})
	ctx, leave := context.WithCancel(startCtx())
	repo.onSetRunState = func() {
		// The person may have left the page by then too.
		leave()
		repo.onSetRunState = nil
		repo.runs["r1"].State, repo.runs["r1"].InstanceID = RunStateStarting, testInstanceID(0)
	}
	if err := f.run.EndRun(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	if repo.runs["r1"].State != RunStateTerminated || !slices.Equal(sm.closedSessions, []string{"r1"}) {
		t.Errorf("state %s, closed %v, want terminated and r1", repo.runs["r1"].State, sm.closedSessions)
	}
}

// A message that arrives as the run ends is refused, so that no session takes it on its way out.
func TestSendMessage_RunEndsMeanwhile(t *testing.T) {
	svc, repo, _, sm := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot", MaxConcurrentRuns: 5})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateIdle})
	repo.onAppendMessage = func() { repo.runs["run-1"].State = RunStateCompleted }

	if err := svc.SendMessage(context.Background(), "run-1", "follow up"); !errors.Is(err, ErrRunNotAcceptingMessages) {
		t.Errorf("err = %v, want ErrRunNotAcceptingMessages", err)
	}
	if len(sm.sentMessages) != 0 {
		t.Errorf("sent %v to a run that ended", sm.sentMessages)
	}
}

// repliesThenTimesOutSM takes a message, lets the agent's turn begin and loses the answer.
type repliesThenTimesOutSM struct {
	*mockSMClient
	reply func()
}

func (s *repliesThenTimesOutSM) SendMessage(context.Context, sessionmanager.Target, string, string, int, bool, *sessionmanager.From, ...sessionmanager.SendOption) error {
	if s.reply != nil {
		s.reply()
	}
	return context.DeadlineExceeded
}

func TestSendMessage_UnansweredMessage(t *testing.T) {
	for _, tc := range []struct {
		name  string
		event string
		want  RunState
	}{
		{"the turn it started is under way", "text_delta", RunStateActive},
		{"a tool call of its turn", "tool_use", RunStateActive},
		{"nothing came of it", "", RunStateIdle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, repo, _, sm := schedulerService(t)
			seedRun(t, repo, Run{ID: "r1", TenantID: "t1", AgentTypeID: "at-1", State: RunStateIdle,
				InstanceID: testInstanceID(0), CreatedBy: "user:1"})
			slow := &repliesThenTimesOutSM{mockSMClient: sm}
			if tc.event != "" {
				slow.reply = func() {
					if err := f.run.PublishEvent(context.Background(), "r1", PushedEvent{Type: tc.event}); err != nil {
						t.Errorf("PublishEvent: %v", err)
					}
				}
			}
			f.run.sm = slow

			err := f.run.SendMessage(startCtx(), "r1", SendMessageRequest{Content: "go on"})

			if err == nil {
				t.Fatal("SendMessage: want the timeout")
			}
			if got := repo.runs["r1"].State; got != tc.want {
				t.Errorf("state = %s, want %s", got, tc.want)
			}
		})
	}
}
