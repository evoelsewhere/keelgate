package agents

import (
	"context"
	"reflect"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
)

type fakeModelFacts struct {
	facts         inference.ModelFacts
	err           error
	hang          bool
	bearer, model string
}

func (f *fakeModelFacts) ModelFacts(ctx context.Context, bearer, model string) (inference.ModelFacts, error) {
	f.bearer, f.model = bearer, model
	if f.hang {
		<-ctx.Done()
		return inference.ModelFacts{}, ctx.Err()
	}
	return f.facts, f.err
}

// An Evo run starts with what the catalog says of its model. It also starts when
// the gateway does not answer, and no other harness asks.
func TestStartClaimed_ModelFacts(t *testing.T) {
	model := "anthropic/claude"
	known := inference.ModelFacts{ID: model, ContextWindow: 1000000, MaxOutputTokens: 64000, InputModalities: []string{"text", "image"},
		Dialects: []string{"anthropic"}, ReasoningEfforts: []string{"low"}, WantsReasoning: true}
	for _, tc := range []struct {
		name      string
		framework AgentFramework
		reader    *fakeModelFacts
		want      *sessionmanager.ModelFacts
		asked     bool
	}{
		{"evo", AgentFrameworkEvo, &fakeModelFacts{facts: known}, &sessionmanager.ModelFacts{ContextWindow: 1000000, MaxOutputTokens: 64000,
			InputModalities: []string{"text", "image"}, Dialects: []string{"anthropic"}, ReasoningEfforts: []string{"low"}, WantsReasoning: true}, true},
		{"the gateway is away", AgentFrameworkEvo, &fakeModelFacts{err: inference.ErrUpstreamUnavailable}, nil, true},
		{"the gateway hangs", AgentFrameworkEvo, &fakeModelFacts{hang: true}, nil, true},
		{"claude code", AgentFrameworkClaudeCode, &fakeModelFacts{facts: known}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, repo, _, sm := schedulerService(t)
			repo.agentTypes["at-1"].Framework, repo.agentTypes["at-1"].ModelID = tc.framework, &model
			f.run.SetModelFactsReader(tc.reader, func(context.Context) (string, error) { return "svc-tok", nil })
			run, err := f.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-1"})
			if err != nil {
				t.Fatal(err)
			}
			claimed, claimedAt := claimRun(repo, run.ID)
			f.run.startClaimed(context.Background(), claimed, claimedAt)
			if len(sm.sessions) != 1 || repo.runs[run.ID].State != RunStateActive {
				t.Fatalf("%d sessions, state %s; want the run started", len(sm.sessions), repo.runs[run.ID].State)
			}
			if got := sm.sessions[0].ModelFacts; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("model facts = %+v, want %+v", got, tc.want)
			}
			if asked := tc.reader.model == model && tc.reader.bearer == "svc-tok"; asked != tc.asked {
				t.Errorf("asked the gateway = %v (%q), want %v", asked, tc.reader.model, tc.asked)
			}
		})
	}
}
