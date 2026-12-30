package agents

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// RunOutcomes counts the runs that finished in a window.
type RunOutcomes struct {
	Completed int64 `json:"completed"`
	Failed    int64 `json:"failed"`
}

// ── Agent Types ───────────────────────────────────────────────────────────────

type AgentTypeState string

const (
	AgentTypeStateProvisioning AgentTypeState = "provisioning"
	AgentTypeStateActive       AgentTypeState = "active"
	AgentTypeStateDeleting     AgentTypeState = "deleting"
	// AgentTypeStateDeleted is terminal. The row stays so the agent's runs keep their history.
	AgentTypeStateDeleted AgentTypeState = "deleted"
)

// IsDeleted reports whether the agent type was deleted. Its slug may belong to a newer agent.
func (at AgentType) IsDeleted() bool { return at.State == AgentTypeStateDeleted }

// AgentFramework identifies the CLI framework running inside agent instances.
type AgentFramework string

const (
	AgentFrameworkClaudeCode AgentFramework = "claude-code"
	AgentFrameworkCodex      AgentFramework = "codex"
	AgentFrameworkEvo        AgentFramework = "evo"
	// These constants must be entries in the shared list; TestAgentFrameworkConstantsAreSupported checks it.
)

// IdentityMode is an agent type's identity model — who the agent acts as.
// Autonomous agents act on their own provisioned grant; delegated agents act on
// behalf of the person who runs them, bounded by the intersection of the agent's
// grant and the delegator's live access. Set at creation and immutable
// thereafter.
type IdentityMode string

const (
	// IdentityModeAutonomous — the agent acts as itself, on its own grant (default).
	IdentityModeAutonomous IdentityMode = "autonomous"
	// IdentityModeDelegated — the agent acts on behalf of the person who runs it;
	// its grant is a ceiling, not an entitlement, and every action requires valid
	// delegation context (fail-closed).
	IdentityModeDelegated IdentityMode = "delegated"
)

// Validate checks the identity mode is a known value. Empty is accepted and
// normalised to autonomous at create time.
func (m IdentityMode) Validate() error {
	switch m {
	case IdentityModeAutonomous, IdentityModeDelegated, "":
		return nil
	default:
		return fmt.Errorf("identity mode %q is invalid: want autonomous or delegated", m)
	}
}

// OrDefault returns the mode with empty normalised to autonomous.
func (m IdentityMode) OrDefault() IdentityMode {
	if m == "" {
		return IdentityModeAutonomous
	}
	return m
}

// IsDelegated reports whether runs of this type execute with a person's
// authority rather than the agent's own.
//
// A named predicate rather than the comparison spelled out at each site: it
// decides who may start a run, whether a delegation is minted, and what the
// sandbox is allowed to do, and an empty mode has to normalise to autonomous
// every time. One spelling that cannot drift.
func (t AgentType) IsDelegated() bool {
	return t.IdentityMode.OrDefault() == IdentityModeDelegated
}

// ConnectivityMode is an agent type's outbound egress posture — the platform's
// reachability gate for the agent's sandboxes. It compiles to egress:<host>:connect
// scopes enforced at the sandbox OPA. See the egress-gateway ADR (Amendment
// 2026-06-07): connections are a credential overlay; this posture decides what a
// sandbox may reach at all.
type ConnectivityMode string

const (
	// ConnectivityNone — no external egress (default; deny-by-default).
	ConnectivityNone ConnectivityMode = "none"
	// ConnectivityWhitelist — egress only to the listed host patterns.
	ConnectivityWhitelist ConnectivityMode = "whitelist"
	// ConnectivityOpen — egress to any host (the egress gateway + connection
	// registry still gate credentialed destinations).
	ConnectivityOpen ConnectivityMode = "open"
)

// Connectivity is an agent type's egress posture. Hosts is consulted only in
// whitelist mode and holds host patterns (exact, "*", or "*.suffix"), IPv4/DNS
// only.
type Connectivity struct {
	Mode  ConnectivityMode `json:"mode"`
	Hosts []string         `json:"hosts,omitempty"`
}

// Validate checks the posture is well-formed. Whitelist hosts must be IPv4/DNS
// host patterns (exact, "*", or "*.suffix") with no whitespace, ":" (an IPv6
// literal or port), or "/" — mirroring the egress scope rules the policy
// service enforces, so a bad host is rejected at config time, not silently at
// grant-reconcile time.
func (c Connectivity) Validate() error {
	switch c.Mode {
	case ConnectivityNone, ConnectivityOpen, "":
		return nil
	case ConnectivityWhitelist:
		for _, h := range c.Hosts {
			if strings.TrimSpace(h) == "" {
				return fmt.Errorf("connectivity whitelist host must not be empty")
			}
			if strings.ContainsAny(h, " \t:/") {
				return fmt.Errorf("connectivity host %q is invalid: IPv4/DNS hostnames only (no spaces, ':' or '/')", h)
			}
		}
		return nil
	default:
		return fmt.Errorf("connectivity mode %q is invalid: want none, whitelist, or open", c.Mode)
	}
}

// EgressScopes compiles the posture into the egress scope set granted to the
// agent principal:
//
//	none       → (nothing)
//	open       → ["egress:connect"]   (the 2-part form the rego reads as any host)
//	whitelist  → ["egress:<host>:connect", …] for each non-empty host
func (c Connectivity) EgressScopes() []string {
	switch c.Mode {
	case ConnectivityOpen:
		return []string{"egress:connect"}
	case ConnectivityWhitelist:
		scopes := make([]string, 0, len(c.Hosts))
		for _, h := range c.Hosts {
			// Lowercase to match: the egress gateway / OPA normalize the CONNECT
			// host to lowercase before comparing, so a scope built from a
			// mixed-case whitelist entry (e.g. "GitHub.com") would never match and
			// egress would be silently denied.
			if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
				scopes = append(scopes, "egress:"+h+":connect")
			}
		}
		return scopes
	default: // none or unset
		return nil
	}
}

// Connector attaches a registered credential connection to an agent type and the
// actions the agent may invoke through it. It is the credential parallel to
// Connectivity: where Connectivity compiles hosts to egress:<host>:connect, a
// Connector compiles to connection:<connection>:<action> grants. The connection
// itself — its adapter, secret, and scope_ceiling — is registered once at the
// tenant level on the egress gateway; a Connector records which agents may use it
// and for which actions.
type Connector struct {
	Connection string   `json:"connection"` // registered connection name, e.g. "github"
	Actions    []string `json:"actions"`    // adapter actions, e.g. ["contents:read","issues:write"]
	// Resources optionally narrows the attachment to specific upstream
	// resources (repositories, the adapter's qualifier
	// dimension). Empty means all resources: the compiled scopes stay
	// unqualified, which the covers hierarchy makes the parent of every
	// qualified form.
	Resources []string `json:"resources,omitempty"`
}

// AgentBudget is the spending configuration applied to the agent's policy
// grant. Not persisted by keelgate-agents — the grant is the source of truth
// (budgets live in policy, one place); this struct carries the desired value
// through create/update and the current value on reads. Both limits zero =
// remove the budget.
type AgentBudget struct {
	// LimitUSD is the per-window ceiling (0 = none).
	LimitUSD float64 `json:"limit_usd,omitempty"`
	// ResetCadence is "weekly" or "monthly" (default monthly).
	ResetCadence string `json:"reset_cadence,omitempty"`
	// PerRunLimitUSD is the windowless per-run ceiling (0 = none).
	PerRunLimitUSD float64 `json:"per_run_limit_usd,omitempty"`
}

// AgentEnvironment attaches an environment to an agent.
type AgentEnvironment struct {
	EnvironmentID string `json:"environment_id"`
	IsDefault     bool   `json:"is_default"`
}

// AgentType defines a category of managed agent within a tenant.
// An active AgentType's instances are pool instances of its tenant bound to it.
type AgentType struct {
	ID           string         `json:"id"`
	TenantID     string         `json:"tenant_id"`
	Name         string         `json:"name"`
	Slug         string         `json:"slug"`
	Description  string         `json:"description"`
	SystemPrompt string         `json:"system_prompt"`
	Framework    AgentFramework `json:"framework"`
	// IdentityMode is the agent's identity model (autonomous or delegated).
	// Immutable after creation.
	IdentityMode IdentityMode `json:"identity_mode"`
	GrantScopes  []string     `json:"grant_scopes"`
	Connectivity Connectivity `json:"connectivity"`
	Connectors   []Connector  `json:"connectors,omitempty"`
	// MCPTools are the governed MCP tools this agent may call through the
	// tool-gateway, as mcp:<server>:<tool>:use scopes. A first-class field the
	// backend composes into EffectiveGrantScopes (like Connectors); the coarse
	// mcp:invoke gate is derived there, not stored.
	MCPTools []string `json:"mcp_tools,omitempty"`
	// EffectiveConnectors are the agent's own connectors merged with its environments', by connection.
	// Only a list read with include=effective_access fills it; it is not stored.
	EffectiveConnectors []Connector `json:"effective_connectors,omitempty"`
	// Environments are the sandboxes this agent may run in, one of them the default; none means keelgate-base.
	// Their egress and connectors join the agent's grant.
	Environments []AgentEnvironment `json:"environments"`
	// Bundles are the slugs of the skill bundles assigned to the agent, in slug
	// order. A read leaves out a slug whose bundle no longer exists. Each
	// compiles to a skills:bundle:<slug>:use scope in EffectiveGrantScopes.
	Bundles []string `json:"bundles"`
	// RepositoryContent is whether runs use what their repositories bring. nil takes the tenant's default.
	RepositoryContent *bool `json:"repository_content"`
	// RepositoryContentEffective is the setting in force. Only a read of the store sets it; nil is on.
	RepositoryContentEffective *bool `json:"repository_content_effective,omitempty"`
	// MaxConcurrentRuns caps the agent's concurrent runs.
	MaxConcurrentRuns int `json:"max_concurrent_runs"`
	// IdleTimeoutSecs is how long the agent's runs stay idle before their session closes, when a person or another
	// agent starts them, or a person messages them. It never applies to a run a trigger started until a person messages it.
	// Zero takes the install's idle timeout.
	IdleTimeoutSecs int `json:"idle_timeout_secs,omitempty"`
	// Guardrails are the loop-guard thresholds; unset fields take the platform defaults.
	Guardrails Guardrails `json:"guardrails"`
	// CreatedBy is the token subject that created the type; the owner check in Authz reads it.
	// A declared agent has resource:<namespace>/<name>.
	CreatedBy string `json:"created_by,omitempty"`
	// Source is declarative.SourceAPI or SourceDeclared. A declared row is read-only through the API.
	Source string `json:"source"`
	// ResourceUID is the UID of the Agent resource a declared row projects.
	ResourceUID string `json:"-"`
	// ResourceGeneration is the resource generation the declared row last applied.
	ResourceGeneration int64 `json:"-"`
	// Repository is the repository that drives a declared row, if its resource names one.
	Repository string `json:"repository,omitempty"`
	// FactoryID is the factory the agent belongs to, by what its row says. Empty, or a factory that is gone, is
	// GeneralFactory.
	FactoryID string         `json:"factory_id,omitempty"`
	State     AgentTypeState `json:"state"`
	// ActivatedAt is when the type last became active; zero if it never has. The run start budget runs from it.
	ActivatedAt time.Time `json:"activated_at"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	ModelID     *string   `json:"model_id,omitempty"`
	// RunModelChoice says whether people may choose the model and effort of one run.
	RunModelChoice RunModelChoice `json:"run_model_choice"`
	// ReasoningEffort is how much the model thinks. Empty is the model's default.
	ReasoningEffort effort.Level `json:"reasoning_effort,omitempty"`
	// Budget mirrors the budget on the agent's policy grant. Transient: only
	// CreationBudget is written to the agent_types table; populated on detail reads and carried
	// as the desired state during grant reconciliation.
	Budget *AgentBudget `json:"budget,omitempty"`
	// CreationBudget is the budget the agent was created with, stored until the agent is active and its grant holds the
	// budget. A creation that a restart cut off is finished with it.
	CreationBudget *AgentBudget `json:"-"`
	// TrialOf is the id of the agent whose versions this hidden one tries. It is in no list, and only comparisons run it.
	TrialOf string `json:"trial_of,omitempty"`
	// untriedReason is why a person saves this version past the gate. It goes into the event of the update and is not stored.
	untriedReason string
	// FactoryLimit is what the factory allows its agents, nil for no limit. It is set on the read of one agent.
	FactoryLimit *policy.FactoryLimit `json:"factory_limit,omitempty"`
	// CanRun and CanEdit are the caller's own permissions on this agent, set per
	// request on reads: CanRun by the run-start check, CanEdit by the mode write
	// check. Triggers ask CanRun for a caller before binding. Absent means not
	// computed: write responses leave them unset. Never stored.
	CanRun  *bool `json:"can_run,omitempty"`
	CanEdit *bool `json:"can_edit,omitempty"`
	// CanDelete is set like CanEdit but by the delete check: mode write, and no
	// delegated caller on an autonomous agent. The scope ceiling does not apply.
	CanDelete *bool `json:"can_delete,omitempty"`
}

// ConnectorScopes compiles the attached connectors into the connection scope set
// granted to the agent principal. An unrestricted connector compiles each action
// to connection:<connection>:<action> (the action fragment keeps its own ':',
// e.g. "contents:read", so the scope is connection:<name>:<category>:<verb>).
// A connector with Resources compiles the qualifier into each category action —
// connection:<name>:<category>:<resource>:<verb> — one scope per selected
// resource. Single-word actions ("use") take no qualifier and stay unqualified.
// Empty connection names or actions are skipped.
func (at AgentType) ConnectorScopes() []string {
	scopes := make([]string, 0, len(at.Connectors))
	for _, c := range at.Connectors {
		name := strings.TrimSpace(c.Connection)
		if name == "" {
			continue
		}
		resources := make([]string, 0, len(c.Resources))
		for _, r := range c.Resources {
			if r = strings.ToLower(strings.TrimSpace(r)); r != "" {
				resources = append(resources, r)
			}
		}
		for _, a := range c.Actions {
			if a = strings.TrimSpace(a); a == "" {
				continue
			}
			i := strings.LastIndex(a, ":")
			if len(resources) == 0 || i <= 0 {
				scopes = append(scopes, "connection:"+name+":"+a)
				continue
			}
			category, verb := a[:i], a[i+1:]
			for _, r := range resources {
				scopes = append(scopes, "connection:"+name+":"+category+":"+r+":"+verb)
			}
		}
	}
	return scopes
}

// deriveInferenceScopes returns the inference grant scopes for a model id:
// inference:invoke, plus the fine-grained inference:{family}:{name}:use when the id
// is a two-segment family/name (e.g. anthropic/claude-sonnet-4-6). This is the
// single source of truth for inference grant derivation — clients (keelgate-mcp, the
// frontend BFF) declare model_id and do NOT derive.
func deriveInferenceScopes(modelID string) []string {
	scopes := []string{"inference:invoke"}
	if parts := strings.Split(modelID, "/"); len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		scopes = append(scopes, modelUseScope(parts[0], parts[1]))
	}
	return scopes
}

// modelUseScope is the scope the inference gateway checks to call the model family/name.
func modelUseScope(family, name string) string {
	return "inference:" + family + ":" + name + ":use"
}

// model is the agent's model id, empty when it has none.
func (at AgentType) model() string {
	if at.ModelID == nil {
		return ""
	}
	return *at.ModelID
}

// inferenceScopes returns the inference:* scopes among scopes.
func inferenceScopes(scopes []string) []string {
	var out []string
	for _, s := range scopes {
		if strings.HasPrefix(s, "inference:") {
			out = append(out, s)
		}
	}
	return out
}

// hasInferenceScope reports whether any scope is an inference:* scope. An explicit
// inference scope on a create/update suppresses auto-derivation (caller override).
func hasInferenceScope(scopes []string) bool {
	for _, s := range scopes {
		if strings.HasPrefix(s, "inference:") {
			return true
		}
	}
	return false
}

// applyDerivedInferenceScopes appends the inference scopes derived from modelID to
// grantScopes, unless the caller already supplied an explicit inference:* scope
// (which is taken as an override and suppresses derivation).
func applyDerivedInferenceScopes(grantScopes []string, modelID *string) []string {
	if hasInferenceScope(grantScopes) {
		return grantScopes
	}
	model := ""
	if modelID != nil {
		model = *modelID
	}
	return append(grantScopes, deriveInferenceScopes(model)...)
}

// reconcileInferenceScopes strips any inference:* scopes from grantScopes and
// re-derives them from modelID, so the inference grant always matches the current
// model after a model change. Non-inference scopes are preserved in order.
func reconcileInferenceScopes(grantScopes []string, modelID *string) []string {
	kept := make([]string, 0, len(grantScopes))
	for _, s := range grantScopes {
		if !strings.HasPrefix(s, "inference:") {
			kept = append(kept, s)
		}
	}
	model := ""
	if modelID != nil {
		model = *modelID
	}
	return append(kept, deriveInferenceScopes(model)...)
}

// mcpInvokeScope is the coarse gate a caller needs to reach the MCP tool-gateway
// at all; the per-tool decision is enforced there. Mirrors toolgateway.mcpInvokeScope.
const mcpInvokeScope = "mcp:invoke"

// MCPToolScopes compiles the agent's governed MCP tool grants into policy scopes:
// the granted mcp:<server>:<tool>:use tools plus the coarse mcp:invoke gate, so a
// granted agent both clears the gateway's coarse gate and is admitted per tool.
// Empty when nothing is granted. The parallel to ConnectorScopes / EgressScopes —
// composed into EffectiveGrantScopes, so the gate can never drift from the tools.
func (at AgentType) MCPToolScopes() []string {
	if len(at.MCPTools) == 0 {
		return nil
	}
	out := make([]string, 0, len(at.MCPTools)+1)
	out = append(out, at.MCPTools...)
	out = append(out, mcpInvokeScope)
	return out
}

// BundleScopes compiles the agent's assigned skill bundles into the
// skills:bundle:<slug>:use scopes skills-service checks before it serves a
// run the files of a bundle's skills.
func (at AgentType) BundleScopes() []string {
	out := make([]string, 0, len(at.Bundles))
	for _, slug := range at.Bundles {
		out = append(out, "skills:bundle:"+slug+":use")
	}
	return out
}

// MCPServers returns the distinct MCP servers this agent has tool grants on,
// derived from MCPTools (mcp:<server>:<...>:use), preserving first-seen order.
// The gateway mounts one endpoint per server (POST /v1/mcp/<server>), so the run
// gets one governed MCP config entry per server. Empty when nothing is granted.
func (at AgentType) MCPServers() []string {
	seen := make(map[string]bool)
	out := make([]string, 0)
	for _, t := range at.MCPTools {
		parts := strings.Split(t, ":")
		if len(parts) < 2 || parts[0] != "mcp" || parts[1] == "" {
			continue
		}
		if server := parts[1]; !seen[server] {
			seen[server] = true
			out = append(out, server)
		}
	}
	return out
}

// ValidateConnectors checks each connector names a connection, lists at least
// one well-formed action, and names resources that can be a qualifier segment.
// Connection names are single scope segments (no whitespace, ':' or '/');
// actions may contain ':' (e.g. "contents:read") but not whitespace or '/';
// resources are a single segment. Mirrors Connectivity.Validate so a bad
// connector is rejected at config time, not silently at grant-reconcile time.
func ValidateConnectors(connectors []Connector) error {
	for _, c := range connectors {
		name := strings.TrimSpace(c.Connection)
		if name == "" {
			return fmt.Errorf("connector connection name must not be empty")
		}
		if strings.ContainsAny(name, " \t:/") {
			return fmt.Errorf("connector connection %q is invalid: no spaces, ':' or '/'", name)
		}
		if len(c.Actions) == 0 {
			return fmt.Errorf("connector %q must list at least one action", name)
		}
		for _, a := range c.Actions {
			if strings.TrimSpace(a) == "" {
				return fmt.Errorf("connector %q has an empty action", name)
			}
			if strings.ContainsAny(a, " \t/") {
				return fmt.Errorf("connector %q action %q is invalid: no spaces or '/'", name, a)
			}
		}
		for _, r := range c.Resources {
			res := strings.TrimSpace(r)
			if res == "" {
				return fmt.Errorf("connector %q has an empty resource", name)
			}
			// A resource becomes the qualifier segment of
			// connection:<name>:<category>:<resource>:<verb>, one segment.
			// Case is not
			// checked: ConnectorScopes lowercases the qualifier before it
			// reaches the grant.
			if strings.ContainsAny(res, " \t:/*") {
				return fmt.Errorf("connector %q resource %q is invalid: must be a single segment, no spaces, ':', '/' or '*'", name, r)
			}
		}
	}
	return nil
}

// EffectiveGrantScopes is the full scope set reconciled onto the agent's policy
// grant: its capability GrantScopes plus the egress scopes compiled from its
// connectivity posture, de-duplicated. This is what ensureAgentGrant enforces,
// so egress posture is durable — it survives every re-provision rather than
// being wiped like a hand-added grant.
func (at AgentType) EffectiveGrantScopes() []string {
	out := make([]string, 0, len(at.GrantScopes)+len(at.Connectivity.Hosts)+len(at.Connectors)+1)
	seen := make(map[string]struct{})
	for _, s := range at.GrantScopes {
		if _, ok := seen[s]; !ok {
			seen[s], out = struct{}{}, append(out, s)
		}
	}
	for _, s := range at.Connectivity.EgressScopes() {
		if _, ok := seen[s]; !ok {
			seen[s], out = struct{}{}, append(out, s)
		}
	}
	for _, s := range at.ConnectorScopes() {
		if _, ok := seen[s]; !ok {
			seen[s], out = struct{}{}, append(out, s)
		}
	}
	for _, s := range at.MCPToolScopes() {
		if _, ok := seen[s]; !ok {
			seen[s], out = struct{}{}, append(out, s)
		}
	}
	for _, s := range at.BundleScopes() {
		if _, ok := seen[s]; !ok {
			seen[s], out = struct{}{}, append(out, s)
		}
	}
	return out
}

// ── Runs ──────────────────────────────────────────────────────────────────────

type RunState string

const (
	RunStatePending    RunState = "pending"    // created, instance not yet assigned
	RunStateStarting   RunState = "starting"   // instance assigned, subprocess starting
	RunStateActive     RunState = "active"     // agent is actively processing a turn
	RunStateIdle       RunState = "idle"       // agent completed its turn; waiting for next user message
	RunStateCompleting RunState = "completing" // subprocess exited cleanly; snapshot in progress
	RunStateCompleted  RunState = "completed"  // snapshot done; resources released
	RunStateFailed     RunState = "failed"     // unrecoverable error; subprocess crashed or failed to start
	// RunStateBudgetExhausted is terminal: the run hit an applicable budget
	// ceiling and the gateway started rejecting its LLM calls with
	// BUDGET_EXCEEDED. Distinct from failed — the run did nothing wrong; its
	// budget ended.
	RunStateBudgetExhausted RunState = "budget_exhausted"
	// RunStateTerminated is terminal: a person or the platform terminated the run
	// before it ended.
	RunStateTerminated RunState = "terminated"
)

// AllRunStates lists every declared RunState. Pinned by a unit test so a new
// state cannot be added without OccupiesInstance answering for it.
func AllRunStates() []RunState {
	return []RunState{
		RunStatePending,
		RunStateStarting,
		RunStateActive,
		RunStateIdle,
		RunStateCompleting,
		RunStateCompleted,
		RunStateFailed,
		RunStateBudgetExhausted,
		RunStateTerminated,
	}
}

// OccupiesInstance reports whether a run in this state still holds its assigned
// instance, and so counts towards the agent's total and keeps the instance from being
// removed.
//
// A state occupies an instance whenever a session process may still be resident:
// pending and starting are on their way in, active is mid-turn, idle has
// finished a turn but keeps the session alive waiting for the next message,
// and completing is snapshotting. The terminal states have released their
// resources by then (RunService.transition deprovisions the sandbox on
// completed, failed and budget_exhausted, and TerminateRun on terminated), so none of them occupies a slot;
// budget_exhausted in particular is terminal rather than a paused run that
// might resume.
//
// known is false for a value that is not a declared RunState, so a caller can
// tell "does not occupy" apart from "not a state at all".
func (s RunState) OccupiesInstance() (occupies, known bool) {
	switch s {
	case RunStatePending, RunStateStarting, RunStateActive, RunStateIdle, RunStateCompleting:
		return true, true
	case RunStateCompleted, RunStateFailed, RunStateBudgetExhausted, RunStateTerminated:
		return false, true
	default:
		return false, false
	}
}

// Terminal reports whether the run has ended.
func (s RunState) Terminal() bool {
	occupies, known := s.OccupiesInstance()
	return known && !occupies
}

// OccupyingRunStates returns the states for which OccupiesInstance reports true,
// in declaration order. It is the source of truth for both the SQL predicate
// that counts runs per instance and the matching partial index on runs.
func OccupyingRunStates() []RunState {
	all := AllRunStates()
	out := make([]RunState, 0, len(all))
	for _, s := range all {
		if occupies, _ := s.OccupiesInstance(); occupies {
			out = append(out, s)
		}
	}
	return out
}

// AgentRunCounts are an agent's unfinished runs. Active counts every run with a
// session on an instance: active, idle and completing.
type AgentRunCounts struct {
	Pending, Starting, Active int
}

// atTotal reports whether the agent's active and starting runs fill its total.
func (c AgentRunCounts) atTotal(total int) bool { return c.Active+c.Starting >= total }

// Run is the durable unit of work. It outlives browser connections and persists
// until completed, failed, or explicitly deleted.
type Run struct {
	// AlreadyStarted is set by StartRun when the call matched a run an earlier call
	// created for the same trigger delivery. It is not stored or serialized.
	AlreadyStarted bool `json:"-"`

	ID          string   `json:"id"`
	TenantID    string   `json:"tenant_id"`
	AgentTypeID string   `json:"agent_type_id"`
	State       RunState `json:"state"`
	// InstanceID is the bound pool instance the run was placed on, empty before placement.
	InstanceID string `json:"instance_id"`
	CreatedBy  string `json:"created_by"`
	// CreatedByName is the starter's display name, never the email. Set on run list rows only.
	CreatedByName string     `json:"created_by_name,omitempty"`
	StartedAt     *time.Time `json:"started_at"`
	CompletedAt   *time.Time `json:"completed_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	// Summary is a short LLM-generated sentence describing the run's task
	// intent, derived from the initial message at run start. Null when the run
	// had no initial message or when generation failed (best-effort).
	Summary *string `json:"summary"`
	// DelegationJTI identifies the delegation issuance minted for this run at
	// start when the agent type is delegated. Nil for autonomous runs. keelgate-agents revokes the issuance
	// by this JTI when the run reaches a terminal state.
	DelegationJTI *string `json:"delegation_jti,omitempty"`
	// AgentConfig is the sha256 hex digest of the agent's effective config when the run started.
	// Nil for a run that never reached a session attempt.
	AgentConfig *string `json:"agent_config"`
	// ModelID is the model the run started with: the one its starter chose, else the agent's, recorded when the run
	// is placed.
	ModelID string `json:"model_id,omitempty"`
	// ReasoningEffort is the effort the run started with. Empty is the model's default.
	ReasoningEffort effort.Level `json:"reasoning_effort,omitempty"`
	// ModelChosen reports that the starter chose the model or the effort of this run.
	ModelChosen bool `json:"model_chosen"`
	// modelChoice is which of the two was chosen.
	modelChoice runChoice
	// Skills are the bundles and skills the run started with, each skill with its
	// commit or why it was not delivered, without file content. Nil before the
	// run's session is created.
	Skills json.RawMessage `json:"skills,omitempty"`
	// IdentityMode is the agent type's identity model, denormalized onto run
	// reads (repository queries join agent_types) so every run surface can show
	// the governance posture — and attribute created_by accordingly — without a
	// second lookup. Not a runs column.
	IdentityMode IdentityMode `json:"identity_mode,omitempty"`
	// AgentSlug and AgentName come from the agent type like IdentityMode. They name the agent of a run whose agent was deleted.
	AgentSlug string `json:"agent_slug,omitempty"`
	AgentName string `json:"agent_name,omitempty"`
	// StartedBy names the trigger that started this run, when one did. Nil for a
	// run a person started, which is what its absence means on the wire.
	//
	// Without it a trigger-started run is attributable only to the trigger's
	// SERVICE principal, which reads as an opaque id: the run detail could not
	// answer "why did this happen?" at all. See the ADR on extended trigger
	// types, US-004.
	StartedBy *StartedByTrigger `json:"started_by,omitempty"`
	// Sources are the links to what started the run and to what later deliveries
	// joined to it. Empty for a run with none recorded.
	Sources []RunSource `json:"sources"`
	// LinkChainID is the link chain the run belongs to, empty when it shares no
	// object with another run.
	LinkChainID string `json:"link_chain_id,omitempty"`
	// HandedOver is true when an agent's work started the run through a trigger, and no person did.
	HandedOver bool `json:"handed_over,omitempty"`
	// HandedTo are the runs that went on with this run's work, oldest first. Set on run list rows and on the open
	// run of a link chain.
	HandedTo []RunHandoff `json:"handed_to,omitempty"`
	// EnvironmentID is the environment of the run's current sandbox. It is nil
	// for the built-in default and before the first sandbox.
	EnvironmentID *string `json:"environment_id,omitempty"`
	// LinkRunID is the run that emitted the event a trigger started this run for.
	// CreateRun joins its link chain. It is not stored or serialized.
	LinkRunID string `json:"-"`
	// RerunOf is the failed run this run runs again, empty for any other run.
	RerunOf string `json:"rerun_of,omitempty"`
	// attempt is the number of the run among those its delivery started of its agent, 0 for the first. Only CreateRun reads it.
	attempt int
	// References are what the starting delivery's text cites. CreateRun links the objects the tenant holds.
	References []RunReference `json:"-"`
	// InitialMessage is the run's first message. Only a claimed run carries it, and
	// the scheduling worker sends it when it creates the session.
	InitialMessage string `json:"-"`
	// InitialTagged is what the agent is told about the things InitialMessage tags. Only a claimed run carries it.
	InitialTagged string `json:"-"`
	// StartFailures is the attempts to start the run that failed retryably. Only a claimed run carries it.
	StartFailures int `json:"-"`
	// StartInstance is the instance that may still hold a session of the run from a failed attempt, empty when none
	// may. Only a claimed run carries it.
	StartInstance string `json:"-"`
	// TraceParent is the StartRun span's traceparent; the scheduler and later run actions continue or link to it.
	TraceParent string `json:"-"`
	// TraceID is the run's trace, read from TraceParent. Nil when the run was not sampled.
	TraceID *string `json:"trace_id"`
	// DeletedAt is when the run was terminated. A terminated run stays readable by ID.
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	// RecordDeletedAt is when the run's messages and events were deleted, RecordKeptDays days after it ended. Its state
	// changes and errors are kept.
	RecordDeletedAt *time.Time `json:"record_deleted_at,omitempty"`
	RecordKeptDays  int        `json:"record_kept_days,omitempty"`
	// CausedBy is the event that led a trigger to start or message the run, and
	// ChainDepth the highest depth of those events plus one.
	CausedBy   string `json:"caused_by,omitempty"`
	ChainDepth int    `json:"chain_depth,omitempty"`
	// TriggerIDs lists every trigger that started or messaged the run, or the
	// run of an agent that started or messaged it.
	TriggerIDs []string `json:"-"`
	// Usage is the run's inference total so far. It is read from
	// inference_usage when the run is served and is not a runs column. A run
	// with no usage rows reads as zeros.
	Usage RunUsage `json:"usage"`
}

// RunUsage is the sum of a run's inference_usage rows. A live run reports its
// total so far.
type RunUsage struct {
	CostUSD      float64 `json:"cost_usd"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	// CacheReadTokens and CacheCreationTokens are the input tokens read from and written to the provider's prompt cache.
	CacheReadTokens     int64 `json:"cache_read_tokens"`
	CacheCreationTokens int64 `json:"cache_creation_tokens"`
	RequestCount        int64 `json:"request_count"`
}

// StartedByTrigger is the run's backlink to the trigger and delivery that
// started it.
//
// The name is a snapshot taken at start time, not a live lookup. A run is audit
// history and outlives the trigger that started it, so a deleted trigger must
// still read as something a person recognizes, and a later rename must not
// rewrite what this run says happened. The kind is empty on runs that predate it.
type StartedByTrigger struct {
	TriggerID   string `json:"trigger_id"`
	TriggerName string `json:"trigger_name,omitempty"`
	TriggerKind string `json:"trigger_kind,omitempty"`
	DeliveryID  string `json:"delivery_id,omitempty"`
	// IdleTimeoutSecs is the idle timeout the trigger asked for, a snapshot at start time. Zero takes the install's trigger timeout.
	IdleTimeoutSecs int `json:"idle_timeout_secs,omitempty"`
	// Sender is who caused the delivery, when its source belongs to an integration.
	Sender *RunSender `json:"sender,omitempty"`
}

// RunSender is who caused the delivery that started a run: the account in the
// outside system, and the person it was matched to. It is a record. No
// authorization, visibility or budget rule reads it.
type RunSender struct {
	ExternalID string `json:"external_id"`
	Name       string `json:"name,omitempty"`
	UserID     string `json:"user_id,omitempty"`
	// UserName is the matched person's display name, read at query time. Never the subject, and never set by a request.
	UserName string `json:"user_name,omitempty"`
	// Match is link, email or none.
	Match string `json:"match"`
	// Provider is the provider of the source's integration, such as github or slack.
	Provider string `json:"provider,omitempty"`
	// Listed is true when the trigger's sender restriction let the account in.
	Listed bool `json:"listed,omitempty"`
}

// ── Sessions ──────────────────────────────────────────────────────────────────

// Session is a transient browser connection to a Run.
// A run can have zero or one active session. Disconnect does not affect the run.
type Session struct {
	ID             string
	RunID          string
	PrincipalID    string
	ConnectedAt    time.Time
	DisconnectedAt *time.Time
}

// ── Events ────────────────────────────────────────────────────────────────────

// RunEvent is one entry in the event log for a run.
// Written by keelgate-agents when state changes, or by draining session-manager events.
type RunEvent struct {
	SequenceNo int64
	RunID      string
	EventType  string
	Payload    json.RawMessage
	CreatedAt  time.Time
}

// ── Messages ──────────────────────────────────────────────────────────────────

// RunMessage is a user message sent to a run. Stored separately from events —
// the event log is agent output only; messages are the input side.
type RunMessage struct {
	ID         string
	RunID      string
	SequenceNo int64
	Content    string
	CreatedAt  time.Time
	// From is the trigger that sent the message, nil for a person. CausedBy and
	// ChainDepth are the event chain it reports, and Triggers the triggers of
	// the run an agent sent it from.
	From       *StartedByTrigger
	CausedBy   string
	ChainDepth int
	Triggers   []string
	// Sender is the person or agent who sent the message, nil for a trigger's.
	Sender *MessageSender
	// TenantID is the run's tenant. Sources are the joined delivery's links, which the run gains.
	TenantID string
	Sources  []RunSource
	// LinkRunID is the run that emitted the event behind the message. The run joins its link chain.
	LinkRunID string
	// References are what the delivery's text cites.
	References []RunReference
}
