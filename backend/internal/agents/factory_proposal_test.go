package agents

import (
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const deskAgent = importHead + `kind: Agent
metadata: {name: po}
spec:
  # What people see.
  displayName: PO
  model: {family: anthropic, name: sonnet}
  environments: [{name: dev}]
`

// newProposals is a tenant whose factory comes from acme/shop, with the agent po and the trigger spec.
func newProposals(t *testing.T, held ...string) (*exportHarness, string) {
	t.Helper()
	h := newExports(t)
	h.hub.files = map[string]string{
		"keelgate.yml": "version: 1\nname: Factory\nresources: [keelgate]\n", "keelgate/env.yaml": importEnv, "keelgate/po.yaml": deskAgent, "keelgate/t.yaml": importTrigger,
	}
	h.hub.branches = []string{"main"}
	h.kinds[declarative.KindEnvironments].items = map[string]*memItem{}
	h.kinds[declarative.KindAgents].items = map[string]*memItem{}
	h.kinds[declarative.KindTriggers].items = map[string]*memItem{}
	imp := h.create(t, true)
	before := `{"displayName":"PO","framework":"claude-code","identityMode":"autonomous","model":{"family":"anthropic","name":"sonnet"}}`
	h.kinds[declarative.KindAgents].changes = map[string]declarative.Changed{"id-po": {
		Before: declarative.Exported{Name: "po", Spec: spec(before)}, After: declarative.Exported{Name: "po", Spec: spec(strings.Replace(before, `"PO"`, `"Owner"`, 1))},
	}}
	if held != nil {
		h.callers = heldScopes(held)
	}
	return h, imp.ID
}

func (h *exportHarness) propose(id string, req FactoryProposalRequest) (*FactoryProposal, error) {
	return h.Propose(personContext(), "t-1", id, ImportApprover{ID: "u-1", Name: "An"}, req)
}

func TestPropose_OpensAPullRequestAndChangesNothing(t *testing.T) {
	h, id := newProposals(t)
	h.log = nil
	p, err := h.propose(id, FactoryProposalRequest{Kind: declarative.KindAgents, ItemID: "id-po", Change: json.RawMessage(`{"name":"Owner"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if p.Number != 7 || p.Name != "po" || p.Title != "Change the agent po" || len(h.exports.proposals) != 1 || len(h.log) != 0 {
		t.Errorf("proposal = %+v, writes %v", p, h.log)
	}
	change := h.pulls.change
	want := strings.Replace(deskAgent, "displayName: PO", "displayName: Owner", 1)
	if len(change.Files) != 1 || string(change.Files["keelgate/po.yaml"]) != want || change.Base != "main" || !strings.Contains(change.Body, "by An") || strings.Contains(change.Branch, "/") {
		t.Errorf("change = %+v", change)
	}
	asked := h.kinds[declarative.KindAgents].asked[0]
	if string(asked.Request) != `{"name":"Owner"}` || asked.Agents["id-po"] != "po" {
		t.Errorf("asked for %s with %v", asked.Request, asked.Agents)
	}

	// The proposal goes with its pull request.
	h.checkProposals(t.Context())
	if len(h.exports.proposals) != 1 {
		t.Error("an open proposal was forgotten")
	}
	h.pulls.pr.State = "closed"
	h.checkProposals(t.Context())
	if len(h.exports.proposals) != 0 {
		t.Errorf("proposals = %+v", h.exports.proposals)
	}
}

func TestPropose_OnAFileThatMovedOn(t *testing.T) {
	h, id := newProposals(t)
	h.push(map[string]string{"keelgate/po.yaml": strings.Replace(deskAgent, "name: sonnet", "name: opus", 1)})
	req := FactoryProposalRequest{Kind: declarative.KindAgents, ItemID: "id-po", Change: json.RawMessage(`{}`)}
	_, err := h.propose(id, req)
	moved, ok := errors.AsType[*errFileMoved](err)
	if !ok || moved.path != "keelgate/po.yaml" || moved.url != "https://github.com/acme/shop/commits/main/keelgate/po.yaml" || h.pulls.change.Files != nil {
		t.Fatalf("moved = %v", err)
	}
	req.OnTop = true
	if _, err = h.propose(id, req); err != nil {
		t.Fatal(err)
	}
	if got := string(h.pulls.change.Files["keelgate/po.yaml"]); !strings.Contains(got, "name: opus") || !strings.Contains(got, "displayName: Owner") {
		t.Errorf("on top = %s", got)
	}
	// A change that was refused here is one that moved on too: the form shows what is applied, and not what the branch says.
	h, id = newProposals(t)
	h.kinds[declarative.KindAgents].answers["po"] = declarative.Result{Outcome: declarative.OutcomeInvalid, Message: "too much"}
	h.push(map[string]string{"keelgate/po.yaml": strings.Replace(deskAgent, "name: sonnet", "name: opus", 1)})
	h.tick(t.Context())
	req.OnTop = false
	if _, err = h.propose(id, req); !errors.As(err, &moved) {
		t.Errorf("on top of a refused change = %v", err)
	}
	// Another file of the branch may move on.
	h, id = newProposals(t)
	h.push(map[string]string{"keelgate/t.yaml": strings.Replace(importTrigger, "promptTemplate: go", "promptTemplate: now", 1)})
	req.OnTop = false
	if _, err = h.propose(id, req); err != nil {
		t.Errorf("a change of another file = %v", err)
	}
}

func TestPropose_Refused(t *testing.T) {
	agent := FactoryProposalRequest{Kind: declarative.KindAgents, ItemID: "id-po", Change: json.RawMessage(`{}`)}
	for name, tc := range map[string]struct {
		held   []string
		change func(*exportHarness)
		req    FactoryProposalRequest
		want   error
		says   string
	}{
		"an environment":          {nil, nil, FactoryProposalRequest{Kind: declarative.KindEnvironments, ItemID: "id-dev"}, errProposalKind, ""},
		"an agent of another one": {nil, nil, FactoryProposalRequest{Kind: declarative.KindAgents, ItemID: "id-x"}, ErrNotFound, ""},
		"a long title":            {nil, nil, FactoryProposalRequest{Kind: declarative.KindAgents, ItemID: "id-po", Title: strings.Repeat("x", 121)}, errProposalTitle, ""},
		"who may only read":       {[]string{"agents:types:read"}, nil, agent, errImportScopes, "agents:types:autonomous:write"},
		"who may not write there": {nil, func(h *exportHarness) { h.repos.src.Policy = &readOnlyPolicy{} }, agent, errExportWrite, ""},
		"what a file cannot say": {nil, func(h *exportHarness) {
			h.kinds[declarative.KindAgents].changes["id-po"] = declarative.Changed{Problem: "It has no model"}
		}, agent, nil, "It has no model"},
		"nothing": {nil, func(h *exportHarness) {
			c := h.kinds[declarative.KindAgents].changes["id-po"]
			h.kinds[declarative.KindAgents].changes["id-po"] = declarative.Changed{Before: c.Before, After: c.Before}
		}, agent, repoimport.ErrSame, ""},
		"an agent that left the branch": {nil, func(h *exportHarness) {
			h.push(map[string]string{"keelgate/po.yaml": strings.Replace(deskAgent, "name: po", "name: other", 1), "keelgate/t.yaml": ""})
		}, agent, errProposalGone, ""},
		"too many": {nil, func(h *exportHarness) { h.exports.proposals = make([]FactoryProposal, maxProposals) }, agent, errProposalsFull, ""},
	} {
		h, id := newProposals(t, tc.held...)
		if tc.change != nil {
			tc.change(h)
		}
		_, err := h.propose(id, tc.req)
		if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) || !strings.Contains(err.Error(), tc.says) || h.pulls.change.Files != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Who may write the agents of this factory alone may propose a change of one.
	h, _ := newProposals(t)
	id := h.only(t).ID
	h.callers = heldScopes{"factories:" + id + ":agents:autonomous:write"}
	if _, err := h.propose(id, agent); err != nil {
		t.Errorf("a builder of the factory = %v", err)
	}
}

func TestPropose_Handler(t *testing.T) {
	h, id := newProposals(t)
	c := &Controller{repositoryImports: h.RepositoryImportService, factories: h.RepositoryImportService.factories, logger: logging.NewLoggerWithOutput(io.Discard)}
	mux := api.NewMux(t.Context(), c.logger)
	c.bootFactoryExports(mux)
	do := func(body string) (int, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(patCtx("t-1"), "POST", "/api/v1/factories/"+id+"/proposals", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer tok")
		mux.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	h.push(map[string]string{"keelgate/po.yaml": strings.Replace(deskAgent, "name: sonnet", "name: opus", 1)})
	const body = `{"kind":"agents","item_id":"id-po","change":{"name":"Owner"},"title":"Call it Owner"`
	if status, says := do(body + `}`); status != 409 || !strings.Contains(says, `"reason":"file_moved"`) || !strings.Contains(says, "commits/main/keelgate/po.yaml") {
		t.Errorf("moved = %d %s", status, says)
	}
	if status, says := do(body + `,"on_top":true}`); status != 201 || !strings.Contains(says, `"title":"Call it Owner"`) || !strings.Contains(says, `"number":7`) {
		t.Errorf("proposed = %d %s", status, says)
	}
	h.pulls.err = &ghclient.StatusError{Code: 422, Message: "Validation Failed: base invalid", Err: errors.New("status 422")}
	if status, says := do(body + `,"on_top":true}`); status != 422 || !strings.Contains(says, `"code":"github_refused"`) || !strings.Contains(says, "base invalid") {
		t.Errorf("refused by GitHub = %d %s", status, says)
	}
	h.push(map[string]string{"keelgate/po.yaml": strings.Replace(deskAgent, "displayName: PO", "displayName: &n PO\n  description: *n", 1)})
	if status, says := do(body + `,"on_top":true}`); status != 422 || !strings.Contains(says, `"code":"file_not_changed"`) {
		t.Errorf("a file that cannot be changed = %d %s", status, says)
	}
	if status, says := do(`{"kind":"environments","item_id":"id-dev"}`); status != 400 {
		t.Errorf("an environment = %d %s", status, says)
	}
	if !slices.ContainsFunc(h.exports.proposals, func(p FactoryProposal) bool { return p.FactoryID == id }) {
		t.Error("the proposal was not kept")
	}
}
