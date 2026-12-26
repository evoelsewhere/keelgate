package agents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
)

// What a run was started with, what is different from the version before, and the way back to an earlier version.

// ConfigChange is one difference between two configurations. A text has Before and After, a list Added and Removed.
type ConfigChange struct {
	Field   string   `json:"field"`
	Before  string   `json:"before,omitempty"`
	After   string   `json:"after,omitempty"`
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
}

// The fields of a ConfigChange. Those of restorableFields come back with a restore.
const (
	fieldInstructions = "instructions"
	fieldModel        = "model"
	fieldEffort       = "reasoning_effort"
	fieldFramework    = "framework"
	fieldSkills       = "skills"
	fieldTools        = "mcp_tools"
	fieldConnectors   = "connectors"
	fieldEnvironments = "environments"
	fieldHosts        = "hosts"
	fieldScopes       = "scopes"
	fieldSoftware     = "software"
	fieldRepository   = "repository_content"
	fieldOther        = "other"
)

// restorableFields say how an agent works. The others say what it may reach, so a restore leaves them alone: an earlier
// version may have had rights that were taken away since.
var restorableFields = []string{fieldInstructions, fieldModel, fieldEffort, fieldFramework}

// RunConfiguration is what a run was started with.
type RunConfiguration struct {
	Digest string `json:"digest"`
	// Kept is false for a run from before configurations were kept: only the digest is known.
	Kept            bool         `json:"kept"`
	Instructions    string       `json:"instructions"`
	Model           string       `json:"model"`
	ReasoningEffort effort.Level `json:"reasoning_effort"`
	Framework       string       `json:"framework"`
	Skills          []string     `json:"skills"`
	// Before is the version that the agent's runs had before this one, nil when there is none.
	Before *EarlierConfiguration `json:"before"`
}

// EarlierConfiguration is the version before another one and what changed after it.
type EarlierConfiguration struct {
	Digest    string    `json:"digest"`
	LastRunAt time.Time `json:"last_run_at"`
	// Comparable is false when the content of one of the two was not kept.
	Comparable bool           `json:"comparable"`
	Changes    []ConfigChange `json:"changes"`
}

// AgentConfiguration is one version of an agent, as its runs had it.
type AgentConfiguration struct {
	Digest     string    `json:"digest"`
	Kept       bool      `json:"kept"`
	FirstRunAt time.Time `json:"first_run_at"`
	LastRunAt  time.Time `json:"last_run_at"`
	Runs       int       `json:"runs"`
	Model      string    `json:"model"`
	// Changes are the differences from the version whose runs began before this one's, Comparable whether they are known.
	Comparable bool           `json:"comparable"`
	Changes    []ConfigChange `json:"changes"`
	// First is the version the agent began with, which has none before it.
	First bool `json:"first"`
	// InUse is true when the agent has the instructions, model, effort and harness of this version now.
	InUse bool `json:"in_use"`
}

// AgentConfigurations is the answer of the list of versions.
type AgentConfigurations struct {
	Configurations []AgentConfiguration `json:"configurations"`
	// CanRestore is true when the caller may change the agent here.
	CanRestore bool `json:"can_restore"`
	Limit      int  `json:"limit"`
}

// RestoredConfiguration is the answer to a restore.
type RestoredConfiguration struct {
	Digest string `json:"digest"`
	// Restored are the fields that changed, and NotRestored those that differ from the version and stay as they are.
	Restored    []string `json:"restored"`
	NotRestored []string `json:"not_restored"`
}

var errConfigNotKept = errors.New("the content of this version was not kept")

// configChanges lists what is different in after.
func configChanges(before, after agentConfig) []ConfigChange {
	out := []ConfigChange{}
	text := func(field, b, a string) {
		if b != a {
			out = append(out, ConfigChange{Field: field, Before: b, After: a})
		}
	}
	list := func(field string, b, a []string) {
		added, removed := without(a, b), without(b, a)
		if len(added)+len(removed) > 0 {
			out = append(out, ConfigChange{Field: field, Added: added, Removed: removed})
		}
	}
	text(fieldInstructions, before.SystemPrompt, after.SystemPrompt)
	text(fieldModel, before.Model, after.Model)
	text(fieldEffort, string(before.ReasoningEffort), string(after.ReasoningEffort))
	text(fieldFramework, before.Framework, after.Framework)
	list(fieldSkills, before.Skills, after.Skills)
	list(fieldTools, before.MCPTools, after.MCPTools)
	list(fieldConnectors, connectorLines(before), connectorLines(after))
	list(fieldEnvironments, environmentIDs(before.Environments), environmentIDs(after.Environments))
	list(fieldHosts, hostLines(before), hostLines(after))
	list(fieldScopes, before.GrantScopes, after.GrantScopes)
	list(fieldSoftware, softwareOf(before), softwareOf(after))
	text(fieldRepository, onOff(!before.RepositoryContentOff), onOff(!after.RepositoryContentOff))
	if len(out) == 0 {
		// Two digests always differ somewhere: a limit, the default environment or a setting of the install.
		out = append(out, ConfigChange{Field: fieldOther})
	}
	return out
}

// without lists the values of a that b has not.
func without(a, b []string) []string {
	var out []string
	for _, v := range a {
		if !slices.Contains(b, v) {
			out = append(out, v)
		}
	}
	return out
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// connectorLines are the rights a run had on connections: those of the brief hold its environments' too.
func connectorLines(c agentConfig) []string {
	connectors := c.Connectors
	if c.Brief != nil {
		connectors = c.Brief.Connectors
	}
	var out []string
	for _, conn := range connectors {
		on := ""
		if len(conn.Resources) > 0 {
			on = " on " + strings.Join(conn.Resources, ", ")
		}
		for _, action := range conn.Actions {
			out = append(out, conn.Connection+" "+action+on)
		}
	}
	return out
}

func hostLines(c agentConfig) []string {
	switch {
	case c.Brief == nil:
		return nil
	case c.Brief.Open:
		return []string{"any host"}
	}
	return c.Brief.Hosts
}

func softwareOf(c agentConfig) []string {
	if c.Brief == nil {
		return nil
	}
	return c.Brief.Software
}

// earlier is before with what changed after it.
func earlier(before storedConfig, ranAt time.Time, after storedConfig) *EarlierConfiguration {
	out := &EarlierConfiguration{Digest: before.Digest, LastRunAt: ranAt, Changes: []ConfigChange{}}
	if before.Config != nil && after.Config != nil {
		out.Comparable, out.Changes = true, configChanges(*before.Config, *after.Config)
	}
	return out
}

// worksLike reports whether at has the restorable fields of c now.
func (at AgentType) worksLike(c agentConfig) bool {
	return at.SystemPrompt == c.SystemPrompt && at.model() == c.Model && at.ReasoningEffort == c.ReasoningEffort &&
		string(at.Framework) == c.Framework
}

// RunConfiguration returns what a run was started with. The caller must be able to read the run and its agent: the
// instructions belong to the agent. ErrNotFound covers both, and a run that did not get as far as a configuration.
func (s *RunService) RunConfiguration(ctx context.Context, runID string) (*RunConfiguration, error) {
	run, at, err := s.loadRunForAction(ctx, runID, "read")
	if err != nil {
		return nil, err
	}
	if err = s.authz.checkAgentType(ctx, *at); errors.Is(err, ErrForbidden) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if s.configs == nil || run.AgentConfig == nil {
		return nil, ErrNotFound
	}
	c, err := s.configs.AgentConfig(ctx, run.TenantID, *run.AgentConfig)
	if err != nil {
		return nil, err
	}
	out := &RunConfiguration{Digest: c.Digest, Skills: []string{}}
	if c.Config != nil {
		out.Kept, out.Instructions, out.Model = true, c.Config.SystemPrompt, c.Config.Model
		out.ReasoningEffort, out.Framework, out.Skills = c.Config.ReasoningEffort, c.Config.Framework, c.Config.Skills
	}
	before, ranAt, found, err := s.configs.ConfigBefore(ctx, run.TenantID, run.AgentTypeID, c.Digest, run.CreatedAt)
	if err != nil {
		return nil, err
	}
	if found {
		out.Before = earlier(before, ranAt, c)
	}
	return out, nil
}

// SetConfigStore reads and restores the versions of an agent.
func (s *AgentTypeService) SetConfigStore(store configStore) { s.configs = store }

// Configurations lists the versions the agent's runs had, the one used last first.
func (s *AgentTypeService) Configurations(ctx context.Context, id string) (*AgentConfigurations, error) {
	at, err := s.GetAgentType(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &AgentConfigurations{Configurations: []AgentConfiguration{}, Limit: maxConfigVersions}
	if s.configs == nil {
		return out, nil
	}
	// One more than the page, to say what the oldest one on it changed.
	versions, err := s.configs.AgentConfigVersions(ctx, at.TenantID, at.ID, maxConfigVersions+1)
	if err != nil {
		return nil, err
	}
	byStart := slices.Clone(versions)
	slices.SortStableFunc(byStart, func(a, b configVersion) int { return a.FirstRunAt.Compare(b.FirstRunAt) })
	for i, v := range versions {
		if i == maxConfigVersions {
			break
		}
		c := AgentConfiguration{Digest: v.Digest, Kept: v.Config != nil, FirstRunAt: v.FirstRunAt, LastRunAt: v.LastRunAt, Runs: v.Runs, Changes: []ConfigChange{}}
		if v.Config != nil {
			c.Model, c.InUse = v.Config.Model, at.worksLike(*v.Config)
		}
		place := slices.IndexFunc(byStart, func(b configVersion) bool { return b.Digest == v.Digest })
		c.First = place == 0 && len(versions) <= maxConfigVersions
		if place > 0 {
			e := earlier(byStart[place-1].storedConfig, byStart[place-1].LastRunAt, v.storedConfig)
			c.Comparable, c.Changes = e.Comparable, e.Changes
		}
		out.Configurations = append(out.Configurations, c)
	}
	out.CanRestore = refuseAPIWrite(ctx, s.authoring, at.TenantID, at.Source) == nil &&
		s.authz.checkAgentTypeModeWrite(ctx, at.IdentityMode.OrDefault()) == nil
	return out, nil
}

// RestoreConfiguration gives the agent the instructions, model, effort and harness of an earlier version of its own. It is
// an edit like any other, with the same checks, and changes no right but that to use the model.
func (s *AgentTypeService) RestoreConfiguration(ctx context.Context, id, digest string) (*RestoredConfiguration, error) {
	at, err := s.GetAgentType(ctx, id)
	if err != nil {
		return nil, err
	}
	if s.configs == nil {
		return nil, ErrNotFound
	}
	versions, err := s.configs.AgentConfigVersions(ctx, at.TenantID, at.ID, maxConfigVersions)
	if err != nil {
		return nil, err
	}
	// Only a version of this agent: the digest of another one must not be a way to read its instructions.
	i := slices.IndexFunc(versions, func(v configVersion) bool { return v.Digest == digest })
	switch {
	case i < 0:
		return nil, ErrNotFound
	case versions[i].Config == nil:
		return nil, errConfigNotKept
	}
	c := *versions[i].Config
	out := &RestoredConfiguration{Digest: digest, Restored: []string{}, NotRestored: notRestored(versions, c)}
	// A run whose starter chose its model is a version that the agent itself never worked by.
	req := UpdateAgentTypeRequest{ID: id, restores: versions[i].Own && isPerson(ctx)}
	if at.SystemPrompt != c.SystemPrompt {
		req.SystemPrompt, out.Restored = &c.SystemPrompt, append(out.Restored, fieldInstructions)
	}
	if at.model() != c.Model && c.Model != "" {
		req.ModelID, out.Restored = &c.Model, append(out.Restored, fieldModel)
	}
	if at.ReasoningEffort != c.ReasoningEffort {
		req.ReasoningEffort, out.Restored = &c.ReasoningEffort, append(out.Restored, fieldEffort)
	}
	if string(at.Framework) != c.Framework {
		framework := AgentFramework(c.Framework)
		req.Framework, out.Restored = &framework, append(out.Restored, fieldFramework)
	}
	if len(out.Restored) == 0 {
		return out, nil
	}
	if _, err = s.UpdateAgentType(ctx, req); err != nil {
		return nil, err
	}
	return out, nil
}

// notRestored are the fields a restore leaves alone and that differ from the latest version.
func notRestored(versions []configVersion, c agentConfig) []string {
	out := []string{}
	if versions[0].Config == nil {
		return out
	}
	for _, change := range configChanges(c, *versions[0].Config) {
		if change.Field != fieldOther && !slices.Contains(restorableFields, change.Field) {
			out = append(out, change.Field)
		}
	}
	return out
}

func (c *Controller) bootAgentConfigs(mux *api.Mux) {
	mux.Handle("GET /api/v1/runs/{id}/configuration", c.handleRunConfiguration)
	mux.Handle("GET /api/v1/agent-types/{id}/configurations", c.handleAgentConfigurations)
	mux.Handle("POST /api/v1/agent-types/{id}/configurations/{digest}/restore", c.handleRestoreConfiguration)
}

func (c *Controller) handleRunConfiguration(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	out, err := c.runs.RunConfiguration(ctx, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "no configuration to show for this run", nil), nil)
		return
	}
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to read the run's configuration", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}

func (c *Controller) handleAgentConfigurations(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	out, err := c.agentTypes.Configurations(ctx, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "agent type not found", nil), nil)
		return
	}
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to read the agent's versions", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}

func (c *Controller) handleRestoreConfiguration(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	out, err := c.agentTypes.RestoreConfiguration(ctx, r.PathValue("id"), r.PathValue("digest"))
	switch {
	case err == nil:
		api.JSON(ctx, w, c.logger, http.StatusOK, out)
	case errors.Is(err, errConfigNotKept):
		api.ErrorResponse(ctx, w, c.logger, api.ConflictError(api.ErrCodeConflict, err.Error(), nil), nil)
	default:
		c.agentUpdateRefused(ctx, w, fmt.Errorf("restore configuration: %w", err))
	}
}
