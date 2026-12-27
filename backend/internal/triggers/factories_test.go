package triggers

import (
	"errors"
	"testing"
)

// A trigger chooses among the agents of one factory. One that crosses factories already goes on working and can be edited,
// and takes no further agent of another one.
func TestRoutedTrigger_StaysInOneFactory(t *testing.T) {
	_, deps, _, src := routedHarness(t)
	only := func(ids ...string) UpdateTriggerRequest {
		return UpdateTriggerRequest{Routing: routingReq(func(r *RoutingConfig) { r.Candidates, r.FallbackAgentTypeID = ids, nil })}
	}
	update := func(id string, req UpdateTriggerRequest) error {
		_, err := deps.triggers.UpdateTrigger(t.Context(), testTenant, id, routingClaims, req)
		return err
	}
	tr := mustRouted(t, deps, src.ID, nil)
	deps.agents.atFactories = map[string]string{"at-c": "f-1"}

	if _, err := deps.triggers.CreateTrigger(t.Context(), testTenant, routingClaims, routedReq(src.ID, func(r *CreateTriggerRequest) { r.Name = "second" })); !errors.Is(err, errRoutingFactories) {
		t.Errorf("a new trigger across factories = %v", err)
	}
	if len(deps.repo.triggers) != 1 {
		t.Errorf("%d triggers, want the first alone", len(deps.repo.triggers))
	}
	// Its agents were in one factory when it was made. Then one of them moved.
	if err := update(tr.ID, only("at-a", "at-b", "at-c")); err != nil {
		t.Errorf("an edit that keeps the candidates = %v", err)
	}
	if err := update(tr.ID, only("at-a", "at-c")); err != nil {
		t.Errorf("an edit that takes one away = %v", err)
	}
	if err := update(tr.ID, only("at-a", "at-b", "at-c")); !errors.Is(err, errRoutingFactories) {
		t.Errorf("an edit that adds one across factories = %v", err)
	}
	if err := update(tr.ID, only("at-a", "at-b")); err != nil {
		t.Errorf("an edit to the agents of one factory = %v", err)
	}
}

func TestTrigger_NamesAFactoryOnlyWithoutAnAgent(t *testing.T) {
	_, deps, _ := messageDeps(t)
	req := messageReq("tell", toSlack)
	req.FactoryID = "f-1"
	tr := mustMessage(t, deps, req)
	if tr.FactoryID != "f-1" {
		t.Errorf("factory = %q", tr.FactoryID)
	}
	got, err := deps.triggers.UpdateTrigger(t.Context(), testTenant, tr.ID, personClaims(), UpdateTriggerRequest{FactoryID: new("general")})
	if err != nil || got.FactoryID != "" {
		t.Errorf("moved to General = %+v, %v", got, err)
	}
	src := mustSource(t, deps.sources)
	starts := CreateTriggerRequest{Name: "starts", SourceID: src.ID, EventType: "issues", PromptTemplate: "x", AgentTypeID: "at-1", FactoryID: "f-1"}
	if _, err := deps.triggers.CreateTrigger(t.Context(), testTenant, personClaims(), starts); !errors.Is(err, errFactoryOfAgents) {
		t.Errorf("a factory for a trigger that starts an agent = %v", err)
	}
	starts.FactoryID = ""
	agent, err := deps.triggers.CreateTrigger(t.Context(), testTenant, personClaims(), starts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := deps.triggers.UpdateTrigger(t.Context(), testTenant, agent.ID, personClaims(), UpdateTriggerRequest{FactoryID: new("f-1")}); !errors.Is(err, errFactoryOfAgents) {
		t.Errorf("a move of a trigger that starts an agent = %v", err)
	}
}
