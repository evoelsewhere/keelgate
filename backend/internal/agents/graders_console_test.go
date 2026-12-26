package agents

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	inference "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// memGraders adds the writes of the console to the applier's fake store.
type memGraders struct{ *fakeGraderStore }

func (m memGraders) InsertConsoleGrader(ctx context.Context, g Grader, spec []byte) (*Grader, error) {
	if _, ok := m.graders[g.Name]; ok {
		return nil, ErrGraderNameHeld
	}
	g.Origin, g.Version = originConsole, 1
	return m.PutGrader(ctx, g, spec)
}

func (m memGraders) UpdateConsoleGrader(ctx context.Context, g Grader, spec []byte) (*Grader, error) {
	if m.graders[g.Name].Version != g.Version {
		return nil, errGraderVersion
	}
	g.Version++
	return m.PutGrader(ctx, g, spec)
}

func (m memGraders) DeleteConsoleGrader(ctx context.Context, tenantID, name string) error {
	return m.DeleteGrader(ctx, tenantID, name)
}

func (m memGraders) graderTenants(context.Context) ([]string, error) {
	return []string{applierTenant}, nil
}

func (m memGraders) graderVersionSpec(_ context.Context, version string) ([]byte, error) {
	return m.versions[version], nil
}

// grantFake is the tenant's grading grant.
type grantFake struct {
	scopes []string
	sets   int
	// fail fails the set of this number, counted from 1.
	fail int
}

func (g *grantFake) Ensure(_ context.Context, _ string, scopes []string) error {
	g.sets++
	if g.sets == g.fail {
		return errors.New("policy service down")
	}
	g.scopes = slices.Sorted(slices.Values(scopes))
	return nil
}

// modelsFake lists the models of each capability.
type modelsFake map[string][]string

func (m modelsFake) ModelsByCapability(_ context.Context, _, capability string) ([]inference.DecisionModel, error) {
	var out []inference.DecisionModel
	for _, id := range m[capability] {
		out = append(out, inference.DecisionModel{ID: id, DisplayName: id})
	}
	return out, nil
}

// denyModels allows everything but the use of the models of a family named "secret".
type denyModels struct{ allowAllEvaluator }

func (denyModels) Check(_ context.Context, in policy.CheckInput) (policy.Result, error) {
	denied := in.ResourceType == "inference" && len(in.PathSegments) > 0 && in.PathSegments[0] == "secret"
	return policy.Result{Allow: !denied}, nil
}

type tenantList []string

func (l tenantList) TenantIDs() []string { return l }

type graderAPI struct {
	t       *testing.T
	store   memGraders
	grant   *grantFake
	service *ConsoleGraders
	locked  authoringOn
	mux     *api.Mux
}

func newGraderAPI(t *testing.T) *graderAPI {
	t.Helper()
	logger := logging.NewLoggerWithOutput(io.Discard)
	repo := newMockRepository()
	// A delegated agent's ceiling covers only its egress, and a declared agent can have Graders of the console.
	at := AgentType{ID: "agent-1", TenantID: applierTenant, Slug: "reviewer", IdentityMode: IdentityModeDelegated,
		State: AgentTypeStateActive, Source: declarative.SourceDeclared}
	if err := repo.CreateAgentType(t.Context(), at); err != nil {
		t.Fatal(err)
	}
	a := &graderAPI{t: t, store: memGraders{newFakeGraderStore()}, grant: &grantFake{}, locked: authoringOn{}}
	authz := NewAuthz(denyModels{})
	agentTypes := NewAgentTypeService(repo, repo, &mockRuntime{}, authz, NewPubSub(), a.locked, AgentTypeServiceConfig{}, logger)
	a.service = NewConsoleGraders(agentTypes, a.store, a.grant, modelsFake{
		inference.CapabilityDecision: {"typesafe/jev-1", "typesafe/jev-2", "secret/jev"},
		inference.CapabilityChat:     {"acme/chat", "typesafe/jev-2"},
	}, authz, logger)
	c := &Controller{logger: logger}
	c.SetConsoleGraders(a.service)
	a.mux = api.NewMux(t.Context(), logger)
	c.bootGraderWrites(a.mux)
	return a
}

func (a *graderAPI) call(tenant, method, path, body string) (int, map[string]any) {
	a.t.Helper()
	claims := &token.PlatformClaims{Keelgate: token.KeelgateClaims{TenantID: tenant, PrincipalType: token.PrincipalTypeHuman}}
	claims.Subject = "person-1"
	w := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(token.WithClaims(a.t.Context(), claims), method, "/api/v1/agent-types/agent-1"+path, strings.NewReader(body))
	a.mux.ServeHTTP(w, req)
	var out map[string]any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			a.t.Fatalf("decode %s: %v", w.Body, err)
		}
	}
	return w.Code, out
}

func graderJSON(model, question string, revision int) string {
	b, _ := json.Marshal(GraderBody{
		Name: "reviews", Description: "Checks reviews.", Model: model, Version: int64(revision),
		Questions: []GraderQuestionBody{{Name: "posted", Type: "boolean", Question: question, Expect: new(true), Accept: []string{}}},
	})
	return string(b)
}

const (
	jev1Scope = "inference:typesafe:jev-1:use"
	jev2Scope = "inference:typesafe:jev-2:use"
)

func TestConsoleGraders_CreateReplaceDelete(t *testing.T) {
	a := newGraderAPI(t)
	status, body := a.call(applierTenant, http.MethodPost, "/graders", graderJSON("typesafe/jev-1", "Was a review posted?", 0))
	if status != http.StatusCreated || body["revision"] != float64(1) || body["origin"] != "console" || body["version"] == "" {
		t.Fatalf("create = %d %v", status, body)
	}
	if !slices.Equal(a.grant.scopes, []string{jev1Scope}) || a.grant.sets != 2 {
		t.Errorf("grant = %v after %d sets, want one widening and one narrowing", a.grant.scopes, a.grant.sets)
	}
	status, body = a.call(applierTenant, http.MethodPut, "/graders/reviews", graderJSON("typesafe/jev-2", "Was a review posted?", 1))
	if status != http.StatusOK || body["revision"] != float64(2) || !slices.Equal(a.grant.scopes, []string{jev2Scope}) {
		t.Fatalf("replace = %d %v, grant %v", status, body, a.grant.scopes)
	}
	// The second person's save is refused, and writes nothing.
	status, body = a.call(applierTenant, http.MethodPut, "/graders/reviews", graderJSON("typesafe/jev-1", "Other?", 1))
	if status != http.StatusConflict || body["code"] != "conflict" || a.store.graders["reviews"].Version != 2 {
		t.Errorf("stale replace = %d %v", status, body)
	}
	if status, _ = a.call("other", http.MethodDelete, "/graders/reviews", ""); status != http.StatusNotFound {
		t.Errorf("another tenant's delete = %d", status)
	}
	if status, _ = a.call(applierTenant, http.MethodDelete, "/graders/reviews", ""); status != http.StatusNoContent || len(a.grant.scopes) != 0 {
		t.Errorf("delete = %d, grant %v", status, a.grant.scopes)
	}
}

func TestConsoleGraders_Refusals(t *testing.T) {
	a := newGraderAPI(t)
	for _, tc := range []struct {
		name, body, code string
		status           int
	}{
		{"model without the use", graderJSON("secret/jev", "q", 0), errCodeModelForbidden, 403},
		{"model that cannot grade", graderJSON("typesafe/embedding", "q", 0), errCodeModelCannotGrade, 422},
		{"empty question", graderJSON("typesafe/jev-1", "", 0), errCodeInvalidGrader, 422},
	} {
		status, body := a.call(applierTenant, http.MethodPost, "/graders", tc.body)
		if status != tc.status || body["code"] != tc.code || len(a.store.graders) != 0 || a.grant.sets != 0 {
			t.Errorf("%s = %d %v", tc.name, status, body)
		}
	}
	_, body := a.call(applierTenant, http.MethodPost, "/graders", graderJSON("typesafe/jev-1", "", 0))
	raw, _ := json.Marshal(body["details"])
	if want := `{"errors":[{"field":"question","message":"must not be empty","name":"posted","question":0}]}`; string(raw) != want {
		t.Errorf("details = %s, want %s", raw, want)
	}

	scale := GraderBody{Name: "s", Description: "d", Model: "typesafe/jev-1", Questions: []GraderQuestionBody{{
		Name: "findings", Type: "scale", Question: "How many?", Accept: []string{"some"},
		Levels: []AnswerOption{{Name: "none-found", Description: "a"}, {Name: "some", Description: "b"}},
	}}}
	b, _ := json.Marshal(scale)
	_, body = a.call(applierTenant, http.MethodPost, "/graders", string(b))
	raw, _ = json.Marshal(body["details"])
	if !strings.Contains(string(raw), `"field":"skip_on"`) || !strings.Contains(string(raw), `"question":0`) {
		t.Errorf("rule of the service = %s", raw)
	}

	a.locked[applierTenant] = true
	status, body := a.call(applierTenant, http.MethodPost, "/graders", graderJSON("typesafe/jev-1", "q", 0))
	if status != http.StatusForbidden || body["code"] != "api_authoring_disabled" {
		t.Errorf("locked tenant = %d %v", status, body)
	}
}

func TestConsoleGraders_Models(t *testing.T) {
	a := newGraderAPI(t)
	status, body := a.call(applierTenant, http.MethodGet, "/grader-models", "")
	raw, _ := json.Marshal(body["models"])
	want := `[{"display_name":"typesafe/jev-1","kind":"decision","model":"typesafe/jev-1"},` +
		`{"display_name":"typesafe/jev-2","kind":"decision","model":"typesafe/jev-2"},` +
		`{"display_name":"secret/jev","kind":"decision","model":"secret/jev"},` +
		`{"display_name":"acme/chat","kind":"chat","model":"acme/chat"}]`
	if status != http.StatusOK || string(raw) != want {
		t.Errorf("models = %d %s, want %s", status, raw, want)
	}
}

// A Grader of a chat model is created, replaced and granted like one of a decision model.
func TestConsoleGraders_ChatModel(t *testing.T) {
	a := newGraderAPI(t)
	status, body := a.call(applierTenant, http.MethodPost, "/graders", graderJSON("acme/chat", "Was a review posted?", 0))
	if status != http.StatusCreated || body["model"] != "acme/chat" || !slices.Equal(a.grant.scopes, []string{"inference:acme:chat:use"}) {
		t.Fatalf("create = %d %v, grant %v", status, body, a.grant.scopes)
	}
	if status, body = a.call(applierTenant, http.MethodPut, "/graders/reviews", graderJSON("typesafe/jev-1", "Was a review posted?", 1)); status != http.StatusOK {
		t.Fatalf("replace with a decision model = %d %v", status, body)
	}
	status, body = a.call(applierTenant, http.MethodPut, "/graders/reviews", graderJSON("acme/chat", "Was a review posted?", 2))
	if status != http.StatusOK || !slices.Equal(a.grant.scopes, []string{"inference:acme:chat:use"}) {
		t.Errorf("replace with a chat model = %d %v, grant %v", status, body, a.grant.scopes)
	}
}

func TestConsoleGraders_FilesAndConsoleLeaveEachOtherAlone(t *testing.T) {
	a := newGraderAPI(t)
	ctx := context.Background()
	applier := newGraderApplier(a.store, a.grant)
	refs := map[string]string{declarative.RefAgent("reviewer"): "agent-1"}
	if _, err := applier.Apply(ctx, item(t, "declared", "u1", 1, graderSpec(boolean("a")), refs)); err != nil {
		t.Fatal(err)
	}
	status, body := a.call(applierTenant, http.MethodPost, "/graders",
		strings.Replace(graderJSON("typesafe/jev-1", "q", 0), `"reviews"`, `"declared"`, 1))
	if status != http.StatusConflict || body["code"] != "managed_by_resource" {
		t.Errorf("create over a file Grader = %d %v", status, body)
	}
	status, body = a.call(applierTenant, http.MethodDelete, "/graders/declared", "")
	if status != http.StatusConflict || body["code"] != "managed_by_resource" {
		t.Errorf("delete of a file Grader = %d %v", status, body)
	}
	a.call(applierTenant, http.MethodPost, "/graders", graderJSON("typesafe/jev-1", "q", 0))
	res, err := applier.Apply(ctx, item(t, "reviews", "u2", 1, graderSpec(boolean("a")), refs))
	if err != nil || res.Outcome != declarative.OutcomeNameConflict || a.store.graders["reviews"].Origin != originConsole {
		t.Errorf("apply over a console Grader = %+v, %v", res, err)
	}
}

func TestConsoleGraders_AFailedNarrowingIsTriedAgain(t *testing.T) {
	a := newGraderAPI(t)
	a.call(applierTenant, http.MethodPost, "/graders", graderJSON("typesafe/jev-1", "q", 0))
	a.grant.fail = a.grant.sets + 2 // the narrowing of the next write
	status, _ := a.call(applierTenant, http.MethodPut, "/graders/reviews", graderJSON("typesafe/jev-2", "q", 1))
	if status != http.StatusOK || !slices.Equal(a.grant.scopes, []string{jev1Scope, jev2Scope}) {
		t.Fatalf("replace = %d, grant %v, want the write to stand with the wide grant", status, a.grant.scopes)
	}
	if !a.service.reconcile(t.Context(), tenantList{applierTenant}) || !slices.Equal(a.grant.scopes, []string{jev2Scope}) {
		t.Errorf("grant after reconcile = %v", a.grant.scopes)
	}
}
