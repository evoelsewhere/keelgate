package agents

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
)

// A run keeps what its starter chose: on the row, on a claim, and against the writes of its start.
func TestPostgres_RunModelChoice(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)

	create := func(run Run) string {
		t.Helper()
		run.ID, run.TenantID, run.AgentTypeID = uuid.NewString(), tenant, at.ID
		if _, _, err := r.CreateRun(ctx, run); err != nil {
			t.Fatalf("CreateRun: %v", err)
		}
		if err := r.QueueRun(ctx, run.ID, past); err != nil {
			t.Fatalf("QueueRun: %v", err)
		}
		return run.ID
	}
	model := create(Run{ModelID: "anthropic/opus", ModelChosen: true, modelChoice: choiceModel})
	level := create(Run{ReasoningEffort: effort.Low, ModelChosen: true, modelChoice: choiceEffort})
	plain := create(Run{})

	got, err := r.ListOpenRunModels(ctx, at.ID)
	if err != nil || !slices.Equal(got, []string{"anthropic/opus"}) {
		t.Errorf("open run models = %v, %v; want the chosen one before the run starts", got, err)
	}

	claimed := map[string]Run{}
	for _, run := range claimOwn(t, r, tenant, time.Now().UTC()) {
		claimed[run.ID] = run
	}
	for id, want := range map[string]Run{
		model: {ModelID: "anthropic/opus", ModelChosen: true, modelChoice: choiceModel},
		level: {ReasoningEffort: effort.Low, ModelChosen: true, modelChoice: choiceEffort},
		plain: {},
	} {
		run := claimed[id]
		if run.ModelID != want.ModelID || run.ReasoningEffort != want.ReasoningEffort || run.ModelChosen != want.ModelChosen || run.modelChoice != want.modelChoice {
			t.Errorf("claimed run = %q, %q, %q; want %q, %q, %q", run.ModelID, run.ReasoningEffort, run.modelChoice, want.ModelID, want.ReasoningEffort, want.modelChoice)
		}
	}

	// The scheduler writes the copy of the agent the run runs as: no effort for a chosen model without one.
	if err := r.InitRunAgentConfig(ctx, model, "d", "anthropic/opus", ""); err != nil {
		t.Fatalf("InitRunAgentConfig: %v", err)
	}
	if err := r.InitRunAgentConfig(ctx, level, "d", "anthropic/sonnet", effort.Low); err != nil {
		t.Fatalf("InitRunAgentConfig: %v", err)
	}
	if run, err := r.GetRun(ctx, model); err != nil || run.ModelID != "anthropic/opus" || run.ReasoningEffort != "" || !run.ModelChosen {
		t.Errorf("model run = %+v, %v", run, err)
	}
	if run, err := r.GetRun(ctx, level); err != nil || run.ModelID != "anthropic/sonnet" || run.ReasoningEffort != effort.Low {
		t.Errorf("effort run = %+v, %v", run, err)
	}
}

// run_model_choice defaults to allowed and is replaced by an update.
func TestPostgres_AgentRunModelChoice(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()

	stored, err := r.GetAgentType(ctx, at.ID)
	if err != nil || stored.RunModelChoice != RunModelAllowed {
		t.Fatalf("new agent = %v, %v; want allowed", stored, err)
	}
	stored.RunModelChoice = RunModelFixed
	if err := r.UpdateAgentType(ctx, *stored); err != nil {
		t.Fatalf("UpdateAgentType: %v", err)
	}
	if stored, err = r.GetAgentType(ctx, at.ID); err != nil || stored.RunModelChoice != RunModelFixed {
		t.Errorf("updated agent = %v, %v; want fixed", stored, err)
	}
}
