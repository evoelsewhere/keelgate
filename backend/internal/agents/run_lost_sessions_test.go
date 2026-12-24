package agents

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
)

// An idle run ends only when its own instance says that it has no session for it.
func TestEndRunsWithoutSession(t *testing.T) {
	tests := []struct {
		name  string
		idle  time.Duration
		setup func(repo *mockRepository, rt *mockRuntime, sm *mockSMClient)
		want  RunState
	}{
		{"the session is gone", time.Hour, func(_ *mockRepository, _ *mockRuntime, sm *mockSMClient) {
			sm.hosted = []string{"another"}
		}, RunStateCompleted},
		{"the session lives", time.Hour, func(_ *mockRepository, _ *mockRuntime, sm *mockSMClient) {
			sm.hosted = []string{"r1"}
		}, RunStateIdle},
		{"the instance does not answer", time.Hour, func(_ *mockRepository, _ *mockRuntime, sm *mockSMClient) {
			sm.sessionsErr = sessionmanager.ErrUnexpectedStatus
		}, RunStateIdle},
		{"the instance has no address", time.Hour, func(_ *mockRepository, rt *mockRuntime, _ *mockSMClient) {
			rt.addrErr = errors.New("registry away")
		}, RunStateIdle},
		{"idle for a moment", time.Minute, func(_ *mockRepository, _ *mockRuntime, sm *mockSMClient) {
			sm.hosted = []string{}
		}, RunStateIdle},
		{"a message arrives meanwhile", time.Hour, func(repo *mockRepository, _ *mockRuntime, sm *mockSMClient) {
			sm.hosted = []string{}
			sm.onSessions = func() {
				repo.mu.Lock()
				defer repo.mu.Unlock()
				repo.runs["r1"].State = RunStateActive
			}
		}, RunStateActive},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, repo, rt, sm := schedulerService(t)
			seedRun(t, repo, Run{ID: "r1", TenantID: "t1", AgentTypeID: "at-1", State: RunStateIdle, InstanceID: testInstanceID(0)})
			repo.runs["r1"].UpdatedAt = time.Now().Add(-tt.idle)
			tt.setup(repo, rt, sm)

			f.run.endRunsWithoutSession(context.Background())

			if got := repo.runs["r1"].State; got != tt.want {
				t.Errorf("state = %s, want %s", got, tt.want)
			}
		})
	}
}
