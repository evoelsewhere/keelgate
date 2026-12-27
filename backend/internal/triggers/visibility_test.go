package triggers

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"testing"

	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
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

func (e coveringEvaluator) Scopes(context.Context, policy.ScopesInput) ([]string, error) {
	return slices.Collect(maps.Keys(e.held)), nil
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
		"the agent only":  {[]string{"agents:types:coder:read", "triggers:agents:coder:switch"}, nil, nil, false},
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
		// A filter that leaves nothing out of the list hides no trigger, and the figures still count the others.
		if body := decode[struct {
			Stats *TenantTriggerStats `json:"stats"`
		}](t, call(t, c.handleListTriggers, http.MethodGet, "/triggers?kind=scheduled", nil, nil)); (body.Stats != nil) != tc.tenant {
			t.Errorf("%s: the figures of the tenant beside an empty list = %v", name, body.Stats)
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
		ids, _, err := c.visibleDeliveryScope(ctx, []string{tc.trigger}, "")
		slices.Sort(ids)
		slices.Sort(tc.want)
		if err != nil || ids == nil || !slices.Equal(ids, tc.want) {
			t.Errorf("deliveries of %q cover %q, want %q, %v", tc.trigger, ids, tc.want, err)
		}
	}
	// Of several triggers those stay that the caller may see.
	if ids, _, err := c.visibleDeliveryScope(ctx, []string{coder.ID, security.ID}, ""); err != nil || !slices.Equal(ids, []string{coder.ID}) {
		t.Errorf("deliveries of two cover %q, %v", ids, err)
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

// Below triggers:write a caller writes the triggers of the agents and factories that the scopes name. What reaches several
// agents takes the right for all of them, and to turn a trigger on or off takes less than to edit it.
func TestTriggers_WriteWhatTheScopesReach(t *testing.T) {
	const coderWrites, reviewerWrites, coderSwitches = "triggers:agents:coder:write", "triggers:agents:reviewer:write", "triggers:agents:coder:switch"
	one := func(agent string) map[string]any {
		return map[string]any{"name": "new " + agent, "kind": KindManual, "manual_config": map[string]any{"inputs": []any{}}, "prompt_template": "x", "agent_type_id": agent}
	}
	tell := func(factory string) map[string]any {
		return map[string]any{"name": "tell " + factory, "kind": KindEvent, "event_type": "agents.run.failed.v1", "target_kind": TargetKindMessage, "message": toSlack, "factory_id": factory}
	}
	rename, off, retarget := map[string]any{"name": "renamed"}, map[string]any{"enabled": false}, map[string]any{"agent_type_id": "at-b"}
	for name, tc := range map[string]struct {
		held []string
		// on is the trigger to write: "coder", "both", "tell", or "" to make one.
		on, method string
		body       map[string]any
		want       bool
	}{
		"makes one for its agent":              {[]string{coderWrites}, "", http.MethodPost, one("at-a"), true},
		"makes none for another agent":         {[]string{coderWrites}, "", http.MethodPost, one("at-b"), false},
		"makes none with the right to switch":  {[]string{coderSwitches}, "", http.MethodPost, one("at-a"), false},
		"makes a message in its factory":       {[]string{"triggers:factories:f-1:write"}, "", http.MethodPost, tell("f-1"), true},
		"makes none in another factory":        {[]string{"triggers:factories:f-1:write"}, "", http.MethodPost, tell("f-2"), false},
		"makes none in General":                {[]string{"triggers:factories:f-1:write", coderWrites}, "", http.MethodPost, tell("general"), false},
		"edits its own":                        {[]string{coderWrites}, "coder", http.MethodPatch, rename, true},
		"does not edit with the switch":        {[]string{coderSwitches}, "coder", http.MethodPatch, rename, false},
		"turns off with the switch":            {[]string{coderSwitches}, "coder", http.MethodPatch, off, true},
		"does not edit while it turns off":     {[]string{coderSwitches}, "coder", http.MethodPatch, map[string]any{"enabled": false, "name": "x"}, false},
		"edits what reaches both with both":    {[]string{coderWrites, reviewerWrites}, "both", http.MethodPatch, rename, true},
		"does not edit both with one":          {[]string{coderWrites}, "both", http.MethodPatch, rename, false},
		"does not turn off both with one":      {[]string{coderSwitches}, "both", http.MethodPatch, off, false},
		"does not hand it to another agent":    {[]string{coderWrites}, "coder", http.MethodPatch, retarget, false},
		"hands it over with both":              {[]string{coderWrites, reviewerWrites}, "coder", http.MethodPatch, retarget, true},
		"moves a message to its other factory": {[]string{"triggers:factories:f-1:write", "triggers:factories:f-2:write"}, "tell", http.MethodPatch, map[string]any{"factory_id": "f-2"}, true},
		"moves it to no other factory":         {[]string{"triggers:factories:f-1:write"}, "tell", http.MethodPatch, map[string]any{"factory_id": "f-2"}, false},
		"deletes its own":                      {[]string{coderWrites}, "coder", http.MethodDelete, nil, true},
		"does not delete both with one":        {[]string{coderWrites}, "both", http.MethodDelete, nil, false},
		"everything with the scope over all":   {[]string{"triggers:write"}, "both", http.MethodDelete, nil, true},
	} {
		svc, deps, _ := messageDeps(t)
		deps.agents.atSlugs = map[string]string{"at-a": "coder", "at-b": "reviewer"}
		src := mustSource(t, deps.sources)
		inFactory := messageReq("tell", toSlack)
		inFactory.FactoryID = "f-1"
		coder, err := deps.triggers.CreateTrigger(t.Context(), testTenant, routingClaims, CreateTriggerRequest{Name: "coder", SourceID: src.ID, EventType: "issues", PromptTemplate: "x", AgentTypeID: "at-a"})
		if err != nil {
			t.Fatal(err)
		}
		stored := map[string]*Trigger{"coder": coder, "tell": mustMessage(t, deps, inFactory), "both": mustRouted(t, deps, src.ID, func(r *CreateTriggerRequest) {
			r.Name = "both"
			r.Routing.Candidates, r.Routing.FallbackAgentTypeID = []string{"at-a", "at-b"}, nil
		})}
		// What the message and the model of the router take is not what this is about.
		held := map[string]bool{"events:read": true, "inference:invoke": true, "inference:liquid:d1:use": true, "mcp:use": true}
		for _, scope := range tc.held {
			held[scope] = true
		}
		eval := coveringEvaluator{scopeSetEvaluator{held: held}}
		c := NewController(svc, deps.sources, deps.triggers, mw.NewMiddleware(nil), eval, nil, "", silentLogger())
		var body any
		if tc.body != nil {
			raw, err := json.Marshal(tc.body)
			if err != nil {
				t.Fatal(err)
			}
			body = raw
		}
		handler, path := c.handleCreateTrigger, map[string]string(nil)
		if tc.on != "" {
			path = map[string]string{"id": stored[tc.on].ID}
			handler = c.handleUpdateTrigger
			if tc.method == http.MethodDelete {
				handler = c.handleDeleteTrigger
			}
		}
		req := newRequest(t, tc.method, "/triggers", path, body)
		w := invoke(handler, req.WithContext(token.WithClaims(req.Context(), personClaims())))
		if tc.want != (w.Code < 300) || (!tc.want && w.Code != http.StatusForbidden) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

func TestTriggers_SayWhatTheCallerMayDo(t *testing.T) {
	c, deps, _ := newTestController(t)
	mustTrigger(t, deps.triggers, mustSource(t, deps.sources).ID, nil, "p")
	for scope, want := range map[string][2]bool{
		"triggers:write":                       {true, true},
		"triggers:agents:code-reviewer:write":  {true, true},
		"triggers:agents:code-reviewer:switch": {false, true},
		"triggers:agents:other:write":          {false, false},
	} {
		c.eval = coveringEvaluator{scopeSetEvaluator{held: map[string]bool{"triggers:read": true, scope: true}}}
		list := decode[struct {
			Triggers []Trigger `json:"triggers"`
		}](t, call(t, c.handleListTriggers, http.MethodGet, "/triggers", nil, nil)).Triggers
		if got := [2]bool{list[0].CanEdit, list[0].CanSwitch}; got != want {
			t.Errorf("%s: may edit and switch = %v, want %v", scope, got, want)
		}
	}
}

// What is about triggers in general needs a right on one of them.
func TestTriggers_SomewhereNeedsARight(t *testing.T) {
	c, _, _ := newTestController(t)
	for scope, want := range map[string][2]int{
		"triggers:read":                 {http.StatusOK, http.StatusForbidden},
		"triggers:write":                {http.StatusForbidden, http.StatusOK},
		"triggers:agents:coder:read":    {http.StatusOK, http.StatusForbidden},
		"triggers:factories:f-1:write":  {http.StatusForbidden, http.StatusOK},
		"triggers:agents:coder:switch":  {http.StatusForbidden, http.StatusForbidden},
		"agents:types:triggers:x:write": {http.StatusForbidden, http.StatusForbidden},
	} {
		c.eval = coveringEvaluator{scopeSetEvaluator{held: map[string]bool{scope: true}}}
		var got [2]int
		for i, action := range []string{"read", "write"} {
			got[i] = call(t, c.somewhere(action, func(http.ResponseWriter, *http.Request) {}), http.MethodGet, "/", nil, nil).Code
		}
		if got != want {
			t.Errorf("%s = %v, want %v", scope, got, want)
		}
	}
}

// Who sees some triggers narrows their deliveries to a source or a kind, as the first delivery of a new trigger is looked for.
func TestDeliveries_OfASourceForWhoSeesSomeTriggers(t *testing.T) {
	c, deps, _ := newTestController(t)
	src := mustSource(t, deps.sources)
	mine := mustTrigger(t, deps.triggers, src.ID, nil, "mine")
	c.eval = coveringEvaluator{scopeSetEvaluator{held: map[string]bool{"triggers:agents:code-reviewer:read": true}}}
	for id, d := range map[string]Delivery{"d-mine": {SourceID: src.ID, TriggerID: &mine.ID}, "d-hidden": {SourceID: src.ID, TriggerID: new("other")}, "d-elsewhere": {SourceID: "src-2", TriggerID: &mine.ID}} {
		d.ID, d.TenantID, d.Kind, d.Status = id, testTenant, KindWebhook, StatusDispatched
		if _, err := deps.repo.InsertDelivery(t.Context(), &d); err != nil {
			t.Fatal(err)
		}
	}
	w := call(t, c.handleListDeliveries, http.MethodGet, "/trigger-deliveries?limit=5&kind=webhook&source_id="+src.ID, nil, nil)
	got := decode[struct {
		Deliveries []Delivery `json:"deliveries"`
	}](t, w).Deliveries
	if w.Code != http.StatusOK || len(got) != 1 || got[0].ID != "d-mine" {
		t.Errorf("%d %+v", w.Code, got)
	}
}
