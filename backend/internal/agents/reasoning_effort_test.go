package agents

import (
	"context"
	"errors"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
)

// An agent's effort is one of the vocabulary or unset, on create and on update. Empty on update clears it.
func TestAgentReasoningEffort(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot", MaxConcurrentRuns: 5, ReasoningEffort: effort.High})
	ctx := context.Background()

	bad := effort.Level("minimal")
	if _, err := svc.UpdateAgentType(ctx, UpdateAgentTypeRequest{ID: "at-1", ReasoningEffort: &bad}); !errors.Is(err, ErrInvalidReasoningEffort) || !invalidAgentTypeField(err) {
		t.Errorf("update to %q: err = %v", bad, err)
	}
	if _, err := svc.CreateAgentType(ctx, CreateAgentTypeRequest{TenantID: "t-1", Name: "x", Slug: "x-bot", ReasoningEffort: bad}); !errors.Is(err, ErrInvalidReasoningEffort) {
		t.Errorf("create with %q: err = %v", bad, err)
	}
	if at, err := svc.UpdateAgentType(ctx, UpdateAgentTypeRequest{ID: "at-1"}); err != nil || at.ReasoningEffort != effort.High {
		t.Errorf("update without the field: %v, %v", at, err)
	}
	unset := effort.Level("")
	if at, err := svc.UpdateAgentType(ctx, UpdateAgentTypeRequest{ID: "at-1", ReasoningEffort: &unset}); err != nil || at.ReasoningEffort != "" {
		t.Errorf("update to empty: %v, %v; want it cleared", at, err)
	}
	at, err := svc.CreateAgentType(ctx, CreateAgentTypeRequest{TenantID: "t-1", Name: "y", Slug: "y-bot", ReasoningEffort: effort.Max})
	if err != nil || at.ReasoningEffort != effort.Max {
		t.Errorf("create with max: %v, %v", at, err)
	}
}

// The effort changes the config digest only when it is set.
func TestAgentConfigDigestReasoningEffort(t *testing.T) {
	digest := func(at AgentType) string {
		return agentConfigDigest(at, nil, sessionmanager.RunGuardrails{}, false, "p", nil)
	}
	plain := digest(AgentType{})
	if got := digest(AgentType{ReasoningEffort: effort.Low}); got == plain {
		t.Error("an effort did not change the digest")
	}
}
