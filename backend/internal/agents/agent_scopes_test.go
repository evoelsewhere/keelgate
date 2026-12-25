package agents

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

const unregistered = "mcp:keelgate:runs.list:use"

func delegatedAgent(slug string, scopes ...string) CreateAgentTypeRequest {
	model := "anthropic/sonnet"
	return CreateAgentTypeRequest{Name: slug, Slug: slug, ModelID: &model, IdentityMode: IdentityModeDelegated, GrantScopes: scopes}
}

func TestCreateAgentType_UnknownScopeStoresNothing(t *testing.T) {
	model := "nobody/none"
	tool, scope, wrongModel := delegatedAgent("b"), delegatedAgent("b", unregistered), delegatedAgent("b")
	tool.MCPTools, wrongModel.ModelID = []string{unregistered}, &model
	for name, req := range map[string]CreateAgentTypeRequest{"an MCP tool": tool, "a scope": scope, "a model": wrongModel} {
		t.Run(name, func(t *testing.T) {
			repo := newMockRepository()
			ctx := withTenantCtx(context.Background(), "acme")
			rt := &mockRuntime{unknownScopes: []string{modelUseScope("nobody", "none"), unregistered}}
			svc := newGrantService(repo, rt)

			_, err := svc.CreateAgentType(ctx, req)

			if !errors.Is(err, ErrUnknownScope) || !invalidAgentTypeField(err) {
				t.Fatalf("err = %v, want ErrUnknownScope, answered with a 400", err)
			}
			if !strings.Contains(err.Error(), unregistered) && !strings.Contains(err.Error(), modelUseScope("nobody", "none")) {
				t.Errorf("err = %q, want it to name the scope", err)
			}
			if len(repo.agentTypes) != 0 {
				t.Error("the refused agent was stored")
			}
			if _, err := svc.CreateAgentType(ctx, delegatedAgent("b")); err != nil {
				t.Errorf("the slug cannot be used after the refusal: %v", err)
			}
		})
	}
}

func TestUpdateAgentType_UnknownScopeChangesNothing(t *testing.T) {
	repo := newMockRepository()
	ctx := seedGrantAgent(repo)
	rt := &grantRuntime{mockRuntime: &mockRuntime{unknownScopes: []string{unregistered}}}
	svc := newGrantService(repo, rt)

	_, err := svc.UpdateAgentType(ctx, UpdateAgentTypeRequest{ID: "at-1", MCPTools: []string{unregistered}})

	if !errors.Is(err, ErrUnknownScope) {
		t.Fatalf("err = %v, want ErrUnknownScope", err)
	}
	if got := storedAgent(t, repo); slices.Contains(got.MCPTools, unregistered) || len(rt.written()) != 0 {
		t.Errorf("tools %v, %d grant writes, want the agent and its grant unchanged", got.MCPTools, len(rt.written()))
	}
	name := "Renamed"
	repo.agentTypes["at-1"].MCPTools = []string{unregistered}
	if _, err := svc.UpdateAgentType(ctx, UpdateAgentTypeRequest{ID: "at-1", Name: &name}); err != nil {
		t.Errorf("an edit that does not touch the access = %v, want it saved", err)
	}
}

func TestCreateAgentType_NothingIsStoredWhenTheScopesCannotBeChecked(t *testing.T) {
	repo := newMockRepository()
	svc := newGrantService(repo, &mockRuntime{unknownErr: errors.New("policy service away")})
	if _, err := svc.CreateAgentType(withTenantCtx(context.Background(), "acme"), delegatedAgent("b")); !errors.Is(err, ErrGrantNotWritten) || len(repo.agentTypes) != 0 {
		t.Errorf("err = %v with %d agents, want ErrGrantNotWritten and none", err, len(repo.agentTypes))
	}
}

func TestCheckScopes_ScopesOfAgentsThatAreRegisteredInAMoment(t *testing.T) {
	const ownRun, other, ghost = "agents:runs:b:write", "agents:runs:a:write", "agents:runs:ghost:write"
	declared := withDeclaredWrite(withTenantCtx(context.Background(), "acme"), declarative.Item{TenantID: "acme", Name: "b"})
	for name, tt := range map[string]struct {
		ctx     context.Context
		scope   string
		refused bool
	}{
		"its own":                             {withTenantCtx(context.Background(), "acme"), ownRun, false},
		"an agent that exists":                {withTenantCtx(context.Background(), "acme"), other, false},
		"no such agent":                       {withTenantCtx(context.Background(), "acme"), ghost, true},
		"one the same apply may still create": {declared, ghost, false},
		"no scope of an agent":                {declared, "agents:runs:ghost:fire", true},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newMockRepository()
			seedGrantAgent(repo)
			repo.slugIndex["acme:a"] = repo.agentTypes["at-1"]
			svc := newGrantService(repo, &mockRuntime{unknownScopes: []string{tt.scope}})
			err := svc.checkScopes(tt.ctx, AgentType{TenantID: "acme", Slug: "b", GrantScopes: []string{tt.scope}})
			if errors.Is(err, ErrUnknownScope) != tt.refused || !tt.refused && err != nil {
				t.Errorf("err = %v, want refused: %v", err, tt.refused)
			}
		})
	}
}

// A declared agent waits for a scope that another resource may publish.
func TestAgentWriteResult_UnknownScopeIsPending(t *testing.T) {
	res, err := agentWriteResult("b", nil, &unknownScopesError{scopes: []string{unregistered}})
	if err != nil || res.Outcome != declarative.OutcomePending || !strings.Contains(res.Message, unregistered) {
		t.Errorf("result = %+v, %v, want pending with the scope", res, err)
	}
}

// lateRuntime refuses the grant until the scopes of the agent it names are registered.
type lateRuntime struct {
	*mockRuntime
	refusals atomic.Int32
}

func (r *lateRuntime) ProvisionAgentType(ctx context.Context, at AgentType) error {
	if r.refusals.Add(-1) >= 0 {
		return &policyclient.ScopeNotInVocabularyError{Scope: "agents:runs:a:write"}
	}
	return r.mockRuntime.ProvisionAgentType(ctx, at)
}

func TestProvisioning_WaitsForTheScopesOfAnotherAgent(t *testing.T) {
	for name, tt := range map[string]struct {
		refusals int32
		wait     time.Duration
		kept     bool
	}{
		"registered a moment later": {1, 5 * time.Second, true},
		"never registered":          {100, time.Millisecond, false},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newMockRepository()
			seedGrantAgent(repo)
			repo.agentTypes["at-1"].State = AgentTypeStateProvisioning
			rt := &lateRuntime{mockRuntime: &mockRuntime{}}
			rt.refusals.Store(tt.refusals)
			svc := newGrantService(repo, rt)
			svc.cfg.ScopeWait = tt.wait

			svc.provisionAgentTypeAsync(context.Background(), *repo.agentTypes["at-1"])

			at, err := repo.GetAgentType(context.Background(), "at-1")
			if tt.kept && (err != nil || at.State != AgentTypeStateActive) {
				t.Errorf("agent = %+v, %v, want it active", at, err)
			}
			if !tt.kept && !errors.Is(err, ErrNotFound) {
				t.Errorf("err = %v, want the agent gone after the wait", err)
			}
		})
	}
}

func TestUnknownScopes_AsksForTheWholeGrant(t *testing.T) {
	g := staleGrantServer(t, new([]string), nil)
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Scopes []string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		asked = req.Scopes
		if r.Method+r.URL.Path != "POST/api/v1/policy/grants/check" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"unknown":["` + unregistered + `"]}`))
	}))
	t.Cleanup(srv.Close)
	g.policyClient = policyclient.NewClient(srv.URL, func(context.Context) (string, error) { return "t", nil }, g.logger)

	got, err := g.unknownScopes(context.Background(), AgentType{TenantID: "acme", Slug: "a", MCPTools: []string{unregistered}, GrantScopes: []string{"mcp:x:read:use"}})

	if err != nil || !slices.Equal(got, []string{unregistered}) || !slices.Contains(asked, "mcp:x:read:use") {
		t.Errorf("unknown = %v, %v after asking for %v", got, err, asked)
	}
}
