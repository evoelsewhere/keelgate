package agents

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// The way back from the rows of agents and environments to the resources that declared_appliers.go reads.

// Export returns the environment with the id as its resource.
func (a *EnvironmentApplier) Export(ctx context.Context, tenantID, id string) (declarative.Exported, error) {
	env, err := a.store.GetEnvironment(ctx, tenantID, id)
	if errors.Is(err, ErrNotFound) {
		return declarative.Exported{}, declarative.ErrNoItem
	}
	if err != nil {
		return declarative.Exported{}, fmt.Errorf("get environment %q: %w", id, err)
	}
	return exported(env.Slug, environmentAsSpec(*env))
}

func exported(name string, spec any) (declarative.Exported, error) {
	raw, err := json.Marshal(spec)
	if err != nil {
		return declarative.Exported{}, fmt.Errorf("encode the spec of %q: %w", name, err)
	}
	return declarative.Exported{Name: name, Spec: raw, State: declarative.StateOf(name, raw)}, nil
}

// environmentAsSpec is the way back from environmentRequest.
func environmentAsSpec(env Environment) v1alpha1.EnvironmentSpec {
	spec := v1alpha1.EnvironmentSpec{
		DisplayName: env.Name, Description: env.Description, SandboxImage: env.SandboxImage,
		Size:        v1alpha1.EnvironmentSize{CPU: env.Size.CPU, Memory: env.Size.Memory, Disk: env.Size.Disk},
		EgressHosts: env.EgressHosts, Connectors: connectorSpecs(env.Connectors), SetupScript: env.SetupScript,
	}
	for _, s := range env.Software {
		spec.Software = append(spec.Software, v1alpha1.EnvironmentSoftware{Name: s.Name, Version: s.Version, Memory: s.Memory})
	}
	for _, v := range env.Variables {
		spec.Variables = append(spec.Variables, v1alpha1.EnvironmentVariable{Name: v.Name, Value: v.Value})
	}
	return spec
}

func connectorSpecs(in []Connector) []v1alpha1.Connector {
	var out []v1alpha1.Connector
	for _, c := range in {
		out = append(out, v1alpha1.Connector{Connection: c.Connection, Actions: c.Actions, Resources: c.Resources})
	}
	return out
}

// Change says that an environment has no form for a change of its file.
func (a *EnvironmentApplier) Change(context.Context, string, string, declarative.Change) (declarative.Changed, error) {
	return declarative.Changed{Problem: "An environment of a repository is changed in its file."}, nil
}

// Export returns the agent with the id as its resource, with the budget that its grant holds.
func (a *AgentApplier) Export(ctx context.Context, tenantID, id string) (declarative.Exported, error) {
	at, err := a.storedItem(ctx, tenantID, id)
	if err != nil {
		return declarative.Exported{}, err
	}
	return a.exported(ctx, *at)
}

// storedItem returns the agent with its budget.
func (a *AgentApplier) storedItem(ctx context.Context, tenantID, id string) (*AgentType, error) {
	at, err := a.store.GetAgentType(ctx, id)
	if errors.Is(err, ErrNotFound) || (err == nil && (at.TenantID != tenantID || at.TrialOf != "")) {
		return nil, declarative.ErrNoItem
	}
	if err != nil {
		return nil, fmt.Errorf("get agent type %q: %w", id, err)
	}
	// An export without the budget would lift it.
	if at.Budget, err = a.writer.AgentBudget(ctx, *at); err != nil {
		return nil, fmt.Errorf("get the budget of agent %q: %w", at.Slug, err)
	}
	return at, nil
}

func (a *AgentApplier) exported(ctx context.Context, at AgentType) (declarative.Exported, error) {
	names := map[string]string{}
	for _, e := range at.Environments {
		env, err := a.store.GetEnvironment(ctx, at.TenantID, e.EnvironmentID)
		if err != nil {
			return declarative.Exported{}, fmt.Errorf("get environment %q: %w", e.EnvironmentID, err)
		}
		names[e.EnvironmentID] = env.Slug
	}
	spec, unsaid := agentAsSpec(at, names)
	if unsaid != "" {
		return declarative.Exported{Name: at.Slug, Unsaid: unsaid}, nil
	}
	out, err := exported(at.Slug, spec)
	for _, e := range at.Environments {
		out.Environments = append(out.Environments, e.EnvironmentID)
	}
	return out, err
}

// Change returns the agent as its resource is and as it would be after the update that the change holds.
func (a *AgentApplier) Change(ctx context.Context, tenantID, id string, change declarative.Change) (declarative.Changed, error) {
	at, err := a.storedItem(ctx, tenantID, id)
	if err != nil {
		return declarative.Changed{}, err
	}
	var out declarative.Changed
	if out.Before, err = a.exported(ctx, *at); err != nil {
		return declarative.Changed{}, err
	}
	var req UpdateAgentTypeRequest
	if err = json.Unmarshal(change.Request, &req); err != nil {
		return declarative.Changed{Problem: "the change is not an update of an agent: " + err.Error()}, nil
	}
	if req.FactoryID != nil {
		return declarative.Changed{Problem: "An agent of a repository stays in its factory."}, nil
	}
	had := budgeted(at.Budget)
	err = a.writer.ApplyForFile(ctx, at, req)
	if invalidAgentTypeField(err) || errors.Is(err, ErrIdentityModeImmutable) {
		return declarative.Changed{Problem: err.Error()}, nil
	}
	if err != nil {
		return declarative.Changed{}, err
	}
	if out.After, err = a.exported(ctx, *at); err != nil {
		return declarative.Changed{}, err
	}
	if had && !budgeted(at.Budget) && out.After.Unsaid == "" {
		// A sync keeps the budget of an agent whose file names none, so the file has to say that there is none.
		if out.After.Spec, err = withField(out.After.Spec, "budget", map[string]any{}); err != nil {
			return declarative.Changed{}, err
		}
	}
	out.Problem = cmp.Or(out.Before.Unsaid, out.After.Unsaid)
	return out, nil
}

func budgeted(b *AgentBudget) bool { return b != nil && (b.LimitUSD > 0 || b.PerRunLimitUSD > 0) }

func withField(raw json.RawMessage, key string, value any) (json.RawMessage, error) {
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("read a spec: %w", err)
	}
	fields[key] = value
	return json.Marshal(fields)
}

// ApplyForFile applies the update to at as an edit would, and saves nothing.
func (s *AgentTypeService) ApplyForFile(ctx context.Context, at *AgentType, req UpdateAgentTypeRequest) error {
	if err := s.validateAgentTypeUpdate(ctx, at, req); err != nil {
		return err
	}
	if err := s.applyBundleUpdate(ctx, at, req.Bundles); err != nil {
		return err
	}
	applyAgentTypeUpdates(at, req)
	if req.ModelID != nil && (req.GrantScopes == nil || !hasInferenceScope(req.GrantScopes)) {
		at.GrantScopes = reconcileInferenceScopes(at.GrantScopes, at.ModelID)
	}
	return nil
}

// agentAsSpec is the way back from agentCreateRequest. environments are the slugs by id. unsaid says why a file cannot hold the
// agent.
func agentAsSpec(at AgentType, environments map[string]string) (spec v1alpha1.AgentSpec, unsaid string) {
	modelID := ""
	if at.ModelID != nil {
		modelID = *at.ModelID
	}
	family, model, ok := strings.Cut(modelID, "/")
	if !ok || family == "" || model == "" {
		return spec, "It has no model of its own, and a file has to name one."
	}
	spec = v1alpha1.AgentSpec{
		DisplayName: at.Name, Description: at.Description, SystemPrompt: at.SystemPrompt, Framework: string(at.Framework),
		IdentityMode: string(at.IdentityMode.OrDefault()),
		Model:        v1alpha1.AgentModel{ModelRef: v1alpha1.ModelRef{Family: family, Name: model}, ReasoningEffort: string(at.ReasoningEffort)},
		Bundles:      at.Bundles, RepositoryContent: at.RepositoryContent, Connectors: connectorSpecs(at.Connectors), Scopes: ownScopes(at.GrantScopes, modelID),
		MaxConcurrentRuns: int32(at.MaxConcurrentRuns), IdleTimeoutSecs: int32(at.IdleTimeoutSecs), //nolint:gosec // Both are bounded far below.
	}
	if at.RunModelChoice.OrDefault() == RunModelFixed {
		spec.Model.RunChoice = string(RunModelFixed)
	}
	if at.Connectivity.Mode != "" && at.Connectivity.Mode != ConnectivityNone || len(at.Connectivity.Hosts) > 0 {
		spec.Connectivity = v1alpha1.Connectivity{Mode: string(at.Connectivity.Mode), Hosts: at.Connectivity.Hosts}
	}
	for _, e := range at.Environments {
		spec.Environments = append(spec.Environments, v1alpha1.AgentEnvironment{Name: environments[e.EnvironmentID], Default: e.IsDefault})
	}
	if spec.MCPTools, ok = toolSpecs(at.MCPTools); !ok {
		return spec, "It may call every tool of an MCP server, and a file has to name each tool."
	}
	if g := at.Guardrails; g != (Guardrails{}) {
		spec.Guardrails = &v1alpha1.Guardrails{
			RepeatedCallWarn: int32Ptr(g.RepeatedCallWarn), RepeatedCallPause: int32Ptr(g.RepeatedCallPause),
			WaitRearmWarn: int32Ptr(g.WaitRearmWarn), WaitRearmPause: int32Ptr(g.WaitRearmPause),
		}
	}
	if b := at.Budget; budgeted(b) {
		spec.Budget = &v1alpha1.AgentBudget{LimitUSD: b.LimitUSD, ResetCadence: b.ResetCadence, PerRunLimitUSD: b.PerRunLimitUSD}
	}
	return spec, ""
}

// ownScopes leaves out the scopes that follow from the model. In a file they would stay behind when somebody changes the model
// there, and the agent could not call the new one.
func ownScopes(scopes []string, modelID string) []string {
	derived := deriveInferenceScopes(modelID)
	if of := inferenceScopes(scopes); len(of) != len(derived) || slices.ContainsFunc(of, func(s string) bool { return !slices.Contains(derived, s) }) {
		return scopes
	}
	return slices.DeleteFunc(slices.Clone(scopes), func(s string) bool { return slices.Contains(derived, s) })
}

// toolSpecs groups mcp:<server>:<tool>:use scopes by server. ok is false for one that names no tool.
func toolSpecs(scopes []string) (out []v1alpha1.MCPTools, ok bool) {
	tools := map[string][]string{}
	for _, scope := range scopes {
		server, tool, found := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(scope, "mcp:"), ":use"), ":")
		if !found || server == "" || tool == "" {
			return nil, false
		}
		tools[server] = append(tools[server], tool)
	}
	for _, server := range slices.Sorted(maps.Keys(tools)) {
		out = append(out, v1alpha1.MCPTools{Server: server, Tools: tools[server]})
	}
	return out, true
}

func int32Ptr(v *int) *int32 {
	if v == nil {
		return nil
	}
	i := int32(*v) //nolint:gosec // A guardrail is a small count.
	return &i
}

// AgentBudget returns the budget on the agent's grant, nil for none.
func (s *AgentTypeService) AgentBudget(ctx context.Context, at AgentType) (*AgentBudget, error) {
	return s.runtime.GetAgentBudget(ctx, at)
}
