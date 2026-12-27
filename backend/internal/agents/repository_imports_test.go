package agents

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// memApplier is the service that owns one kind, with its items by name.
type memApplier struct {
	kind  string
	items map[string]*memItem
	// log is shared by the appliers and holds each write in order.
	log *[]string
	// answers replaces the outcome of an apply, by name.
	answers map[string]declarative.Result
	delErr  error
	// exports are what an export returns, by id.
	exports map[string]declarative.Exported
	// changes are what a change makes of an item, by id, and asked the changes.
	changes map[string]declarative.Changed
	asked   []declarative.Change
	terms   *declarative.ImportTerms
	refs    map[string]string
}

type memItem struct {
	source, uid string
	generation  int64
	// id is "id-" with the name when it is empty, and state what an export says of the item.
	id, state string
}

func (i *memItem) idOf(name string) string { return cmp.Or(i.id, "id-"+name) }

func (a *memApplier) Apply(_ context.Context, item declarative.Item) (declarative.Result, error) {
	a.terms, a.refs = item.Import, item.Refs
	if r, ok := a.answers[item.Name]; ok {
		return r, nil
	}
	held := a.items[item.Name]
	over := item.Import.TakeOver
	switch {
	case held == nil && over != nil && over.State != "":
		return declarative.TakeOverGone.Refused(), nil
	case held != nil && (held.source == declarative.SourceAPI && over == nil || held.uid != "" && held.uid != item.UID):
		return declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: "held"}, nil
	case held != nil && held.source == declarative.SourceAPI && over.ID != held.idOf(item.Name):
		return declarative.TakeOverOther.Refused(), nil
	case held != nil && held.source == declarative.SourceAPI && over.State != "" && over.State != held.state:
		return declarative.TakeOverChanged.Refused(), nil
	}
	if held == nil || held.generation != item.Generation {
		*a.log = append(*a.log, "apply "+a.kind+"/"+item.Name)
	}
	id := ""
	if held != nil {
		id = held.id
	}
	a.items[item.Name] = &memItem{source: declarative.SourceDeclared, uid: item.UID, generation: item.Generation, id: id}
	return declarative.Result{Outcome: declarative.OutcomeProjected, ID: cmp.Or(id, "id-"+item.Name), Ready: true}, nil
}

func (a *memApplier) Delete(_ context.Context, _, name string) error {
	if a.delErr != nil {
		return a.delErr
	}
	*a.log = append(*a.log, "delete "+a.kind+"/"+name)
	delete(a.items, name)
	return nil
}

func (a *memApplier) List(context.Context, string) ([]declarative.Declared, error) { return nil, nil }

func (a *memApplier) Holder(_ context.Context, _, name string) (declarative.Holding, error) {
	if h := a.items[name]; h != nil {
		return declarative.Holding{Exists: true, ID: h.idOf(name), Source: h.source, UID: h.uid}, nil
	}
	return declarative.Holding{}, nil
}

func (a *memApplier) Export(_ context.Context, _, id string) (declarative.Exported, error) {
	if e, ok := a.exports[id]; ok {
		return e, nil
	}
	return declarative.Exported{}, declarative.ErrNoItem
}

func (a *memApplier) Change(_ context.Context, _, id string, change declarative.Change) (declarative.Changed, error) {
	a.asked = append(a.asked, change)
	if c, ok := a.changes[id]; ok {
		return c, nil
	}
	return declarative.Changed{}, declarative.ErrNoItem
}

func (a *memApplier) Release(_ context.Context, _, uids string) error {
	for _, h := range a.items {
		if strings.HasPrefix(h.uid, uids) {
			h.source, h.uid = declarative.SourceAPI, ""
		}
	}
	return nil
}

type memImports struct {
	rows map[string]RepositoryImport
	// busy holds the imports that a writer holds.
	busy map[string]bool
	// saves counts the writes, and stopAt is the one that fails, as when the service dies.
	saves, stopAt int
	limit         *policy.FactoryLimit
	// kept are the factories that stay when their repository is disconnected.
	kept []string
}

func (m *memImports) FactoryLimit(context.Context, string, string) (*policy.FactoryLimit, error) {
	return m.limit, nil
}

func (m *memImports) KeepFactory(_ context.Context, i *RepositoryImport) error {
	m.kept = append(m.kept, i.ID+" "+i.Name)
	return nil
}

var errStopped = errors.New("stopped")

func (m *memImports) LockRepositoryImport(ctx context.Context, tenantID, id string, _ time.Duration) (*RepositoryImport, error) {
	r, err := m.GetRepositoryImport(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if m.busy[id] {
		return nil, errImportBusy
	}
	m.busy[id] = true
	r.version++
	m.rows[id] = *r
	return r, nil
}

func (m *memImports) UnlockRepositoryImport(_ context.Context, i *RepositoryImport) error {
	if m.rows[i.ID].version == i.version {
		delete(m.busy, i.ID)
	}
	return nil
}

func (m *memImports) InsertRepositoryImport(_ context.Context, i RepositoryImport, _ time.Duration) error {
	for _, r := range m.rows {
		if strings.EqualFold(r.Repository, i.Repository) {
			return errRepositoryImported
		}
	}
	m.rows[i.ID], m.busy[i.ID] = i, true
	return nil
}

func (m *memImports) GetRepositoryImport(_ context.Context, tenantID, id string) (*RepositoryImport, error) {
	r, ok := m.rows[id]
	if !ok || r.TenantID != tenantID {
		return nil, ErrNotFound
	}
	return &r, nil
}

func (m *memImports) ListRepositoryImports(context.Context, string) ([]RepositoryImport, error) {
	var out []RepositoryImport
	for _, r := range m.rows {
		out = append(out, r)
	}
	return out, nil
}

func (m *memImports) SaveRepositoryImport(_ context.Context, i *RepositoryImport) error {
	if m.saves++; m.saves == m.stopAt {
		return errStopped
	}
	if m.rows[i.ID].version != i.version {
		return ErrConflict
	}
	i.version++
	stored := *i
	// The items are kept as JSON.
	raw, err := json.Marshal(i.Items)
	if err != nil {
		return err
	}
	stored.Items = nil
	if err := json.Unmarshal(raw, &stored.Items); err != nil {
		return err
	}
	m.rows[i.ID] = stored
	return nil
}

func (m *memImports) DeleteRepositoryImport(_ context.Context, _, id string) error {
	delete(m.rows, id)
	return nil
}

func (m *memImports) ClaimDueRepositoryImports(ctx context.Context, _, lease time.Duration, _ int) ([]RepositoryImport, error) {
	var out []RepositoryImport
	for id, r := range m.rows {
		if (r.Follow || !r.Settled) && !m.busy[id] {
			locked, _ := m.LockRepositoryImport(ctx, r.TenantID, id, lease)
			out = append(out, *locked)
		}
	}
	return out, nil
}

// movingGitHub is acme/shop with files that a test changes. Each change is a new commit.
type movingGitHub struct {
	fakeGitHub
	files  map[string]string
	commit int
	// branches are at the head too.
	branches []string
	reads    int
}

func (g *movingGitHub) ListRefs(ctx context.Context, tok, owner, repo string) (map[string]string, error) {
	if _, err := g.fakeGitHub.ListRefs(ctx, tok, owner, repo); err != nil {
		return nil, err
	}
	refs := map[string]string{"HEAD": fmt.Sprintf("sha-%d", g.commit)}
	for _, b := range g.branches {
		refs["refs/heads/"+b] = refs["HEAD"]
	}
	return refs, nil
}

func (g *movingGitHub) GetArchive(_ context.Context, _, _, _, _ string, read func(io.Reader) error) error {
	g.reads++
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, content := range g.files {
		if err := tw.WriteHeader(&tar.Header{Name: "acme-shop-x/" + name, Typeflag: tar.TypeReg, Size: int64(len(content)), Mode: 0o644}); err != nil {
			return err
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			return err
		}
	}
	if err := errors.Join(tw.Close(), zw.Close()); err != nil {
		return err
	}
	return read(&buf)
}

const (
	importHead    = "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\n"
	importEnv     = importHead + "kind: Environment\nmetadata: {name: dev}\nspec: {displayName: Dev}\n"
	importAgent   = importHead + "kind: Agent\nmetadata: {name: po}\nspec: {displayName: PO, model: {family: anthropic, name: sonnet}, environments: [{name: dev}]}\n"
	importTrigger = importHead + "kind: Trigger\nmetadata: {name: spec}\nspec: {integration: github, eventType: issues, agent: po, promptTemplate: go}\n"
)

type importHarness struct {
	*RepositoryImportService
	hub   *movingGitHub
	store *memImports
	kinds map[string]*memApplier
	log   []string
}

func newImports(t *testing.T, held ...string) *importHarness {
	t.Helper()
	importRoundWait, importBusyWait = time.Millisecond, 20*time.Millisecond
	h := &importHarness{store: &memImports{rows: map[string]RepositoryImport{}, busy: map[string]bool{}}, kinds: map[string]*memApplier{}, hub: &movingGitHub{commit: 1, files: map[string]string{
		"keelgate.yml": "version: 1\nname: Factory\nresources: [keelgate]\n", "keelgate/a.yaml": importEnv + "---\n" + importAgent, "keelgate/t.yaml": importTrigger, "main.go": "x",
	}}}
	repos := testSuggestions(t, &h.hub.fakeGitHub, &fakeGateway{names: []string{"shop"}}, &contentsPolicy{allow: true})
	repos.src.Repositories = h.hub
	appliers := map[string]declarative.ImportApplier{}
	for _, kind := range importKinds {
		h.kinds[kind] = &memApplier{kind: kind, items: map[string]*memItem{}, log: &h.log, answers: map[string]declarative.Result{}}
		appliers[kind] = h.kinds[kind]
	}
	if held == nil {
		held = []string{"agents:types:write", "agents:environments:write", "triggers:write", "agents:runs:write"}
	}
	h.RepositoryImportService = NewRepositoryImportService(h.store, repos, appliers, heldScopes(held), lockedTenants{"locked": true}, logging.NewLoggerWithOutput(io.Discard))
	return h
}

func (h *importHarness) request(follow bool, takeOver ...string) RepositoryImportRequest {
	return RepositoryImportRequest{Connection: "github-acme", Repository: "acme/shop", Commit: fmt.Sprintf("sha-%d", h.hub.commit), Follow: follow, TakeOver: takeOver}
}

func (h *importHarness) create(t *testing.T, follow bool) *RepositoryImport {
	t.Helper()
	imp, err := h.Create(personContext(), "t-1", ImportApprover{ID: "u-1", Name: "An"}, h.request(follow))
	if err != nil {
		t.Fatal(err)
	}
	return imp
}

// push is a merge that sets the files.
func (h *importHarness) push(files map[string]string) {
	h.hub.commit++
	for name, content := range files {
		if content == "" {
			delete(h.hub.files, name)
			continue
		}
		h.hub.files[name] = content
	}
}

func (h *importHarness) only(t *testing.T) RepositoryImport {
	t.Helper()
	for _, r := range h.store.rows {
		return r
	}
	t.Fatal("no import")
	return RepositoryImport{}
}

func actions(p *ImportPreview) []string {
	var out []string
	for _, i := range p.Items {
		out = append(out, i.Action+" "+i.Kind+"/"+i.Name)
	}
	return out
}

func TestImportPreviewChangesNothing(t *testing.T) {
	h := newImports(t)
	h.kinds[declarative.KindAgents].items["po"] = &memItem{source: declarative.SourceAPI}
	h.kinds[declarative.KindTriggers].items["spec"] = &memItem{source: declarative.SourceDeclared, uid: "a-file"}
	p, err := h.Preview(personContext(), "t-1", h.request(false))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"create environments/dev", "take_over agents/po", "conflict triggers/spec"}; !slices.Equal(actions(p), want) || p.Name != "Factory" || p.Commit != "sha-1" {
		t.Errorf("preview = %+v, want %v", p, want)
	}
	if len(h.log) != 0 || len(h.store.rows) != 0 {
		t.Errorf("a preview wrote %v", h.log)
	}
}

func TestImportAppliesInOrder(t *testing.T) {
	h := newImports(t)
	imp := h.create(t, false)
	if want := []string{"apply environments/dev", "apply agents/po", "apply triggers/spec"}; !slices.Equal(h.log, want) {
		t.Errorf("writes = %v, want %v", h.log, want)
	}
	if !imp.Settled || imp.Commit != "sha-1" || len(imp.Items) != 3 || imp.ApprovedBy.Name != "An" {
		t.Errorf("import = %+v", imp)
	}
	terms := h.kinds[declarative.KindTriggers].terms
	if terms == nil || !terms.StartDisabled || terms.TakeOver != nil || !slices.Contains(terms.Ceiling, "triggers:write") {
		t.Errorf("terms = %+v, want new triggers off and the ceiling of the person", terms)
	}
	if _, err := h.Create(personContext(), "t-1", ImportApprover{}, h.request(false)); !errors.Is(err, errRepositoryImported) {
		t.Errorf("a second import = %v", err)
	}
}

// The flow comes and goes with keelgate.yml, also when no item changes. A flow that is wrong leaves everything as it was.
func TestImportKeepsTheFlow(t *testing.T) {
	const file = "version: 1\nname: Factory\nresources: [keelgate]\n"
	const flow = "description: Decides what to build.\nflow: {steps: [{id: decide, title: Decide, kind: decide, agents: [po], triggers: [spec]}]}\n"
	h := newImports(t)
	if imp := h.create(t, true); imp.Flow != nil || imp.Description != "" {
		t.Errorf("without a flow = %+v", imp)
	}
	h.log = nil
	h.push(map[string]string{"keelgate.yml": file + flow})
	h.tick(context.Background())
	if got := h.only(t); got.Flow == nil || got.Flow.Steps[0].ID != "decide" || got.Description != "Decides what to build." || len(h.log) != 0 {
		t.Errorf("with a flow = %+v, wrote %v", got, h.log)
	}
	h.push(map[string]string{"keelgate.yml": file + strings.Replace(flow, "agents: [po]", "agents: [qa]", 1)})
	h.tick(context.Background())
	if got := h.only(t); got.Flow == nil || !strings.Contains(got.Error, `the agent "qa"`) || got.Commit != "sha-2" {
		t.Errorf("with a wrong flow = %+v, want the one before and why", got)
	}
	h.push(map[string]string{"keelgate.yml": file})
	h.tick(context.Background())
	if got := h.only(t); got.Flow != nil || got.Description != "" || got.Error != "" {
		t.Errorf("after the flow went = %+v", got)
	}
}

func TestImportRefusals(t *testing.T) {
	person := personContext()
	for name, tc := range map[string]struct {
		held   []string
		tenant string
		req    func(*importHarness) RepositoryImportRequest
		want   error
	}{
		"without the right to write triggers": {held: []string{"agents:types:write", "agents:environments:write"}, want: errImportScopes},
		"without the right to write agents":   {held: []string{"triggers:write", "agents:environments:write"}, want: errImportScopes},
		"another repository": {req: func(*importHarness) RepositoryImportRequest {
			return RepositoryImportRequest{Connection: "github-acme", Repository: "acme/other"}
		}, want: errRepositoryForbidden},
		"no connection": {req: func(*importHarness) RepositoryImportRequest { return RepositoryImportRequest{Repository: "acme/shop"} }, want: errImportConnection},
		"a branch that moved": {req: func(h *importHarness) RepositoryImportRequest {
			r := h.request(false)
			h.push(nil)
			return r
		}, want: errBranchMoved},
		"a take over nobody agreed to": {req: func(h *importHarness) RepositoryImportRequest {
			h.kinds[declarative.KindAgents].items["po"] = &memItem{source: declarative.SourceAPI}
			return h.request(false)
		}, want: errTakeOverNeeded},
		"no keelgate.yml": {req: func(h *importHarness) RepositoryImportRequest {
			delete(h.hub.files, "keelgate.yml")
			return h.request(false)
		}, want: repoimport.ErrNoFile},
	} {
		t.Run(name, func(t *testing.T) {
			h := newImports(t, tc.held...)
			req := h.request(false)
			if tc.req != nil {
				req = tc.req(h)
			}
			if _, err := h.Create(person, "t-1", ImportApprover{}, req); !errors.Is(err, tc.want) {
				t.Errorf("Create = %v, want %v", err, tc.want)
			}
			if len(h.log) != 0 || len(h.store.rows) != 0 {
				t.Errorf("a refused import wrote %v", h.log)
			}
		})
	}
	t.Run("a locked tenant", func(t *testing.T) {
		if _, err := newImports(t).approve(person, "locked", "", nil, nil); !errors.Is(err, declarative.ErrAPIAuthoringDisabled) {
			t.Errorf("approve = %v", err)
		}
	})
}

func TestImportFollowsItsBranch(t *testing.T) {
	h := newImports(t)
	h.create(t, true)
	h.log = nil

	reads := h.hub.reads
	h.tick(context.Background())
	if len(h.log) != 0 || h.hub.reads != reads {
		t.Errorf("a branch that did not move was read again (%d reads) and wrote %v", h.hub.reads-reads, h.log)
	}

	h.push(map[string]string{"main.go": "y"})
	h.tick(context.Background())
	if len(h.log) != 0 || h.only(t).Commit != "sha-2" {
		t.Errorf("a merge outside keelgate.yml wrote %v, commit %s", h.log, h.only(t).Commit)
	}

	h.push(map[string]string{"keelgate/a.yaml": importEnv + "---\n" + strings.Replace(importAgent, "displayName: PO", "displayName: Owner", 1)})
	h.tick(context.Background())
	if want := []string{"apply agents/po"}; !slices.Equal(h.log, want) || h.only(t).Commit != "sha-3" {
		t.Errorf("writes = %v, want only the agent that changed", h.log)
	}

	h.log = nil
	h.push(map[string]string{"keelgate/a.yaml": importEnv, "keelgate/t.yaml": ""})
	h.tick(context.Background())
	if want := []string{"delete triggers/spec", "delete agents/po"}; !slices.Equal(h.log, want) || len(h.only(t).Items) != 1 {
		t.Errorf("writes = %v, want %v", h.log, want)
	}
}

func TestImportThatCannotBeReadKeepsEverything(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"no keelgate.yml":    {"keelgate.yml": ""},
		"a newer version":    {"keelgate.yml": "version: 9\nresources: [keelgate]\n"},
		"a file that breaks": {"keelgate/a.yaml": "a: [b"},
		"nothing left":       {"keelgate/a.yaml": "", "keelgate/t.yaml": ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := newImports(t)
			h.create(t, true)
			h.log = nil
			h.push(files)
			h.tick(context.Background())
			if got := h.only(t); len(h.log) != 0 || got.Error == "" || len(got.Items) != 3 || got.Commit != "sha-1" {
				t.Errorf("writes = %v, import = %+v", h.log, got)
			}
		})
	}
}

func TestImportTriesAgainWhatWaits(t *testing.T) {
	h := newImports(t)
	h.kinds[declarative.KindTriggers].answers["spec"] = declarative.Result{Outcome: declarative.OutcomePending, Message: "the agent is being set up"}
	if imp := h.create(t, true); imp.Settled || imp.Items[2].Outcome != declarative.OutcomePending {
		t.Fatalf("import = %+v, want it unsettled", imp)
	}
	delete(h.kinds[declarative.KindTriggers].answers, "spec")
	h.tick(context.Background())
	if got := h.only(t); !got.Settled || got.Items[2].Outcome != declarative.OutcomeProjected {
		t.Errorf("after the next check = %+v", got)
	}
}

// A refused item stays refused until the repository or the person changes, and the others are applied.
func TestImportKeepsARefusal(t *testing.T) {
	h := newImports(t)
	h.kinds[declarative.KindAgents].answers["po"] = declarative.Result{Outcome: declarative.OutcomeInvalid, Message: "needs contents:write"}
	imp := h.create(t, true)
	if !imp.Settled || imp.Items[1].Message != "needs contents:write" || imp.Items[0].Outcome != declarative.OutcomeProjected {
		t.Errorf("import = %+v", imp)
	}
}

func TestImportDeletesLaterWhatIsInUse(t *testing.T) {
	h := newImports(t)
	h.create(t, true)
	h.kinds[declarative.KindTriggers].delErr = errors.New("busy")
	h.push(map[string]string{"keelgate/t.yaml": ""})
	h.tick(context.Background())
	if got := h.only(t); got.Settled || len(got.Items) != 3 {
		t.Fatalf("import = %+v, want the trigger kept to try again", got)
	}
	h.kinds[declarative.KindTriggers].delErr = nil
	h.tick(context.Background())
	if got := h.only(t); !got.Settled || len(got.Items) != 2 || h.kinds[declarative.KindTriggers].items["spec"] != nil {
		t.Errorf("import = %+v", got)
	}
}

func TestImportDisconnectKeepsTheItems(t *testing.T) {
	h := newImports(t)
	imp := h.create(t, true)
	if err := h.Disconnect(personContext(), "t-1", imp.ID); err != nil {
		t.Fatal(err)
	}
	for _, kind := range importKinds {
		for name, item := range h.kinds[kind].items {
			if item.source != declarative.SourceAPI || item.uid != "" {
				t.Errorf("%s/%s = %+v, want an ordinary item", kind, name, item)
			}
		}
	}
	if len(h.store.rows) != 0 {
		t.Error("the import is still there")
	}
	if want := []string{imp.ID + " " + imp.Name}; !slices.Equal(h.store.kept, want) {
		t.Errorf("kept %q, want its factory %q", h.store.kept, want)
	}
}

// The person agrees once. An item that has to wait, as a trigger does for its agent, still takes the place later.
func TestImportKeepsTheConsentOfAnItemThatWaits(t *testing.T) {
	h := newImports(t)
	triggers := h.kinds[declarative.KindTriggers]
	triggers.items["spec"] = &memItem{source: declarative.SourceAPI}
	triggers.answers["spec"] = declarative.Result{Outcome: declarative.OutcomePending, Message: "the agent is being set up"}
	if _, err := h.Create(personContext(), "t-1", ImportApprover{ID: "u-1"}, h.request(true, "triggers/spec")); err != nil {
		t.Fatal(err)
	}
	// A later commit brings a name the console holds. Nobody agreed to that one.
	h.kinds[declarative.KindEnvironments].items["other"] = &memItem{source: declarative.SourceAPI}
	h.push(map[string]string{"keelgate/b.yaml": strings.Replace(importEnv, "name: dev", "name: other", 1)})
	delete(triggers.answers, "spec")
	h.tick(context.Background())
	if got := triggers.items["spec"]; got.source != declarative.SourceDeclared {
		t.Errorf("the trigger = %+v, want it taken over", got)
	}
	if got := h.kinds[declarative.KindEnvironments].items["other"]; got.source != declarative.SourceAPI {
		t.Errorf("an item nobody agreed to replace = %+v", got)
	}
	for _, item := range h.only(t).Items {
		if item.Name == "other" && item.Outcome != declarative.OutcomeNameConflict || item.TakeOver {
			t.Errorf("item = %+v", item)
		}
	}
}

// An agent that is refused a change works on as it was, and so do its triggers.
func TestImportRefusedChangeKeepsWhatNeedsIt(t *testing.T) {
	h := newImports(t)
	h.create(t, true)
	h.kinds[declarative.KindAgents].answers["po"] = declarative.Result{Outcome: declarative.OutcomeInvalid, Message: "too much"}
	h.push(map[string]string{"keelgate/t.yaml": strings.Replace(importTrigger, "promptTemplate: go", "promptTemplate: stop", 1)})
	h.log = nil
	h.tick(context.Background())
	got := h.only(t)
	if !slices.Equal(h.log, []string{"apply triggers/spec"}) || h.kinds[declarative.KindTriggers].refs[declarative.RefAgent("po")] != "id-po" {
		t.Errorf("writes = %v, refs %v", h.log, h.kinds[declarative.KindTriggers].refs)
	}
	if !got.Settled || got.Items[1].ID != "id-po" || got.Items[1].Message != "too much" {
		t.Errorf("import = %+v", got)
	}
}

func TestImportSaysWhatANewItemWaitsFor(t *testing.T) {
	h := newImports(t)
	h.kinds[declarative.KindAgents].answers["po"] = declarative.Result{Outcome: declarative.OutcomeInvalid, Message: "too much"}
	imp := h.create(t, true)
	if last := imp.Items[2]; !imp.Settled || last.Outcome != declarative.OutcomeInvalid || !strings.Contains(last.Message, `"po"`) {
		t.Errorf("import = %+v, want the trigger refused because of its agent and nothing left to try", imp)
	}
}

func TestImportHasOneWriter(t *testing.T) {
	h := newImports(t)
	imp := h.create(t, true)
	if len(h.store.busy) != 0 {
		t.Fatal("the import is still locked after its create")
	}
	h.store.busy[imp.ID] = true
	h.log = nil
	h.push(map[string]string{"keelgate/t.yaml": ""})
	h.tick(context.Background())
	_, applied := h.Apply(personContext(), "t-1", imp.ID, ImportApprover{}, nil)
	_, followed := h.SetFollow(personContext(), "t-1", imp.ID, false, ImportApprover{})
	for _, err := range []error{applied, followed, h.Disconnect(personContext(), "t-1", imp.ID)} {
		if !errors.Is(err, errImportBusy) {
			t.Errorf("a write during a sync = %v, want errImportBusy", err)
		}
	}
	if len(h.log) != 0 {
		t.Errorf("writes = %v", h.log)
	}
	delete(h.store.busy, imp.ID)
	if off, err := h.SetFollow(personContext(), "t-1", imp.ID, false, ImportApprover{}); err != nil || off.Follow || len(h.store.busy) != 0 {
		t.Errorf("after the sync = %+v, %v", off, err)
	}
}

// The service dies after it applied a commit and before it noted that. The commit is then taken back.
func TestImportAppliesAgainAfterACrash(t *testing.T) {
	h := newImports(t)
	imp := h.create(t, true)
	changed := strings.Replace(importTrigger, "promptTemplate: go", "promptTemplate: stop", 1)
	h.push(map[string]string{"keelgate/t.yaml": changed})
	h.store.stopAt = h.store.saves + 2
	h.tick(context.Background())
	if got := h.only(t); got.Settled || got.Commit != "sha-2" {
		t.Fatalf("import = %+v, want it unfinished", got)
	}
	delete(h.store.busy, imp.ID)
	h.hub.commit, h.hub.files["keelgate/t.yaml"] = 1, importTrigger
	h.log = nil
	h.tick(context.Background())
	if got := h.only(t); !slices.Equal(h.log, []string{"apply triggers/spec"}) || !got.Settled {
		t.Errorf("writes = %v, import %+v", h.log, got)
	}
}

// Whoever turns the sync off, syncs or disconnects may write each item the import holds.
func TestImportChangeNeedsTheRightsOfItsItems(t *testing.T) {
	h := newImports(t)
	imp := h.create(t, true)
	h.callers = heldScopes{"agents:types:write", "agents:environments:write"}
	h.push(map[string]string{"keelgate/t.yaml": ""})
	h.log = nil
	_, applied := h.Apply(personContext(), "t-1", imp.ID, ImportApprover{}, nil)
	_, followed := h.SetFollow(personContext(), "t-1", imp.ID, false, ImportApprover{})
	for _, err := range []error{applied, followed, h.Disconnect(personContext(), "t-1", imp.ID)} {
		if !errors.Is(err, errImportScopes) || !strings.Contains(err.Error(), "triggers:write") {
			t.Errorf("without triggers:write = %v", err)
		}
	}
	if got := h.only(t); len(h.log) != 0 || !got.Follow || got.ApprovedBy.ID != "u-1" {
		t.Errorf("writes = %v, import %+v", h.log, got)
	}
}

type branchedGitHub struct {
	fakeGitHub
	refs map[string]string
}

func (g *branchedGitHub) ListRefs(context.Context, string, string, string) (map[string]string, error) {
	return g.refs, nil
}

func TestImportBranches(t *testing.T) {
	h := newImports(t)
	hub := &branchedGitHub{refs: map[string]string{"HEAD": "a", "refs/heads/main": "a", "refs/heads/feat/x": "b", "refs/tags/v1": "a", "refs/pull/1/head": "c"}}
	h.repos.src.Repositories = hub
	got, err := h.Branches(personContext(), "t-1", "github-acme", "acme/shop")
	if err != nil || !slices.Equal(got.Branches, []string{"feat/x", "main"}) || got.Default != "main" {
		t.Errorf("branches = %+v, %v", got, err)
	}
	hub.refs["refs/heads/feat/x"] = "a"
	if got, _ = h.Branches(personContext(), "t-1", "github-acme", "acme/shop"); got.Default != "" {
		t.Errorf("default = %q while two branches are at its commit", got.Default)
	}
	if _, err := h.Branches(personContext(), "t-1", "github-acme", "acme/other"); !errors.Is(err, errRepositoryForbidden) {
		t.Errorf("a repository the person may not read = %v", err)
	}
}

// Agreeing to replace what the preview showed says nothing about an item that came later.
func TestImportConsentIsForTheItemsThatWereShown(t *testing.T) {
	h := newImports(t)
	h.kinds[declarative.KindAgents].items["po"] = &memItem{source: declarative.SourceAPI}
	h.kinds[declarative.KindEnvironments].items["dev"] = &memItem{source: declarative.SourceAPI}
	if _, err := h.Create(personContext(), "t-1", ImportApprover{}, h.request(true, "agents/po")); !errors.Is(err, errTakeOverNeeded) || len(h.log) != 0 {
		t.Errorf("Create = %v, writes %v", err, h.log)
	}
}

// The person agreed to replace one item. Another one that has its name by the time of the write stays.
func TestImportConsentIsForOneRow(t *testing.T) {
	h := newImports(t)
	triggers := h.kinds[declarative.KindTriggers]
	triggers.items["spec"] = &memItem{source: declarative.SourceAPI, id: "t-1"}
	triggers.answers["spec"] = declarative.Result{Outcome: declarative.OutcomePending, Message: "wait"}
	if _, err := h.Create(personContext(), "t-1", ImportApprover{ID: "u-1"}, h.request(true, "triggers/spec")); err != nil {
		t.Fatal(err)
	}
	delete(triggers.answers, "spec")
	triggers.items["spec"] = &memItem{source: declarative.SourceAPI, id: "t-2"}
	h.tick(t.Context())
	if got := h.only(t).Items[2]; got.Outcome != declarative.OutcomeNameConflict || got.Message != declarative.TakeOverOther.Error() || !got.Replaceable || triggers.items["spec"].source != declarative.SourceAPI {
		t.Errorf("item = %+v, trigger %+v", got, triggers.items["spec"])
	}
	if _, err := h.Apply(personContext(), "t-1", h.only(t).ID, ImportApprover{ID: "u-1"}, []string{"triggers/spec"}); err != nil {
		t.Fatal(err)
	}
	if got := h.only(t).Items[2]; got.ID != "t-2" || got.TakeOver || got.TakeOverID != "" {
		t.Errorf("after the person agreed again = %+v", got)
	}
}

func TestImportReplacesALaterNameOnceAPersonAgrees(t *testing.T) {
	h := newImports(t)
	imp := h.create(t, true)
	h.kinds[declarative.KindEnvironments].items["other"] = &memItem{source: declarative.SourceAPI}
	h.push(map[string]string{"keelgate/b.yaml": strings.Replace(importEnv, "name: dev", "name: other", 1)})
	h.tick(context.Background())
	other := func() ImportItem {
		items := h.only(t).Items
		return items[slices.IndexFunc(items, func(i ImportItem) bool { return i.Name == "other" })]
	}
	if got := other(); got.Outcome != declarative.OutcomeNameConflict || !got.Replaceable {
		t.Fatalf("item = %+v, want a conflict that a person can resolve", got)
	}
	if _, err := h.Apply(personContext(), "t-1", imp.ID, ImportApprover{}, []string{"environments/other"}); err != nil {
		t.Fatal(err)
	}
	if got := other(); got.Outcome != declarative.OutcomeProjected || got.Replaceable || got.TakeOver {
		t.Errorf("item = %+v", got)
	}
}

// A commit renames an agent, and the new one is refused. The old one goes on until the new one is there.
func TestImportKeepsAnAgentWhileItsReplacementIsRefused(t *testing.T) {
	h := newImports(t)
	h.create(t, true)
	agents := h.kinds[declarative.KindAgents]
	agents.answers["product"] = declarative.Result{Outcome: declarative.OutcomeInvalid, Message: "too much"}
	h.push(map[string]string{
		"keelgate/a.yaml": importEnv + "---\n" + strings.Replace(importAgent, "name: po", "name: product", 1),
		"keelgate/t.yaml": strings.Replace(importTrigger, "agent: po", "agent: product", 1),
	})
	h.tick(context.Background())
	if agents.items["po"] == nil || !h.only(t).Settled {
		t.Fatalf("import = %+v, want po kept and nothing left to try", h.only(t))
	}
	delete(agents.answers, "product")
	h.push(map[string]string{"keelgate/a.yaml": importEnv + "---\n" + strings.Replace(strings.Replace(importAgent, "name: po", "name: product", 1), "displayName: PO", "displayName: Product", 1)})
	h.tick(context.Background())
	if agents.items["po"] != nil || agents.items["product"] == nil || len(h.only(t).Items) != 3 {
		t.Errorf("items = %v, import %+v", agents.items, h.only(t))
	}
}

// Without the sync, the worker finishes the commit that the person applied and takes no newer one.
func TestImportThatDoesNotFollowIsFinished(t *testing.T) {
	h := newImports(t)
	h.kinds[declarative.KindTriggers].answers["spec"] = declarative.Result{Outcome: declarative.OutcomePending, Message: "wait"}
	h.create(t, false)
	delete(h.kinds[declarative.KindTriggers].answers, "spec")
	h.hub.commit++
	h.tick(context.Background())
	if got := h.only(t); !got.Settled || got.Commit != "sha-1" || h.kinds[declarative.KindTriggers].items["spec"] == nil {
		t.Errorf("import = %+v", got)
	}
}

// keelgate removes an agent when anything fails while it is set up, so one removal is tried again.
func TestImportTriesARemovedAgentAgain(t *testing.T) {
	h := newImports(t)
	agents := h.kinds[declarative.KindAgents]
	agents.answers["po"] = declarative.Result{Outcome: declarative.OutcomeProjected, ID: "id-po"}
	h.create(t, true)
	po := func() ImportItem { return h.only(t).Items[1] }
	if got := po(); got.Outcome != importFailed || got.Tries != 1 || h.only(t).Settled {
		t.Fatalf("after one removal = %+v", got)
	}
	h.tick(context.Background())
	h.tick(context.Background())
	if got := po(); got.Outcome != declarative.OutcomeInvalid || got.Tries != importTries || !h.only(t).Settled {
		t.Errorf("after %d removals = %+v", importTries, got)
	}
}

func TestImportOfASuspendedTenantRests(t *testing.T) {
	h := newImports(t)
	imp := h.create(t, true)
	stored := h.store.rows[imp.ID]
	stored.TenantID = "suspended"
	h.store.rows[imp.ID] = stored
	h.push(map[string]string{"keelgate/t.yaml": ""})
	h.log = nil
	h.tick(context.Background())
	if len(h.log) != 0 || len(h.store.busy) != 0 {
		t.Errorf("writes = %v, busy %v", h.log, h.store.busy)
	}
}

// An agent whose connection is not there would be created without it. It waits instead, and the preview says so.
func TestImportWaitsForAConnectionThatIsMissing(t *testing.T) {
	h := newImports(t)
	h.hub.files["keelgate/a.yaml"] = importEnv + "---\n" + strings.Replace(importAgent, "displayName: PO", "displayName: PO, connectors: [{connection: github-gone, actions: [\"contents:read\"]}]", 1)
	preview, err := h.Preview(personContext(), "t-1", h.request(true))
	if err != nil || !strings.Contains(preview.Items[1].Problem, `"github-gone"`) || preview.Items[0].Problem != "" {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	imp := h.create(t, true)
	if got := imp.Items[1]; got.Outcome != declarative.OutcomePending || !strings.Contains(got.Message, `"github-gone"`) || h.kinds[declarative.KindAgents].items["po"] != nil || imp.Settled {
		t.Errorf("item = %+v", got)
	}
}

// The archive of a commit is read once, however long the import waits for something else or its files stay invalid.
func TestImportReadsACommitOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		setup func(*importHarness)
		files map[string]string
	}{
		"waits for a trigger's agent": {setup: func(h *importHarness) {
			h.kinds[declarative.KindTriggers].answers["spec"] = declarative.Result{Outcome: declarative.OutcomePending, Message: "wait"}
		}, files: map[string]string{"keelgate/t.yaml": strings.Replace(importTrigger, "promptTemplate: go", "promptTemplate: stop", 1)}},
		"an invalid file": {files: map[string]string{"keelgate.yml": "version: 9\nresources: [keelgate]\n"}},
		"no keelgate.yml": {files: map[string]string{"keelgate.yml": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newImports(t)
			h.create(t, true)
			if tc.setup != nil {
				tc.setup(h)
			}
			h.push(tc.files)
			h.tick(context.Background())
			problem, reads := h.only(t).Error, h.hub.reads
			h.tick(context.Background())
			h.tick(context.Background())
			if h.hub.reads != reads || h.only(t).Error != problem {
				t.Errorf("%d more reads of one commit, error %q then %q", h.hub.reads-reads, problem, h.only(t).Error)
			}
			// The next commit is read, and an import that is done keeps nothing.
			clear(h.kinds[declarative.KindTriggers].answers)
			h.push(map[string]string{"keelgate.yml": "version: 1\nname: Factory\nresources: [keelgate]\n"})
			h.tick(context.Background())
			if got := h.only(t); !got.Settled || got.Error != "" || len(h.read) != 0 {
				t.Errorf("after a repair = %+v, %d reads kept", got, len(h.read))
			}
		})
	}
}

func TestImportReadsAreLimited(t *testing.T) {
	h := newImports(t)
	for range cap(h.repos.busy) {
		h.repos.busy <- struct{}{}
	}
	if _, err := h.Preview(personContext(), "t-1", h.request(false)); !errors.Is(err, errSuggestionsBusy) || h.hub.reads != 0 {
		t.Errorf("a preview over the limit = %v, %d reads", err, h.hub.reads)
	}
	<-h.repos.busy
	if _, err := h.Preview(personContext(), "t-1", h.request(false)); err != nil || len(h.repos.busy) != cap(h.repos.busy)-1 {
		t.Errorf("a preview with room = %v, %d slots held", err, len(h.repos.busy))
	}
}

// A person who may write nothing neither downloads a repository nor keeps the sync off.
func TestImportRefusesAReaderFirst(t *testing.T) {
	h := newImports(t)
	imp := h.create(t, true)
	h.callers = heldScopes{"agents:types:read"}
	reads, version := h.hub.reads, h.store.rows[imp.ID].version
	_, previewed := h.Preview(personContext(), "t-1", h.request(false))
	_, applied := h.Apply(personContext(), "t-1", imp.ID, ImportApprover{}, nil)
	for _, err := range []error{previewed, applied, h.Disconnect(personContext(), "t-1", imp.ID)} {
		if !errors.Is(err, errImportScopes) {
			t.Errorf("a reader = %v, want errImportScopes", err)
		}
	}
	if h.hub.reads != reads || h.store.rows[imp.ID].version != version {
		t.Errorf("a reader caused %d reads, and the import went from version %d to %d", h.hub.reads-reads, version, h.store.rows[imp.ID].version)
	}
}
