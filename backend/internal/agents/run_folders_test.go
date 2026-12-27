package agents

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
)

// The folders of a run go only when nothing can need them any more.
func TestSweepRunFolders(t *testing.T) {
	tests := []struct {
		name  string
		state RunState
		setup func(repo *mockRepository, rt *mockRuntime, sm *mockSMClient)
		want  bool
	}{
		{"completed", RunStateCompleted, nil, true},
		{"failed", RunStateFailed, nil, true},
		{"terminated", RunStateTerminated, nil, true},
		{"budget exhausted", RunStateBudgetExhausted, nil, true},
		{"waits, as for its check or for another try", RunStatePending, nil, false},
		{"starts, as while its check runs", RunStateStarting, nil, false},
		{"at work", RunStateActive, nil, false},
		{"idle, so a message can go on with it", RunStateIdle, nil, false},
		{"about to end", RunStateCompleting, nil, false},
		{"ended with its sandbox still there", RunStateCompleted, func(_ *mockRepository, rt *mockRuntime, _ *mockSMClient) {
			rt.sandboxes = map[string]bool{"r1": true}
		}, false},
		{"the containers cannot be listed", RunStateCompleted, func(_ *mockRepository, rt *mockRuntime, _ *mockSMClient) {
			rt.containersErr = errors.New("engine away")
		}, false},
		{"no row", RunStateCompleted, func(repo *mockRepository, _ *mockRuntime, _ *mockSMClient) { delete(repo.runs, "r1") }, false},
		{"the instance does not answer", RunStateCompleted, func(_ *mockRepository, _ *mockRuntime, sm *mockSMClient) {
			sm.runFoldersErr = sessionmanager.ErrUnexpectedStatus
		}, false},
		{"the instance has no address", RunStateCompleted, func(_ *mockRepository, rt *mockRuntime, _ *mockSMClient) {
			rt.addrErr = errors.New("registry away")
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, repo, rt, sm := schedulerService(t)
			seedRun(t, repo, Run{ID: "r1", TenantID: "t1", AgentTypeID: "at-1", State: tt.state})
			repo.hostInstances = []string{testInstanceID(0)}
			sm.runFolders = []string{"r1"}
			if tt.setup != nil {
				tt.setup(repo, rt, sm)
			}

			f.run.sweepRunFolders(context.Background())

			if got := slices.Equal(sm.deletedFolders, []string{"r1"}); got != tt.want || !tt.want && len(sm.deletedFolders) != 0 {
				t.Errorf("deleted = %v, want deleted %v", sm.deletedFolders, tt.want)
			}
		})
	}
}

// The reaper removes the sandbox of an ended run first, and its folders after that.
func TestStartReaper_DeletesTheFoldersOfAnEndedRun(t *testing.T) {
	svc, repo, rt, sm := newTestServiceWithReaper(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	for id, state := range map[string]RunState{"idle": RunStateIdle, "ended": RunStateCompleted} {
		seedRun(t, repo, Run{ID: id, TenantID: "t-1", AgentTypeID: at.ID, State: state})
		rt.setSandbox(id, true)
	}
	repo.hostInstances = []string{testInstanceID(0)}
	sm.runFolders = []string{"idle", "ended"}
	deleted := func() []string {
		sm.mu.Lock()
		defer sm.mu.Unlock()
		return slices.Compact(slices.Clone(sm.deletedFolders))
	}

	runReaperUntil(t, svc, func() bool { return len(deleted()) > 0 })

	if got := deleted(); !slices.Equal(got, []string{"ended"}) || slices.Contains(rt.sandboxRuns(), "ended") {
		t.Errorf("deleted = %v with the sandboxes %v", got, rt.sandboxRuns())
	}
}
