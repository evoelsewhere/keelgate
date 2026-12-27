package agents

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

type fakeLimits struct {
	limits map[string]*policy.FactoryLimit
	budget error
}

func (f *fakeLimits) FactoryLimit(_ context.Context, _, id string) (*policy.FactoryLimit, error) {
	return f.limits[id], nil
}

func (f *fakeLimits) FactoryAtBudget(context.Context, string, string) error { return f.budget }

func onlyModels(models ...string) *policy.FactoryLimit {
	return &policy.FactoryLimit{Models: models, Internet: policy.InternetAny}
}

// An agent is saved only within the limit of its factory, whoever saves it and whatever they hold.
func TestAgents_StayWithinTheLimitOfTheirFactory(t *testing.T) {
	held := heldScopes{"inference:use", "inference:invoke", "egress:connect", "connection:read"}
	svc, _, _, _ := newTestServiceWithEval(t, allowAllEvaluator{})
	svc.at.SetCallerScopes(held)
	limits := &fakeLimits{limits: map[string]*policy.FactoryLimit{"f-1": onlyModels("anthropic/haiku")}}
	svc.at.SetFactoryLimits(limits)
	ctx := WithCallerBearer(withRunCallerCtx(t.Context(), "t1", "ann"), "token")
	create := func(slug, factory, model string, mode IdentityMode) error {
		_, err := svc.at.CreateAgentType(ctx, CreateAgentTypeRequest{Name: slug, Slug: slug, FactoryID: factory, ModelID: &model, IdentityMode: mode})
		return err
	}
	for name, tc := range map[string]struct {
		factory, model string
		mode           IdentityMode
		want           bool
	}{
		"allowed":       {"f-1", "anthropic/haiku", IdentityModeAutonomous, true},
		"not-allowed":   {"f-1", "anthropic/opus", IdentityModeAutonomous, false},
		"acts-for-one":  {"f-1", "anthropic/opus", IdentityModeDelegated, false},
		"other-factory": {"f-2", "anthropic/opus", IdentityModeAutonomous, true},
		"in-general":    {"general", "anthropic/opus", IdentityModeAutonomous, true},
		"no-factory":    {"", "anthropic/opus", IdentityModeAutonomous, true},
	} {
		if err := create(name, tc.factory, tc.model, tc.mode); (err == nil) != tc.want || (err != nil && !errors.Is(err, policy.ErrFactoryLimit)) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Another service, since the first one still sets up the agents it created.
	svc, repo, _, _ := newTestServiceWithEval(t, allowAllEvaluator{})
	svc.at.SetCallerScopes(held)
	svc.at.SetFactoryLimits(limits)
	seedAgentType(t, repo, AgentType{ID: "a", TenantID: "t1", Slug: "a", FactoryID: "f-1", ModelID: new("anthropic/haiku"), GrantScopes: deriveInferenceScopes("anthropic/haiku"), State: AgentTypeStateActive})
	seedAgentType(t, repo, AgentType{ID: "b", TenantID: "t1", Slug: "b", FactoryID: "f-2", ModelID: new("anthropic/opus"), GrantScopes: deriveInferenceScopes("anthropic/opus"), State: AgentTypeStateActive})
	for name, tc := range map[string]struct {
		req  UpdateAgentTypeRequest
		want bool
	}{
		"another model":    {UpdateAgentTypeRequest{ID: "a", ModelID: new("anthropic/opus")}, false},
		"another text":     {UpdateAgentTypeRequest{ID: "a", Description: new("x")}, true},
		"a move into it":   {UpdateAgentTypeRequest{ID: "b", FactoryID: new("f-1")}, false},
		"a move out of it": {UpdateAgentTypeRequest{ID: "a", FactoryID: new("f-2")}, true},
	} {
		at := *repo.agentTypes[tc.req.ID]
		if _, err := svc.at.UpdateAgentType(ctx, tc.req); (err == nil) != tc.want || (err != nil && !errors.Is(err, policy.ErrFactoryLimit)) {
			t.Errorf("%s: %v", name, err)
		}
		repo.agentTypes[tc.req.ID] = &at
	}
	// An agent that a repository brings names no factory while it is made: its resource names the import.
	limits.limits["imp-1"] = &policy.FactoryLimit{Models: []string{}, Internet: policy.InternetAny}
	imported := AgentType{TenantID: "t1", ResourceUID: declarative.RepositoryUID("imp-1", declarative.KindAgents, "c"), GrantScopes: deriveInferenceScopes("anthropic/opus")}
	declared := withDeclaredWrite(t.Context(), declarative.Item{TenantID: "t1", UID: imported.ResourceUID, Import: &declarative.ImportTerms{Ceiling: []string{"inference:use", "inference:invoke"}}})
	if err := svc.at.checkCeiling(declared, imported, svc.at.scopeResolver()); !errors.Is(err, policy.ErrFactoryLimit) {
		t.Errorf("an imported agent = %v", err)
	}
	if !invalidAgentTypeField(policy.FactoryLimitError([]string{"x"})) {
		t.Error("the refusal is no answer to the request")
	}
}

// A scope that opens a host of a connection is bounded when a person typed it, and not when it follows a connection.
func TestFactoryLimit_TypedConnectorHosts(t *testing.T) {
	limit := &policy.FactoryLimit{Internet: policy.InternetHosts, Hosts: []string{"ok.example.com"}}
	for scope, want := range map[string]string{
		"egress:ok.example.com:connector": "", "egress:far.example.com:connector": "the host far.example.com", "egress:*:connector": "the host *",
	} {
		over, err := overLimit(t.Context(), limit, AgentType{GrantScopes: []string{scope}}, nil)
		if err != nil || strings.Join(over, ", ") != want {
			t.Errorf("%s: over %q, %v, want %q", scope, over, err, want)
		}
	}
	if over := limit.Over([]string{"egress:github.com:connector"}); len(over) != 0 {
		t.Errorf("a host that follows a connection is over: %q", over)
	}
}

// keelgate-triggers holds triggers to a limit whoever may see the factory, and nobody else reads it that way.
func TestFactoryLimitOf_ForTheTriggerService(t *testing.T) {
	s, store := newFactories(t)
	store.limits = map[string]*policy.FactoryLimit{"f-1": onlyModels("anthropic/haiku")}
	c := &Controller{factories: s, logger: logging.NewLoggerWithOutput(nil)}
	mux := api.NewMux(t.Context(), c.logger)
	c.bootFactories(mux)
	for _, tc := range []struct {
		id, name string
		kind     token.PrincipalType
		status   int
		says     string
	}{
		{"f-1", "keelgate-triggers", token.PrincipalTypeSystem, http.StatusOK, "anthropic/haiku"},
		{"gone", "keelgate-triggers", token.PrincipalTypeSystem, http.StatusOK, `{"limit":null}`},
		{"f-1", "egress-gateway", token.PrincipalTypeSystem, http.StatusForbidden, ""},
		{"f-1", "keelgate-triggers", token.PrincipalTypeAgent, http.StatusForbidden, ""},
	} {
		w := httptest.NewRecorder()
		ctx := token.WithClaims(t.Context(), principalClaims(tc.kind, tc.name))
		mux.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/internal/factories/"+tc.id+"/limit?tenant=t1", http.NoBody))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.says) {
			t.Errorf("%s as %s: %d %s", tc.id, tc.name, w.Code, w.Body)
		}
	}
}

// A run starts, and goes on with a message, only while its agent is within the limit and the factory below its budget.
func TestRuns_StayWithinTheLimitOfTheirFactory(t *testing.T) {
	over, spent := onlyModels("anthropic/haiku"), &FactoryBudgetError{LimitUSD: 50}
	for name, tc := range map[string]struct {
		factory string
		limits  *fakeLimits
		model   string
		want    bool
	}{
		"no limit":              {"f-1", &fakeLimits{}, "", true},
		"over the limit":        {"f-1", &fakeLimits{limits: map[string]*policy.FactoryLimit{"f-1": over}}, "", false},
		"within the limit":      {"f-1", &fakeLimits{limits: map[string]*policy.FactoryLimit{"f-1": onlyModels("anthropic/opus")}}, "", true},
		"a model beside it":     {"f-1", &fakeLimits{limits: map[string]*policy.FactoryLimit{"f-1": onlyModels("anthropic/opus")}}, "openai/big", false},
		"the month is spent":    {"f-1", &fakeLimits{budget: spent}, "", false},
		"spent, and in General": {"", &fakeLimits{budget: spent}, "", true},
		"over, and in another":  {"f-2", &fakeLimits{limits: map[string]*policy.FactoryLimit{"f-1": over}}, "", true},
	} {
		svc, _, _, _ := newTestServiceWithEval(t, allowAllEvaluator{})
		svc.run.SetFactoryLimits(tc.limits)
		err := svc.run.checkFactoryLimits(t.Context(), AgentType{TenantID: "t1", FactoryID: tc.factory, GrantScopes: deriveInferenceScopes("anthropic/opus")}, tc.model)
		if (err == nil) != tc.want || (err != nil && !atFactoryLimit(err)) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil {
			if refusal := startRunRequestError(err); refusal == nil || refusal.StatusCode != http.StatusConflict {
				t.Errorf("%s: answered as %+v", name, refusal)
			}
		}
	}
	svc, repo, _, _ := newTestServiceWithEval(t, allowAllEvaluator{})
	seedAutonomousRun(t, repo, "run-1", "ann", RunStateIdle)
	repo.agentTypes["at-auto"].FactoryID = "f-1"
	svc.run.SetFactoryLimits(&fakeLimits{budget: spent})
	ctx := withRunCallerCtx(t.Context(), "t1", "ann")
	if err := svc.run.SendMessage(ctx, "run-1", SendMessageRequest{Content: "go on"}); !atFactoryLimit(err) {
		t.Errorf("a message = %v", err)
	}
	if _, err := svc.run.StartRun(ctx, StartRunRequest{AgentTypeID: "at-auto", InitialMessage: "go"}); !atFactoryLimit(err) || len(repo.runs) != 1 {
		t.Errorf("a start = %v, %d runs", err, len(repo.runs))
	}
}

// The runs of evals are held to the limit of the factory of the agent that they try, whose hidden agent is in none.
func TestEvals_StayWithinTheLimitOfTheFactory(t *testing.T) {
	spent, haiku := &FactoryBudgetError{LimitUSD: 50}, map[string]*policy.FactoryLimit{"f-1": onlyModels("anthropic/haiku")}
	for name, tc := range map[string]struct {
		limits *fakeLimits
		grader string
		want   error
	}{
		"no limit":                {&fakeLimits{}, "openai/judge", nil},
		"within the limit":        {&fakeLimits{limits: haiku}, "", nil},
		"the month is spent":      {&fakeLimits{budget: spent}, "", spent},
		"a judge not allowed":     {&fakeLimits{limits: haiku}, "openai/judge", policy.ErrFactoryLimit},
		"a judge that is allowed": {&fakeLimits{limits: haiku}, "anthropic/haiku", nil},
	} {
		svc, repo, _, _ := newTestServiceWithEval(t, allowAllEvaluator{})
		svc.run.SetFactoryLimits(tc.limits)
		svc.at.SetFactoryLimits(tc.limits)
		svc.at.SetCallerScopes(heldScopes{"inference:use"})
		svc.run.SetChecks(&memoryChecks{repo: repo, checks: map[string]*storedCheck{}}, &checkExec{})
		parent := AgentType{ID: "at-1", TenantID: "t1", Slug: "bot", FactoryID: "f-1"}
		seedAgentType(t, repo, parent)
		hidden := seedAgentType(t, repo, AgentType{ID: "at-try", TenantID: "t1", Slug: "trial-bot", TrialOf: "at-1", GrantScopes: deriveInferenceScopes("anthropic/haiku")})
		err := svc.run.startEvalRun(t.Context(), evalRun{id: "run-1", agent: hidden, message: "x", command: trialCommand, purpose: checkTrial, graderModel: tc.grader})
		if _, started := repo.runs["run-1"]; !errors.Is(err, tc.want) || started != (tc.want == nil) {
			t.Errorf("%s: a run of a trial = %v, started %t", name, err, started)
		}
		b := newEvalBench(t, "a")
		b.trial.State = TrialDone
		trial := EvalTrial{GraderModel: tc.grader}
		err = (&EvalService{store: oneTrial{b}, types: svc.at, runs: svc.run}).prepareTrial(withRunCallerCtx(t.Context(), "t1", "ann"), parent, &trial)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: a comparison = %v", name, err)
		}
		if tc.want == nil {
			continue
		}
		w := httptest.NewRecorder()
		(&Controller{logger: logging.NewLoggerWithOutput(nil)}).evalAnswer(t.Context(), w, http.StatusCreated, nil, err)
		if w.Code >= http.StatusInternalServerError || !strings.Contains(w.Body.String(), "factory") {
			t.Errorf("%s: answered with %d %s", name, w.Code, w.Body)
		}
	}
}

// oneTrial is a store of evals with the cases of a bench and no comparison before.
type oneTrial struct{ *evalBench }

func (oneTrial) EvalTrials(context.Context, string, string, int) ([]EvalTrial, error) {
	return nil, nil
}

type agentsOfTenant []AgentType

func (l agentsOfTenant) ListAgentTypes(context.Context, string) ([]AgentType, error) { return l, nil }

// A limit that would stop agents is refused with their names, until the person agrees.
func TestFactories_SetLimit(t *testing.T) {
	uses := func(id, factory, model string) AgentType {
		return AgentType{ID: id, Slug: id, Name: strings.ToUpper(id), TenantID: "t1", FactoryID: factory, GrantScopes: deriveInferenceScopes(model)}
	}
	s, store := newFactories(t, "factories:f-1:manage")
	store.cost = 12.5
	s.SetLimitedAgents(agentsOfTenant{uses("helper", "f-1", "anthropic/opus"), uses("small", "f-1", "anthropic/haiku"), uses("free", "", "anthropic/opus"), uses("other", "imp-1", "anthropic/opus")}, nil)
	c := &Controller{factories: s, logger: logging.NewLoggerWithOutput(nil)}
	mux := api.NewMux(t.Context(), c.logger)
	c.bootFactories(mux)
	do := func(method, id, body string) (int, string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(patCtx("t1"), method, "/api/v1/factories/"+id+"/limit", strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	narrow := `"limit":{"models":["anthropic/haiku"],"internet":"any","monthly_usd":50}`
	for _, step := range []struct {
		method, id, body string
		status           int
		says             []string
	}{
		{"GET", "f-1", "", 200, []string{`"limit":null`, `"month_usd":12.5`, `"stopped":[]`}},
		{"PUT", "f-1", "{" + narrow + "}", 409, []string{`"stops_agents"`, `"slug":"helper"`, `"the model anthropic/opus"`}},
		{"GET", "f-1", "", 200, []string{`"limit":null`}},
		{"PUT", "f-1", "{" + narrow + `,"stop_agents":true}`, 200, []string{`"slug":"helper"`, `"monthly_usd":50`}},
		{"GET", "f-1", "", 200, []string{`"slug":"helper"`, `"connections":null`}},
		{"PUT", "f-1", `{"limit":{"internet":"any"}}`, 200, []string{`"limit":null`}}, // It bounds nothing.
		{"PUT", "f-1", `{"limit":{"models":["opus"]}}`, 400, []string{"family/name"}},
		{"PUT", "imp-1", "{" + narrow + "}", 403, nil}, // The caller does not manage that one.
		{"PUT", "general", "{" + narrow + "}", 403, nil},
		{"PUT", "gone", "{" + narrow + "}", 403, nil},
	} {
		status, body := do(step.method, step.id, step.body)
		if status != step.status || slices.ContainsFunc(step.says, func(s string) bool { return !strings.Contains(body, s) }) {
			t.Errorf("%s %s %s = %d %s", step.method, step.id, step.body, status, body)
		}
		if strings.Contains(body, `"slug":"small"`) || strings.Contains(body, `"slug":"other"`) || strings.Contains(body, `"slug":"free"`) {
			t.Errorf("%s %s names an agent that is within the limit: %s", step.method, step.id, body)
		}
	}
	s.authz = NewAuthz(coversEvaluator{granted: []string{"agents:types:read", "agents:types:write"}})
	if status, body := do("PUT", "general", "{"+narrow+"}"); status != 409 {
		t.Errorf("General = %d %s", status, body)
	}
	if status, body := do("PUT", "imp-1", "{"+narrow+`,"stop_agents":true}`); status != 200 || !strings.Contains(body, `"slug":"other"`) {
		t.Errorf("a factory from a repository = %d %s", status, body)
	}
}

// Who may write agents of one mode alone does not take away what bounds those of the other.
func TestFactories_SetLimitTakesTheManager(t *testing.T) {
	for scope, want := range map[string]error{"agents:types:delegated:write": ErrIdentityModeWriteForbidden, "agents:types:write": nil, "factories:f-1:manage": nil} {
		s, _ := newFactories(t, scope)
		s.SetLimitedAgents(agentsOfTenant{}, nil)
		if _, err := s.SetLimit(patCtx("t1"), "t1", "f-1", "bob", FactoryLimitWrite{}); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", scope, err, want)
		}
	}
}

func TestImports_PassTheLimitOn(t *testing.T) {
	h := newImports(t)
	h.store.limit = onlyModels("anthropic/haiku")
	h.create(t, false)
	for kind, a := range h.kinds {
		if a.terms == nil || a.terms.Limit != h.store.limit {
			t.Errorf("%s applied under %+v", kind, a.terms)
		}
	}
}
