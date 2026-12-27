package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

// `keelgate apply` projects Environment, Agent and Grader resources through these Appliers, which write
// through the services' declared write path.

// declaredEnvironmentStore reads the rows the Environment applier projects into.
type declaredEnvironmentStore interface {
	GetEnvironmentBySlug(ctx context.Context, tenantID, slug string) (*Environment, error)
	ListDeclaredEnvironments(ctx context.Context, tenantID string) ([]declarative.Declared, error)
	importedRowStore
	GetEnvironment(ctx context.Context, tenantID, id string) (*Environment, error)
}

// importedRowStore hands rows between the API and an import from a repository. The service's own writes never change
// the source of a row.
type importedRowStore interface {
	// TakeOverRow makes the API-built row a declared one with the UID, or is ErrConflict when it changed since it was read.
	TakeOverRow(ctx context.Context, kind, tenantID string, row heldRow, uid string) error
	// ReleaseRows makes the row with the UID API-built, or every row of an import when uids is its RepositoryUIDs.
	ReleaseRows(ctx context.Context, kind, tenantID, uids string) error
}

// environmentWriter is the environment service's write path.
type environmentWriter interface {
	CreateEnvironment(ctx context.Context, req EnvironmentRequest) (*Environment, error)
	UpdateEnvironment(ctx context.Context, req EnvironmentRequest) (*Environment, error)
	DeleteEnvironment(ctx context.Context, id string) error
}

// declaredAgentStore reads the rows the Agent applier projects into and the environments it attaches.
type declaredAgentStore interface {
	GetAgentTypeBySlug(ctx context.Context, tenantID, slug string) (*AgentType, error)
	GetAgentType(ctx context.Context, id string) (*AgentType, error)
	ListDeclaredAgentTypes(ctx context.Context, tenantID string) ([]declarative.Declared, error)
	importedRowStore
	GetEnvironment(ctx context.Context, tenantID, id string) (*Environment, error)
}

// agentWriter is the agent type service's write path.
type agentWriter interface {
	CreateAgentType(ctx context.Context, req CreateAgentTypeRequest) (*AgentType, error)
	UpdateAgentType(ctx context.Context, req UpdateAgentTypeRequest) (*AgentType, error)
	DeleteAgentType(ctx context.Context, id string) error
	AgentBudget(ctx context.Context, at AgentType) (*AgentBudget, error)
	ApplyForFile(ctx context.Context, at *AgentType, req UpdateAgentTypeRequest) error
}

// ── Environment ─────────────────────────────────────────────────────────────

// environmentsWrite is the scope that writes an environment through the API.
const environmentsWrite = "agents:environments:write"

// EnvironmentApplier applies declared environments.
type EnvironmentApplier struct {
	store  declaredEnvironmentStore
	writer environmentWriter
}

// NewEnvironmentApplier returns the declarative.Applier for KindEnvironments.
func NewEnvironmentApplier(store declaredEnvironmentStore, writer environmentWriter) *EnvironmentApplier {
	return &EnvironmentApplier{store: store, writer: writer}
}

// Apply creates or updates the environment named item.Name. A recreated resource takes over the
// row and keeps its id, so attached agents stay attached.
func (a *EnvironmentApplier) Apply(ctx context.Context, item declarative.Item) (declarative.Result, error) {
	var spec v1alpha1.EnvironmentSpec
	if err := json.Unmarshal(item.Spec, &spec); err != nil {
		return invalidResult(fmt.Errorf("decode spec: %w", err)), nil
	}
	row, err := a.store.GetEnvironmentBySlug(ctx, item.TenantID, item.Name)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return declarative.Result{}, fmt.Errorf("get environment %q: %w", item.Name, err)
	}
	if item.Import != nil && len(policy.Uncovered(item.Import.Ceiling, []string{environmentsWrite})) > 0 {
		return invalidResult(fmt.Errorf("the person who approved the import does not hold %s", environmentsWrite)), nil
	}
	takenOver, err := a.takeOver(ctx, item, row)
	if err != nil {
		return environmentResult(item.Name, nil, err)
	}
	if row != nil && row.ResourceUID == item.UID && row.ResourceGeneration == item.Generation && row.Repository == item.Repository {
		return declarative.Result{Outcome: declarative.OutcomeProjected, ID: row.ID, Ready: true}, nil
	}

	ctx = withDeclaredWrite(ctx, item)
	req := environmentRequest(item.Name, spec)
	var env *Environment
	if row == nil {
		env, err = a.writer.CreateEnvironment(ctx, req)
	} else {
		req.ID = row.ID
		env, err = a.writer.UpdateEnvironment(ctx, req)
	}
	if err != nil && takenOver {
		err = errors.Join(err, a.store.ReleaseRows(ctx, declarative.KindEnvironments, item.TenantID, item.UID))
	}
	return environmentResult(item.Name, env, err)
}

// takeOver makes the row the item's when its terms allow that. row is nil when nothing has the name.
func (a *EnvironmentApplier) takeOver(ctx context.Context, item declarative.Item, row *Environment) (bool, error) {
	if row == nil {
		return false, missingRow(item)
	}
	held := heldEnvironment(*row)
	return takeOver(ctx, a.store, declarative.KindEnvironments, item, held, func() error {
		return checkTakeOver(item, held, nil, func() (bool, error) {
			now, err := exported(row.Slug, environmentAsSpec(*row))
			return now.State != item.Import.TakeOver.State, err
		})
	})
}

func environmentResult(name string, env *Environment, err error) (declarative.Result, error) {
	if res, refused := refusedRow("environment", name, err); refused {
		return res, nil
	}
	switch {
	case errors.Is(err, ErrEnvironmentSlugTaken):
		return nameConflictResult("environment", name), nil
	case errors.Is(err, ErrInvalidEnvironment), errors.Is(err, ErrScopeCeiling):
		return invalidResult(err), nil
	case err != nil:
		return declarative.Result{}, fmt.Errorf("apply environment %q: %w", name, err)
	}
	return declarative.Result{Outcome: declarative.OutcomeProjected, ID: env.ID, Ready: true}, nil
}

// Delete deletes the declared environment. One still attached to an agent returns an error
// wrapping ErrEnvironmentInUse and declarative.ErrInUse, and `keelgate apply` retries.
func (a *EnvironmentApplier) Delete(ctx context.Context, tenantID, name string) error {
	row, err := a.store.GetEnvironmentBySlug(ctx, tenantID, name)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get environment %q: %w", name, err)
	}
	if row.Source != declarative.SourceDeclared {
		return nil
	}
	err = a.writer.DeleteEnvironment(withDeclaredWrite(ctx, declarative.Item{TenantID: tenantID, Name: name}), row.ID)
	if errors.Is(err, ErrEnvironmentInUse) {
		return fmt.Errorf("delete environment %q: %w: %w", name, declarative.ErrInUse, err)
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("delete environment %q: %w", name, err)
	}
	return nil
}

// List returns the tenant's declared environments.
func (a *EnvironmentApplier) List(ctx context.Context, tenantID string) ([]declarative.Declared, error) {
	return a.store.ListDeclaredEnvironments(ctx, tenantID)
}

// Holder says who holds the environment's name.
func (a *EnvironmentApplier) Holder(ctx context.Context, tenantID, name string) (declarative.Holding, error) {
	row, err := a.store.GetEnvironmentBySlug(ctx, tenantID, name)
	if errors.Is(err, ErrNotFound) {
		return declarative.Holding{}, nil
	}
	if err != nil {
		return declarative.Holding{}, fmt.Errorf("get environment %q: %w", name, err)
	}
	return declarative.Holding{Exists: true, ID: row.ID, Source: row.Source, UID: row.ResourceUID}, nil
}

// Release makes the import's environments API-built.
func (a *EnvironmentApplier) Release(ctx context.Context, tenantID, uids string) error {
	return a.store.ReleaseRows(ctx, declarative.KindEnvironments, tenantID, uids)
}

// errHeldByAnother reports a name that an item of another writer holds.
var errHeldByAnother = errors.New("another item has this name")

func environmentRequest(name string, spec v1alpha1.EnvironmentSpec) EnvironmentRequest {
	var selection []software.Selection
	for _, s := range spec.Software {
		selection = append(selection, software.Selection{Name: s.Name, Version: s.Version, Memory: s.Memory})
	}
	var variables []software.Variable
	for _, v := range spec.Variables {
		variables = append(variables, software.Variable{Name: v.Name, Value: v.Value})
	}
	return EnvironmentRequest{
		Software:     selection,
		Variables:    variables,
		SetupScript:  spec.SetupScript,
		Slug:         name,
		Name:         spec.DisplayName,
		Description:  spec.Description,
		SandboxImage: spec.SandboxImage,
		Size:         EnvironmentSize{CPU: spec.Size.CPU, Memory: spec.Size.Memory, Disk: spec.Size.Disk},
		EgressHosts:  spec.EgressHosts,
		Connectors:   connectorsOf(spec.Connectors),
	}
}

// ── Agent ───────────────────────────────────────────────────────────────────

// AgentApplier applies declared agents and provisions them.
type AgentApplier struct {
	store  declaredAgentStore
	writer agentWriter
}

// NewAgentApplier returns the declarative.Applier for KindAgents.
func NewAgentApplier(store declaredAgentStore, writer agentWriter) *AgentApplier {
	return &AgentApplier{store: store, writer: writer}
}

// Apply creates or updates the agent named item.Name. A recreated resource is a new agent with a
// new id. Ready is false until the agent's row is active.
func (a *AgentApplier) Apply(ctx context.Context, item declarative.Item) (declarative.Result, error) {
	var spec v1alpha1.AgentSpec
	if err := json.Unmarshal(item.Spec, &spec); err != nil {
		return invalidResult(fmt.Errorf("decode spec: %w", err)), nil
	}
	envs, err := agentEnvironments(spec, item.Refs)
	if err == nil {
		err = a.checkDeclaredEnvironments(ctx, item.TenantID, envs)
	}
	if errors.Is(err, errEnvironmentUnresolved) {
		return declarative.Result{Outcome: declarative.OutcomePending, Message: err.Error()}, nil
	}
	if err != nil {
		return declarative.Result{}, err
	}
	ctx = withDeclaredWrite(ctx, item)
	row, takenOver, err := a.currentRow(ctx, item)
	if res, refused := refusedRow("agent", item.Name, err); refused {
		return res, nil
	}
	if err != nil {
		return declarative.Result{}, err
	}
	if row != nil && row.ResourceGeneration == item.Generation && row.Repository == item.Repository && slices.Equal(row.Environments, envs) {
		return agentResult(row), nil
	}

	create := agentCreateRequest(item.Name, spec, envs)
	var at *AgentType
	if row == nil {
		at, err = a.writer.CreateAgentType(ctx, create)
	} else {
		at, err = a.writer.UpdateAgentType(ctx, itemUpdateRequest(item, row.ID, create))
	}
	if err != nil && takenOver {
		err = errors.Join(err, a.store.ReleaseRows(ctx, declarative.KindAgents, item.TenantID, item.UID))
	}
	return agentWriteResult(item.Name, at, err)
}

// agentWriteResult maps the outcome of an agent create or update to the apply result.
func agentWriteResult(name string, at *AgentType, err error) (declarative.Result, error) {
	switch {
	case errors.Is(err, ErrSlugTaken):
		return nameConflictResult("agent", name), nil
	case errors.Is(err, policyclient.ErrScopeNotInVocabulary):
		// Another resource may publish the scope later, so `keelgate apply` applies this one again.
		return declarative.Result{Outcome: declarative.OutcomePending, Message: err.Error()}, nil
	case invalidAgentTypeField(err), errors.Is(err, ErrIdentityModeImmutable), errors.Is(err, ErrScopeCeiling):
		return invalidResult(err), nil
	case err != nil:
		return declarative.Result{}, fmt.Errorf("apply agent %q: %w", name, err)
	}
	return agentResult(at), nil
}

// currentRow returns the item's declared row, or nil when it has none, and whether the item just took it over. An agent
// of another writer with the slug is errHeldByAnother, and one that may not be taken over a declarative.TakeOverRefused. The
// row of a deleted and recreated resource is deleted first: a recreated agent is a new agent with a new id.
func (a *AgentApplier) currentRow(ctx context.Context, item declarative.Item) (row *AgentType, takenOver bool, err error) {
	row, err = a.store.GetAgentTypeBySlug(ctx, item.TenantID, item.Name)
	switch {
	case errors.Is(err, ErrNotFound):
		return nil, false, missingRow(item)
	case err != nil:
		return nil, false, fmt.Errorf("get agent type %q: %w", item.Name, err)
	}
	held := heldAgent(*row)
	takenOver, err = takeOver(ctx, a.store, declarative.KindAgents, item, held, func() error {
		return checkTakeOver(item, held, row, func() (bool, error) {
			now, exportErr := a.Export(ctx, item.TenantID, row.ID)
			return now.State != item.Import.TakeOver.State, exportErr
		})
	})
	if err != nil {
		return nil, false, err
	}
	if !takenOver && row.ResourceUID != item.UID {
		if err = a.writer.DeleteAgentType(ctx, row.ID); err != nil {
			return nil, false, fmt.Errorf("delete agent type of a replaced resource: %w", err)
		}
		return nil, false, nil
	}
	return row, takenOver, nil
}

// Holder says who holds the agent's name.
func (a *AgentApplier) Holder(ctx context.Context, tenantID, name string) (declarative.Holding, error) {
	row, err := a.store.GetAgentTypeBySlug(ctx, tenantID, name)
	if errors.Is(err, ErrNotFound) {
		return declarative.Holding{}, nil
	}
	if err != nil {
		return declarative.Holding{}, fmt.Errorf("get agent type %q: %w", name, err)
	}
	return declarative.Holding{Exists: true, ID: row.ID, Source: row.Source, UID: row.ResourceUID}, nil
}

// Release makes the import's agents API-built.
func (a *AgentApplier) Release(ctx context.Context, tenantID, uids string) error {
	return a.store.ReleaseRows(ctx, declarative.KindAgents, tenantID, uids)
}

// Delete soft-deletes the declared agent.
func (a *AgentApplier) Delete(ctx context.Context, tenantID, name string) error {
	row, err := a.store.GetAgentTypeBySlug(ctx, tenantID, name)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get agent type %q: %w", name, err)
	}
	if row.Source != declarative.SourceDeclared {
		return nil
	}
	err = a.writer.DeleteAgentType(withDeclaredWrite(ctx, declarative.Item{TenantID: tenantID, Name: name}), row.ID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("delete agent type %q: %w", name, err)
	}
	return nil
}

// List returns the tenant's live declared agents.
func (a *AgentApplier) List(ctx context.Context, tenantID string) ([]declarative.Declared, error) {
	return a.store.ListDeclaredAgentTypes(ctx, tenantID)
}

// agentResult is Projected once the spec is applied. Ready waits for provisioning to finish.
func agentResult(at *AgentType) declarative.Result {
	return declarative.Result{Outcome: declarative.OutcomeProjected, ID: at.ID, Ready: at.State == AgentTypeStateActive}
}

// errEnvironmentUnresolved marks an Agent environment the applier cannot attach yet.
var errEnvironmentUnresolved = errors.New("environment not resolved")

// checkDeclaredEnvironments refuses any environment that is not a declared environment of the
// tenant. API environment edits then never reach a declared agent's grant.
func (a *AgentApplier) checkDeclaredEnvironments(ctx context.Context, tenantID string, envs []AgentEnvironment) error {
	for _, e := range envs {
		env, err := a.store.GetEnvironment(ctx, tenantID, e.EnvironmentID)
		if errors.Is(err, ErrNotFound) || (err == nil && env.Source != declarative.SourceDeclared) {
			return fmt.Errorf("%w: %q is not a declared environment of this tenant", errEnvironmentUnresolved, e.EnvironmentID)
		}
		if err != nil {
			return fmt.Errorf("get environment %q: %w", e.EnvironmentID, err)
		}
	}
	return nil
}

// agentEnvironments maps the spec's environments to the ids `keelgate apply` resolved, in the order
// the store returns them: the default first, then by id.
func agentEnvironments(spec v1alpha1.AgentSpec, refs map[string]string) ([]AgentEnvironment, error) {
	envs := []AgentEnvironment{}
	for _, e := range spec.Environments {
		id := refs[declarative.RefEnvironment(e.Name)]
		if id == "" {
			return nil, fmt.Errorf("%w: %q", errEnvironmentUnresolved, e.Name)
		}
		envs = append(envs, AgentEnvironment{EnvironmentID: id, IsDefault: e.Default})
	}
	// The service marks a lone environment as the default; mirror it so a re-read compares equal.
	if len(envs) == 1 {
		envs[0].IsDefault = true
	}
	slices.SortStableFunc(envs, func(x, y AgentEnvironment) int {
		if x.IsDefault != y.IsDefault {
			if x.IsDefault {
				return -1
			}
			return 1
		}
		return strings.Compare(x.EnvironmentID, y.EnvironmentID)
	})
	return envs, nil
}

// agentCreateRequest maps an Agent's spec onto the API's create request.
func agentCreateRequest(name string, spec v1alpha1.AgentSpec, envs []AgentEnvironment) CreateAgentTypeRequest {
	modelID := spec.Model.Family + "/" + spec.Model.Name
	scopes := spec.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	mcpTools := []string{}
	for _, t := range spec.MCPTools {
		for _, tool := range t.Tools {
			mcpTools = append(mcpTools, "mcp:"+t.Server+":"+tool+":use")
		}
	}
	req := CreateAgentTypeRequest{
		Name:              spec.DisplayName,
		Slug:              name,
		Description:       spec.Description,
		SystemPrompt:      spec.SystemPrompt,
		Framework:         AgentFramework(spec.Framework),
		IdentityMode:      IdentityMode(spec.IdentityMode),
		GrantScopes:       scopes,
		Connectivity:      &Connectivity{Mode: ConnectivityMode(spec.Connectivity.Mode), Hosts: spec.Connectivity.Hosts},
		Connectors:        connectorsOf(spec.Connectors),
		MCPTools:          mcpTools,
		Environments:      envs,
		Bundles:           spec.Bundles,
		RepositoryContent: spec.RepositoryContent,
		MaxConcurrentRuns: int(spec.MaxConcurrentRuns),
		IdleTimeoutSecs:   int(spec.IdleTimeoutSecs),
		ModelID:           &modelID,
		ReasoningEffort:   effort.Level(spec.Model.ReasoningEffort),
		RunModelChoice:    RunModelChoice(spec.Model.RunChoice),
	}
	if g := spec.Guardrails; g != nil {
		req.Guardrails = &Guardrails{
			RepeatedCallWarn:  intPtr(g.RepeatedCallWarn),
			RepeatedCallPause: intPtr(g.RepeatedCallPause),
			WaitRearmWarn:     intPtr(g.WaitRearmWarn),
			WaitRearmPause:    intPtr(g.WaitRearmPause),
		}
	}
	if b := spec.Budget; b != nil {
		req.Budget = &AgentBudget{LimitUSD: b.LimitUSD, ResetCadence: b.ResetCadence, PerRunLimitUSD: b.PerRunLimitUSD}
	}
	return req
}

// itemUpdateRequest is the update that makes the agent what the item says. An import never lifts a spending limit by
// leaving it out, since it may have been set in the console.
func itemUpdateRequest(item declarative.Item, id string, c CreateAgentTypeRequest) UpdateAgentTypeRequest {
	req := agentUpdateRequest(id, c)
	if item.Import != nil && c.Budget == nil {
		req.Budget = nil
	}
	return req
}

// agentUpdateRequest replaces every field the spec owns. An unset guardrail or budget clears it,
// and an unset framework or run ceiling keeps the stored value.
func agentUpdateRequest(id string, c CreateAgentTypeRequest) UpdateAgentTypeRequest {
	req := UpdateAgentTypeRequest{
		ID:           id,
		Name:         &c.Name,
		Description:  &c.Description,
		SystemPrompt: &c.SystemPrompt,
		ModelID:      c.ModelID,
		Guardrails:   c.Guardrails,
		GrantScopes:  c.GrantScopes,
		Budget:       c.Budget,
		Connectivity: c.Connectivity,
		Connectors:   c.Connectors,
		MCPTools:     c.MCPTools,
		Environments: &c.Environments,
		Bundles:      &c.Bundles,
	}
	if req.Guardrails == nil {
		req.Guardrails = &Guardrails{}
	}
	if req.Budget == nil {
		req.Budget = &AgentBudget{}
	}
	if c.Framework != "" {
		req.Framework = &c.Framework
	}
	if c.IdentityMode != "" {
		req.IdentityMode = &c.IdentityMode
	}
	if c.MaxConcurrentRuns > 0 {
		req.MaxConcurrentRuns = &c.MaxConcurrentRuns
	}
	// An unset idleTimeoutSecs clears the stored one, like an unset guardrail.
	req.IdleTimeoutSecs = &c.IdleTimeoutSecs
	// An unset reasoningEffort returns the agent to the model's default.
	req.ReasoningEffort = &c.ReasoningEffort
	// An unset repositoryContent returns the agent to the tenant's default.
	req.RepositoryContent = OptionalBool{Set: true, Value: c.RepositoryContent}
	// An unset runChoice allows the choice again.
	req.RunModelChoice = &c.RunModelChoice
	return req
}

func intPtr(v *int32) *int {
	if v == nil {
		return nil
	}
	i := int(*v)
	return &i
}

func connectorsOf(in []v1alpha1.Connector) []Connector {
	out := make([]Connector, 0, len(in))
	for _, c := range in {
		out = append(out, Connector{Connection: c.Connection, Actions: c.Actions, Resources: c.Resources})
	}
	return out
}

// ── Grader ──────────────────────────────────────────────────────────────────

// declaredGraderStore reads and writes the rows the Grader applier projects into. It leaves those of the console
// alone.
type declaredGraderStore interface {
	GetAgentTypeBySlug(ctx context.Context, tenantID, slug string) (*AgentType, error)
	GetGraderByName(ctx context.Context, tenantID, name string) (*Grader, error)
	PutGrader(ctx context.Context, g Grader, versionSpec []byte) (*Grader, error)
	DeleteGrader(ctx context.Context, tenantID, name string) error
	ListDeclaredGraders(ctx context.Context, tenantID string) ([]declarative.Declared, error)
	graderGrantStore
}

// graderGrant sets the tenant's grading grant. *GraderPrincipal implements it.
type graderGrant interface {
	Ensure(ctx context.Context, tenantID string, modelScopes []string) error
}

// GraderApplier applies declared Graders.
type GraderApplier struct {
	store     declaredGraderStore
	principal graderGrant
}

// NewGraderApplier returns the declarative.Applier for KindGraders. principal is the tenant's
// grading principal, whose grant follows the models the tenant's Graders ask.
func NewGraderApplier(store declaredGraderStore, principal *GraderPrincipal) *GraderApplier {
	return newGraderApplier(store, principal)
}

func newGraderApplier(store declaredGraderStore, principal graderGrant) *GraderApplier {
	return &GraderApplier{store: store, principal: principal}
}

// syncGrant sets the grading grant to the models of the tenant's Graders. It runs on every
// Grader apply and delete, so a removed model leaves the grant at once. A failure fails the
// apply, and the next `keelgate apply` tries it again.
func (a *GraderApplier) syncGrant(ctx context.Context, tenantID string) error {
	return narrowGraderGrant(ctx, a.store, a.principal, tenantID)
}

// Apply validates the spec, stores its version and points the Grader named item.Name at it. A
// recreated Agent has a new id, which `keelgate apply` sends in item.Refs and the row follows.
func (a *GraderApplier) Apply(ctx context.Context, item declarative.Item) (declarative.Result, error) {
	var spec v1alpha1.GraderSpec
	if err := json.Unmarshal(item.Spec, &spec); err != nil {
		return invalidResult(fmt.Errorf("decode spec: %w", err)), nil
	}
	c, err := compileGrader(spec)
	if errors.Is(err, ErrInvalidGrader) {
		return invalidResult(err), nil
	}
	if err != nil {
		return declarative.Result{}, err
	}
	agentID, err := a.agentID(ctx, item, c.spec.Agent)
	if err != nil {
		return declarative.Result{}, err
	}
	if agentID == "" {
		return declarative.Result{Outcome: declarative.OutcomePending, Message: fmt.Sprintf("agent %q is not resolved yet", c.spec.Agent)}, nil
	}
	g := Grader{
		TenantID: item.TenantID, Name: item.Name, AgentTypeID: agentID, Description: c.spec.Description, MinPassRate: c.minPassRate,
		CurrentVersion: c.version, ResourceUID: item.UID, ResourceGeneration: item.Generation, Repository: item.Repository,
	}
	row, err := a.store.GetGraderByName(ctx, item.TenantID, item.Name)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return declarative.Result{}, fmt.Errorf("get grader %q: %w", item.Name, err)
	}
	if row != nil && row.Origin == originConsole {
		return graderNameHeld(item.Name), nil
	}
	if row != nil && sameGrader(*row, g) {
		// The grant is synced again, so a sync that failed after the write is retried here.
		if syncErr := a.syncGrant(ctx, item.TenantID); syncErr != nil {
			return declarative.Result{}, syncErr
		}
		return declarative.Result{Outcome: declarative.OutcomeProjected, ID: row.ID, Ready: true}, nil
	}
	return a.putGrader(ctx, item, g, c)
}

// putGrader stores a new or changed Grader with the model it asks added to the grading grant, then
// narrows the grant to the models the tenant's Graders ask.
func (a *GraderApplier) putGrader(ctx context.Context, item declarative.Item, g Grader, c compiledGrader) (declarative.Result, error) {
	var stored *Grader
	err := writeWithGraderGrant(ctx, a.store, a.principal, item.TenantID, modelUseScope(c.spec.Model.Family, c.spec.Model.Name),
		func(ctx context.Context) error {
			var putErr error
			stored, putErr = a.store.PutGrader(ctx, g, c.versionSpec)
			return putErr
		})
	if errors.Is(err, ErrGraderNameHeld) {
		return graderNameHeld(item.Name), a.syncGrant(ctx, item.TenantID)
	}
	if err != nil {
		return declarative.Result{}, fmt.Errorf("apply grader %q: %w", item.Name, err)
	}
	if err := a.syncGrant(ctx, item.TenantID); err != nil {
		return declarative.Result{}, err
	}
	return declarative.Result{Outcome: declarative.OutcomeProjected, ID: stored.ID, Ready: true}, nil
}

func graderNameHeld(name string) declarative.Result {
	return declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: fmt.Sprintf("a Grader named %q was added in the console", name)}
}

// agentID returns the id of the tenant's live agent named slug when it matches the id
// `keelgate apply` resolved, or "" while the two disagree, such as just after the Agent is recreated.
func (a *GraderApplier) agentID(ctx context.Context, item declarative.Item, slug string) (string, error) {
	ref := item.Refs[declarative.RefAgent(slug)]
	if ref == "" {
		return "", nil
	}
	at, err := a.store.GetAgentTypeBySlug(ctx, item.TenantID, slug)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get agent type %q: %w", slug, err)
	}
	if at.ID != ref {
		return "", nil
	}
	return at.ID, nil
}

// sameGrader reports whether a stored row already holds every field of g but its id.
func sameGrader(row, g Grader) bool {
	rate, gRate := row.MinPassRate, g.MinPassRate
	row.ID, row.AgentSlug, row.MinPassRate, g.AgentSlug, g.MinPassRate = "", "", nil, "", nil
	row.Version, row.CreatedBy, row.UpdatedBy, g.ID, g.Version, g.CreatedBy, g.UpdatedBy = 0, "", "", "", 0, "", ""
	return row == g && (rate == nil) == (gRate == nil) && (rate == nil || *rate == *gRate)
}

// Delete deletes the declared Grader and sets the grading grant to the models left.
func (a *GraderApplier) Delete(ctx context.Context, tenantID, name string) error {
	if err := a.store.DeleteGrader(ctx, tenantID, name); err != nil {
		return err
	}
	return a.syncGrant(ctx, tenantID)
}

// List returns the tenant's declared Graders.
func (a *GraderApplier) List(ctx context.Context, tenantID string) ([]declarative.Declared, error) {
	return a.store.ListDeclaredGraders(ctx, tenantID)
}

func invalidResult(err error) declarative.Result {
	return declarative.Result{Outcome: declarative.OutcomeInvalid, Message: err.Error()}
}

func nameConflictResult(kind, name string) declarative.Result {
	return declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: fmt.Sprintf("an %s named %q was created through the API", kind, name)}
}
