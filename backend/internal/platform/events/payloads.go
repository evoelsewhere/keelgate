package events

import (
	"slices"
	"time"
)

// Payload structs are the public contract of data.entity, one per entity kind.
// Producers map their models
// into them. The json, doc and enum tags drive the published schema, and an
// enum tag names a value set in enums.

// Run error codes a run_error records, the enum of RunPayload.Error.
const (
	RunErrorAgentError      = "agent_error"
	RunErrorEmptyResponse   = "empty_response"
	RunErrorRunnerError     = "runner_error"
	RunErrorSandboxLost     = "sandbox_lost"
	RunErrorLoopDetected    = "loop_detected"
	RunErrorEmptyTurn       = "empty_turn"
	RunErrorSubprocessExit  = "subprocess_exit"
	RunErrorOutOfMemory     = "out_of_memory"
	RunErrorBudgetExhausted = "budget_exhausted"
	RunErrorStartFailed     = "start_failed"
	RunErrorCheckFailed     = "check_failed"
	RunErrorStalled         = "run_stalled"
	RunErrorAgentDeleted    = "agent_deleted"
	// RunErrorTasksEnded records that background tasks were ended for going on too long after the agent's turn.
	RunErrorTasksEnded = "background_tasks_ended"
	// RunErrorUnknown stands for a code outside this list.
	RunErrorUnknown = "unknown"
)

// Loop guard kinds, the enum of GuardrailFinding.Kind.
const (
	GuardrailRepeatedCall = "repeated_call"
	GuardrailWaitRearm    = "wait_rearm"
	// GuardrailUnknown stands for a kind outside this list.
	GuardrailUnknown = "unknown"
)

// enums are the value sets an enum tag names.
var enums = map[string][]string{
	"run_state":         {"pending", "starting", "active", "idle", "completing", "completed", "failed", "budget_exhausted", "terminated"},
	"run_source_kind":   {"trigger", "pull_request", "repository", "branch", "issue", "thread", "link"},
	"run_source_origin": {"direct", "observed", "inferred", "inherited"},
	"run_error": {RunErrorAgentError, RunErrorEmptyResponse, RunErrorRunnerError, RunErrorSandboxLost, RunErrorLoopDetected,
		RunErrorEmptyTurn, RunErrorSubprocessExit, RunErrorOutOfMemory, RunErrorBudgetExhausted, RunErrorStartFailed, RunErrorCheckFailed, RunErrorStalled, RunErrorAgentDeleted,
		RunErrorTasksEnded, RunErrorUnknown},
	"guardrail_kind":        {GuardrailRepeatedCall, GuardrailWaitRearm, GuardrailUnknown},
	"sandbox_egress":        {"passed", "skipped"},
	"memory_state":          {"proposed", "active", "retired", "rejected"},
	"memory_trust":          {"person", "agent", "outside"},
	"agent_state":           {"provisioning", "active", "deleting", "deleted"},
	"identity_mode":         {"autonomous", "delegated"},
	"trigger_kind":          {"webhook", "scheduled", "manual", "event"},
	"target_kind":           {"agent", "routed", "message"},
	"overflow":              {"wait", "replace", "refuse"},
	"resource_source":       {"api", "declared"},
	"delivery_status":       {"failed", "denied"},
	"delivery_reason":       {"forbidden", "agent_not_found", "run_not_found", "run_not_accepting_messages", "run_loop", "agents_unavailable", "timeout", "dispatch_failed", "message_not_sent"},
	"feedback_reason":       {"unavailable", "refused", "mint_failed"},
	"budget_scope":          {"tenant", "principal"},
	"budget_level":          {"50", "80", "100"},
	"token_principal_type":  {"HUMAN", "AGENT", "SERVICE", "SYSTEM", "PAT"},
	"identity_source":       {"FEDERATED", "ATTESTED", "PLATFORM"},
	"switch_direction":      {"in", "out"},
	"provider_preset":       {"anthropic", "openai", "compatible", "bedrock", "vertexai", "azure"},
	"link_method":           {"link", "email"},
	"sender_match":          {"link", "email", "none"},
	"link_removal":          {"unlinked", "replaced", "integration_removed"},
	"grant_principal_type":  {"AGENT", "HUMAN", "SERVICE", "PAT"},
	"declared_outcome":      {"NameConflict", "Invalid", "Pending"},
	"event_principal_type":  {PrincipalUser, PrincipalAgent, PrincipalTrigger, PrincipalSystem},
	"cloudevents_version":   {"1.0"},
	"datacontenttype_value": {"application/json"},
	"skill_source_kind":     {"marketplace", "repository", "upload"},
	"skill_source_origin":   {"internal", "external"},
}

// Enum returns the values of the named set.
func Enum(name string) []string { return slices.Clone(enums[name]) }

// RunPayload is a run after the change.
type RunPayload struct {
	ID               string            `json:"id" doc:"The run id."`
	AgentID          string            `json:"agent_id" doc:"The id of the run's agent."`
	Agent            string            `json:"agent" doc:"The slug of the run's agent."`
	State            string            `json:"state" doc:"The run state after the change." enum:"run_state"`
	CreatedBy        string            `json:"created_by" doc:"The principal that created the run."`
	TriggerID        string            `json:"trigger_id,omitempty" doc:"The trigger that started the run."`
	DeliveryID       string            `json:"delivery_id,omitempty" doc:"The delivery that started the run."`
	RerunOf          string            `json:"rerun_of,omitempty" doc:"The failed run this run runs again."`
	EnvironmentID    string            `json:"environment_id,omitempty" doc:"The environment the run's sandbox uses."`
	StartedAt        *time.Time        `json:"started_at,omitempty" doc:"When the run started."`
	CompletedAt      *time.Time        `json:"completed_at,omitempty" doc:"When the run ended."`
	DeletedAt        *time.Time        `json:"deleted_at,omitempty" doc:"When the run was terminated."`
	Error            string            `json:"error,omitempty" doc:"The error code of an errored turn, or of a failed run's last run error." enum:"run_error"`
	CutOff           bool              `json:"cut_off,omitempty" doc:"Whether the platform cut a failed run off in the middle of a turn: its container or its sandbox was lost. Set on agents.run.failed."`
	Guardrail        *GuardrailFinding `json:"guardrail,omitempty" doc:"The loop guard finding of a warning."`
	SenderTriggerID  string            `json:"sender_trigger_id,omitempty" doc:"The trigger that sent the run a message."`
	StartedByUserID  string            `json:"started_by_user_id,omitempty" doc:"The person who started the run, linked to the account behind the delivery that started it."`
	SenderExternalID string            `json:"sender_external_id,omitempty" doc:"The provider's id for that account."`
	SenderMatch      string            `json:"sender_match,omitempty" doc:"How that account was linked to the person." enum:"sender_match"`
	// The message_sender fields are set only on agents.run.message_received, for the account the message is from.
	MessageSenderExternalID string             `json:"message_sender_external_id,omitempty" doc:"The provider's id for the account the message is from."`
	MessageSenderUserID     string             `json:"message_sender_user_id,omitempty" doc:"The person the message is from, linked to that account."`
	MessageSenderMatch      string             `json:"message_sender_match,omitempty" doc:"How that account was linked to the person." enum:"sender_match"`
	MessageSenderProvider   string             `json:"message_sender_provider,omitempty" doc:"The provider of the integration the delivery arrived through."`
	Sources                 []RunSourcePayload `json:"sources,omitempty" doc:"The run's sources, on agents.run.created and agents.run.linked: links to what started or joined it, and to what other runs in its link chain hold."`
	LinkChainID             string             `json:"link_chain_id,omitempty" doc:"The link chain the run belongs to. A merged chain id stays valid on older events."`
	// MessageSources is set only on agents.run.message_received.
	MessageSources []RunSourcePayload `json:"message_sources,omitempty" doc:"The sources the message's delivery named."`
	// Link is set only on agents.run.linked.
	Link *RunLinkPayload `json:"link,omitempty" doc:"The link that changed the run's chain or objects."`
}

// RunSourcePayload is one source of a run.
type RunSourcePayload struct {
	Kind       string `json:"kind" doc:"What the source points at." enum:"run_source_kind"`
	Provider   string `json:"provider,omitempty" doc:"The system the source points into."`
	URL        string `json:"url" doc:"The source's link."`
	Label      string `json:"label" doc:"The source's label, a snapshot."`
	ObjectKey  string `json:"object_key,omitempty" doc:"The tenant-wide key of the outside object, <provider>:<instance>/<path>."`
	ObjectKind string `json:"object_kind,omitempty" doc:"The kind of the outside object." enum:"run_source_kind"`
	Ref        string `json:"ref,omitempty" doc:"The object's short reference, such as a Jira key."`
	Origin     string `json:"origin" doc:"How keelgate obtained the source." enum:"run_source_origin"`
	FromRun    string `json:"from_run,omitempty" doc:"The run an inherited source was copied from."`
}

// RunLinkPayload is one link operation.
type RunLinkPayload struct {
	ChainID        string            `json:"chain_id" doc:"The link chain the run belongs to after the link."`
	MergedChainIDs []string          `json:"merged_chain_ids,omitempty" doc:"The link chains that merged into chain_id."`
	Objects        []RunLinkedObject `json:"objects,omitempty" doc:"The objects the run holds for the first time."`
}

// RunLinkedObject is an object a run gained.
type RunLinkedObject struct {
	Key    string `json:"key" doc:"The tenant-wide key of the object."`
	Kind   string `json:"kind" doc:"The kind of the object." enum:"run_source_kind"`
	Origin string `json:"origin" doc:"How keelgate obtained the object." enum:"run_source_origin"`
}

// GuardrailFinding is a loop guard warning.
type GuardrailFinding struct {
	Kind  string `json:"kind" doc:"The loop the guard detected." enum:"guardrail_kind"`
	Count int    `json:"count" doc:"How many times the agent repeated the call."`
	Tool  string `json:"tool" doc:"The tool the agent repeated."`
}

// SandboxPayload is a run's sandbox.
type SandboxPayload struct {
	RunID       string `json:"run_id" doc:"The run the sandbox belongs to."`
	Environment string `json:"environment,omitempty" doc:"The environment the sandbox runs in."`
	Image       string `json:"image,omitempty" doc:"The sandbox image."`
	Egress      string `json:"egress,omitempty" doc:"Whether the egress check passed or was skipped." enum:"sandbox_egress"`
}

// AgentPayload is an agent after the change, or before it for a delete.
type AgentPayload struct {
	ID             string   `json:"id" doc:"The agent id."`
	Slug           string   `json:"slug" doc:"The agent slug."`
	Name           string   `json:"name" doc:"The agent name."`
	ModelID        *string  `json:"model_id,omitempty" doc:"The agent's model."`
	State          string   `json:"state" doc:"The agent's provisioning state." enum:"agent_state"`
	IdentityMode   string   `json:"identity_mode" doc:"Whether the agent acts for itself or for a person." enum:"identity_mode"`
	EnvironmentIDs []string `json:"environment_ids" doc:"The environments the agent may run in."`
	Connections    []string `json:"connections" doc:"The connections the agent uses."`
	Bundles        []string `json:"bundles" doc:"The slugs of the skill bundles assigned to the agent."`
	// UntriedReason is set on an update that a person saved past the gate of the agent.
	UntriedReason string `json:"untried_reason,omitempty" doc:"Why a person saved a version that no comparison found as good, past the agent's gate."`
}

// FactoryPayload is a factory after the change, or before it for a delete.
type FactoryPayload struct {
	ID   string `json:"id" doc:"The factory id."`
	Name string `json:"name" doc:"The factory name."`
}

// EnvironmentPayload is an environment after the change, or before it for a delete.
type EnvironmentPayload struct {
	ID           string          `json:"id" doc:"The environment id."`
	Slug         string          `json:"slug" doc:"The environment slug."`
	Name         string          `json:"name" doc:"The environment name."`
	SandboxImage string          `json:"sandbox_image" doc:"The sandbox image the environment runs."`
	Size         EnvironmentSize `json:"size" doc:"The sandbox resources."`
	Connections  []string        `json:"connections" doc:"The connections the environment grants."`
	// Software is empty for an environment with an image and a size only.
	Software []EnvironmentSoftware `json:"software" doc:"The software every sandbox of the environment starts with."`
}

// EnvironmentSoftware is one tool or service of an environment.
type EnvironmentSoftware struct {
	Name    string `json:"name" doc:"The catalog entry."`
	Version string `json:"version" doc:"Its version."`
	Memory  string `json:"memory,omitempty" doc:"The memory limit of a service, when the environment raises it."`
}

// EnvironmentSize is a sandbox's resources.
type EnvironmentSize struct {
	CPU    string `json:"cpu" doc:"The CPU request."`
	Memory string `json:"memory" doc:"The memory request."`
	Disk   string `json:"disk" doc:"The disk size."`
}

// AgentDefaultsPayload is a tenant's agent defaults as saved.
type AgentDefaultsPayload struct {
	RepositoryContent bool   `json:"repository_content" doc:"Whether runs use what their repositories bring, for agents that set nothing."`
	StageLabelPrefix  string `json:"stage_label_prefix,omitempty" doc:"What the label starts with that names a ticket's stage. Left out when no stage is shown."`
	UpdatedBy         string `json:"updated_by" doc:"The principal that saved the settings."`
	UpdatedByName     string `json:"updated_by_name,omitempty" doc:"Its name."`
}

// GraderPayload is a Grader after the change, or before it for a delete.
type GraderPayload struct {
	ID          string `json:"id" doc:"The Grader id."`
	Name        string `json:"name" doc:"The Grader name."`
	AgentID     string `json:"agent_id" doc:"The id of the agent the Grader scores."`
	Agent       string `json:"agent" doc:"The slug of the agent the Grader scores."`
	Description string `json:"description" doc:"What the Grader checks."`
	MinPassRate *int   `json:"min_pass_rate,omitempty" doc:"The percent of graded runs that must pass."`
	Version     string `json:"version" doc:"The Grader version it grades with."`
	Repository  string `json:"repository,omitempty" doc:"The repository that declares the Grader."`
}

// MemoryPayload is a memory after the change. It leaves out the text, which may quote a private repository.
type MemoryPayload struct {
	ID         string    `json:"id" doc:"The memory id."`
	AgentID    string    `json:"agent_id,omitempty" doc:"The id of the agent the memory belongs to. Left out for a memory of a repository."`
	Repository string    `json:"repository,omitempty" doc:"The repository the memory belongs to, as host/owner/name."`
	State      string    `json:"state" doc:"Where the memory stands." enum:"memory_state"`
	Version    int       `json:"version" doc:"The version of its text."`
	Trust      string    `json:"trust" doc:"Where the memory comes from." enum:"memory_trust"`
	RunID      string    `json:"run_id,omitempty" doc:"The run that proposed it."`
	ExpiresAt  time.Time `json:"expires_at" doc:"When it stops reaching runs."`
}

// SandboxImagePayload is a sandbox image of the console after the change, or before it for a delete. It has no
// credential.
type SandboxImagePayload struct {
	Name           string `json:"name" doc:"The image name."`
	Image          string `json:"image" doc:"The image reference."`
	Digest         string `json:"digest,omitempty" doc:"The digest the image is pinned to."`
	Description    string `json:"description,omitempty" doc:"What environment authors are told about the image."`
	Warm           bool   `json:"warm" doc:"Whether the image is downloaded ahead of its first use."`
	HasCredentials bool   `json:"has_credentials" doc:"Whether registry credentials are stored for the image."`
}

// SandboxServicePayload is a service of the team's own after the change, or before it for a delete. It has no
// credential and none of the variables.
type SandboxServicePayload struct {
	Name           string `json:"name" doc:"The service name, which an environment names as custom/<name>."`
	Image          string `json:"image" doc:"The image reference."`
	Digest         string `json:"digest" doc:"The digest the image is pinned to."`
	Description    string `json:"description" doc:"What environment authors are told about the service."`
	Port           int    `json:"port" doc:"The port the service listens on."`
	User           string `json:"user" doc:"The uid:gid the service runs as."`
	Memory         string `json:"memory" doc:"The memory limit of the service."`
	HasCredentials bool   `json:"has_credentials" doc:"Whether registry credentials are stored for the image."`
}

// TriggerPayload is a trigger after the change, or before it for a delete.
type TriggerPayload struct {
	ID               string           `json:"id" doc:"The trigger id."`
	Name             string           `json:"name" doc:"The trigger name."`
	Kind             string           `json:"kind" doc:"What starts the trigger." enum:"trigger_kind"`
	TargetKind       string           `json:"target_kind" doc:"Whether the trigger runs one agent, chooses one or sends a message." enum:"target_kind"`
	MessageTo        string           `json:"message_to,omitempty" doc:"Where a message trigger sends: the Slack integration and channel, or the host of a web address."`
	SourceID         string           `json:"source_id,omitempty" doc:"The webhook source of a webhook trigger."`
	AgentTypeID      string           `json:"agent_type_id,omitempty" doc:"The agent the trigger runs."`
	AgentSlug        string           `json:"agent_slug,omitempty" doc:"The slug of the agent the trigger runs."`
	EventType        string           `json:"event_type,omitempty" doc:"The event type the trigger listens for."`
	IgnoreOwnRuns    *bool            `json:"ignore_own_runs,omitempty" doc:"Whether an event trigger skips events about its own runs."`
	Schedule         *TriggerSchedule `json:"schedule_config,omitempty" doc:"The schedule of a scheduled trigger."`
	GrantID          *string          `json:"grant_id,omitempty" doc:"The trigger's grant."`
	Enabled          bool             `json:"enabled" doc:"Whether the trigger fires."`
	AutoPausedAt     *time.Time       `json:"auto_paused_at,omitempty" doc:"When the trigger paused itself."`
	MaxParallel      int16            `json:"max_parallel" doc:"How many runs the trigger keeps at once."`
	Overflow         string           `json:"overflow" doc:"What a fire does when the trigger is at its limit." enum:"overflow"`
	MaxQueueDepth    int16            `json:"max_queue_depth" doc:"How many fires may wait."`
	TimeoutSeconds   int16            `json:"timeout_seconds" doc:"How long a start may take."`
	IdleTimeoutSecs  *int             `json:"idle_timeout_secs,omitempty" doc:"How long a run the trigger starts may stay idle, in seconds."`
	DedupeEnabled    bool             `json:"dedupe_enabled" doc:"Whether a repeated delivery is dropped."`
	AutopauseEnabled bool             `json:"autopause_enabled" doc:"Whether the trigger pauses after repeated failures."`
	RunAgainOnLoss   bool             `json:"run_again_on_loss" doc:"Whether a delivery's run starts once more when the platform cut the first one off."`
	Source           string           `json:"source" doc:"Whether the trigger was made through the API or declared." enum:"resource_source"`
	Repository       string           `json:"repository,omitempty" doc:"The repository that declares the trigger."`
}

// TriggerSchedule is a scheduled trigger's cron schedule.
type TriggerSchedule struct {
	CronExpression string `json:"cron_expression" doc:"The cron expression."`
	Timezone       string `json:"timezone" doc:"The schedule's time zone."`
	CatchUp        bool   `json:"catch_up" doc:"Whether a missed fire runs late."`
	RunsCommand    bool   `json:"runs_command" doc:"Whether a command runs before the agent, which starts only when there is work."`
}

// SourcePayload is a webhook source after the change, or before it for a delete.
type SourcePayload struct {
	ID              string     `json:"id" doc:"The source id."`
	Name            string     `json:"name" doc:"The source name."`
	Provider        string     `json:"provider" doc:"The webhook provider."`
	GrantID         *string    `json:"grant_id,omitempty" doc:"The source's grant."`
	Enabled         bool       `json:"enabled" doc:"Whether the source accepts deliveries."`
	SecretRotatedAt *time.Time `json:"secret_rotated_at,omitempty" doc:"When the signing secret last changed."`
	Source          string     `json:"source" doc:"Whether the source was made through the API or declared." enum:"resource_source"`
	Repository      string     `json:"repository,omitempty" doc:"The repository that declares the source."`
	Integration     string     `json:"integration,omitempty" doc:"The Integration that owns the source."`
}

// DeliveryPayload is a fire that could not start its run.
type DeliveryPayload struct {
	ID               string `json:"id" doc:"The outcome id."`
	DeliveryID       string `json:"delivery_id" doc:"The delivery."`
	TriggerID        string `json:"trigger_id" doc:"The trigger that fired."`
	TriggerName      string `json:"trigger_name,omitempty" doc:"The trigger name."`
	Status           string `json:"status" doc:"The outcome." enum:"delivery_status"`
	Reason           string `json:"reason" doc:"Why the run did not start or the message was not sent." enum:"delivery_reason"`
	StartedByUserID  string `json:"started_by_user_id,omitempty" doc:"The person the delivery is from, linked to the account that caused it."`
	SenderExternalID string `json:"sender_external_id,omitempty" doc:"The provider's id for that account."`
	SenderMatch      string `json:"sender_match,omitempty" doc:"How that account was linked to the person." enum:"sender_match"`
}

// FeedbackWritePayload is a failed write of a delivery's run state to the item it came from.
type FeedbackWritePayload struct {
	Integration string `json:"integration" doc:"The Integration the write went through."`
	Provider    string `json:"provider" doc:"The Integration's provider."`
	DeliveryID  string `json:"delivery_id" doc:"The delivery the item came with."`
	Reason      string `json:"reason" doc:"Why the write failed." enum:"feedback_reason"`
	Status      int    `json:"status,omitempty" doc:"The provider's HTTP status for a refused or unavailable write. Omitted when the provider gave no response."`
}

// BudgetPayload is a budget's spend at a threshold or a refusal.
type BudgetPayload struct {
	Scope       string    `json:"scope" doc:"Whether the budget is the tenant's or a principal's." enum:"budget_scope"`
	ID          string    `json:"id" doc:"The principal of a principal budget."`
	Window      string    `json:"window" doc:"The budget period."`
	PeriodStart time.Time `json:"period_start" doc:"When the budget period started."`
	LimitUSD    float64   `json:"limit_usd" doc:"The budget limit in US dollars."`
	SpendUSD    float64   `json:"spend_usd" doc:"The spend in the period in US dollars."`
	Level       int       `json:"level,omitempty" doc:"The percentage of the limit that spend crossed." enum:"budget_level"`
}

// SessionPayload is a session that started.
type SessionPayload struct {
	ID             string    `json:"id" doc:"The session id."`
	PrincipalID    string    `json:"principal_id" doc:"The principal that signed in."`
	PrincipalType  string    `json:"principal_type" doc:"The principal's type." enum:"token_principal_type"`
	IdentitySource string    `json:"identity_source" doc:"Where the principal's identity comes from." enum:"identity_source"`
	CreatedAt      time.Time `json:"created_at" doc:"When the session started."`
	ExpiresAt      time.Time `json:"expires_at" doc:"When the session expires."`
}

// TenantSwitchPayload is one side of a tenant switch.
type TenantSwitchPayload struct {
	SessionID   string `json:"session_id" doc:"The session that switched."`
	PrincipalID string `json:"principal_id" doc:"The person who switched."`
	Direction   string `json:"direction" doc:"Whether the person entered or left this tenant." enum:"switch_direction"`
}

// IntegrationLinkPayload is the link between an outside account and a person.
type IntegrationLinkPayload struct {
	Integration         string `json:"integration" doc:"The integration the account belongs to."`
	Provider            string `json:"provider" doc:"The integration's provider."`
	ExternalUserID      string `json:"external_user_id" doc:"The provider's id for the account."`
	ExternalDisplayName string `json:"external_display_name" doc:"The account's name at the provider."`
	UserID              string `json:"user_id" doc:"The person the account belongs to."`
	Method              string `json:"method" doc:"How the account was linked: by sign-in or by email." enum:"link_method"`
	Reason              string `json:"reason,omitempty" doc:"Why the link was removed." enum:"link_removal"`
}

// RunPausePayload is a pause of new runs.
type RunPausePayload struct {
	Reason string    `json:"reason" doc:"Why new runs are paused."`
	EndsAt time.Time `json:"ends_at" doc:"When the pause ends by itself, or when it was ended."`
}

// PlatformSettingPayload is a change of one setting of the install. Before and After hold the field of the setting
// that changed, the default included, and neither holds the theme itself.
type PlatformSettingPayload struct {
	Key    string                `json:"key" doc:"The setting: product_name, theme, event_retention_days, run_record_days, environment_sizes, disabled_software or accepted_terms."`
	Before *PlatformSettingValue `json:"before,omitempty" doc:"The value before the change. Absent for the default theme."`
	After  *PlatformSettingValue `json:"after,omitempty" doc:"The value after the change. Absent for the default theme."`
}

// PlatformSettingValue is the value of one setting.
type PlatformSettingValue struct {
	ProductName        string           `json:"product_name,omitempty" doc:"The product name."`
	ThemeHash          string           `json:"theme_hash,omitempty" doc:"The SHA-256 of the theme."`
	EventRetentionDays int              `json:"event_retention_days,omitempty" doc:"The days events are kept."`
	RunRecordDays      *int             `json:"run_record_days,omitempty" doc:"The days the messages and events of an ended run are kept. 0 is for good."`
	DefaultSize        *EnvironmentSize `json:"default_size,omitempty" doc:"The default environment size."`
	MaxSize            *EnvironmentSize `json:"max_size,omitempty" doc:"The largest environment size."`
	DisabledSoftware   []string         `json:"disabled_software,omitempty" doc:"The catalog entries turned off."`
	AcceptedTerms      []string         `json:"accepted_terms,omitempty" doc:"The catalog entries whose terms were accepted."`
}

// ThemeAssetPayload is a file a person uploaded for the theme. It never holds the file.
type ThemeAssetPayload struct {
	Name        string `json:"name" doc:"The file's name: the SHA-256 of its bytes and its extension."`
	ContentType string `json:"content_type" doc:"The file's media type."`
	Size        int    `json:"size" doc:"The file's size in bytes."`
}

// PATPayload is a personal access token after the change.
type PATPayload struct {
	ID        string     `json:"id" doc:"The token id."`
	UserID    string     `json:"user_id" doc:"The token's owner."`
	Name      string     `json:"name" doc:"The token name."`
	Scopes    []string   `json:"scopes" doc:"The token's scopes."`
	GrantID   *string    `json:"grant_id,omitempty" doc:"The token's grant."`
	ExpiresAt time.Time  `json:"expires_at" doc:"When the token expires."`
	CreatedAt time.Time  `json:"created_at" doc:"When the token was issued."`
	RevokedAt *time.Time `json:"revoked_at,omitempty" doc:"When the token was revoked."`
}

// DelegationPayload is a delegation a person issued to an agent.
type DelegationPayload struct {
	RunID                  string    `json:"run_id" doc:"The run the delegation is bound to."`
	AgentPrincipalID       string    `json:"agent_principal_id" doc:"The agent that acts for the person."`
	DelegatorPrincipalID   string    `json:"delegator_principal_id" doc:"The person who delegated."`
	DelegatorPrincipalType string    `json:"delegator_principal_type" doc:"The delegator's type." enum:"token_principal_type"`
	CreatedAt              time.Time `json:"created_at" doc:"When the delegation was issued."`
}

// GrantPayload is a grant after the change, or before it for a delete.
type GrantPayload struct {
	ID                 string       `json:"id" doc:"The grant id."`
	PrincipalType      string       `json:"principal_type" doc:"The type of the principal the grant is for." enum:"grant_principal_type"`
	PrincipalID        string       `json:"principal_id" doc:"The principal the grant is for."`
	Scopes             []string     `json:"scopes" doc:"The scopes the grant holds."`
	Budget             *GrantBudget `json:"budget,omitempty" doc:"The grant's budget."`
	DelegationRequired bool         `json:"delegation_required" doc:"Whether the grant applies only under a delegation."`
	CreatedAt          time.Time    `json:"created_at" doc:"When the grant was created."`
}

// GrantBudget is a grant's budget.
type GrantBudget struct {
	LimitUSD       float64 `json:"limit_usd,omitempty" doc:"The limit in US dollars."`
	ResetCadence   string  `json:"reset_cadence" doc:"How often the budget resets."`
	PerRunLimitUSD float64 `json:"per_run_limit_usd,omitempty" doc:"The limit of one run in US dollars."`
}

// RolePayload is a role after the change, or before it for a delete.
type RolePayload struct {
	ID         string      `json:"id" doc:"The role id."`
	Role       string      `json:"role" doc:"The role name."`
	Scopes     []string    `json:"scopes" doc:"The scopes the role holds."`
	Budget     *RoleBudget `json:"budget,omitempty" doc:"The role's budget."`
	CreatedAt  time.Time   `json:"created_at" doc:"When the role was created."`
	Source     string      `json:"source" doc:"Whether the role was made through the API or declared." enum:"resource_source"`
	Repository string      `json:"repository,omitempty" doc:"The repository that declares the role."`
}

// RoleBudget is a role's budget.
type RoleBudget struct {
	LimitUSD     float64 `json:"limit_usd" doc:"The limit in US dollars."`
	ResetCadence string  `json:"reset_cadence" doc:"How often the budget resets."`
	Pooled       bool    `json:"pooled,omitempty" doc:"Whether the role's members share one budget."`
}

// TenantBudgetPayload is the tenant budget after the change, or before it for a delete.
type TenantBudgetPayload struct {
	LimitUSD     float64 `json:"limit_usd" doc:"The limit in US dollars."`
	ResetCadence string  `json:"reset_cadence" doc:"How often the budget resets."`
	Source       string  `json:"source" doc:"Whether the budget was set through the API or declared." enum:"resource_source"`
}

// TicketLimitPayload is the ticket limit after the change, or before it for a delete.
type TicketLimitPayload struct {
	LimitUSD float64 `json:"limit_usd" doc:"What all runs of one ticket may cost together, in US dollars."`
	Source   string  `json:"source" doc:"Whether the limit was set through the API or declared." enum:"resource_source"`
}

// SkillBundlePayload is a skill bundle after the change, or before it for a delete.
type SkillBundlePayload struct {
	ID          string              `json:"id" doc:"The bundle id."`
	Slug        string              `json:"slug" doc:"The bundle slug."`
	Name        string              `json:"name" doc:"The bundle name."`
	Description string              `json:"description" doc:"What the bundle is for."`
	Skills      []SkillBundleSkill  `json:"skills" doc:"The skills in the bundle, in order."`
	Plugins     []SkillBundlePlugin `json:"plugins" doc:"The plugins in the bundle, in order."`
	Source      string              `json:"source" doc:"Whether the bundle was made through the API or declared." enum:"resource_source"`
	Repository  string              `json:"repository,omitempty" doc:"The repository that declares the bundle."`
}

// SkillBundleSkill is one skill of a bundle, by Marketplace and folder.
type SkillBundleSkill struct {
	Marketplace string `json:"marketplace" doc:"The Marketplace slug."`
	Path        string `json:"path" doc:"The skill folder in the Marketplace repository."`
}

// SkillBundlePlugin is one plugin of a bundle, by source and name.
type SkillBundlePlugin struct {
	Source string `json:"source" doc:"The slug of the source."`
	Name   string `json:"name" doc:"The plugin's name."`
}

// SkillPluginPayload is a plugin after what the tenant set on it changed.
type SkillPluginPayload struct {
	Source   string               `json:"source" doc:"The slug of the source."`
	Name     string               `json:"name" doc:"The plugin's name."`
	Version  string               `json:"version,omitempty" doc:"The version the manifest names."`
	Commit   string               `json:"commit,omitempty" doc:"The accepted commit."`
	Programs []SkillPluginProgram `json:"programs,omitempty" doc:"The hooks and local servers whose acceptance changed."`
	Options  []string             `json:"options,omitempty" doc:"The keys of the options that were set or removed, without their values."`
	Servers  []SkillPluginServer  `json:"servers,omitempty" doc:"The remote servers that were connected or disconnected."`
}

// SkillPluginServer is a remote server of a plugin and the MCP server it is connected as.
type SkillPluginServer struct {
	Name      string `json:"name" doc:"The server's name in the plugin."`
	Server    string `json:"server" doc:"The name of the MCP server."`
	Connected bool   `json:"connected" doc:"Whether it is connected now."`
}

// SkillPluginProgram is a hook or local server that was accepted or taken back.
type SkillPluginProgram struct {
	ID       string `json:"id" doc:"The part, as kind and name."`
	Digest   string `json:"digest" doc:"A hash over the part and every file of the plugin."`
	Accepted bool   `json:"accepted" doc:"Whether the program may run."`
}

// SkillSourcePayload is a skill source after the change, or before it for a
// delete. It names skills and never carries their content.
type SkillSourcePayload struct {
	ID           string `json:"id" doc:"The source id."`
	Slug         string `json:"slug" doc:"The source slug."`
	Name         string `json:"name" doc:"The source name."`
	Kind         string `json:"kind" doc:"Whether the source is a marketplace, a repository or uploads." enum:"skill_source_kind"`
	Origin       string `json:"origin" doc:"Whether the source belongs to the organization." enum:"skill_source_origin"`
	Repository   string `json:"repository,omitempty" doc:"The repository the source reads."`
	Ref          string `json:"ref,omitempty" doc:"The branch, tag or commit the source follows."`
	Commit       string `json:"commit,omitempty" doc:"The accepted commit."`
	LatestCommit string `json:"latest_commit,omitempty" doc:"The newest commit seen."`
	// ContentVersion changes with any stored file, also where no commit does.
	ContentVersion string   `json:"content_version" doc:"A hash over the stored skills."`
	Follow         bool     `json:"follow" doc:"Whether new commits are accepted without a person."`
	Skills         []string `json:"skills" doc:"The names of the skills of the source."`
	Plugins        []string `json:"plugins" doc:"The names of the plugins of the source."`
}

// InferenceProviderPayload is a model provider made in the console after the
// change, or before it for a delete. It never carries the credential: a new one
// shows as a change of credential_updated_at. It names the extra headers and
// never carries a value.
type InferenceProviderPayload struct {
	Name                string     `json:"name" doc:"The provider's resource name."`
	DisplayName         string     `json:"display_name" doc:"The name shown in the console."`
	Preset              string     `json:"preset" doc:"The kind of provider chosen." enum:"provider_preset"`
	BaseURL             string     `json:"base_url" doc:"The address the gateway calls, the endpoint for Azure. Empty for Bedrock and Vertex AI."`
	APIs                []string   `json:"apis" doc:"The APIs the address serves."`
	Models              []string   `json:"models" doc:"The model ids offered. Empty offers every discovered model."`
	Enabled             bool       `json:"enabled" doc:"Whether the provider gets requests."`
	CredentialUpdatedAt *time.Time `json:"credential_updated_at,omitempty" doc:"When the credential was last set."`
	DecisionModels      []string   `json:"decision_models,omitempty" doc:"Model ids served on systemone that the address does not mark."`
	HeaderNames         []string   `json:"header_names,omitempty" doc:"The names of the extra request headers."`
	Region              string     `json:"region,omitempty" doc:"The AWS region of a Bedrock provider."`
	AssumeRoleARN       string     `json:"assume_role_arn,omitempty" doc:"The role a Bedrock provider assumes."`
	ExternalID          string     `json:"external_id,omitempty" doc:"The external id sent when the role is assumed."`
	ProjectID           string     `json:"project_id,omitempty" doc:"The Google Cloud project of a Vertex AI provider."`
	Location            string     `json:"location,omitempty" doc:"The Vertex AI location."`
	AnthropicLocation   string     `json:"anthropic_location,omitempty" doc:"The Vertex AI location of Claude models."`
	AnthropicEndpoint   string     `json:"anthropic_endpoint,omitempty" doc:"The Azure address of Claude models."`
	APIVersion          string     `json:"api_version,omitempty" doc:"The Azure API version."`
}

// IntegrationPayload is an integration made in the console after the change, or
// before it for a delete. It never carries a credential: a new one shows as a
// change of credential_updated_at.
type IntegrationPayload struct {
	Name        string `json:"name" doc:"The integration's name."`
	Provider    string `json:"provider" doc:"The outside system."`
	DisplayName string `json:"display_name" doc:"The name shown in the console."`
}

// ConnectionPayload is a connection made in the console after the change, or
// before it for a delete. It never carries the credential: a new one shows as a
// change of credential_updated_at.
type ConnectionPayload struct {
	Name                string     `json:"name" doc:"The connection's name."`
	Adapter             string     `json:"adapter" doc:"The kind of connection."`
	BaseHost            string     `json:"base_host" doc:"The host the credential is sent to."`
	CredentialUpdatedAt *time.Time `json:"credential_updated_at,omitempty" doc:"When the credential was last set."`
}

// MCPServerPayload is an MCP server made in the console after the change, or
// before it for a delete. It carries no header and no credential.
type MCPServerPayload struct {
	Name                string     `json:"name" doc:"The server's name."`
	DisplayName         string     `json:"display_name" doc:"The name shown in the console."`
	Endpoint            string     `json:"endpoint" doc:"The address of the server."`
	CredentialUpdatedAt *time.Time `json:"credential_updated_at,omitempty" doc:"When a credential header was last set."`
}

// OAuthClientPayload is an OAuth client made in the console after the change, or
// before it for a delete. A client has no secret.
type OAuthClientPayload struct {
	Name         string   `json:"name" doc:"The client's name."`
	ClientID     string   `json:"client_id" doc:"The id the application signs people in with."`
	ClientName   string   `json:"client_name" doc:"The name shown on the consent page."`
	RedirectURIs []string `json:"redirect_uris" doc:"The addresses people are sent back to."`
}

// DeclaredResourcePayload is a declared resource the platform could not apply.
type DeclaredResourcePayload struct {
	Kind       string `json:"kind" doc:"The declared resource kind."`
	Namespace  string `json:"namespace" doc:"The namespace of the declared resource."`
	Name       string `json:"name" doc:"The declared resource name."`
	Generation int64  `json:"generation" doc:"The generation that failed."`
	Outcome    string `json:"outcome" doc:"Why the resource was not applied." enum:"declared_outcome"`
}
