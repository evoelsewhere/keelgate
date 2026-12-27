package triggers

import (
	"context"
	"net/http"
	"slices"
	"testing"

	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// coveringEvaluator allows what a held scope covers.
type coveringEvaluator struct{ scopeSetEvaluator }

func (e coveringEvaluator) allows(resource string, path []string, action string) bool {
	for scope := range e.held {
		if policy.ScopeCovers(scope, policy.DeriveRequiredScope(resource, path, action)) {
			return true
		}
	}
	return false
}

func (e coveringEvaluator) Check(_ context.Context, in policy.CheckInput) (policy.Result, error) {
	return policy.Result{Allow: e.allows(in.ResourceType, in.PathSegments, in.Action)}, nil
}

func (e coveringEvaluator) Query(_ context.Context, in policy.QueryInput) ([]string, error) {
	var out []string
	for _, c := range in.Candidates {
		if e.allows(in.ResourceType, c.PathSegments, in.Action) {
			out = append(out, c.ID)
		}
	}
	return out, nil
}

// Below triggers:read a caller sees the triggers of the agents and factories that the scopes name, with their sources and
// deliveries, and nothing that is about the others.
func TestTriggers_ShowWhatTheCallerMaySee(t *testing.T) {
	svc, deps, _ := messageDeps(t)
	deps.agents.atSlugs = map[string]string{"at-a": "coder", "at-b": "reviewer", "at-c": "security"}
	decisions := &fakeDecisions{}
	svc.decisions = decisions
	mine := mustSource(t, deps.sources)
	theirs := integrationSource(t, deps.sources, "theirs", ProviderGitHub, "their-signing-secret")
	webhook := func(name, source, agent string) *Trigger {
		t.Helper()
		tr, err := deps.triggers.CreateTrigger(t.Context(), testTenant, routingClaims, CreateTriggerRequest{Name: name, SourceID: source, EventType: "issues", PromptTemplate: "x", AgentTypeID: agent})
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	coder, security := webhook("coder", mine.ID, "at-a"), webhook("security", theirs.ID, "at-c")
	both := mustRouted(t, deps, mine.ID, func(r *CreateTriggerRequest) {
		r.Name = "both"
		r.Routing.Candidates, r.Routing.FallbackAgentTypeID = []string{"at-a", "at-b"}, nil
	})
	inFactory, inGeneral := messageReq("tell", toSlack), messageReq("tell all", toSlack)
	inFactory.FactoryID = "f-1"
	tell, tellAll := mustMessage(t, deps, inFactory), mustMessage(t, deps, inGeneral)
	// One event that reached the triggers of two factories, the hidden one first.
	run := func(tr *Trigger, id string) DeliveryRun {
		return DeliveryRun{ID: "r-" + tr.ID, DeliveryID: "d-both", TriggerID: tr.ID, TriggerName: tr.Name, RunID: &id}
	}
	shared := Delivery{ID: "d-both", TenantID: testTenant, SourceID: mine.ID, Kind: KindWebhook, TriggerID: &security.ID, TriggerName: security.Name, RunID: new("run-security"),
		Runs: []DeliveryRun{run(security, "run-security"), run(coder, "run-coder")}, CoalesceKeys: []DeliveryKey{{TriggerID: security.ID, Key: "secret"}, {TriggerID: coder.ID, Key: "mine"}}}

	for name, tc := range map[string]struct {
		held    []string
		want    []*Trigger
		sources []string
		tenant  bool
	}{
		"every trigger":   {[]string{"triggers:read"}, []*Trigger{coder, security, both, tell, tellAll}, []string{mine.ID, theirs.ID}, true},
		"one agent":       {[]string{"triggers:agents:coder:read"}, []*Trigger{coder, both}, []string{mine.ID}, false},
		"one it may pick": {[]string{"triggers:agents:reviewer:read"}, []*Trigger{both}, []string{mine.ID}, false},
		"a factory":       {[]string{"triggers:factories:f-1:read"}, []*Trigger{tell}, nil, false},
		"the agent only":  {[]string{"agents:types:coder:read", "triggers:write"}, nil, nil, false},
	} {
		held := map[string]bool{}
		for _, scope := range tc.held {
			held[scope] = true
		}
		c := NewController(svc, deps.sources, deps.triggers, mw.NewMiddleware(nil), coveringEvaluator{scopeSetEvaluator{held: held}}, nil, "", silentLogger())
		list := decode[struct {
			Triggers []Trigger           `json:"triggers"`
			Stats    *TenantTriggerStats `json:"stats"`
		}](t, call(t, c.handleListTriggers, http.MethodGet, "/triggers", nil, nil))
		sees := func(id string) bool {
			return slices.ContainsFunc(tc.want, func(tr *Trigger) bool { return tr.ID == id })
		}
		if len(list.Triggers) != len(tc.want) || slices.ContainsFunc(list.Triggers, func(tr Trigger) bool { return !sees(tr.ID) }) {
			t.Errorf("%s: lists %d triggers %+v", name, len(list.Triggers), list.Triggers)
		}
		if (list.Stats != nil) != tc.tenant {
			t.Errorf("%s: the figures of the tenant = %v", name, list.Stats)
		}
		for _, tr := range []*Trigger{coder, security, both, tell, tellAll} {
			status := http.StatusNotFound
			if sees(tr.ID) {
				status = http.StatusOK
			}
			if w := call(t, c.handleGetTrigger, http.MethodGet, "/triggers/"+tr.ID, map[string]string{"id": tr.ID}, nil); w.Code != status {
				t.Errorf("%s: get %s = %d, want %d", name, tr.Name, w.Code, status)
			}
		}
		sources := decode[struct {
			Sources []WebhookSource `json:"sources"`
		}](t, call(t, c.handleListSources, http.MethodGet, "/trigger-sources", nil, nil)).Sources
		if len(sources) != len(tc.sources) || slices.ContainsFunc(sources, func(s WebhookSource) bool { return !slices.Contains(tc.sources, s.ID) }) {
			t.Errorf("%s: lists %d sources", name, len(sources))
		}
		if w := call(t, c.handleGetSource, http.MethodGet, "/trigger-sources/"+theirs.ID, map[string]string{"id": theirs.ID}, nil); (w.Code == http.StatusOK) != tc.tenant {
			t.Errorf("%s: another source = %d", name, w.Code)
		}
		d := shared
		err := c.checkDelivery(withTenant(newRequest(t, http.MethodGet, "/", nil, nil)).Context(), &d)
		switch {
		case tc.tenant:
			if err != nil || len(d.Runs) != 2 {
				t.Errorf("%s: delivery = %+v, %v", name, d, err)
			}
		case sees(coder.ID):
			if err != nil || len(d.Runs) != 1 || len(d.CoalesceKeys) != 1 || *d.TriggerID != coder.ID || d.TriggerName != "coder" || *d.RunID != "run-coder" {
				t.Errorf("%s: delivery = %+v, %v", name, d, err)
			}
		case err == nil:
			t.Errorf("%s: sees a delivery that reached none of its triggers", name)
		}
	}
	c := NewController(svc, deps.sources, deps.triggers, mw.NewMiddleware(nil), coveringEvaluator{scopeSetEvaluator{held: map[string]bool{"triggers:agents:coder:read": true}}}, nil, "", silentLogger())
	ctx := withTenant(newRequest(t, http.MethodGet, "/", nil, nil)).Context()
	for _, tc := range []struct {
		trigger string
		want    []string
	}{{"", []string{coder.ID, both.ID}}, {coder.ID, []string{coder.ID}}, {security.ID, []string{}}} {
		ids, _, err := c.visibleDeliveryScope(ctx, tc.trigger, "")
		slices.Sort(ids)
		slices.Sort(tc.want)
		if err != nil || ids == nil || !slices.Equal(ids, tc.want) {
			t.Errorf("deliveries of %q cover %q, want %q, %v", tc.trigger, ids, tc.want, err)
		}
	}
	if len(shared.Runs) != 2 || *shared.TriggerID != security.ID {
		t.Error("the delivery that others hold changed")
	}
}

func TestTriggers_WithoutAnEvaluatorShowNothing(t *testing.T) {
	c, deps, _ := newTestController(t)
	c.eval = nil
	mustTrigger(t, deps.triggers, mustSource(t, deps.sources).ID, nil, "p")
	if w := call(t, c.handleListTriggers, http.MethodGet, "/triggers", nil, nil); w.Code < 400 {
		t.Errorf("status = %d %s", w.Code, w.Body)
	}
}
