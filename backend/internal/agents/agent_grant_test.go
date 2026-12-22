package agents

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const writeTool = "mcp:x:write:use"

// grantRuntime records the agent of each grant write that succeeded. hook runs before a write and can fail it.
type grantRuntime struct {
	*mockRuntime
	gmu    sync.Mutex
	writes []AgentType
	hook   func(AgentType) error
}

func (g *grantRuntime) EnsureAgentGrant(_ context.Context, at AgentType) error {
	g.gmu.Lock()
	hook := g.hook
	g.gmu.Unlock()
	if hook != nil {
		if err := hook(at); err != nil {
			return err
		}
	}
	g.gmu.Lock()
	defer g.gmu.Unlock()
	g.writes = append(g.writes, at)
	return nil
}

func (g *grantRuntime) written() []AgentType {
	g.gmu.Lock()
	defer g.gmu.Unlock()
	return slices.Clone(g.writes)
}

func newGrantService(repo *mockRepository, rt provisioner) *AgentTypeService {
	evaluator := &scopedEvaluator{granted: []string{"agents:types:delegated:write"}}
	return NewAgentTypeService(repo, repo, rt, NewAuthz(evaluator), nil, lockedTenants{},
		AgentTypeServiceConfig{MaxConcurrentRuns: 5}, logging.NewLoggerWithOutput(io.Discard))
}

// seedGrantAgent seeds the agent at-1 of the tenant acme, which holds one MCP tool.
func seedGrantAgent(repo *mockRepository) context.Context {
	model := "anthropic/sonnet"
	repo.agentTypes["at-1"] = &AgentType{ID: "at-1", TenantID: "acme", Slug: "a", Name: "A", IdentityMode: IdentityModeDelegated,
		State: AgentTypeStateActive, ModelID: &model, Source: "api", GrantScopes: []string{"mcp:x:read:use"},
		MCPTools: []string{"mcp:x:delete:use"}, Connectivity: Connectivity{Mode: ConnectivityNone}}
	return withTenantCtx(context.Background(), "acme")
}

func storedAgent(t *testing.T, repo *mockRepository) AgentType {
	t.Helper()
	at, err := repo.GetAgentType(context.Background(), "at-1")
	if err != nil {
		t.Fatal(err)
	}
	return *at
}

// slowSaveRepo starts another edit while the first one saves its row, and gives it time to finish.
type slowSaveRepo struct {
	*mockRepository
	once  sync.Once
	other func()
}

func (r *slowSaveRepo) UpdateAgentType(ctx context.Context, at AgentType) error {
	r.once.Do(func() {
		done := make(chan struct{})
		go func() { r.other(); close(done) }()
		select {
		case <-done:
		case <-time.After(200 * time.Millisecond):
		}
	})
	return r.mockRepository.UpdateAgentType(ctx, at)
}

func TestUpdateAgentType_EditsAtOnceDoNotUndoEachOther(t *testing.T) {
	repo := newMockRepository()
	ctx := seedGrantAgent(repo)
	rt := &grantRuntime{mockRuntime: &mockRuntime{}}
	svc := newGrantService(repo, rt)
	removed := make(chan error, 1)
	svc.repo = &slowSaveRepo{mockRepository: repo, other: func() {
		_, err := svc.UpdateAgentType(ctx, UpdateAgentTypeRequest{ID: "at-1", MCPTools: []string{}})
		removed <- err
	}}

	name := "Renamed"
	if _, err := svc.UpdateAgentType(ctx, UpdateAgentTypeRequest{ID: "at-1", Name: &name}); err != nil {
		t.Fatal(err)
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}

	got := storedAgent(t, repo)
	if got.Name != name || len(got.MCPTools) != 0 {
		t.Errorf("name %q, tools %v: want the new name and no tool", got.Name, got.MCPTools)
	}
	time.Sleep(50 * time.Millisecond)
	if writes := rt.written(); len(writes) == 0 || len(writes[len(writes)-1].MCPTools) != 0 {
		t.Errorf("grant writes %d, the last one still holds the tool", len(writes))
	}
}

func TestUpdateAgentType_EditsInARowLeaveTheGrantOfTheSecond(t *testing.T) {
	repo := newMockRepository()
	ctx := seedGrantAgent(repo)
	release := make(chan struct{})
	rt := &grantRuntime{mockRuntime: &mockRuntime{}, hook: func(at AgentType) error {
		if slices.Contains(at.MCPTools, writeTool) {
			<-release
		}
		return nil
	}}
	svc := newGrantService(repo, rt)

	var edits sync.WaitGroup
	edit := func(tools []string) {
		edits.Go(func() {
			if _, err := svc.UpdateAgentType(ctx, UpdateAgentTypeRequest{ID: "at-1", MCPTools: tools}); err != nil {
				t.Error(err)
			}
		})
	}
	edit([]string{writeTool})
	time.Sleep(50 * time.Millisecond)
	edit([]string{})
	time.Sleep(100 * time.Millisecond)
	close(release)
	edits.Wait()
	time.Sleep(100 * time.Millisecond)

	writes := rt.written()
	if got := storedAgent(t, repo).MCPTools; len(got) != 0 || len(writes) == 0 || len(writes[len(writes)-1].MCPTools) != 0 {
		t.Errorf("stored tools %v, grant writes %d: want the tools of the second edit in both", got, len(writes))
	}
}

func TestUpdateAgentType_FailsWhenTheGrantIsNotWritten(t *testing.T) {
	away := func(AgentType) error { return errors.New("policy service away") }
	name := "Renamed"
	tests := []struct {
		name    string
		req     UpdateAgentTypeRequest
		wantErr error
	}{
		{"an edit of what it can access", UpdateAgentTypeRequest{ID: "at-1", MCPTools: []string{}}, ErrGrantNotWritten},
		{"a rename", UpdateAgentTypeRequest{ID: "at-1", Name: &name}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newMockRepository()
			ctx := seedGrantAgent(repo)
			svc := newGrantService(repo, &grantRuntime{mockRuntime: &mockRuntime{}, hook: away})

			_, err := svc.UpdateAgentType(ctx, tt.req)

			if !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
			if got := storedAgent(t, repo); len(got.MCPTools) != 1 {
				t.Errorf("tools %v, want the saved tool to stay", got.MCPTools)
			}
		})
	}
}

func TestUpdateAgentType_RefusesAnAgentBeingDeleted(t *testing.T) {
	repo := newMockRepository()
	ctx := seedGrantAgent(repo)
	repo.agentTypes["at-1"].State = AgentTypeStateDeleting
	rt := &grantRuntime{mockRuntime: &mockRuntime{}}
	svc := newGrantService(repo, rt)

	_, err := svc.UpdateAgentType(ctx, UpdateAgentTypeRequest{ID: "at-1", MCPTools: []string{writeTool}})

	time.Sleep(50 * time.Millisecond)
	if !errors.Is(err, ErrConflict) || len(rt.written()) != 0 {
		t.Errorf("err = %v, %d grant writes: want a conflict and no write", err, len(rt.written()))
	}
}

func TestWriteGrantEditError(t *testing.T) {
	c := &Controller{logger: logging.NewLoggerWithOutput(io.Discard)}
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{fmt.Errorf("%w: away", ErrGrantNotWritten), http.StatusServiceUnavailable, "grant_not_written"},
		{fmt.Errorf("%w: the agent is being deleted", ErrConflict), http.StatusConflict, "conflict"},
	}
	for _, tt := range tests {
		w := httptest.NewRecorder()
		if !c.writeGrantEditError(context.Background(), w, tt.err) || w.Code != tt.status || !strings.Contains(w.Body.String(), tt.code) {
			t.Errorf("%v: status %d, body %s, want %d %s", tt.err, w.Code, w.Body, tt.status, tt.code)
		}
	}
}

// orderRuntime records the order in which an agent is provisioned and deprovisioned, and the budget provisioned.
type orderRuntime struct {
	*mockRuntime
	omu                   sync.Mutex
	steps                 []string
	budget                *AgentBudget
	onProvision, onRemove func()
}

func (o *orderRuntime) step(name string, hook func()) {
	if hook != nil {
		hook()
	}
	o.omu.Lock()
	defer o.omu.Unlock()
	o.steps = append(o.steps, name)
}

func (o *orderRuntime) ProvisionAgentType(_ context.Context, at AgentType) error {
	o.step("grant written", o.onProvision)
	o.budget = at.Budget
	return nil
}

func (o *orderRuntime) DeprovisionAgentType(context.Context, AgentType) error {
	// The hook runs after the removal, while the deletion still goes on.
	o.step("grant removed", nil)
	if o.onRemove != nil {
		o.onRemove()
	}
	return nil
}

func (o *orderRuntime) done() []string {
	o.omu.Lock()
	defer o.omu.Unlock()
	return slices.Clone(o.steps)
}

// within starts fn and gives it time to finish, which it does not when it waits for a lock.
func within(fn func()) <-chan struct{} {
	done := make(chan struct{})
	go func() { fn(); close(done) }()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
	}
	return done
}

func TestCreationAndDeletionThatOverlapLeaveNoGrant(t *testing.T) {
	for _, first := range []string{"deletion", "creation"} {
		t.Run(first+" first", func(t *testing.T) {
			repo := newMockRepository()
			ctx := seedGrantAgent(repo)
			repo.agentTypes["at-1"].State = AgentTypeStateProvisioning
			creating := storedAgent(t, repo)
			rt := &orderRuntime{mockRuntime: &mockRuntime{}}
			svc := newGrantService(repo, rt)
			create := func() { svc.provisionAgentTypeAsync(context.Background(), creating) }
			remove := func() {
				if err := svc.DeleteAgentType(ctx, "at-1"); err != nil {
					t.Error(err)
				}
			}

			var other <-chan struct{}
			if first == "deletion" {
				rt.onRemove = func() { other = within(create) }
				remove()
			} else {
				rt.onProvision = func() { other = within(remove) }
				create()
			}
			<-other

			if steps := rt.done(); len(steps) == 0 || steps[len(steps)-1] != "grant removed" {
				t.Errorf("steps %v: a grant is left after the deletion", steps)
			}
		})
	}
}

func TestProvisionAgentTypeAsync_KeepsTheBudgetOfTheCreation(t *testing.T) {
	repo := newMockRepository()
	seedGrantAgent(repo)
	repo.agentTypes["at-1"].State = AgentTypeStateProvisioning
	creating := storedAgent(t, repo)
	creating.Budget = &AgentBudget{LimitUSD: 5}
	rt := &orderRuntime{mockRuntime: &mockRuntime{}}

	newGrantService(repo, rt).provisionAgentTypeAsync(context.Background(), creating)

	if rt.budget == nil || rt.budget.LimitUSD != 5 || storedAgent(t, repo).State != AgentTypeStateActive {
		t.Errorf("budget %v, state %s: want the creation's budget and an active agent", rt.budget, storedAgent(t, repo).State)
	}
}

// staleAgents is the list a caller read before the agents changed: at-1 had a write tool, at-2 is being deleted by now and at-3 is gone.
func staleAgents(t *testing.T, repo *mockRepository) []AgentType {
	t.Helper()
	at := storedAgent(t, repo)
	at.MCPTools = []string{writeTool}
	deleting, gone := at, at
	deleting.ID, gone.ID = "at-2", "at-3"
	row := at
	row.ID, row.State = "at-2", AgentTypeStateDeleting
	repo.agentTypes["at-2"] = &row
	return []AgentType{at, deleting, gone}
}

func TestEnvironmentEditWritesTheSavedAgents(t *testing.T) {
	repo := newMockRepository()
	ctx := seedGrantAgent(repo)
	rt := &grantRuntime{mockRuntime: &mockRuntime{}}
	svc := &EnvironmentService{agents: repo, grants: rt, logger: logging.NewLoggerWithOutput(io.Discard)}

	svc.reReconcileAgents(ctx, staleAgents(t, repo))

	time.Sleep(200 * time.Millisecond)
	writes := rt.written()
	if len(writes) != 1 || writes[0].ID != "at-1" || slices.Contains(writes[0].MCPTools, writeTool) {
		t.Errorf("grant writes %d, want one of at-1 as it is saved", len(writes))
	}
}

type listedAgents []AgentType

func (l listedAgents) ListActiveAgentTypes(context.Context) ([]AgentType, error) { return l, nil }

func TestApplyAll_SkipsAgentsThatAreNoLongerThere(t *testing.T) {
	repo := newMockRepository()
	seedGrantAgent(repo)
	rt := &mockRuntime{}

	newGrantService(repo, rt).ApplyAll(context.Background(), listedAgents(staleAgents(t, repo)))

	if !slices.Equal(rt.provisionedAgentTypes, []string{"at-1"}) {
		t.Errorf("provisioned %v, want at-1 alone", rt.provisionedAgentTypes)
	}
}
