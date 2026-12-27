package agents

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
)

const applierTenant = "acme"

func item(t *testing.T, name, uid string, generation int64, spec any, refs map[string]string) declarative.Item {
	t.Helper()
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	return declarative.Item{TenantID: applierTenant, Namespace: "keelgate-tenant-acme", Name: name, UID: uid, Generation: generation, Spec: raw, Refs: refs}
}

// newEnvironmentApplier runs the applier on the real environment service in a locked tenant,
// so every write it makes passes as a declared write.
func newEnvironmentApplier() (*EnvironmentApplier, *fakeEnvStore) {
	rt := &mockRuntime{sandboxImages: map[string]*si.SandboxImage{
		"keelgate-go": validSandboxImage("keelgate-go", "ghcr.io/acme/go:1", "sha256:go"),
		si.BaseName:   validSandboxImage(si.BaseName, "ghcr.io/evoelsewhere/base:1", "sha256:b"),
	}}
	store := &fakeEnvStore{envs: map[string]Environment{}}
	svc := NewEnvironmentService(store, newMockRepository(), rt, rt, fakeWriteChecker{}, lockedTenants{applierTenant: true}, EnvironmentServiceConfig{
		EnvironmentSizes: testSizes,
	}, logging.NewLoggerWithOutput(io.Discard))
	return NewEnvironmentApplier(store, svc), store
}

func envSpec() v1alpha1.EnvironmentSpec {
	return v1alpha1.EnvironmentSpec{DisplayName: "Go build", SandboxImage: "keelgate-go",
		Connectors: []v1alpha1.Connector{{Connection: "github", Actions: []string{"read"}}}}
}

func TestEnvironmentApplier(t *testing.T) {
	ctx := context.Background()
	a, store := newEnvironmentApplier()

	res, err := a.Apply(ctx, item(t, "go-build", "uid-1", 1, envSpec(), nil))
	if err != nil || res.Outcome != declarative.OutcomeProjected || !res.Ready {
		t.Fatalf("create = %+v, %v", res, err)
	}
	env := store.envs[res.ID]
	if env.Slug != "go-build" || env.Name != "Go build" || env.SandboxImage != "keelgate-go" || len(env.Connectors) != 1 ||
		env.Source != declarative.SourceDeclared || env.ResourceUID != "uid-1" || env.ResourceGeneration != 1 {
		t.Errorf("created row = %+v", env)
	}

	if _, err := a.Apply(ctx, item(t, "go-build", "uid-1", 1, envSpec(), nil)); err != nil || store.writes != 1 {
		t.Errorf("an unchanged generation was written again: %d writes, %v", store.writes, err)
	}

	spec := envSpec()
	spec.DisplayName = "Go builds"
	if got, err := a.Apply(ctx, item(t, "go-build", "uid-1", 2, spec, nil)); err != nil || got.ID != res.ID || store.envs[res.ID].Name != "Go builds" {
		t.Fatalf("update = %+v, %v, row %+v", got, err, store.envs[res.ID])
	}

	// A recreated resource takes over the row, keeps its id and takes the new repository.
	recreated := item(t, "go-build", "uid-2", 1, spec, nil)
	recreated.Repository = "github.com/acme/agents"
	if got, err := a.Apply(ctx, recreated); err != nil || got.ID != res.ID || store.envs[res.ID].ResourceUID != "uid-2" || store.envs[res.ID].Repository != "github.com/acme/agents" {
		t.Fatalf("takeover = %+v, %v, row %+v", got, err, store.envs[res.ID])
	}
	// An annotation change keeps the generation, and still reaches the row.
	recreated.Repository = ""
	if _, err := a.Apply(ctx, recreated); err != nil || store.envs[res.ID].Repository != "" {
		t.Fatalf("after removing the annotation: %v, row %+v", err, store.envs[res.ID])
	}

	if got, _ := a.List(ctx, applierTenant); !slices.Equal(got, []declarative.Declared{{Name: "go-build", UID: "uid-2"}}) {
		t.Errorf("list = %+v", got)
	}
}

func TestEnvironmentApplierRefusals(t *testing.T) {
	ctx := context.Background()
	a, store := newEnvironmentApplier()
	store.envs["e1"] = Environment{ID: "e1", TenantID: applierTenant, Slug: "dash", Source: declarative.SourceAPI}

	if res, _ := a.Apply(ctx, item(t, "dash", "uid-1", 1, envSpec(), nil)); res.Outcome != declarative.OutcomeNameConflict || store.writes != 0 {
		t.Errorf("conflict = %+v, writes %d", res, store.writes)
	}
	spec := envSpec()
	spec.Size.Memory = "64Gi"
	res, err := a.Apply(ctx, item(t, "go-build", "uid-1", 1, spec, nil))
	if err != nil || res.Outcome != declarative.OutcomeInvalid || res.Message == "" {
		t.Errorf("invalid = %+v, %v", res, err)
	}
	if res, _ := a.Apply(ctx, declarative.Item{TenantID: applierTenant, Name: "x", UID: "u", Spec: json.RawMessage(`[]`)}); res.Outcome != declarative.OutcomeInvalid {
		t.Errorf("undecodable spec = %+v", res)
	}
}

func TestEnvironmentApplierDelete(t *testing.T) {
	ctx := context.Background()
	a, store := newEnvironmentApplier()
	store.envs["env-1"] = Environment{ID: "env-1", TenantID: applierTenant, Slug: "go-build", Source: declarative.SourceDeclared}
	store.envs["env-2"] = Environment{ID: "env-2", TenantID: applierTenant, Slug: "dash", Source: declarative.SourceAPI}

	store.deleteErr = ErrEnvironmentInUse
	if err := a.Delete(ctx, applierTenant, "go-build"); !errors.Is(err, ErrEnvironmentInUse) || !errors.Is(err, declarative.ErrInUse) {
		t.Errorf("in-use delete = %v, want ErrEnvironmentInUse and declarative.ErrInUse for keelgate apply to retry", err)
	}
	store.deleteErr = nil
	for _, name := range []string{"go-build", "dash", "absent"} {
		if err := a.Delete(ctx, applierTenant, name); err != nil {
			t.Errorf("delete %s: %v", name, err)
		}
	}
	if _, ok := store.envs["env-1"]; ok {
		t.Error("the declared environment was kept")
	}
	if _, ok := store.envs["env-2"]; !ok {
		t.Error("the dashboard-built environment was deleted")
	}
}

// slugStore reads agents by slug through the id, since the mock repository's slug index keeps
// the row as created.
type slugStore struct{ *mockRepository }

func (s slugStore) GetAgentTypeBySlug(ctx context.Context, tenantID, slug string) (*AgentType, error) {
	at, err := s.mockRepository.GetAgentTypeBySlug(ctx, tenantID, slug)
	if err != nil {
		return nil, err
	}
	return s.GetAgentType(ctx, at.ID)
}

func (s slugStore) ListDeclaredAgentTypes(ctx context.Context, tenantID string) ([]declarative.Declared, error) {
	ats, err := s.ListAgentTypes(ctx, tenantID)
	var out []declarative.Declared
	for _, at := range ats {
		if at.Source == declarative.SourceDeclared {
			out = append(out, declarative.Declared{Name: at.Slug, UID: at.ResourceUID})
		}
	}
	return out, err
}

// countingWriter counts the writes that reach the real service.
type countingWriter struct {
	*AgentTypeService
	writes int
}

func (c *countingWriter) CreateAgentType(ctx context.Context, req CreateAgentTypeRequest) (*AgentType, error) {
	c.writes++
	return c.AgentTypeService.CreateAgentType(ctx, req)
}

func (c *countingWriter) UpdateAgentType(ctx context.Context, req UpdateAgentTypeRequest) (*AgentType, error) {
	c.writes++
	return c.AgentTypeService.UpdateAgentType(ctx, req)
}

// newAgentApplier runs the applier on the real agent type service under an evaluator that
// refuses every caller, in a locked tenant. The repository holds the declared environments
// env-go and env-go-2.
func newAgentApplier() (*AgentApplier, *mockRepository, *countingWriter) {
	repo := newMockRepository()
	for _, id := range []string{"env-go", "env-go-2"} {
		repo.envs[id] = &Environment{ID: id, TenantID: applierTenant, Source: declarative.SourceDeclared}
	}
	writer := &countingWriter{AgentTypeService: newDenyingAgentTypeService(repo, lockedTenants{applierTenant: true})}
	return NewAgentApplier(slugStore{repo}, writer), repo, writer
}

func agentSpec() v1alpha1.AgentSpec {
	return v1alpha1.AgentSpec{
		DisplayName: "Code reviewer", Framework: "claude-code", IdentityMode: "autonomous",
		Model:        v1alpha1.AgentModel{ModelRef: v1alpha1.ModelRef{Family: "anthropic", Name: "sonnet"}},
		Environments: []v1alpha1.AgentEnvironment{{Name: "go-build"}},
		MCPTools:     []v1alpha1.MCPTools{{Server: "github", Tools: []string{"create_review", "list_prs"}}},
	}
}

var agentRefs = map[string]string{"environment/go-build": "env-go"}

// waitActive waits for the service's background provisioning to finish, so a later write does
// not race its state change.
func waitActive(t *testing.T, repo *mockRepository, id string) {
	t.Helper()
	waitFor(t, time.Second, func() bool {
		at, err := repo.GetAgentType(context.Background(), id)
		return err == nil && at.State == AgentTypeStateActive
	})
}

func TestAgentApplier(t *testing.T) {
	ctx := context.Background()
	a, repo, writer := newAgentApplier()

	res, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 1, agentSpec(), agentRefs))
	if err != nil || res.Outcome != declarative.OutcomeProjected || res.ID == "" || res.Ready {
		t.Fatalf("create = %+v, %v; want Projected with the id and not ready while provisioning", res, err)
	}
	at, _ := repo.GetAgentType(ctx, res.ID)
	if at.Slug != "code-reviewer" || at.Name != "Code reviewer" || at.ModelID == nil || *at.ModelID != "anthropic/sonnet" || at.IdentityMode != IdentityModeAutonomous {
		t.Errorf("created row = %+v", at)
	}
	if at.Source != declarative.SourceDeclared || at.CreatedBy != "resource:keelgate-tenant-acme/code-reviewer" || at.ResourceUID != "uid-1" || at.ResourceGeneration != 1 {
		t.Errorf("row = source %q created_by %q uid %q generation %d", at.Source, at.CreatedBy, at.ResourceUID, at.ResourceGeneration)
	}
	if !slices.Equal(at.MCPTools, []string{"mcp:github:create_review:use", "mcp:github:list_prs:use"}) {
		t.Errorf("mcp tools = %v", at.MCPTools)
	}
	if !slices.Equal(at.Environments, []AgentEnvironment{{EnvironmentID: "env-go", IsDefault: true}}) {
		t.Errorf("environments = %+v", at.Environments)
	}

	waitActive(t, repo, res.ID)
	res, err = a.Apply(ctx, item(t, "code-reviewer", "uid-1", 1, agentSpec(), agentRefs))
	if err != nil || !res.Ready || writer.writes != 1 {
		t.Fatalf("re-apply once active = %+v, %v, %d writes; want ready with no new write", res, err, writer.writes)
	}

	// `keelgate apply` sends a different environment id, and the agent follows it at the same generation.
	refs := map[string]string{"environment/go-build": "env-go-2"}
	if _, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 1, agentSpec(), refs)); err != nil {
		t.Fatal(err)
	}
	spec := agentSpec()
	spec.DisplayName = "Reviewer"
	if _, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 2, spec, refs)); err != nil {
		t.Fatal(err)
	}
	at, _ = repo.GetAgentType(ctx, res.ID)
	if writer.writes != 3 || at.Name != "Reviewer" || at.ResourceGeneration != 2 || at.Environments[0].EnvironmentID != "env-go-2" {
		t.Errorf("after updates: %d writes, row %+v; want one write for the new environment id and one for the new generation", writer.writes, at)
	}

	if got, _ := a.List(ctx, applierTenant); !slices.Equal(got, []declarative.Declared{{Name: "code-reviewer", UID: "uid-1"}}) {
		t.Errorf("list = %+v", got)
	}
}

// spec.model.reasoningEffort reaches the agent, and unsetting it returns to the model's default.
func TestAgentApplierReasoningEffort(t *testing.T) {
	ctx := context.Background()
	a, repo, _ := newAgentApplier()
	spec := agentSpec()
	spec.Model.ReasoningEffort = "xhigh"
	res, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 1, spec, agentRefs))
	if err != nil {
		t.Fatal(err)
	}
	if at, _ := repo.GetAgentType(ctx, res.ID); at.ReasoningEffort != "xhigh" {
		t.Errorf("effort = %q, want xhigh", at.ReasoningEffort)
	}
	waitActive(t, repo, res.ID)
	if _, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 2, agentSpec(), agentRefs)); err != nil {
		t.Fatal(err)
	}
	if at, _ := repo.GetAgentType(ctx, res.ID); at.ReasoningEffort != "" {
		t.Errorf("effort = %q, want it cleared", at.ReasoningEffort)
	}
}

func TestAgentApplierRecordsTheRepository(t *testing.T) {
	ctx := context.Background()
	a, repo, _ := newAgentApplier()
	it := item(t, "code-reviewer", "uid-1", 1, agentSpec(), agentRefs)
	it.Repository = "github.com/acme/agents"
	res, err := a.Apply(ctx, it)
	if err != nil {
		t.Fatal(err)
	}
	if at, _ := repo.GetAgentType(ctx, res.ID); at.CreatedBy != "resource:keelgate-tenant-acme/code-reviewer" || at.Repository != "github.com/acme/agents" {
		t.Errorf("row = created_by %q repository %q", at.CreatedBy, at.Repository)
	}
	waitActive(t, repo, res.ID)

	// An annotation change keeps the generation, and still reaches the row.
	it.Repository = ""
	if _, err := a.Apply(ctx, it); err != nil {
		t.Fatal(err)
	}
	if at, _ := repo.GetAgentType(ctx, res.ID); at.Repository != "" || at.CreatedBy != "resource:keelgate-tenant-acme/code-reviewer" {
		t.Errorf("after removing the annotation: created_by %q repository %q", at.CreatedBy, at.Repository)
	}
}

func TestAgentApplierRecreatedResourceIsANewAgent(t *testing.T) {
	ctx := context.Background()
	a, repo, _ := newAgentApplier()
	old, err := a.Apply(ctx, item(t, "code-reviewer", "uid-old", 1, agentSpec(), agentRefs))
	if err != nil {
		t.Fatal(err)
	}
	waitActive(t, repo, old.ID)
	res, err := a.Apply(ctx, item(t, "code-reviewer", "uid-new", 1, agentSpec(), agentRefs))
	if err != nil || res.ID == "" || res.ID == old.ID {
		t.Fatalf("apply = %+v, %v; want a new agent", res, err)
	}
	if _, err := repo.GetAgentType(ctx, old.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("old agent = %v, want it deleted", err)
	}
}

func TestAgentApplierRefusals(t *testing.T) {
	ctx := context.Background()
	t.Run("name conflict", func(t *testing.T) {
		a, repo, writer := newAgentApplier()
		if err := repo.CreateAgentType(ctx, AgentType{ID: "a1", TenantID: applierTenant, Slug: "code-reviewer", Source: declarative.SourceAPI}); err != nil {
			t.Fatal(err)
		}
		res, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 1, agentSpec(), agentRefs))
		if err != nil || res.Outcome != declarative.OutcomeNameConflict || writer.writes != 0 {
			t.Errorf("conflict = %+v, %v, writes %d", res, err, writer.writes)
		}
	})
	t.Run("identity mode change", func(t *testing.T) {
		a, repo, _ := newAgentApplier()
		created, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 1, agentSpec(), agentRefs))
		if err != nil {
			t.Fatal(err)
		}
		waitActive(t, repo, created.ID)
		spec := agentSpec()
		spec.IdentityMode = "delegated"
		res, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 2, spec, agentRefs))
		if err != nil || res.Outcome != declarative.OutcomeInvalid || res.Message == "" {
			t.Errorf("invalid = %+v, %v", res, err)
		}
	})
	t.Run("dashboard-built environment", func(t *testing.T) {
		a, repo, writer := newAgentApplier()
		repo.envs["env-dash"] = &Environment{ID: "env-dash", TenantID: applierTenant, Source: declarative.SourceAPI}
		res, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 1, agentSpec(), map[string]string{"environment/go-build": "env-dash"}))
		if err != nil || res.Outcome != declarative.OutcomePending || writer.writes != 0 {
			t.Errorf("dashboard environment = %+v, %v, writes %d", res, err, writer.writes)
		}
	})
	t.Run("unresolved environment", func(t *testing.T) {
		a, _, writer := newAgentApplier()
		res, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 1, agentSpec(), nil))
		if err != nil || res.Outcome != declarative.OutcomePending || writer.writes != 0 {
			t.Errorf("unresolved = %+v, %v, writes %d", res, err, writer.writes)
		}
	})
}

func TestAgentApplierDelete(t *testing.T) {
	ctx := context.Background()
	a, repo, _ := newAgentApplier()
	declared, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 1, agentSpec(), agentRefs))
	if err != nil {
		t.Fatal(err)
	}
	waitActive(t, repo, declared.ID)
	if err := repo.CreateAgentType(ctx, AgentType{ID: "a2", TenantID: applierTenant, Slug: "dash", Source: declarative.SourceAPI}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"code-reviewer", "dash", "absent"} {
		if err := a.Delete(ctx, applierTenant, name); err != nil {
			t.Errorf("delete %s: %v", name, err)
		}
	}
	if _, err := repo.GetAgentType(ctx, declared.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("declared agent = %v, want it deleted", err)
	}
	if _, err := repo.GetAgentType(ctx, "a2"); err != nil {
		t.Errorf("dashboard-built agent = %v, want it kept", err)
	}
}

// failingAgentWriter refuses every write with err.
type failingAgentWriter struct {
	agentWriter
	err error
}

func (w failingAgentWriter) CreateAgentType(context.Context, CreateAgentTypeRequest) (*AgentType, error) {
	return nil, w.err
}

// A scope the vocabulary lacks is pending, since another resource may publish it. Any other
// refusal stays an error.
func TestAgentApplierGrantRefusal(t *testing.T) {
	ctx := context.Background()
	a, repo, _ := newAgentApplier()
	missing := &policyclient.ScopeNotInVocabularyError{Scope: "agents:runs:implementer:write"}
	a.writer = failingAgentWriter{err: missing}
	res, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 1, agentSpec(), agentRefs))
	if err != nil || res.Outcome != declarative.OutcomePending || !strings.Contains(res.Message, missing.Scope) {
		t.Errorf("missing scope = %+v, %v, want pending naming the scope", res, err)
	}
	if _, rowErr := repo.GetAgentTypeBySlug(ctx, applierTenant, "code-reviewer"); !errors.Is(rowErr, ErrNotFound) {
		t.Errorf("row after pending = %v, want none", rowErr)
	}

	a.writer = failingAgentWriter{err: errors.New("policy service unavailable")}
	if _, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 1, agentSpec(), agentRefs)); err == nil {
		t.Error("other refusal returned no error")
	}
}

func TestEnvironmentRequestCarriesSoftware(t *testing.T) {
	var spec v1alpha1.EnvironmentSpec
	if err := json.Unmarshal([]byte(`{"displayName":"Web","software":[{"name":"postgresql","version":"17","memory":"1Gi"}],
		"variables":[{"name":"LOG_LEVEL","value":"debug"}],"setupScript":"make deps"}`), &spec); err != nil {
		t.Fatal(err)
	}
	got := environmentRequest("web", spec)
	if !slices.Equal(got.Software, []software.Selection{{Name: "postgresql", Version: "17", Memory: "1Gi"}}) ||
		!slices.Equal(got.Variables, []software.Variable{{Name: "LOG_LEVEL", Value: "debug"}}) || got.SetupScript != "make deps" {
		t.Errorf("request = %+v", got)
	}
}

// ── Items of an import from a repository ────────────────────────────────────

func importedItem(t *testing.T, kind, name string, generation int64, spec any, refs map[string]string, terms declarative.ImportTerms) declarative.Item {
	t.Helper()
	i := item(t, name, declarative.RepositoryUID("imp-1", kind, name), generation, spec, refs)
	i.Import = &terms
	return i
}

func TestImportedAgentCeiling(t *testing.T) {
	ctx := context.Background()
	a, repo, _ := newAgentApplier()
	enough := declarative.ImportTerms{Ceiling: []string{"agents:types:autonomous:write", "inference:invoke", "inference:anthropic:sonnet:use", "mcp:invoke", "mcp:github:create_review:use", "mcp:github:list_prs:use"}}
	res, err := a.Apply(ctx, importedItem(t, declarative.KindAgents, "code-reviewer", 1, agentSpec(), agentRefs, enough))
	if err != nil || res.Outcome != declarative.OutcomeProjected {
		t.Fatalf("within the ceiling = %+v, %v", res, err)
	}
	waitActive(t, repo, res.ID)

	wider := agentSpec()
	wider.DisplayName, wider.MCPTools[0].Tools = "Wider", append(wider.MCPTools[0].Tools, "merge")
	got, err := a.Apply(ctx, importedItem(t, declarative.KindAgents, "code-reviewer", 2, wider, agentRefs, enough))
	if err != nil || got.Outcome != declarative.OutcomeInvalid || !strings.Contains(got.Message, "mcp:github:merge:use") {
		t.Fatalf("above the ceiling = %+v, %v; want it refused by name", got, err)
	}
	if at, _ := repo.GetAgentType(ctx, res.ID); at.Name != "Code reviewer" || len(at.MCPTools) != 2 {
		t.Errorf("a refused change reached the agent: %+v", at)
	}
}

func TestImportedItemsAndOtherWriters(t *testing.T) {
	ctx := context.Background()
	a, store := newEnvironmentApplier()
	store.envs["e-api"] = Environment{ID: "e-api", TenantID: applierTenant, Slug: "dash", Name: "Old", Source: declarative.SourceAPI}
	store.envs["e-file"] = Environment{ID: "e-file", TenantID: applierTenant, Slug: "file", Source: declarative.SourceDeclared, ResourceUID: "file-uid"}

	apply := func(name, takeOver string) declarative.Result {
		t.Helper()
		terms := declarative.ImportTerms{Ceiling: []string{environmentsWrite}}
		if takeOver != "" {
			terms.TakeOver = &declarative.TakeOver{ID: takeOver}
		}
		res, err := a.Apply(ctx, importedItem(t, declarative.KindEnvironments, name, 1, envSpec(), nil, terms))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := apply("dash", ""); res.Outcome != declarative.OutcomeNameConflict {
		t.Errorf("an item of the console without consent = %+v", res)
	}
	if res := apply("file", "e-file"); res.Outcome != declarative.OutcomeNameConflict || store.envs["e-file"].ResourceUID != "file-uid" {
		t.Errorf("an item of a file = %+v", res)
	}
	if res := apply("dash", "e-api"); res.ID != "e-api" || store.envs["e-api"].Name != "Go build" || store.envs["e-api"].Source != declarative.SourceDeclared {
		t.Errorf("taken over = %+v, row %+v; want the same id", res, store.envs["e-api"])
	}
	if res, _ := a.Apply(ctx, item(t, "dash", "file-uid-2", 1, envSpec(), nil)); res.Outcome != declarative.OutcomeNameConflict {
		t.Errorf("keelgate apply on an imported item = %+v", res)
	}
	if err := a.Release(ctx, applierTenant, declarative.RepositoryUIDs("imp-1")); err != nil || store.envs["e-api"].Source != declarative.SourceAPI || store.envs["e-file"].Source != declarative.SourceDeclared {
		t.Errorf("after a release: %v, %+v", err, store.envs)
	}
}

// An agent of the console is taken over by its id: as it was when it went into the repository, and only by who may write it
// where it is now.
func TestImportedAgentTakesOver(t *testing.T) {
	uses := []string{"inference:invoke", "inference:anthropic:sonnet:use", "mcp:invoke", "mcp:github:create_review:use", "mcp:github:list_prs:use"}
	own := append([]string{"factories:imp-1:agents:autonomous:write"}, uses...)
	for name, tc := range map[string]struct {
		ceiling []string
		factory string
		// change is what happens after the export.
		change func(*AgentType)
		over   declarative.TakeOver
		want   declarative.TakeOverRefused
	}{
		"who writes every agent":        {append([]string{"agents:types:write"}, uses...), "f-9", nil, declarative.TakeOver{ID: "a-1"}, ""},
		"one of the factory":            {own, "imp-1", nil, declarative.TakeOver{ID: "a-1"}, ""},
		"as it was exported":            {own, "imp-1", nil, declarative.TakeOver{ID: "a-1", State: "now"}, ""},
		"changed after the export":      {own, "imp-1", func(at *AgentType) { at.MCPTools = nil }, declarative.TakeOver{ID: "a-1", State: "now"}, declarative.TakeOverChanged},
		"moved after the export":        {append([]string{"agents:types:write"}, uses...), "imp-1", func(at *AgentType) { at.FactoryID = "f-9" }, declarative.TakeOver{ID: "a-1", State: "now"}, declarative.TakeOverMoved},
		"made again after the export":   {own, "imp-1", func(at *AgentType) { at.ID = "a-2" }, declarative.TakeOver{ID: "a-1", State: "now"}, declarative.TakeOverOther},
		"one of another factory":        {own, "f-9", nil, declarative.TakeOver{ID: "a-1"}, declarative.TakeOverForeign},
		"one of no factory":             {own, "", nil, declarative.TakeOver{ID: "a-1"}, declarative.TakeOverForeign},
		"a right of the other mode":     {append([]string{"factories:f-9:agents:delegated:write"}, own...), "f-9", nil, declarative.TakeOver{ID: "a-1"}, declarative.TakeOverForeign},
		"one of two factories he holds": {append([]string{"factories:f-9:agents:autonomous:write"}, own...), "f-9", nil, declarative.TakeOver{ID: "a-1"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			a, repo, _ := newAgentApplier()
			at := AgentType{ID: "a-1", TenantID: applierTenant, Slug: "code-reviewer", Name: "Old", Framework: "claude-code", IdentityMode: IdentityModeAutonomous, ModelID: new("anthropic/sonnet"),
				MCPTools: []string{"mcp:github:list_prs:use"}, FactoryID: tc.factory, Source: declarative.SourceAPI}
			seedAgentType(t, repo, at)
			if tc.over.State != "" {
				was, err := a.Export(t.Context(), applierTenant, at.ID)
				if err != nil || was.State == "" {
					t.Fatalf("export = %+v, %v", was, err)
				}
				tc.over.State = was.State
			}
			if tc.change != nil {
				tc.change(&at)
				delete(repo.agentTypes, "a-1")
				seedAgentType(t, repo, at)
			}
			res, err := a.Apply(t.Context(), importedItem(t, declarative.KindAgents, "code-reviewer", 1, agentSpec(), agentRefs, declarative.ImportTerms{Ceiling: tc.ceiling, TakeOver: &tc.over}))
			stored := repo.agentTypes[at.ID]
			switch {
			case err != nil:
				t.Error(err)
			case tc.want != "" && (res != tc.want.Refused() || stored.Source != declarative.SourceAPI || stored.Name != "Old" || len(repo.agentTypes) != 1):
				t.Errorf("result = %+v, agent %+v, want %q", res, stored, tc.want)
			case tc.want == "" && (res.Outcome != declarative.OutcomeProjected || res.ID != "a-1" || stored.Source != declarative.SourceDeclared || stored.Name != "Code reviewer"):
				t.Errorf("result = %+v, agent %+v", res, stored)
			}
		})
	}
	// One that was deleted here meanwhile is not made again, unless a person asks for it.
	a, repo, _ := newAgentApplier()
	res, err := a.Apply(t.Context(), importedItem(t, declarative.KindAgents, "code-reviewer", 1, agentSpec(), agentRefs, declarative.ImportTerms{Ceiling: own, TakeOver: &declarative.TakeOver{ID: "a-1", State: "x"}}))
	if err != nil || res != declarative.TakeOverGone.Refused() || len(repo.agentTypes) != 0 {
		t.Errorf("deleted after the export = %+v, %v", res, err)
	}
}

// An environment that changed after it went into a repository stays as it is.
func TestImportedEnvironmentThatChanged(t *testing.T) {
	a, store := newEnvironmentApplier()
	store.envs["e-api"] = Environment{ID: "e-api", TenantID: applierTenant, Slug: "dash", Name: "Old", Source: declarative.SourceAPI}
	was, err := a.Export(t.Context(), applierTenant, "e-api")
	if err != nil {
		t.Fatal(err)
	}
	apply := func() declarative.Result {
		t.Helper()
		terms := declarative.ImportTerms{TakeOver: &declarative.TakeOver{ID: "e-api", State: was.State}, Ceiling: []string{environmentsWrite}}
		res, applyErr := a.Apply(t.Context(), importedItem(t, declarative.KindEnvironments, "dash", 1, envSpec(), nil, terms))
		if applyErr != nil {
			t.Fatal(applyErr)
		}
		return res
	}
	changed := store.envs["e-api"]
	changed.SetupScript = "make"
	store.envs["e-api"] = changed
	if res := apply(); res != declarative.TakeOverChanged.Refused() || store.envs["e-api"].Name != "Old" {
		t.Errorf("changed = %+v, %+v", res, store.envs["e-api"])
	}
	changed.SetupScript = ""
	store.envs["e-api"] = changed
	if res := apply(); res.Outcome != declarative.OutcomeProjected || res.ID != "e-api" {
		t.Errorf("as it was = %+v", res)
	}
}

// A take over that is refused leaves the item with the console, as it was.
func TestRefusedTakeOverIsUndone(t *testing.T) {
	a, store := newEnvironmentApplier()
	store.envs["e-api"] = Environment{ID: "e-api", TenantID: applierTenant, Slug: "dash", Name: "Old", Source: declarative.SourceAPI}
	spec := envSpec()
	spec.Size.Memory = "64Gi"
	res, err := a.Apply(context.Background(), importedItem(t, declarative.KindEnvironments, "dash", 1, spec, nil, declarative.ImportTerms{TakeOver: &declarative.TakeOver{ID: "e-api"}, Ceiling: []string{environmentsWrite}}))
	if row := store.envs["e-api"]; err != nil || res.Outcome != declarative.OutcomeInvalid || row.Source != declarative.SourceAPI || row.Name != "Old" {
		t.Errorf("result = %+v, %v, row %+v", res, err, row)
	}
}

// A later commit cannot bring a kind of item that the person who approved the import may not write.
func TestImportedItemsNeedTheWriteScopeOfTheirKind(t *testing.T) {
	ctx := context.Background()
	agents, _, writer := newAgentApplier()
	terms := declarative.ImportTerms{Ceiling: []string{"agents:types:delegated:write", "inference:invoke", "inference:anthropic:sonnet:use", "mcp:invoke", "mcp:github:create_review:use", "mcp:github:list_prs:use"}}
	res, err := agents.Apply(ctx, importedItem(t, declarative.KindAgents, "code-reviewer", 1, agentSpec(), agentRefs, terms))
	if err != nil || res.Outcome != declarative.OutcomeInvalid || !strings.Contains(res.Message, "agents:types:autonomous:write") {
		t.Errorf("an autonomous agent = %+v, %v (%d writes)", res, err, writer.writes)
	}
	envs, store := newEnvironmentApplier()
	res, err = envs.Apply(ctx, importedItem(t, declarative.KindEnvironments, "dev", 1, envSpec(), nil, terms))
	if err != nil || res.Outcome != declarative.OutcomeInvalid || !strings.Contains(res.Message, environmentsWrite) || store.writes != 0 {
		t.Errorf("an environment = %+v, %v (%d writes)", res, err, store.writes)
	}
}

// budgetWriter keeps the budget of the last update.
type budgetWriter struct {
	*countingWriter
	budget *AgentBudget
}

func (b *budgetWriter) UpdateAgentType(ctx context.Context, req UpdateAgentTypeRequest) (*AgentType, error) {
	b.budget = req.Budget
	return b.countingWriter.UpdateAgentType(ctx, req)
}

// A nil budget leaves the one the agent has, and an empty one removes it.
func TestImportKeepsABudgetItDoesNotName(t *testing.T) {
	ctx := context.Background()
	_, repo, counting := newAgentApplier()
	writer := &budgetWriter{countingWriter: counting}
	a := NewAgentApplier(slugStore{repo}, writer)
	terms := declarative.ImportTerms{Ceiling: []string{"agents:types:autonomous:write", "inference:invoke", "inference:anthropic:sonnet:use", "mcp:invoke", "mcp:github:create_review:use", "mcp:github:list_prs:use"}}
	apply := func(generation int64, spec v1alpha1.AgentSpec) {
		t.Helper()
		res, err := a.Apply(ctx, importedItem(t, declarative.KindAgents, "code-reviewer", generation, spec, agentRefs, terms))
		if err != nil || res.Outcome != declarative.OutcomeProjected {
			t.Fatalf("apply = %+v, %v", res, err)
		}
		waitActive(t, repo, res.ID)
	}
	apply(1, agentSpec())
	writer.budget = &AgentBudget{}
	apply(2, agentSpec())
	if writer.budget != nil {
		t.Errorf("an import without a budget sent %+v, want the budget left as it is", writer.budget)
	}
	spec := agentSpec()
	spec.Budget = &v1alpha1.AgentBudget{LimitUSD: 5}
	apply(3, spec)
	if writer.budget == nil || writer.budget.LimitUSD != 5 {
		t.Errorf("budget = %+v, want the one the repository names", writer.budget)
	}
	// The files of `keelgate apply` are the whole truth, as before.
	if req := agentUpdateRequest("a", agentCreateRequest("a", agentSpec(), nil)); req.Budget == nil || *req.Budget != (AgentBudget{}) {
		t.Errorf("a file without a budget = %+v, want it removed", req.Budget)
	}
}
