package agents

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

type memExports struct {
	rows map[string]FactoryExport
	// opening are the factories whose pull request is being opened.
	opening   map[string]bool
	proposals []FactoryProposal
}

func (m *memExports) CountFactoryProposals(context.Context, string, string) (int, error) {
	return len(m.proposals), nil
}

func (m *memExports) InsertFactoryProposal(_ context.Context, p FactoryProposal) error {
	m.proposals = append(m.proposals, p)
	return nil
}

func (m *memExports) DeleteFactoryProposal(_ context.Context, _, id string) error {
	m.proposals = slices.DeleteFunc(m.proposals, func(p FactoryProposal) bool { return p.ID == id })
	return nil
}

func (m *memExports) ClaimDueFactoryProposals(context.Context, time.Duration, int) ([]FactoryProposal, error) {
	return slices.Clone(m.proposals), nil
}

func (m *memExports) ReserveFactoryExport(_ context.Context, _, id string, _ time.Duration) error {
	if m.rows[id].State == exportOpen {
		return errExportOpen
	}
	if m.opening[id] {
		return errExportOpening
	}
	m.opening[id] = true
	return nil
}

func (m *memExports) FreeFactoryExport(_ context.Context, _, id string) error {
	delete(m.opening, id)
	return nil
}

func (m *memExports) PutFactoryExport(_ context.Context, e FactoryExport) error {
	if m.rows[e.FactoryID].State == exportOpen {
		return errExportOpen
	}
	delete(m.opening, e.FactoryID)
	m.rows[e.FactoryID] = e
	return nil
}

func (m *memExports) DeleteFactoryExport(_ context.Context, _, id string) error {
	delete(m.rows, id)
	return nil
}

func (m *memExports) SetFactoryExportState(_ context.Context, e FactoryExport) error {
	m.rows[e.FactoryID] = e
	return nil
}

func (m *memExports) ClaimDueFactoryExports(context.Context, int) ([]FactoryExport, error) {
	return slices.Collect(maps.Values(m.rows)), nil
}

// pullHub holds one pull request.
type pullHub struct {
	change ghclient.Change
	pr     ghclient.PullRequest
	err    error
	// opened counts the pull requests, and meanwhile runs while one is being opened.
	opened    int
	meanwhile func()
}

func (p *pullHub) ProposeChange(_ context.Context, _, _, _ string, change ghclient.Change) (ghclient.PullRequest, error) {
	if p.err != nil {
		return ghclient.PullRequest{}, p.err
	}
	if p.opened++; p.meanwhile != nil {
		p.meanwhile()
	}
	p.change, p.pr = change, ghclient.PullRequest{Number: 7, URL: "https://github.com/acme/shop/pull/7", State: exportOpen}
	return p.pr, nil
}

func (p *pullHub) GetPullRequest(context.Context, string, string, string, int) (ghclient.PullRequest, error) {
	return p.pr, p.err
}

// readOnlyPolicy lets the caller read a repository and not write to it.
type readOnlyPolicy struct{}

func (readOnlyPolicy) Check(_ context.Context, in policy.CheckInput) (policy.Result, error) {
	return policy.Result{Allow: in.Action == "read"}, nil
}

func (p *pullHub) DefaultBranch(context.Context, string, string, string) (string, error) {
	return "main", nil
}

type exportHarness struct {
	*importHarness
	factories *memFactories
	exports   *memExports
	pulls     *pullHub
}

func spec(raw string) json.RawMessage { return json.RawMessage(raw) }

// newExports is a tenant with the factory Support: its agents helper and writer, and triggers of every sort.
func newExports(t *testing.T, held ...string) *exportHarness {
	t.Helper()
	h := &exportHarness{importHarness: newImports(t, held...), exports: &memExports{rows: map[string]FactoryExport{}, opening: map[string]bool{}}, pulls: &pullHub{}}
	h.hub.files = map[string]string{"main.go": "x"}
	h.factories = &memFactories{
		own:    []Factory{{ID: "f-1", TenantID: "t-1", Name: "Support", Description: "Answers", Flow: &repoimport.Flow{Steps: []repoimport.FlowStep{{ID: "help", Title: "Help", Kind: repoimport.StepWork, Agents: []string{"helper"}}}}}},
		agents: []memberAgent{{"a-help", "helper", "f-1"}, {"a-write", "writer", "f-1"}, {"a-other", "other", ""}},
		triggers: []memberTrigger{
			{ID: "t-ask", Name: "ask", AgentIDs: []string{"a-help"}}, {ID: "t-both", Name: "both", AgentIDs: []string{"a-help", "a-other"}},
			{ID: "t-hook", Name: "hook", FactoryID: "f-1"}, {ID: "t-long", Name: "My trigger", AgentIDs: []string{"a-help"}}, {ID: "t-write", Name: "write", AgentIDs: []string{"a-write"}},
		},
	}
	const agent = `{"displayName":"X","framework":"claude-code","identityMode":"autonomous","model":{"family":"anthropic","name":"sonnet"},"environments":[{"name":"dev","default":true}]}`
	h.kinds[declarative.KindEnvironments].exports = map[string]declarative.Exported{"e-1": {Name: "dev", State: "dev-1", Spec: spec(`{"displayName":"Dev"}`)}}
	h.kinds[declarative.KindEnvironments].items["dev"] = &memItem{source: declarative.SourceAPI, id: "e-1", state: "dev-1"}
	h.kinds[declarative.KindAgents].exports = map[string]declarative.Exported{
		"a-help": {Name: "helper", State: "helper-1", Spec: spec(agent), Environments: []string{"e-1"}}, "a-write": {Name: "writer", Unsaid: "It has no model of its own."},
	}
	h.kinds[declarative.KindAgents].items["helper"] = &memItem{source: declarative.SourceAPI, id: "a-help", state: "helper-1"}
	trigger := func(agent string) json.RawMessage {
		return spec(`{"kind":"webhook","integration":"github","eventType":"issues","agent":"` + agent + `","promptTemplate":"go","enabled":true}`)
	}
	h.kinds[declarative.KindTriggers].exports = map[string]declarative.Exported{
		"t-ask": {Name: "ask", State: "ask-1", Spec: trigger("helper")}, "t-hook": {Name: "hook", Unsaid: "It sends a message to a web address."},
		"t-long": {Name: "My trigger", Spec: trigger("helper")}, "t-write": {Name: "write", Spec: trigger("writer")},
	}
	h.kinds[declarative.KindTriggers].items["ask"] = &memItem{source: declarative.SourceAPI, id: "t-ask", state: "ask-1"}
	if held == nil {
		held = []string{"agents:types:read", "agents:types:write"}
	}
	service := NewFactoryService(h.factories, NewAuthz(coversEvaluator{granted: held}), lockedTenants{"locked": true}, func() {})
	h.SetWriter(service, h.exports, h.pulls)
	return h
}

func (h *exportHarness) open() (*FactoryExport, error) {
	return h.OpenExport(personContext(), "t-1", "f-1", ImportApprover{ID: "u-1", Name: "An"}, FactoryExportRequest{Connection: "github-acme", Repository: "acme/shop", Branch: "main"})
}

func paths(files []ExportFile) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}

func TestExport_SaysWhatStaysBehind(t *testing.T) {
	h := newExports(t)
	files, err := h.Files(personContext(), "t-1", "f-1", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"keelgate.yml", "keelgate/agents/helper.yaml", "keelgate/environments/dev.yaml", "keelgate/triggers/ask.yaml"}; !slices.Equal(paths(files.Files), want) {
		t.Errorf("files = %v", paths(files.Files))
	}
	left := map[string]string{}
	for _, l := range files.LeftOut {
		left[l.Name] = l.Why
	}
	for name, why := range map[string]string{"writer": "no model", "both": "other factories", "hook": "web address", "My trigger": "Rename it", "write": `starts "writer"`} {
		if !strings.Contains(left[name], why) || len(left) != 5 {
			t.Errorf("%s = %q of %v", name, left[name], left)
		}
	}
	if len(files.Notes) != 1 || !strings.Contains(files.Files[0].Content, "flow:") {
		t.Errorf("notes = %v, index %s", files.Notes, files.Files[0].Content)
	}
	// An environment of another repository can be copied into a file, and not follow this one.
	h.kinds[declarative.KindEnvironments].items["dev"].source = declarative.SourceDeclared
	if files, err = h.Files(personContext(), "t-1", "f-1", "", false); err != nil || len(files.Files) != 4 {
		t.Errorf("a download = %+v, %v", files, err)
	}
	if _, err = h.Files(personContext(), "t-1", "f-1", "", true); !errors.Is(err, errExportEmpty) {
		t.Errorf("an agent in the environment of another repository = %v", err)
	}
	// A flow that names what stays behind goes too.
	h.kinds[declarative.KindEnvironments].items["dev"].source = declarative.SourceAPI
	h.factories.own[0].Flow.Steps[0].Agents = []string{"writer"}
	if files, err = h.Files(personContext(), "t-1", "f-1", "", true); err != nil || strings.Contains(files.Files[0].Content, "flow:") || len(files.Notes) != 2 {
		t.Errorf("a flow with the writer = %+v, %v", files, err)
	}
}

// The factory of the console is the factory of the repository once the pull request is merged: the same id, and the same items.
func TestExport_IsFollowedOnceItIsMerged(t *testing.T) {
	h := newExports(t)
	h.hub.branches = []string{"main"}
	out, err := h.open()
	if err != nil {
		t.Fatal(err)
	}
	if out.Number != 7 || out.State != exportOpen || h.pulls.change.Base != "main" || h.pulls.change.Commit != "sha-1" || strings.Contains(h.pulls.change.Branch, "/") {
		t.Errorf("export = %+v, change %+v", out, h.pulls.change)
	}
	if body := h.pulls.change.Body; !strings.Contains(body, "by An") || !strings.Contains(body, "- trigger `both`: It starts agents of other factories too.") {
		t.Errorf("body = %s", body)
	}
	h.checkExports(t.Context())
	if len(h.store.rows) != 0 || len(h.log) != 0 {
		t.Fatalf("an open pull request changed %v", h.log)
	}
	if _, err = h.open(); !errors.Is(err, errExportOpen) || h.pulls.opened != 1 {
		t.Errorf("a second export = %v, %d pull requests", err, h.pulls.opened)
	}

	// GitHub is down, and then the reviewers merge it with an agent of their own that has a name of the console.
	h.pulls.err = errors.New("down")
	h.checkExports(t.Context())
	if e := h.exports.rows["f-1"]; e.State != exportOpen || e.Error == "" {
		t.Errorf("while GitHub is down = %+v", e)
	}
	h.pulls.err, h.pulls.pr.Merged, h.pulls.pr.State = nil, true, "closed"
	merged := map[string]string{"keelgate/agents/other.yaml": strings.Replace(strings.Replace(importAgent, "name: po", "name: other", 1), ", environments: [{name: dev}]", "", 1)}
	for name, content := range h.pulls.change.Files {
		merged[name] = string(content)
	}
	h.push(merged)
	h.kinds[declarative.KindAgents].items["other"] = &memItem{source: declarative.SourceAPI}
	h.checkExports(t.Context())
	imp := h.only(t)
	if imp.ID != "f-1" || !imp.Follow || imp.Name != "Support" || imp.ApprovedBy.Name != "An" || len(h.exports.rows) != 0 {
		t.Errorf("import = %+v, exports %v", imp, h.exports.rows)
	}
	outcomes := map[string]string{}
	for _, i := range imp.Items {
		outcomes[i.key()] = i.Outcome
	}
	if outcomes["agents/helper"] != declarative.OutcomeProjected || outcomes["triggers/ask"] != declarative.OutcomeProjected || outcomes["environments/dev"] != declarative.OutcomeProjected || outcomes["agents/other"] != declarative.OutcomeNameConflict {
		t.Errorf("items = %v, want those of the export taken over and no other", outcomes)
	}
	if h.kinds[declarative.KindAgents].items["other"].source != declarative.SourceAPI {
		t.Error("an agent that was not exported was taken over")
	}
}

func TestExport_ClosedOrStopped(t *testing.T) {
	h := newExports(t)
	h.hub.branches = []string{"main"}
	if _, err := h.open(); err != nil {
		t.Fatal(err)
	}
	h.pulls.pr.State = "closed"
	h.checkExports(t.Context())
	if h.exports.rows["f-1"].State != exportClosed || len(h.store.rows) != 0 {
		t.Errorf("closed = %+v", h.exports.rows)
	}
	if _, err := h.open(); err != nil {
		t.Errorf("a new one after that = %v", err)
	}
	// Closed and opened again on GitHub, it is waited for as before.
	h.pulls.pr.State = "closed"
	h.checkExports(t.Context())
	h.pulls.pr.State = "open"
	h.checkExports(t.Context())
	if h.exports.rows["f-1"].State != exportOpen {
		t.Errorf("opened again = %+v", h.exports.rows)
	}
	if err := h.CancelExport(personContext(), "t-1", "f-1"); err != nil || len(h.exports.rows) != 0 {
		t.Errorf("stopped = %v, %v", err, h.exports.rows)
	}
}

// merge brings the files of the pull request into the branch.
func (h *exportHarness) merge() {
	files := map[string]string{}
	for name, content := range h.pulls.change.Files {
		files[name] = string(content)
	}
	h.push(files)
	h.pulls.pr.State, h.pulls.pr.Merged = "closed", true
}

func (h *exportHarness) item(t *testing.T, key string) ImportItem {
	t.Helper()
	items := h.only(t).Items
	i := slices.IndexFunc(items, func(i ImportItem) bool { return i.key() == key })
	if i < 0 {
		t.Fatalf("no item %s in %+v", key, items)
	}
	return items[i]
}

// A bot closes the pull request, and somebody opens it again and merges it.
func TestExport_IsFollowedAfterItWasClosed(t *testing.T) {
	h := newExports(t)
	h.hub.branches = []string{"main"}
	if _, err := h.open(); err != nil {
		t.Fatal(err)
	}
	h.pulls.pr.State = "closed"
	h.checkExports(t.Context())
	h.merge()
	h.checkExports(t.Context())
	if imp := h.only(t); imp.ID != "f-1" || len(h.exports.rows) != 0 {
		t.Errorf("import = %+v, exports %+v", imp, h.exports.rows)
	}
}

// What was changed or deleted here while the pull request was open stays so, and says why. A person can still have it replaced.
func TestExport_LeavesWhatChangedMeanwhile(t *testing.T) {
	h := newExports(t)
	h.hub.branches = []string{"main"}
	if _, err := h.open(); err != nil {
		t.Fatal(err)
	}
	h.kinds[declarative.KindAgents].items["helper"].state = "helper-2"
	h.merge()
	h.checkExports(t.Context())
	helper, ask := h.item(t, "agents/helper"), h.item(t, "triggers/ask")
	if helper.Outcome != declarative.OutcomeNameConflict || helper.Message != declarative.TakeOverChanged.Error() || !helper.Replaceable || h.kinds[declarative.KindAgents].items["helper"].source != declarative.SourceAPI {
		t.Errorf("the agent that changed = %+v", helper)
	}
	if ask.Outcome != declarative.OutcomeInvalid || !strings.Contains(ask.Message, `needs "helper"`) {
		t.Errorf("its trigger = %+v", ask)
	}
	// The next commit does not take it either.
	h.push(map[string]string{"keelgate/agents/helper.yaml": strings.Replace(h.hub.files["keelgate/agents/helper.yaml"], "displayName: X", "displayName: Zed", 1)})
	h.tick(t.Context())
	if got := h.item(t, "agents/helper"); got.Message != declarative.TakeOverChanged.Error() {
		t.Errorf("after the next commit = %+v", got)
	}
	if _, err := h.Apply(personContext(), "t-1", "f-1", ImportApprover{ID: "u-1"}, []string{"agents/helper"}); err != nil {
		t.Fatal(err)
	}
	if helper, ask = h.item(t, "agents/helper"), h.item(t, "triggers/ask"); helper.ID != "a-help" || helper.TakeOver || ask.ID != "t-ask" {
		t.Errorf("replaced = %+v, and its trigger %+v", helper, ask)
	}
}

func TestExport_DoesNotBringBackWhatWasDeleted(t *testing.T) {
	h := newExports(t)
	h.hub.branches = []string{"main"}
	if _, err := h.open(); err != nil {
		t.Fatal(err)
	}
	delete(h.kinds[declarative.KindTriggers].items, "ask")
	h.merge()
	h.checkExports(t.Context())
	if got := h.item(t, "triggers/ask"); got.Outcome != declarative.OutcomeInvalid || got.Message != declarative.TakeOverGone.Error() || got.Replaceable || h.kinds[declarative.KindTriggers].items["ask"] != nil {
		t.Errorf("deleted here = %+v", got)
	}
	// Whoever syncs asks for what the repository holds.
	if _, err := h.Apply(personContext(), "t-1", "f-1", ImportApprover{ID: "u-1"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := h.item(t, "triggers/ask"); got.Outcome != declarative.OutcomeProjected {
		t.Errorf("after a sync by a person = %+v", got)
	}
}

// One request opens a pull request, and one that fails is not in the way of the next.
func TestExport_OpensOnePullRequest(t *testing.T) {
	h := newExports(t)
	h.hub.branches = []string{"main"}
	h.pulls.err = errors.New("down")
	if _, err := h.open(); err == nil || len(h.exports.opening) != 0 {
		t.Fatalf("a refused one = %v, reservations %v", err, h.exports.opening)
	}
	h.pulls.err = nil
	h.pulls.meanwhile = func() {
		h.pulls.meanwhile = nil
		if _, err := h.open(); !errors.Is(err, errExportOpening) {
			t.Errorf("at the same time = %v", err)
		}
	}
	if _, err := h.open(); err != nil || h.pulls.opened != 1 || len(h.exports.opening) != 0 {
		t.Errorf("export = %v, %d pull requests, reservations %v", err, h.pulls.opened, h.exports.opening)
	}
}

func TestExport_Refused(t *testing.T) {
	all := []string{"agents:types:read", "agents:types:write", "agents:environments:write", "triggers:write"}
	for name, tc := range map[string]struct {
		held   []string
		change func(*exportHarness)
		req    FactoryExportRequest
		want   error
		says   string
	}{
		"no connection":        {all, nil, FactoryExportRequest{Repository: "acme/shop", Branch: "main"}, errImportConnection, ""},
		"no branch":            {all, nil, FactoryExportRequest{Connection: "github-acme", Repository: "acme/shop"}, errExportBranch, ""},
		"a branch that is not": {all, nil, FactoryExportRequest{Connection: "github-acme", Repository: "acme/shop", Branch: "dev"}, errNoBranch, ""},
		"a folder outside":     {all, nil, FactoryExportRequest{Connection: "github-acme", Repository: "acme/shop", Branch: "main", Folder: "../x"}, repoimport.ErrInvalid, ""},
		"not a manager":        {[]string{"agents:types:read"}, nil, FactoryExportRequest{}, ErrIdentityModeWriteForbidden, ""},
		"no right to import":   {[]string{"agents:types:read", "factories:f-1:manage"}, nil, FactoryExportRequest{}, errImportScopes, ""},
		"no right to write":    {all, func(h *exportHarness) { h.repos.src.Policy = &readOnlyPolicy{} }, FactoryExportRequest{}, errExportWrite, ""},
		"a factory is there":   {all, func(h *exportHarness) { h.hub.files["keelgate.yml"] = "version: 1" }, FactoryExportRequest{}, nil, "holds a factory already"},
		"the folder is taken":  {all, func(h *exportHarness) { h.hub.files["keelgate/a.yaml"] = "x: 1" }, FactoryExportRequest{}, nil, "keelgate/a.yaml"},
		"imported already":     {all, func(h *exportHarness) { h.store.rows["x"] = RepositoryImport{ID: "x", Repository: "Acme/Shop"} }, FactoryExportRequest{}, errRepositoryImported, ""},
		"the App may not": {all, func(h *exportHarness) {
			h.pulls.err = &ghclient.StatusError{Code: http.StatusForbidden, Err: ghclient.ErrUnauthorized}
		}, FactoryExportRequest{}, errExportPermission, "Pull requests: read and write"},
		"a rule of the repository": {all, func(h *exportHarness) {
			h.pulls.err = &ghclient.StatusError{Code: http.StatusUnprocessableEntity, Message: "Repository rule violations found", Err: errors.New("status 422")}
		}, FactoryExportRequest{}, nil, "GitHub refused the pull request: Repository rule violations found"},
		"an archived repository": {all, func(h *exportHarness) {
			h.pulls.err = &ghclient.StatusError{Code: http.StatusForbidden, Message: "Repository was archived so is read-only.", Err: ghclient.ErrUnauthorized}
		}, FactoryExportRequest{}, nil, "archived"},
		"GitHub is busy": {all, func(h *exportHarness) {
			h.pulls.err = &ghclient.StatusError{Code: http.StatusForbidden, Err: fmt.Errorf("%w: %w", ghclient.ErrUnavailable, ghclient.ErrRateLimited)}
		}, FactoryExportRequest{}, ghclient.ErrRateLimited, ""},
		"nothing to write": {all, func(h *exportHarness) { h.factories.agents, h.factories.triggers = nil, nil }, FactoryExportRequest{}, errExportEmpty, ""},
	} {
		h := newExports(t, tc.held...)
		h.hub.branches = []string{"main"}
		if tc.change != nil {
			tc.change(h)
		}
		req := tc.req
		if req == (FactoryExportRequest{}) {
			req = FactoryExportRequest{Connection: "github-acme", Repository: "acme/shop", Branch: "main"}
		}
		_, err := h.OpenExport(personContext(), "t-1", "f-1", ImportApprover{ID: "u-1"}, req)
		if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: %v", name, err)
		}
		if len(h.exports.rows)+len(h.exports.opening) != 0 {
			t.Errorf("%s left an export", name)
		}
	}
}

func TestExport_Handlers(t *testing.T) {
	h := newExports(t)
	h.hub.branches = []string{"main"}
	c := &Controller{repositoryImports: h.RepositoryImportService, factories: h.RepositoryImportService.factories, logger: logging.NewLoggerWithOutput(io.Discard)}
	mux := api.NewMux(t.Context(), c.logger)
	c.bootFactoryExports(mux)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(patCtx("t-1"), method, "/api/v1/factories/"+path, strings.NewReader(body)))
		return w
	}
	w := do("GET", "f-1/export/archive", "")
	archive, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || w.Code != 200 || len(archive.File) != 4 || archive.File[0].Name != "keelgate.yml" {
		t.Fatalf("archive = %d, %v", w.Code, err)
	}
	for _, step := range []struct {
		method, path, body string
		status             int
		says               string
	}{
		{"GET", "f-1/export?for=repository&folder=ops", "", 200, `"path":"ops/agents/helper.yaml"`},
		{"GET", "f-1/export?folder=../x", "", 422, "is not a folder"},
		{"GET", "general/export", "", 409, "General"},
		{"GET", "gone/export", "", 404, "factory not found"},
		{"DELETE", "f-1/export", "", 204, ""},
	} {
		if w := do(step.method, step.path, step.body); w.Code != step.status || !strings.Contains(w.Body.String(), step.says) {
			t.Errorf("%s %s = %d %s", step.method, step.path, w.Code, w.Body)
		}
	}
}
