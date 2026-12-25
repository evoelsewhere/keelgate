package agents

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

const (
	agentModel  = "anthropic/sonnet"
	chosenModel = "anthropic/opus"
	chosenScope = "inference:anthropic:opus:use"
)

// runChooserScopes let a person start runs and use the chosen model.
var runChooserScopes = []string{"agents:runs:write", "agents:runs:read", "inference:invoke", chosenScope}

// modelGrants records, for each grant write, the scopes the grant would hold.
type modelGrants struct {
	*mockRuntime
	repo *mockRepository
	err  error

	mu     sync.Mutex
	writes [][]string
	queued []int
}

func (g *modelGrants) EnsureAgentGrant(ctx context.Context, at AgentType) error {
	if g.err != nil {
		return g.err
	}
	scopes, err := (&grantManager{openRuns: g.repo}).desiredScopes(ctx, at)
	if err != nil {
		return err
	}
	g.repo.mu.Lock()
	queued := len(g.repo.queued)
	g.repo.mu.Unlock()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.writes, g.queued = append(g.writes, scopes), append(g.queued, queued)
	return nil
}

// holdsChosen reports whether the last grant written holds the chosen model.
func (g *modelGrants) holdsChosen(t *testing.T) bool {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.writes) == 0 {
		t.Fatal("no grant was written")
	}
	return slices.Contains(g.writes[len(g.writes)-1], chosenScope)
}

func (g *modelGrants) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.writes)
}

// runModelFixture is a run service with the agent at-1, which runs agentModel at a high effort.
func runModelFixture(t *testing.T, scopes ...string) (*testServiceFacade, *mockRepository, *modelGrants, *mockSMClient) {
	t.Helper()
	f, repo, rt, sm := newTestServiceWithEval(t, coversEvaluator{granted: scopes})
	model := agentModel
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t1", Slug: "bot", MaxConcurrentRuns: 5,
		ModelID: &model, ReasoningEffort: effort.High, GrantScopes: deriveInferenceScopes(model)})
	grants := &modelGrants{mockRuntime: rt, repo: repo}
	f.run.runtime = grants
	return f, repo, grants, sm
}

func chooseModel() StartRunRequest { return StartRunRequest{AgentTypeID: "at-1", ModelID: chosenModel} }

func TestStartRun_ModelChoiceRefused(t *testing.T) {
	human := startCtx()
	caller := func(pt token.PrincipalType, sub string) context.Context {
		return withPrincipalCtx(context.Background(), "t1", pt, sub)
	}
	byTrigger := chooseModel()
	byTrigger.TriggerID = "trig-1"
	effortByTrigger := StartRunRequest{AgentTypeID: "at-1", ReasoningEffort: effort.Low, TriggerID: "trig-1"}
	for _, tc := range []struct {
		name  string
		ctx   context.Context
		req   StartRunRequest
		setup func(*AgentType)
		held  []string
		want  error
	}{
		{name: "caller without the model's scope", ctx: human, req: chooseModel(), held: []string{"agents:runs:write", "inference:invoke"}, want: ErrRunModelNotHeld},
		{name: "caller without invoke", ctx: human, req: chooseModel(), held: []string{"agents:runs:write", chosenScope}, want: ErrRunModelNotHeld},
		{name: "service", ctx: caller(token.PrincipalTypeService, "svc:slack"), req: chooseModel(), want: ErrRunChoiceRefused},
		{name: "agent", ctx: caller(token.PrincipalTypeAgent, "agent:t1/bot"), req: chooseModel(), want: ErrRunChoiceRefused},
		{name: "agent with an effort", ctx: caller(token.PrincipalTypeAgent, "agent:t1/bot"), req: StartRunRequest{AgentTypeID: "at-1", ReasoningEffort: effort.Low}, want: ErrRunChoiceRefused},
		{name: "trigger", ctx: caller(token.PrincipalTypeService, "trigger:trig-1"), req: byTrigger, want: ErrRunChoiceRefused},
		{name: "trigger with an effort", ctx: caller(token.PrincipalTypeService, "trigger:trig-1"), req: effortByTrigger, want: ErrRunChoiceRefused},
		{name: "fixed agent", ctx: human, req: chooseModel(), setup: func(at *AgentType) { at.RunModelChoice = RunModelFixed }, want: ErrRunModelFixed},
		{name: "fixed agent with an effort", ctx: human, req: StartRunRequest{AgentTypeID: "at-1", ReasoningEffort: effort.Low},
			setup: func(at *AgentType) { at.RunModelChoice = RunModelFixed }, want: ErrRunModelFixed},
		{name: "scopes set by hand", ctx: human, req: chooseModel(),
			setup: func(at *AgentType) { at.GrantScopes = []string{"inference:invoke", "inference:anthropic:use"} }, want: ErrRunModelFixed},
		{name: "no family", ctx: human, req: StartRunRequest{AgentTypeID: "at-1", ModelID: "opus"}, want: ErrRunModelInvalid},
		{name: "three parts", ctx: human, req: StartRunRequest{AgentTypeID: "at-1", ModelID: "a/b/c"}, want: ErrRunModelInvalid},
		{name: "a star", ctx: human, req: StartRunRequest{AgentTypeID: "at-1", ModelID: "anthropic/*"}, want: ErrRunModelInvalid},
		{name: "unknown effort", ctx: human, req: StartRunRequest{AgentTypeID: "at-1", ReasoningEffort: "minimal"}, want: ErrInvalidReasoningEffort},
	} {
		t.Run(tc.name, func(t *testing.T) {
			held := tc.held
			if held == nil {
				held = runChooserScopes
			}
			f, repo, grants, _ := runModelFixture(t, held...)
			if tc.setup != nil {
				tc.setup(repo.agentTypes["at-1"])
			}
			if _, err := f.run.StartRun(tc.ctx, tc.req); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(repo.runs) != 0 || grants.count() != 0 {
				t.Errorf("runs = %d, grant writes = %d; a refused start leaves nothing", len(repo.runs), grants.count())
			}
		})
	}
}

// A model equal to the agent's own is no choice, so every caller may send it.
func TestStartRun_OwnModelIsNoChoice(t *testing.T) {
	f, repo, grants, _ := runModelFixture(t, "agents:runs:write")
	repo.agentTypes["at-1"].RunModelChoice = RunModelFixed
	ctx := withPrincipalCtx(context.Background(), "t1", token.PrincipalTypeService, "svc:slack")

	run, err := f.run.StartRun(ctx, StartRunRequest{AgentTypeID: "at-1", ModelID: agentModel})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if run.ModelChosen || run.ModelID != "" || grants.count() != 0 {
		t.Errorf("chosen = %v, model = %q, grant writes = %d; want no choice", run.ModelChosen, run.ModelID, grants.count())
	}
}

func TestStartRun_ChosenModelAndEffort(t *testing.T) {
	for _, tc := range []struct {
		name       string
		req        StartRunRequest
		wantModel  string
		wantEffort effort.Level
		wantChosen bool
		wantGrant  bool
	}{
		{name: "neither", req: StartRunRequest{AgentTypeID: "at-1"}, wantModel: agentModel, wantEffort: effort.High},
		{name: "model without effort", req: chooseModel(), wantModel: chosenModel, wantChosen: true, wantGrant: true},
		{name: "model with effort", req: StartRunRequest{AgentTypeID: "at-1", ModelID: chosenModel, ReasoningEffort: effort.Max},
			wantModel: chosenModel, wantEffort: effort.Max, wantChosen: true, wantGrant: true},
		{name: "effort without model", req: StartRunRequest{AgentTypeID: "at-1", ReasoningEffort: effort.Low},
			wantModel: agentModel, wantEffort: effort.Low, wantChosen: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, repo, grants, sm := runModelFixture(t, runChooserScopes...)
			run, err := startAndSchedule(startCtx(), f.run, tc.req)
			if err != nil {
				t.Fatalf("start: %v", err)
			}
			if len(sm.sessions) != 1 {
				t.Fatalf("sessions = %d, want 1", len(sm.sessions))
			}
			req := sm.sessions[0]
			if req.Model != tc.wantModel || req.ReasoningEffort != string(tc.wantEffort) || req.Record.Model != tc.wantModel {
				t.Errorf("session model, effort = %q, %q; want %q, %q", req.Model, req.ReasoningEffort, tc.wantModel, tc.wantEffort)
			}
			if run.ModelID != tc.wantModel || run.ReasoningEffort != tc.wantEffort || run.ModelChosen != tc.wantChosen {
				t.Errorf("run model, effort, chosen = %q, %q, %v; want %q, %q, %v",
					run.ModelID, run.ReasoningEffort, run.ModelChosen, tc.wantModel, tc.wantEffort, tc.wantChosen)
			}
			if at := repo.agentTypes["at-1"]; at.model() != agentModel || at.ReasoningEffort != effort.High {
				t.Errorf("the run's settings were saved on the agent: %q, %q", at.model(), at.ReasoningEffort)
			}
			if tc.wantGrant != (grants.count() > 0) {
				t.Fatalf("grant writes = %d, want a write: %v", grants.count(), tc.wantGrant)
			}
			if tc.wantGrant && (grants.queued[0] != 0 || !grants.holdsChosen(t)) {
				t.Errorf("the first grant write must hold the model and come before the run is queued: queued = %d", grants.queued[0])
			}
		})
	}
}

// The digest is that of a run of an agent that has the chosen model.
func TestStartRun_DigestUsesTheChosenModel(t *testing.T) {
	f, repo, _, _ := runModelFixture(t, runChooserScopes...)
	repo.agentTypes["at-1"].ReasoningEffort = ""
	digest := func(req StartRunRequest) string {
		t.Helper()
		run, err := startAndSchedule(startCtx(), f.run, req)
		if err != nil || run.AgentConfig == nil {
			t.Fatalf("start: %v", err)
		}
		return *run.AgentConfig
	}
	own := digest(StartRunRequest{AgentTypeID: "at-1"})
	chosen := digest(chooseModel())
	model := chosenModel
	repo.agentTypes["at-1"].ModelID = &model
	if after := digest(StartRunRequest{AgentTypeID: "at-1"}); chosen == own || chosen != after {
		t.Errorf("digests: own %s, chosen %s, agent on that model %s", own, chosen, after)
	}
}

func TestStartRun_FailedGrantFailsTheStart(t *testing.T) {
	f, repo, grants, _ := runModelFixture(t, runChooserScopes...)
	grants.err = errors.New("policy service down")

	if _, err := f.run.StartRun(startCtx(), chooseModel()); !errors.Is(err, ErrRunModelGrant) {
		t.Fatalf("err = %v, want ErrRunModelGrant", err)
	}
	if len(repo.queued) != 0 {
		t.Errorf("queued = %v, want none", repo.queued)
	}
	for _, r := range repo.runs {
		if r.State != RunStateFailed {
			t.Errorf("run state = %s, want failed", r.State)
		}
	}
}

// A start that fails after its grant was written takes the model out again.
func TestStartRun_FailedQueueNarrowsTheGrant(t *testing.T) {
	f, _, grants, _ := runModelFixture(t, runChooserScopes...)
	f.run.queue = &failQueueOnce{runQueue: f.run.queue}

	if _, err := f.run.StartRun(startCtx(), chooseModel()); err == nil {
		t.Fatal("want the queue error")
	}
	if grants.count() != 2 || grants.holdsChosen(t) {
		t.Errorf("grant writes = %d; the last must not hold the model", grants.count())
	}
}

// Every way a run ends writes the grant again, which keeps the model while another open run uses it.
func TestRunEnd_NarrowsTheGrant(t *testing.T) {
	ends := map[string]func(t *testing.T, f *testServiceFacade, run *Run){
		"session reports the end": func(t *testing.T, f *testServiceFacade, run *Run) {
			if err := f.run.TransitionRunState(context.Background(), run.ID, RunStateActive, RunStateCompleted); err != nil {
				t.Fatal(err)
			}
		},
		"terminated": func(t *testing.T, f *testServiceFacade, run *Run) {
			if err := f.run.TerminateRun(startCtx(), run.ID); err != nil {
				t.Fatal(err)
			}
		},
		"reaped": func(t *testing.T, f *testServiceFacade, run *Run) {
			repo := f.run.repo.(*mockRepository)
			repo.mu.Lock()
			repo.runs[run.ID].State = RunStateFailed
			ended := *repo.runs[run.ID]
			repo.mu.Unlock()
			f.run.settleReaped(context.Background(), "reaped", []Run{ended}, runFailure{code: "code"}, "message")
		},
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			f, _, grants, _ := runModelFixture(t, runChooserScopes...)
			var runs []*Run
			for range 2 {
				run, err := startAndSchedule(startCtx(), f.run, chooseModel())
				if err != nil || run.State != RunStateActive {
					t.Fatalf("start: %v, %v", run, err)
				}
				runs = append(runs, run)
			}
			writes := grants.count()
			end(t, f, runs[0])
			if grants.count() == writes || !grants.holdsChosen(t) {
				t.Errorf("after the first run: writes = %d, want one more that keeps the model", grants.count()-writes)
			}
			end(t, f, runs[1])
			if grants.holdsChosen(t) {
				t.Error("after the last run the grant still holds the model")
			}
		})
	}
}

func TestHandleStartRun_ModelChoiceAnswers(t *testing.T) {
	for _, tc := range []struct {
		name     string
		held     []string
		setup    func(*AgentType)
		grantErr error
		status   int
		message  string
	}{
		{name: "started", held: runChooserScopes, status: http.StatusCreated, message: `"model_chosen":true`},
		{name: "scope not held", held: []string{"agents:runs:write", "inference:invoke"}, status: http.StatusForbidden, message: chosenScope},
		{name: "fixed", held: runChooserScopes, setup: func(at *AgentType) { at.RunModelChoice = RunModelFixed }, status: http.StatusBadRequest, message: "run_model_choice is fixed"},
		{name: "grant not written", held: runChooserScopes, grantErr: errors.New("down"), status: http.StatusInternalServerError, message: "the run was not started"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, repo, rt, _ := newTestControllerWithEval(t, coversEvaluator{granted: tc.held})
			model := agentModel
			seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t1", Slug: "bot", MaxConcurrentRuns: 5,
				ModelID: &model, GrantScopes: deriveInferenceScopes(model)})
			if tc.setup != nil {
				tc.setup(repo.agentTypes["at-1"])
			}
			rt.ensureAgentGrantErr = tc.grantErr
			raw, err := json.Marshal(chooseModel())
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(raw))).WithContext(startCtx())
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			c.handleStartRun(w, req)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.message) {
				t.Errorf("answer = %d %s, want %d with %q", w.Code, w.Body, tc.status, tc.message)
			}
		})
	}
}

// An agent allows the choice unless it says fixed, on create and on update.
func TestAgentRunModelChoice(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot", MaxConcurrentRuns: 5})
	ctx := context.Background()

	bad := RunModelChoice("never")
	if _, err := svc.UpdateAgentType(ctx, UpdateAgentTypeRequest{ID: "at-1", RunModelChoice: &bad}); !errors.Is(err, ErrInvalidRunModelChoice) || !invalidAgentTypeField(err) {
		t.Errorf("update to %q: err = %v", bad, err)
	}
	if _, err := svc.CreateAgentType(ctx, CreateAgentTypeRequest{TenantID: "t-1", Name: "x", Slug: "x-bot", RunModelChoice: bad}); !errors.Is(err, ErrInvalidRunModelChoice) {
		t.Errorf("create with %q: err = %v", bad, err)
	}
	fixed := RunModelFixed
	if at, err := svc.UpdateAgentType(ctx, UpdateAgentTypeRequest{ID: "at-1", RunModelChoice: &fixed}); err != nil || at.RunModelChoice != RunModelFixed {
		t.Errorf("update to fixed: %v, %v", at, err)
	}
	if at, err := svc.UpdateAgentType(ctx, UpdateAgentTypeRequest{ID: "at-1"}); err != nil || at.RunModelChoice != RunModelFixed {
		t.Errorf("update without the field: %v, %v", at, err)
	}
	unset := RunModelChoice("")
	if at, err := svc.UpdateAgentType(ctx, UpdateAgentTypeRequest{ID: "at-1", RunModelChoice: &unset}); err != nil || at.RunModelChoice != RunModelAllowed {
		t.Errorf("update to empty: %v, %v; want allowed", at, err)
	}
	if at, err := svc.CreateAgentType(ctx, CreateAgentTypeRequest{TenantID: "t-1", Name: "y", Slug: "y-bot"}); err != nil || at.RunModelChoice != RunModelAllowed {
		t.Errorf("create without the field: %v, %v", at, err)
	}
}
