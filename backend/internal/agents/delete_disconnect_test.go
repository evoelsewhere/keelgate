package agents

import (
	"context"
	"testing"
)

// The agent's rows are written with the caller's context, as Postgres takes it.
type ctxAgentTypes struct{ AgentTypeRepository }

func (r ctxAgentTypes) SoftDeleteAgentType(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return r.AgentTypeRepository.SoftDeleteAgentType(ctx, id)
}

// leavingRuntime has the caller hang up while the sandboxes of the agent's runs stop, which can take ten seconds each.
type leavingRuntime struct {
	*mockRuntime
	leave context.CancelFunc
}

func (r leavingRuntime) DeleteSandbox(ctx context.Context, runID, tenantID string) (bool, error) {
	r.leave()
	return r.mockRuntime.DeleteSandbox(ctx, runID, tenantID)
}

func TestDeleteAgentType_FinishesWhenTheCallerLeaves(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot", State: AgentTypeStateActive})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})
	ctx, leave := context.WithCancel(withTenantCtx(context.Background(), "t-1"))
	defer leave()
	svc.at.repo, svc.at.runtime = ctxAgentTypes{repo}, leavingRuntime{rt, leave}

	if err := svc.DeleteAgentType(ctx, at.ID); err != nil {
		t.Errorf("DeleteAgentType: %v", err)
	}
	if _, err := repo.GetAgentType(t.Context(), at.ID); err == nil {
		t.Error("the agent is still there, and stays in deleting until somebody deletes it again")
	}
}
