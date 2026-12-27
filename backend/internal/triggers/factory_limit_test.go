package triggers

import (
	"errors"
	"strings"
	"testing"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// A trigger is saved only when the factory of its agents allows its integration and the model that chooses.
func TestTriggers_StayWithinTheLimitOfTheirFactory(t *testing.T) {
	const closed, open = `{"connections":[],"tools":null,"models":[],"skills":null,"internet":"any"}`, `{"connections":["gh","team-slack"],"tools":null,"models":["liquid/*"],"skills":null,"internet":"any"}`
	for name, tc := range map[string]struct {
		limit string
		want  bool
	}{"no limit": {"null", true}, "allowed": {open, true}, "not allowed": {closed, false}} {
		_, deps, _ := messageDeps(t)
		deps.agents.atSlugs = map[string]string{"at-a": "coder", "at-b": "reviewer", "at-z": "free"}
		deps.agents.atFactories = map[string]string{"at-a": "f-1", "at-b": "f-1"}
		deps.agents.limits = map[string]string{"f-1": tc.limit}
		src := mustSource(t, deps.sources)
		check := func(what string, err error) {
			t.Helper()
			if (err == nil) != tc.want || (err != nil && (!errors.Is(err, policy.ErrFactoryLimit) || !errors.Is(err, ErrValidation))) {
				t.Errorf("%s, %s: %v", name, what, err)
			}
		}
		create := func(req CreateTriggerRequest) error {
			_, err := deps.triggers.CreateTrigger(t.Context(), testTenant, personClaims(), req)
			return err
		}
		one := CreateTriggerRequest{Name: "one", SourceID: src.ID, EventType: "issues", PromptTemplate: "x", AgentTypeID: "at-a"}
		check("one agent", create(one))
		check("a model that chooses", create(routedReq(src.ID, func(r *CreateTriggerRequest) {
			r.Name = "routed"
			r.Routing.Candidates, r.Routing.FallbackAgentTypeID = []string{"at-a", "at-b"}, nil
		})))
		tell := messageReq("tell", toSlack)
		tell.FactoryID = "f-1"
		check("a message", create(tell))

		// Those of General have no limit, until they are handed to an agent of the factory or moved there.
		one.Name, one.AgentTypeID = "free", "at-z"
		free, err := deps.triggers.CreateTrigger(t.Context(), testTenant, personClaims(), one)
		if err != nil {
			t.Fatal(err)
		}
		update := func(id string, req UpdateTriggerRequest) error {
			_, err := deps.triggers.UpdateTrigger(t.Context(), testTenant, id, personClaims(), req)
			return err
		}
		check("a new agent", update(free.ID, UpdateTriggerRequest{AgentTypeID: new("at-a")}))
		all := mustMessage(t, deps, messageReq("tell all", toSlack))
		check("a move", update(all.ID, UpdateTriggerRequest{FactoryID: new("f-1")}))
	}
}

// What a repository brings is held to the same limit.
func TestImportedTriggers_StayWithinTheLimit(t *testing.T) {
	limit := &policy.FactoryLimit{Connections: []string{"other"}, Internet: policy.InternetAny}
	item := declarative.Item{TenantID: testTenant, Import: &declarative.ImportTerms{Limit: limit}}
	at, err := refsBinder(item, map[string]string{"at-a": "coder"})(t.Context(), "at-a")
	if err != nil || at.FactoryLimit != limit || at.TenantID != testTenant {
		t.Errorf("bound = %+v, %v", at, err)
	}
	if at, err = refsBinder(declarative.Item{TenantID: testTenant}, map[string]string{"at-a": "coder"})(t.Context(), "at-a"); err != nil || at.FactoryLimit != nil {
		t.Errorf("an item of keelgate apply = %+v, %v", at, err)
	}
	_, deps, _ := messageDeps(t)
	item.Import.Ceiling = []string{"triggers:write", "mcp:use"}
	if got := deps.triggers.importCeiling(item, messageReq("tell", toSlack), nil); !strings.Contains(got, "the integration team-slack") {
		t.Errorf("a message = %q", got)
	}
}

var _ agentTypeReader = (*agentsclient.Client)(nil)
