package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// memFactories is the store of factories in memory.
type memFactories struct {
	imports   []RepositoryImport
	own       []Factory
	agents    []memberAgent
	triggers  []memberTrigger
	err       error
	limits    map[string]*policy.FactoryLimit
	cost      float64
	exports   map[string]*FactoryExport
	proposals map[string][]FactoryProposal
}

func (m *memFactories) ListRepositoryImports(_ context.Context, tenantID string) ([]RepositoryImport, error) {
	return slices.DeleteFunc(slices.Clone(m.imports), func(i RepositoryImport) bool { return i.TenantID != tenantID }), m.err
}

func (m *memFactories) ListFactories(_ context.Context, tenantID string) ([]Factory, error) {
	return slices.DeleteFunc(slices.Clone(m.own), func(f Factory) bool { return f.TenantID != tenantID }), nil
}

func (m *memFactories) InsertFactory(_ context.Context, f Factory, _ string) error {
	m.own = append(m.own, f)
	return nil
}

func (m *memFactories) UpdateFactory(_ context.Context, f Factory) error {
	i := slices.IndexFunc(m.own, func(o Factory) bool { return o.ID == f.ID })
	m.own[i].Name, m.own[i].Description = f.Name, f.Description
	return nil
}

func (m *memFactories) DeleteFactory(_ context.Context, _, id string, release bool) error {
	if !release && slices.ContainsFunc(m.agents, func(a memberAgent) bool { return a.FactoryID == id }) {
		return errFactoryHoldsAgents
	}
	m.own = slices.DeleteFunc(m.own, func(f Factory) bool { return f.ID == id })
	return nil
}

func (m *memFactories) FactoryLimitsOf(context.Context, string) (map[string]*policy.FactoryLimit, error) {
	return m.limits, nil
}

func (m *memFactories) SetFactoryLimit(_ context.Context, f Factory, limit *policy.FactoryLimit, _ string) error {
	if m.limits == nil {
		m.limits = map[string]*policy.FactoryLimit{}
	}
	m.limits[f.ID] = limit
	return nil
}

func (m *memFactories) FactoryExportsOf(context.Context, string) (map[string]*FactoryExport, error) {
	return m.exports, nil
}

func (m *memFactories) FactoryProposalsOf(context.Context, string) (map[string][]FactoryProposal, error) {
	return m.proposals, nil
}

func (m *memFactories) FactoryMonthCost(context.Context, string, string) (float64, error) {
	return m.cost, nil
}

func (m *memFactories) FactoryMembers(_ context.Context, tenantID string) ([]memberAgent, []memberTrigger, error) {
	if tenantID == "t2" {
		return nil, nil, nil
	}
	return m.agents, m.triggers, nil
}

func newFactories(t *testing.T, scopes ...string) (*FactoryService, *memFactories) {
	t.Helper()
	m := &memFactories{
		imports: []RepositoryImport{{ID: "imp-1", TenantID: "t1", Name: "Issue desk", Flow: &repoimport.Flow{}, Repository: "acme/desk"}},
		own:     []Factory{{ID: "f-1", TenantID: "t1", Name: "Support"}, {ID: "f-2", TenantID: "t2", Name: "Other tenant"}},
		agents: []memberAgent{
			{"a-build", "builder", "imp-1"}, {"a-qa", "qa", "imp-1"}, {"a-help", "helper", "f-1"}, {"a-free", "free", ""}, {"a-lost", "lost", "gone"},
		},
		triggers: []memberTrigger{
			{ID: "t-build", Name: "build", AgentIDs: []string{"a-build"}},
			{ID: "t-any", Name: "any", FactoryID: "f-1", AgentIDs: []string{"a-build", "a-qa", "a-help"}},
			{ID: "t-tell", Name: "tell", FactoryID: "f-1"},
			{ID: "t-free", Name: "hourly", AgentIDs: []string{"a-free"}},
			{ID: "t-dead", Name: "dead", FactoryID: "gone", AgentIDs: []string{"a-deleted"}},
		},
	}
	return NewFactoryService(m, NewAuthz(coversEvaluator{granted: append([]string{"agents:types:read"}, scopes...)}), lockedTenants{"t-locked": true}, func() {}), m
}

// members writes each factory as "Name: agents / triggers", a shared trigger with a star.
func members(factories []Factory) []string {
	var out []string
	for _, f := range factories {
		var agents, triggers []string
		for _, a := range f.Agents {
			agents = append(agents, a.Name)
		}
		for _, tr := range f.Triggers {
			name := tr.Name
			if tr.Shared {
				name += "*"
			}
			triggers = append(triggers, name)
		}
		out = append(out, fmt.Sprintf("%s: %s / %s", f.Name, strings.Join(agents, " "), strings.Join(triggers, " ")))
	}
	return out
}

func TestFactories_EveryAgentAndTriggerIsInOne(t *testing.T) {
	s, m := newFactories(t)
	list, err := s.List(t.Context(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Issue desk: builder qa / build any*", "Support: helper / any* tell", "General: free lost / hourly dead"}
	if got := members(list); !slices.Equal(got, want) {
		t.Errorf("factories = %q\nwant %q", got, want)
	}
	if list[0].Import == nil || list[0].Flow == nil || list[1].Import != nil || !list[2].General {
		t.Errorf("list = %+v", list)
	}
	if other, err := s.List(t.Context(), "t2"); err != nil || !slices.Equal(members(other), []string{"Other tenant:  / "}) {
		t.Errorf("another tenant = %q, %v: General is not listed while it holds nothing", members(other), err)
	}
	if f, err := s.Get(t.Context(), "t2", GeneralFactory); err != nil || !f.General {
		t.Errorf("General of a tenant without one = %+v, %v", f, err)
	}
	if _, err := s.Get(t.Context(), "t2", "f-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a factory of another tenant = %v", err)
	}
	// A disconnect that stopped half way left the import and the factory that takes its place.
	m.own = append(m.own, Factory{ID: "imp-1", TenantID: "t1", Name: "Issue desk"})
	if list, _ = s.List(t.Context(), "t1"); len(list) != 3 || list[0].Import == nil {
		t.Errorf("the factory shows twice: %q", members(list))
	}
}

func TestFactories_Write(t *testing.T) {
	const right = "agents:types:write"
	name := func(n string) FactoryChange { return FactoryChange{Name: &n} }
	for what, tc := range map[string]struct {
		scopes []string
		tenant string
		do     func(s *FactoryService, tenant string) error
		want   error
	}{
		"create": {[]string{right}, "t1", func(s *FactoryService, tn string) error {
			_, err := s.Create(t.Context(), tn, "u", FactoryWrite{Name: "  Night \n watch "})
			return err
		}, nil},
		"create without the right": {nil, "t1", func(s *FactoryService, tn string) error {
			_, err := s.Create(t.Context(), tn, "u", FactoryWrite{Name: "X"})
			return err
		}, ErrIdentityModeWriteForbidden},
		"create with a taken name": {[]string{right}, "t1", func(s *FactoryService, tn string) error {
			_, err := s.Create(t.Context(), tn, "u", FactoryWrite{Name: "issue DESK"})
			return err
		}, errFactoryNameTaken},
		"create a second General": {[]string{right}, "t1", func(s *FactoryService, tn string) error {
			_, err := s.Create(t.Context(), tn, "u", FactoryWrite{Name: "general"})
			return err
		}, errFactoryNameTaken},
		"create without a name": {[]string{right}, "t1", func(s *FactoryService, tn string) error {
			_, err := s.Create(t.Context(), tn, "u", FactoryWrite{Name: " "})
			return err
		}, errFactoryName},
		"create with a long name": {[]string{right}, "t1", func(s *FactoryService, tn string) error {
			_, err := s.Create(t.Context(), tn, "u", FactoryWrite{Name: strings.Repeat("ế", maxFactoryName+1)})
			return err
		}, errFactoryName},
		"rename": {[]string{right}, "t1", func(s *FactoryService, tn string) error {
			_, err := s.Update(t.Context(), tn, "f-1", name("Help"))
			return err
		}, nil},
		"rename to its own name": {[]string{right}, "t1", func(s *FactoryService, tn string) error {
			_, err := s.Update(t.Context(), tn, "f-1", name("SUPPORT"))
			return err
		}, nil},
		"rename General": {[]string{right}, "t1", func(s *FactoryService, tn string) error {
			_, err := s.Update(t.Context(), tn, GeneralFactory, name("Mine"))
			return err
		}, errFactoryGeneral},
		"rename that of a repository": {[]string{right}, "t1", func(s *FactoryService, tn string) error {
			_, err := s.Update(t.Context(), tn, "imp-1", name("Mine"))
			return err
		}, errFactoryImported},
		"rename that of another tenant": {[]string{right}, "t1", func(s *FactoryService, tn string) error {
			_, err := s.Update(t.Context(), tn, "f-2", name("Mine"))
			return err
		}, ErrNotFound},
		"delete one that holds agents":  {[]string{right}, "t1", func(s *FactoryService, tn string) error { return s.Delete(t.Context(), tn, "f-1", false) }, errFactoryHoldsAgents},
		"delete it and keep the agents": {[]string{right}, "t1", func(s *FactoryService, tn string) error { return s.Delete(t.Context(), tn, "f-1", true) }, nil},
		"delete General":                {[]string{right}, "t1", func(s *FactoryService, tn string) error { return s.Delete(t.Context(), tn, GeneralFactory, true) }, errFactoryGeneral},
		"delete without the right":      {nil, "t1", func(s *FactoryService, tn string) error { return s.Delete(t.Context(), tn, "f-1", true) }, ErrIdentityModeWriteForbidden},
	} {
		s, m := newFactories(t, tc.scopes...)
		before := len(m.own)
		if err := tc.do(s, tc.tenant); !errors.Is(err, tc.want) {
			t.Errorf("%s = %v, want %v", what, err, tc.want)
		}
		if tc.want != nil && (len(m.own) != before || m.own[0].Name != "Support") {
			t.Errorf("%s was refused and changed something: %+v", what, m.own)
		}
	}
	s, _ := newFactories(t, right)
	if _, err := s.Create(t.Context(), "t-locked", "u", FactoryWrite{Name: "X"}); err == nil {
		t.Error("a tenant that takes its agents from files made a factory")
	}
	f, err := s.Create(t.Context(), "t1", "u", FactoryWrite{Name: "  Night \n watch "})
	if err != nil || f.Name != "Night watch" {
		t.Errorf("created %+v, %v", f, err)
	}
}

func TestFactories_Requests(t *testing.T) {
	for _, tc := range []struct {
		method, path, body string
		status             int
		says               string
	}{
		{http.MethodGet, "/api/v1/factories", "", http.StatusOK, `"general":true`},
		{http.MethodGet, "/api/v1/factories/general", "", http.StatusOK, `"name":"General"`},
		{http.MethodGet, "/api/v1/factories/nothing", "", http.StatusNotFound, "factory not found"},
		{http.MethodPost, "/api/v1/factories", `{"name":"New"}`, http.StatusCreated, `"agents":[]`},
		{http.MethodPost, "/api/v1/factories", `{"name":""}`, http.StatusBadRequest, "needs a name"},
		{http.MethodPatch, "/api/v1/factories/imp-1", `{"name":"New"}`, http.StatusConflict, "comes from a repository"},
		{http.MethodDelete, "/api/v1/factories/f-1", "", http.StatusConflict, "still holds agents"},
		{http.MethodDelete, "/api/v1/factories/f-1?agents=general", "", http.StatusNoContent, ""},
	} {
		s, _ := newFactories(t, "agents:types:write")
		c := &Controller{factories: s, logger: logging.NewLoggerWithOutput(io.Discard)}
		mux := api.NewMux(t.Context(), c.logger)
		c.bootFactories(mux)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(patCtx("t1"), tc.method, tc.path, strings.NewReader(tc.body)))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.says) {
			t.Errorf("%s %s = %d %s, want %d with %q", tc.method, tc.path, w.Code, w.Body, tc.status, tc.says)
		}
	}
	// A store that is down is an error and never an empty list.
	s, m := newFactories(t)
	m.err = errors.New("database down")
	c := &Controller{factories: s, logger: logging.NewLoggerWithOutput(io.Discard)}
	mux := api.NewMux(t.Context(), c.logger)
	c.bootFactories(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(patCtx("t1"), http.MethodGet, "/api/v1/factories", nil))
	if w.Code != http.StatusInternalServerError || json.Valid(w.Body.Bytes()) && strings.Contains(w.Body.String(), "database down") {
		t.Errorf("a store that is down = %d %s", w.Code, w.Body)
	}
}

// Who may see every agent sees every factory. Below that the scope of a factory shows this one, and General has none.
func TestFactories_ListHoldsWhatTheCallerMaySee(t *testing.T) {
	for name, tc := range map[string]struct {
		held []string
		want []string
	}{
		"every agent":     {[]string{"agents:types:read"}, []string{"imp-1", "f-1", "general"}},
		"every factory":   {[]string{"factories:read"}, []string{"imp-1", "f-1"}},
		"one":             {[]string{"factories:f-1:read"}, []string{"f-1"}},
		"another's":       {[]string{"factories:f-2:read"}, nil},
		"one agent alone": {[]string{"agents:types:helper:read"}, nil},
		"General by name": {[]string{"factories:general:read"}, nil},
	} {
		s, _ := newFactories(t)
		s.authz = NewAuthz(coversEvaluator{granted: tc.held})
		list, err := s.List(t.Context(), "t1")
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range list {
			got = append(got, f.ID)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
		for _, id := range []string{"imp-1", "f-1", "general"} {
			if _, err := s.Get(t.Context(), "t1", id); (err == nil) != slices.Contains(tc.want, id) {
				t.Errorf("%s: get %s = %v", name, id, err)
			}
		}
	}
}

// The scopes of factories are published again when one comes or goes, and not by a rename.
func TestFactories_PublishTheirScopes(t *testing.T) {
	s, _ := newFactories(t, "agents:types:write")
	published := 0
	s.scopesChanged = func() { published++ }
	f, err := s.Create(t.Context(), "t1", "u", FactoryWrite{Name: "Docs"})
	if err != nil || published != 1 {
		t.Fatalf("published %d times by a create, %v", published, err)
	}
	if _, err := s.Create(t.Context(), "t1", "u", FactoryWrite{Name: "Docs"}); err == nil || published != 1 {
		t.Errorf("published %d times by a refused create, %v", published, err)
	}
	if _, err := s.Update(t.Context(), "t1", f.ID, FactoryChange{Name: new("Guides")}); err != nil || published != 1 {
		t.Errorf("published %d times by a rename, %v", published, err)
	}
	if err := s.Delete(t.Context(), "t1", f.ID, true); err != nil || published != 2 {
		t.Errorf("published %d times by a delete, %v", published, err)
	}
}

// Who may make, change and delete a factory: who manages it, and who may write agents everywhere.
func TestFactories_WhoMayWriteThem(t *testing.T) {
	makes := func(s *FactoryService) error {
		_, err := s.Create(t.Context(), "t1", "u", FactoryWrite{Name: "Docs"})
		return err
	}
	renames := func(s *FactoryService) error {
		_, err := s.Update(t.Context(), "t1", "f-1", FactoryChange{Name: new("Help")})
		return err
	}
	deletes := func(s *FactoryService) error { return s.Delete(t.Context(), "t1", "f-1", true) }
	for scope, want := range map[string][3]bool{
		"agents:types:write":                {true, true, true},
		"agents:types:delegated:write":      {true, false, false},
		"agents:types:autonomous:write":     {true, false, false},
		"factories:create":                  {true, false, false},
		"factories:f-1:manage":              {false, true, true},
		"factories:imp-1:manage":            {false, false, false},
		"factories:f-1:agents:write":        {false, false, false},
		"factories:f-1:triggers:write":      {false, false, false},
		"factories:general:manage":          {false, false, false},
		"factories:f-1:run":                 {false, false, false},
		"agents:types:helper:read":          {false, false, false},
		"factories:f-1:agents:manage:write": {false, false, false},
	} {
		var got [3]bool
		for i, write := range []func(*FactoryService) error{makes, renames, deletes} {
			s, _ := newFactories(t, scope)
			err := write(s)
			if err != nil && !errors.Is(err, ErrIdentityModeWriteForbidden) {
				t.Errorf("%s: %v", scope, err)
			}
			got[i] = err == nil
		}
		if got != want {
			t.Errorf("%s: makes, renames, deletes = %v, want %v", scope, got, want)
		}
	}
}

func TestFactories_SayWhatTheCallerMayDo(t *testing.T) {
	for name, tc := range map[string]struct {
		held []string
		want map[string][]string
	}{
		"a viewer of everything": {nil, map[string][]string{"f-1": {"read"}, "general": {"read"}}},
		"the builder of one": {policy.FactoryRoles[2].Scopes("f-1"), map[string][]string{
			"f-1": {"read", "run", "triggers:switch", "agents:delegated:write"}, "imp-1": {"read"}, "general": {"read"},
		}},
		"who writes agents of both modes": {[]string{"agents:types:delegated:write", "agents:types:autonomous:write"}, map[string][]string{
			"f-1": {"read", "agents:delegated:write", "agents:autonomous:write", "manage"},
		}},
		"who writes delegated agents": {[]string{"agents:types:delegated:write"}, map[string][]string{
			"f-1": {"read", "agents:delegated:write"}, "general": {"read", "agents:delegated:write"},
		}},
	} {
		s, _ := newFactories(t, tc.held...)
		list, err := s.List(patCtx("t1"), "t1")
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range list {
			if want, ok := tc.want[f.ID]; ok && !slices.Equal(f.Rights, want) {
				t.Errorf("%s: rights in %s = %q, want %q", name, f.ID, f.Rights, want)
			}
		}
	}
}

type fakeManagers struct {
	made []string
	err  error
}

func (m *fakeManagers) MakeManager(_ context.Context, tenantID, factoryID, userID string) error {
	m.made = append(m.made, tenantID+" "+factoryID+" "+userID)
	return m.err
}

func TestFactories_WhoeverMakesOneManagesIt(t *testing.T) {
	for _, scope := range []string{"factories:create", "agents:types:delegated:write"} {
		s, _ := newFactories(t, scope)
		managers := &fakeManagers{}
		s.SetManagers(managers)
		f, err := s.Create(patCtx("t1"), "t1", "ann", FactoryWrite{Name: "Docs"})
		if err != nil || !slices.Equal(managers.made, []string{"t1 " + f.ID + " ann"}) {
			t.Fatalf("%s: made %q, %v", scope, managers.made, err)
		}
		s.authz = NewAuthz(coversEvaluator{granted: append(policy.FactoryManager().Scopes(f.ID), scope)})
		if _, err = s.Update(patCtx("t1"), "t1", f.ID, FactoryChange{Name: new("Guides")}); err != nil {
			t.Errorf("%s: its maker renames it: %v", scope, err)
		}
	}
	s, store := newFactories(t, "factories:create")
	managers := &fakeManagers{}
	s.SetManagers(managers)
	before := len(store.own)
	managers.err = errors.New("policy service down")
	if _, err := s.Create(patCtx("t1"), "t1", "ann", FactoryWrite{Name: "Guides"}); !errors.Is(err, errFactoryManager) || len(store.own) != before {
		t.Errorf("a factory without a manager = %v, %d factories left, want %d", err, len(store.own), before)
	}
}

type fakeManagerGrants struct {
	log    *[]string
	scopes []string
}

func (g *fakeManagerGrants) CreateGrant(_ context.Context, tenantID, principalType, principalID string, scopes []string, _ *policyclient.BudgetAssignment, _ bool) (string, error) {
	*g.log = append(*g.log, "grant "+tenantID+" "+principalType+" "+principalID)
	g.scopes = scopes
	return "g-1", nil
}

// lateScopes knows the new grant from the third read on.
type lateScopes struct {
	allowAllEvaluator
	reads int
	grant *fakeManagerGrants
}

func (e *lateScopes) Scopes(_ context.Context, in policy.ScopesInput) ([]string, error) {
	if e.reads++; e.reads < 3 || !in.Current {
		return nil, nil
	}
	return e.grant.scopes, nil
}

func TestFactoryManagers_PublishThenGrantThenWait(t *testing.T) {
	var log []string
	grants := &fakeManagerGrants{log: &log}
	eval := &lateScopes{grant: grants}
	m := &FactoryManagers{publish: func(context.Context) error { log = append(log, "publish"); return nil }, grants: grants, eval: eval, wait: 5 * time.Second}
	ctx := token.WithClaims(t.Context(), &token.PlatformClaims{Keelgate: token.KeelgateClaims{TenantID: "t1", PrincipalType: token.PrincipalTypeHuman}})
	if err := m.MakeManager(ctx, "t1", "f-9", "ann"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(log, []string{"publish", "grant t1 HUMAN ann"}) || eval.reads != 3 || !slices.Contains(grants.scopes, "factories:f-9:manage") {
		t.Errorf("log %q after %d reads, scopes %q", log, eval.reads, grants.scopes)
	}
	m.publish = func(context.Context) error { return errors.New("down") }
	if err := m.MakeManager(ctx, "t1", "f-9", "ann"); err == nil || len(log) != 2 {
		t.Errorf("a grant of scopes that nobody knows: %v, %q", err, log)
	}
	// A grant that takes long to arrive stands all the same.
	m.publish, m.wait, eval.reads = func(context.Context) error { return nil }, 10*time.Millisecond, -1000
	if err := m.MakeManager(ctx, "t1", "f-9", "ann"); err != nil {
		t.Errorf("a slow grant = %v", err)
	}
}
