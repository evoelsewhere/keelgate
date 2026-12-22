package agents

import (
	"context"
	"io"
	"net/http/httptest"
	"slices"
	"testing"

	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// modelChangeAgent is the agent at-1 on anthropic/sonnet with the run run-1 open on that model, and a service whose
// grant writes reach a fake policy service.
func modelChangeAgent(t *testing.T) (context.Context, *mockRepository, *policyStore, *AgentTypeService) {
	t.Helper()
	store := &policyStore{}
	srv := httptest.NewServer(store)
	t.Cleanup(srv.Close)
	repo := newMockRepository()
	ctx := seedGrantAgent(repo)
	repo.agentTypes["at-1"].GrantScopes = deriveInferenceScopes("anthropic/sonnet")
	repo.runs["run-1"] = &Run{ID: "run-1", TenantID: "acme", AgentTypeID: "at-1", State: RunStateActive, InstanceID: "i-1"}
	repo.runModels = map[string]string{"run-1": "anthropic/sonnet"}
	log := logging.NewLoggerWithOutput(io.Discard)
	token := func(context.Context) (string, error) { return "t", nil }
	rt := NewRuntimeProvisioner(nil, RuntimeConfig{}, policyclient.NewClient(srv.URL, token, log), log)
	rt.SetOpenRunModels(repo)
	svc := newGrantService(repo, &mockRuntime{})
	svc.runtime = provisionerWithGrants{&mockRuntime{}, rt}
	return ctx, repo, store, svc
}

// grantedInference returns the inference scopes of the agent's only grant, sorted.
func grantedInference(t *testing.T, store *policyStore) []string {
	t.Helper()
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.grants) != 1 {
		t.Fatalf("the agent holds %d grants, want 1", len(store.grants))
	}
	var scopes []string
	for _, s := range store.grants[0]["scopes"].([]any) {
		if name := s.(string); hasInferenceScope([]string{name}) {
			scopes = append(scopes, name)
		}
	}
	slices.Sort(scopes)
	return scopes
}

func changeModel(ctx context.Context, t *testing.T, svc *AgentTypeService, req UpdateAgentTypeRequest) {
	t.Helper()
	model := "anthropic/opus"
	req.ID, req.ModelID = "at-1", &model
	if _, err := svc.UpdateAgentType(ctx, req); err != nil {
		t.Fatalf("UpdateAgentType: %v", err)
	}
}

var (
	opusOnly      = []string{"inference:anthropic:opus:use", "inference:invoke"}
	opusAndSonnet = []string{"inference:anthropic:opus:use", "inference:anthropic:sonnet:use", "inference:invoke"}
)

// A run keeps the model its session started with, and the grant must allow that model until the run ends.
func TestModelChange_AnOpenRunKeepsItsModelUntilItEnds(t *testing.T) {
	ctx, repo, store, svc := modelChangeAgent(t)

	changeModel(ctx, t, svc, UpdateAgentTypeRequest{})
	if got := grantedInference(t, store); !slices.Equal(got, opusAndSonnet) {
		t.Errorf("with the run open the grant holds %v, want %v", got, opusAndSonnet)
	}

	repo.runs["run-1"].State = RunStateCompleted
	svc.syncGrants(context.Background(), repo)
	if got := grantedInference(t, store); !slices.Equal(got, opusOnly) {
		t.Errorf("after the run ended the grant holds %v, want %v", got, opusOnly)
	}
}

func TestModelChange_WithoutOpenRunsTheOldModelLeavesAtOnce(t *testing.T) {
	ctx, repo, store, svc := modelChangeAgent(t)
	repo.runs["run-1"].State = RunStateFailed

	changeModel(ctx, t, svc, UpdateAgentTypeRequest{})

	if got := grantedInference(t, store); !slices.Equal(got, opusOnly) {
		t.Errorf("the grant holds %v, want %v", got, opusOnly)
	}
}

func TestModelChange_NamedScopesAreKeptAsTheyAre(t *testing.T) {
	ctx, repo, store, svc := modelChangeAgent(t)
	named := []string{"inference:anthropic:haiku:use", "inference:invoke"}

	changeModel(ctx, t, svc, UpdateAgentTypeRequest{GrantScopes: named})
	svc.syncGrants(context.Background(), repo)

	if got := grantedInference(t, store); !slices.Equal(got, named) {
		t.Errorf("the grant holds %v, want the named %v", got, named)
	}
}

// The run records the model its session was started with, also when the session of an earlier attempt won.
func TestStartClaimed_RecordsTheModelOfTheSession(t *testing.T) {
	won := func(model string) []error {
		return []error{&sessionmanager.SessionConflict{Record: sessionmanager.StartRecord{Digest: "d", Model: model}}}
	}
	for _, tc := range []struct {
		name string
		errs []error
		want string
	}{
		{"a new session", nil, "anthropic/sonnet"},
		{"an earlier session won", won("anthropic/haiku"), "anthropic/haiku"},
		{"an earlier session that names no model", won(""), "anthropic/sonnet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, repo, _, sm := schedulerService(t)
			model := "anthropic/sonnet"
			repo.agentTypes["at-1"].ModelID = &model
			scripted := &scriptedSM{mockSMClient: sm, errs: tc.errs}
			f.run.sm = scripted

			run, err := startAndSchedule(startCtx(), f.run, StartRunRequest{AgentTypeID: "at-1"})
			if err != nil {
				t.Fatalf("startAndSchedule: %v", err)
			}

			if scripted.record == nil || scripted.record.Model != model {
				t.Errorf("sent record %+v, want the model %s", scripted.record, model)
			}
			if got := repo.runModels[run.ID]; got != tc.want {
				t.Errorf("recorded model = %q, want %q", got, tc.want)
			}
		})
	}
}
