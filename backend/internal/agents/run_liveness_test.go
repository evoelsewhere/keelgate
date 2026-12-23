package agents

import (
	"context"
	"testing"
	"time"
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
