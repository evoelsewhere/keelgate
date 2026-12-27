package agents

import (
	"context"

	"go.opentelemetry.io/otel"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
)

// agentsTracer is the package-level OpenTelemetry tracer used by both services.
var agentsTracer = otel.Tracer("github.com/evoelsewhere/keelgate/backend/internal/agents")

// provisioner abstracts RuntimeProvisioner so it can be replaced in tests.
type provisioner interface {
	ProvisionAgentType(ctx context.Context, at AgentType) error
	DeprovisionAgentType(ctx context.Context, at AgentType) error
	EnsureAgentGrant(ctx context.Context, at AgentType) error
	// UnknownScopes returns the scopes of the agent's grant that no service has registered.
	UnknownScopes(ctx context.Context, at AgentType) ([]string, error)
	GetAgentBudget(ctx context.Context, at AgentType) (*AgentBudget, error)
	// Instances returns the agent's bound instances that are not draining, oldest first, with each Ready instance's address.
	Instances(ctx context.Context, at AgentType) (agentInstances, error)
	// BindInstance binds a pool instance to the agent and returns its id, marked busy when busy is set.
	BindInstance(ctx context.Context, at AgentType, busy bool) (string, error)
	// ReserveSandbox keeps host memory for the sandbox the run will ask for, and ReleaseSandbox gives it back. ahead are
	// the runs before it in line.
	ReserveSandbox(ctx context.Context, at AgentType, runID string, bytes int64, ahead []dockerruntime.Ahead) error
	// NoteQueuedRun makes a run that waits for one more instance of its agent count as waiting for memory.
	NoteQueuedRun(ctx context.Context, at AgentType) error
	ReleaseSandbox(runID string)
	// InstanceAddr returns the address of the bound instance id, Ready or draining.
	InstanceAddr(ctx context.Context, id string) (string, error)
	// MarkBusy reports whether the instance id exists and is not draining, and marks a live instance busy.
	MarkBusy(ctx context.Context, id string) (bool, error)
	ProvisionSandbox(ctx context.Context, run Run, agentTypeSlug string, spec SandboxSpec) (Sandbox, error)
	LookupSandbox(ctx context.Context, runID, tenantID string) (Sandbox, bool, error)
	SandboxEnvironment(ctx context.Context, runID, tenantID string) (envID string, live bool, err error)
	// DeleteSandbox reports whether there was a sandbox to delete.
	DeleteSandbox(ctx context.Context, runID, tenantID string) (bool, error)
	// RunsWithContainer returns the runs that a container on the host belongs to, a stopped one included.
	RunsWithContainer(ctx context.Context) (map[string]bool, error)
}

// smClient abstracts sessionmanager.Client so it can be replaced in tests.
type smClient interface {
	CreateSession(ctx context.Context, target sessionmanager.Target, req sessionmanager.CreateSessionRequest) error
	// idleTimeoutSecs, when above zero, replaces the session's idle timeout from this message on.
	SendMessage(ctx context.Context, target sessionmanager.Target, runID, content string, idleTimeoutSecs int, fromPerson bool, from *sessionmanager.From, opts ...sessionmanager.SendOption) error
	InterruptSession(ctx context.Context, target sessionmanager.Target, runID string) error
	CloseSession(ctx context.Context, target sessionmanager.Target, runID string) error
	Memory(ctx context.Context, target sessionmanager.Target) (sessionmanager.Memory, error)
	// Sessions returns the runs the target still answers for.
	Sessions(ctx context.Context, target sessionmanager.Target) ([]string, error)
	// RunFolders returns the runs that left folders on the target, and DeleteRunFolders has it delete those of one.
	RunFolders(ctx context.Context, target sessionmanager.Target) ([]string, error)
	DeleteRunFolders(ctx context.Context, target sessionmanager.Target, runID string) error
	// Bound reports whether the target serves the agent's sessions.
	Bound(ctx context.Context, target sessionmanager.Target) (bool, error)
}

// ── Request types ─────────────────────────────────────────────────────────────

type CreateAgentTypeRequest struct {
	TenantID     string         `json:"tenant_id"`
	Name         string         `json:"name"`
	Slug         string         `json:"slug"`
	Description  string         `json:"description"`
	SystemPrompt string         `json:"system_prompt"`
	Framework    AgentFramework `json:"framework"`
	// IdentityMode selects the agent's identity model: autonomous (default) or
	// delegated. Immutable after creation.
	IdentityMode IdentityMode  `json:"identity_mode"`
	GrantScopes  []string      `json:"grant_scopes"`
	Connectivity *Connectivity `json:"connectivity"`
	Connectors   []Connector   `json:"connectors"`
	// MCPTools are the governed MCP tools this agent may call (mcp:<server>:<tool>:use).
	MCPTools []string `json:"mcp_tools"`
	// Environments attaches environments. One is the default. Omitted means the
	// built-in default environment.
	Environments      []AgentEnvironment `json:"environments"`
	MaxConcurrentRuns int                `json:"max_concurrent_runs"`
	// IdleTimeoutSecs is the agent's idle timeout for runs a person or another agent starts, 1 to 86400. Zero leaves it to the install.
	IdleTimeoutSecs int     `json:"idle_timeout_secs"`
	ModelID         *string `json:"model_id"`
	// ReasoningEffort is one of the effort levels, or empty for the model's default.
	ReasoningEffort effort.Level `json:"reasoning_effort"`
	// RunModelChoice is allowed or fixed. Empty is allowed.
	RunModelChoice RunModelChoice `json:"run_model_choice"`
	// Guardrails sets loop-guard thresholds; omitted fields take the defaults.
	Guardrails *Guardrails `json:"guardrails"`
	// Budget is applied to the agent's policy grant (nil = no budget).
	Budget *AgentBudget `json:"budget"`
	// Bundles assigns skill bundles by slug. Each must be a bundle of the tenant.
	Bundles []string `json:"bundles"`
	// RepositoryContent is whether runs use what their repositories bring. nil takes the tenant's default.
	RepositoryContent *bool `json:"repository_content"`
	// FactoryID is the factory the agent is made in. Empty is GeneralFactory. The factory of a repository takes its agents
	// from there alone.
	FactoryID string `json:"factory_id"`
}

type UpdateAgentTypeRequest struct {
	ID                string          `json:"-"`
	Name              *string         `json:"name"`
	Description       *string         `json:"description"`
	SystemPrompt      *string         `json:"system_prompt"`
	Framework         *AgentFramework `json:"framework"`
	MaxConcurrentRuns *int            `json:"max_concurrent_runs"`
	// IdleTimeoutSecs replaces the agent's idle timeout. nil = unchanged; zero clears it.
	IdleTimeoutSecs *int    `json:"idle_timeout_secs"`
	ModelID         *string `json:"model_id"`
	// ReasoningEffort replaces the agent's effort. nil = unchanged; empty is the model's default.
	ReasoningEffort *effort.Level `json:"reasoning_effort"`
	// RunModelChoice replaces the setting. nil = unchanged; empty is allowed.
	RunModelChoice *RunModelChoice `json:"run_model_choice"`
	// Guardrails replaces the loop-guard thresholds. nil = unchanged; an empty
	// object restores every default.
	Guardrails  *Guardrails `json:"guardrails"`
	GrantScopes []string    `json:"grant_scopes"`
	// Budget updates the agent's grant budget. nil = unchanged; both limits
	// zero = remove the budget.
	Budget       *AgentBudget  `json:"budget"`
	Connectivity *Connectivity `json:"connectivity"`
	Connectors   []Connector   `json:"connectors"`
	// MCPTools replaces the governed MCP tool grants. nil = unchanged; an empty
	// slice clears all MCP tool access.
	MCPTools []string `json:"mcp_tools"`
	// Environments replaces the attached environments. nil leaves them unchanged.
	// An empty list leaves the built-in default.
	Environments *[]AgentEnvironment `json:"environments"`
	// Bundles replaces the assigned skill bundles. nil leaves them unchanged and
	// an empty list clears them.
	Bundles *[]string `json:"bundles"`
	// RepositoryContent replaces the setting. Left out = unchanged; null is the tenant's default.
	RepositoryContent OptionalBool `json:"repository_content"`
	// FactoryID moves the agent to another factory. nil = unchanged. Its triggers go with it.
	FactoryID *string `json:"factory_id"`
	// IdentityMode is accepted only to be validated: the identity model is
	// immutable after creation, so any value other than the current one is
	// rejected with ErrIdentityModeImmutable. nil/empty = untouched.
	IdentityMode *IdentityMode `json:"identity_mode"`
	// UntriedReason saves a version that the agent's gate holds back because no comparison tried it. Only a person may.
	UntriedReason string `json:"untried_reason"`
	// restores marks the return to a version that the agent worked by before.
	restores bool
}

type StartRunRequest struct {
	TenantID       string `json:"tenant_id"`
	AgentTypeID    string `json:"agent_type_id"`
	InitialMessage string `json:"initial_message"`
	// Mentions are the things InitialMessage tags. Only a person may send them.
	Mentions []Mention `json:"mentions,omitempty"`
	// ModelID and ReasoningEffort choose the model and effort of this run alone. Empty is the agent's. Only a person
	// may set them, and only where the agent's run_model_choice allows it. A model without an effort runs on the
	// model's default effort.
	ModelID         string       `json:"model_id,omitempty"`
	ReasoningEffort effort.Level `json:"reasoning_effort,omitempty"`
	// CreatedBy is intentionally absent: the run creator is always derived from the
	// verified platform token in ctx, never from the request body.

	// TriggerID, TriggerName, TriggerKind and DeliveryID attribute the run to
	// the trigger that started it. Only a SERVICE principal may set them — see
	// authorizeTriggerAttribution — because a run claiming a trigger started it
	// is an audit record, and an audit record a human caller can author about
	// itself is worth nothing.
	//
	// Unlike created_by these cannot be derived from the token: the token names
	// the trigger's principal, not which of its deliveries is being dispatched,
	// and keelgate-agents does not read the triggers database.
	TriggerID   string `json:"trigger_id,omitempty"`
	TriggerName string `json:"trigger_name,omitempty"`
	TriggerKind string `json:"trigger_kind,omitempty"`
	DeliveryID  string `json:"delivery_id,omitempty"`
	// TriggerIdleTimeoutSecs is how long the trigger lets the run stay idle. Zero leaves it to the install's
	// agents.idleTimeout.triggerSecs. Only a trigger may set it, and only with a trigger_id.
	TriggerIdleTimeoutSecs int `json:"trigger_idle_timeout_secs,omitempty"`

	// CausedBy is the event that led a trigger to send this, and ChainDepth that
	// event's depth plus one. Only a trigger may set them.
	CausedBy   string `json:"caused_by,omitempty"`
	ChainDepth int    `json:"chain_depth,omitempty"`

	// LinkRunID is the run that emitted the event behind CausedBy. Only a trigger
	// that sets CausedBy may set it, and the run joins its link chain.
	LinkRunID string `json:"link_run_id,omitempty"`
	// LinkRunAgent, when set, is the agent LinkRunID must belong to, or the run joins no chain.
	LinkRunAgent string `json:"link_run_agent,omitempty"`
	// Sources link to what started the run. Only a SERVICE principal may set them.
	Sources []RunSource `json:"sources,omitempty"`
	// References cite other objects in the delivery's text. Only a SERVICE principal may set them.
	References []RunReference `json:"references,omitempty"`
	// Event summarizes the event behind the first message. Only a SERVICE principal may set it.
	Event *RunEventSummary `json:"event,omitempty"`
	// Sender is who caused the delivery that starts the run. Only a trigger
	// principal may set it, with the trigger it names.
	Sender *RunSender `json:"sender,omitempty"`

	// RerunOf is the lost run of the same trigger, delivery and agent to run again. Only a trigger may set it. The
	// message, event, sender and chain are then the first run's, and those of the request are not read.
	RerunOf string `json:"rerun_of,omitempty"`

	// CheckFirst is a command that runs in the run's sandbox before the agent starts, which it only does when the
	// command prints something. Only a trigger may set it.
	CheckFirst *RunCheck `json:"check_first,omitempty"`

	// rerunOf is the failed run this one runs again, once the caller was found to be allowed to, and attempt the
	// number of the run among those of its delivery, 0 for the first.
	rerunOf string
	attempt int
}

// SendMessageRequest is the body of POST /api/v1/runs/{id}/messages.
type SendMessageRequest struct {
	Content string `json:"content"`
	// Mentions are the things Content tags. Only a person may send them.
	Mentions []Mention `json:"mentions,omitempty"`
	// TriggerID, TriggerName and DeliveryID name the trigger and delivery that
	// sent the message. Only a SERVICE principal may set them, under the same
	// check as a run start's attribution.
	TriggerID   string `json:"trigger_id,omitempty"`
	TriggerName string `json:"trigger_name,omitempty"`
	DeliveryID  string `json:"delivery_id,omitempty"`

	// CausedBy is the event that led a trigger to send this, and ChainDepth that
	// event's depth plus one. Only a trigger may set them.
	CausedBy   string `json:"caused_by,omitempty"`
	ChainDepth int    `json:"chain_depth,omitempty"`

	// LinkRunID is the run that emitted the event behind CausedBy. Only a trigger
	// that sets CausedBy may set it, and the run joins its link chain.
	LinkRunID string `json:"link_run_id,omitempty"`
	// LinkRunAgent, when set, is the agent LinkRunID must belong to, or the run joins no chain.
	LinkRunAgent string `json:"link_run_agent,omitempty"`
	// Sources link to what sent the message and are appended to the run's
	// sources. Only a SERVICE principal may set them.
	Sources []RunSource `json:"sources,omitempty"`
	// References cite other objects in the delivery's text. Only a SERVICE principal may set them.
	References []RunReference `json:"references,omitempty"`
	// Event summarizes the event behind the message. Only a SERVICE principal may set it.
	Event *RunEventSummary `json:"event,omitempty"`
	// Sender is who caused the delivery that sent the message. Only a trigger
	// principal with an accepted trigger_id may set it, and it grants nothing.
	Sender *RunSender `json:"sender,omitempty"`
}

// EffectiveAccessPreviewRequest is a draft connectivity config resolved without
// persisting — backs the live "Effective access" preview as the user edits.
type EffectiveAccessPreviewRequest struct {
	Connectivity Connectivity       `json:"connectivity"`
	Connectors   []Connector        `json:"connectors"`
	Environments []AgentEnvironment `json:"environments"`
}
