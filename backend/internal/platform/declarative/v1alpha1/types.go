// Package v1alpha1 holds the declarative resource kinds. A manifest file
// holds one resource per YAML document, in the shape `apiVersion`, `kind`,
// `metadata`, `spec`. `keelgate apply` reads the files and projects each
// kind into its owning service.
//
// ApplyDefaults fills a spec's defaults and Validate on each kind checks it.
package v1alpha1

import (
	"encoding/json"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// ModelRef names a VirtualModel by its family and name.
type ModelRef struct {
	Family string `json:"family"`
	Name   string `json:"name"`
}

// AgentModel is the VirtualModel an Agent runs on and how much it thinks.
type AgentModel struct {
	ModelRef
	// ReasoningEffort is low, medium, high, xhigh or max. Empty is the
	// model's default.
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
	// RunChoice is allowed or fixed: whether people may choose another model
	// and effort for one run. Empty is allowed.
	RunChoice string `json:"runChoice,omitempty"`
}

// SecretKeyRef names one key of a Secret in the resource's namespace.
type SecretKeyRef struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

// Connector attaches a Connection and the actions the agent may invoke
// through it. Resources narrows it to upstream resources; empty means all.
type Connector struct {
	// Connection is a Connection name in this namespace.
	Connection string   `json:"connection"`
	Actions    []string `json:"actions"`
	Resources  []string `json:"resources,omitempty"`
}

// ─── VirtualModel ─────────────────────────────────────────────────────────────

// VirtualModel is a platform-wide catalog model. It lives in the system
// namespace and inference-gateway owns it.
type VirtualModel struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec VirtualModelSpec `json:"spec"`
}

// VirtualModelSpec mirrors the virtual model create request. Enabled
// defaults to true.
type VirtualModelSpec struct {
	// Family is the model family. It is the first segment of the model's scope.
	Family string `json:"family"`
	// Name is the model name within its family.
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Description string `json:"description,omitempty"`
	// Strategy is how a request picks among enabled routes. Weighted routes
	// must sum to 100.
	Strategy string              `json:"strategy"`
	Enabled  bool                `json:"enabled"`
	Routes   []VirtualModelRoute `json:"routes,omitempty"`
}

// VirtualModelRoute sends the model to one provider model. Enabled defaults
// to true.
type VirtualModelRoute struct {
	// Provider is a provider name, <type>:<InferenceProvider name>.
	Provider string `json:"provider"`
	// ModelID is the provider's model id.
	ModelID  string `json:"modelID"`
	Priority int32  `json:"priority"`
	Weight   int32  `json:"weight,omitempty"`
	Enabled  bool   `json:"enabled"`
}

// ─── Environment ──────────────────────────────────────────────────────────────

// Environment is a sandbox environment for the tenant whose namespace holds
// it. Its metadata.name is the environment slug.
type Environment struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec EnvironmentSpec `json:"spec"`
}

// EnvironmentSpec mirrors the environment create request.
type EnvironmentSpec struct {
	DisplayName string `json:"displayName"`
	Description string `json:"description,omitempty"`
	// SandboxImage is a SandboxImage name in this namespace. Empty runs keelgate-base.
	SandboxImage string          `json:"sandboxImage,omitempty"`
	Size         EnvironmentSize `json:"size,omitzero"`
	// EgressHosts are the hosts a sandbox may reach, exact or "*.suffix".
	EgressHosts []string    `json:"egressHosts,omitempty"`
	Connectors  []Connector `json:"connectors,omitempty"`
	// Software is what every sandbox starts with, from the catalog.
	Software []EnvironmentSoftware `json:"software,omitempty"`
	// Variables are settings of the sandbox. They are not secrets.
	Variables []EnvironmentVariable `json:"variables,omitempty"`
	// SetupScript prepares the home folder before the agent's first command.
	SetupScript string `json:"setupScript,omitempty"`
}

// EnvironmentSoftware names a tool or service of the catalog. An empty version
// is the default one, and memory raises the limit of a service.
type EnvironmentSoftware struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Memory  string `json:"memory,omitempty"`
}

// EnvironmentVariable is one variable of a sandbox.
type EnvironmentVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// EnvironmentSize holds quantities such as 500m and 4Gi. An empty one takes the
// install default.
type EnvironmentSize struct {
	CPU    string `json:"cpu,omitempty"`
	Memory string `json:"memory,omitempty"`
	Disk   string `json:"disk,omitempty"`
}

// ─── Agent ────────────────────────────────────────────────────────────────────

// Agent is an agent type for the tenant whose namespace holds it. Its
// metadata.name is the agent slug.
type Agent struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec AgentSpec `json:"spec"`
}

// MaxAgentBundles is the bundles an agent holds, through the API and in an
// Agent resource.
const MaxAgentBundles = 50

// AgentSpec mirrors the agent create request. Scopes is the API's
// grant_scopes. Framework, IdentityMode and Connectivity.Mode have
// defaults.
type AgentSpec struct {
	DisplayName  string `json:"displayName"`
	Description  string `json:"description,omitempty"`
	SystemPrompt string `json:"systemPrompt,omitempty"`
	Framework    string `json:"framework"`
	// IdentityMode is who the agent acts as. Recreate the Agent to change it.
	IdentityMode string `json:"identityMode"`
	// Model is the VirtualModel the agent runs on.
	Model AgentModel `json:"model"`
	// Environments the agent may run in, by name. One is the default. Empty
	// runs keelgate-base.
	Environments []AgentEnvironment `json:"environments,omitempty"`
	// Bundles are the SkillBundle names whose skills every run of the agent
	// starts with. A name with no bundle is kept and skipped.
	Bundles []string `json:"bundles,omitempty"`
	// RepositoryContent is whether runs use what their repositories bring.
	// Unset takes the tenant's default, which is on.
	RepositoryContent *bool        `json:"repositoryContent,omitempty"`
	Connectivity      Connectivity `json:"connectivity,omitzero"`
	Connectors        []Connector  `json:"connectors,omitempty"`
	// MCPTools are the tools the agent may call, per MCPServer.
	MCPTools []MCPTools `json:"mcpTools,omitempty"`
	// Scopes are further scopes on the agent's grant.
	Scopes []string `json:"scopes,omitempty"`
	// Guardrails are loop-guard thresholds. Each pause must be above its warn.
	// Unset fields take the platform defaults.
	Guardrails *Guardrails  `json:"guardrails,omitempty"`
	Budget     *AgentBudget `json:"budget,omitempty"`
	// MaxConcurrentRuns caps the agent's concurrent runs. Unset takes the
	// install default.
	MaxConcurrentRuns int32 `json:"maxConcurrentRuns,omitempty"`
	// IdleTimeoutSecs is how long a run of this agent may stay idle before its
	// session closes, when a person or another agent starts it. It does not apply
	// to a run a trigger starts: that takes the trigger's idleTimeoutSecs, else
	// the install's agents.idleTimeout.triggerSecs, until a person messages it.
	// Unset takes the install's agents.idleTimeout.manualSecs.
	IdleTimeoutSecs int32 `json:"idleTimeoutSecs,omitempty"`
}

// AgentEnvironment attaches an Environment by name.
type AgentEnvironment struct {
	Name    string `json:"name"`
	Default bool   `json:"default,omitempty"`
}

// Connectivity is the agent's egress posture. Hosts applies in whitelist mode.
type Connectivity struct {
	Mode string `json:"mode,omitempty"`
	// Hosts the agent may reach in whitelist mode, exact or "*.suffix".
	Hosts []string `json:"hosts,omitempty"`
}

// MCPTools lists the tools of one MCPServer the agent may call. Each expands
// to the scope mcp:<server>:<tool>:use.
type MCPTools struct {
	// Server is an MCPServer name in this namespace.
	Server string   `json:"server"`
	Tools  []string `json:"tools"`
}

// Guardrails are loop-guard thresholds. Unset fields take the platform
// defaults.
type Guardrails struct {
	RepeatedCallWarn  *int32 `json:"repeatedCallWarn,omitempty"`
	RepeatedCallPause *int32 `json:"repeatedCallPause,omitempty"`
	WaitRearmWarn     *int32 `json:"waitRearmWarn,omitempty"`
	WaitRearmPause    *int32 `json:"waitRearmPause,omitempty"`
}

// AgentBudget is applied to the agent's grant.
type AgentBudget struct {
	LimitUSD       float64 `json:"limitUSD,omitempty"`
	ResetCadence   string  `json:"resetCadence,omitempty"`
	PerRunLimitUSD float64 `json:"perRunLimitUSD,omitempty"`
}

// ─── TriggerSource ────────────────────────────────────────────────────────────

// TriggerSource is a webhook source for the tenant whose namespace holds it.
type TriggerSource struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec TriggerSourceSpec `json:"spec"`
}

// TriggerSourceSpec mirrors the source create request. The signing secret
// comes from a Secret instead of the request body. The Secret must carry the
// label keelgate.evoelsewhere.asia/trigger-source=true. Enabled defaults to true.
type TriggerSourceSpec struct {
	// Provider is the webhook provider, such as github or slack.
	Provider string `json:"provider"`
	// Config is the provider-specific configuration, as the API accepts it.
	Config *RawExtension `json:"config,omitempty"`
	// SigningSecretRef is the Secret key that holds the signing secret. The
	// Secret must carry the label keelgate.evoelsewhere.asia/trigger-source=true.
	// A source that verifies a signed token has none.
	SigningSecretRef SecretKeyRef `json:"signingSecretRef,omitzero"`
	Enabled          bool         `json:"enabled"`
}

// VerifiesSignedToken reports whether the source verifies a token its sender
// signs, so that it has no signing secret. Only generic and alert sources can.
func (s TriggerSourceSpec) VerifiesSignedToken() bool {
	if (s.Provider != "generic" && s.Provider != "alert") || s.Config == nil {
		return false
	}
	var config struct {
		Verification struct {
			Method string `json:"method"`
		} `json:"verification"`
	}
	return json.Unmarshal(s.Config.Raw, &config) == nil && config.Verification.Method == integrations.VerificationGoogleIDToken
}

// ─── Trigger ──────────────────────────────────────────────────────────────────

// Trigger starts runs of an Agent, or of a routed choice of Agents, for the
// tenant whose namespace holds it.
type Trigger struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec TriggerSpec `json:"spec"`
}

// TriggerSpec mirrors the trigger create request. Source, Integration, Agent
// and the routing names are resource names in the same namespace. A nil admission
// field takes the platform default. Kind defaults to webhook and Enabled to
// true.
type TriggerSpec struct {
	Kind string `json:"kind"`
	// Source is a TriggerSource name in this namespace.
	Source string `json:"source,omitempty"`
	// Integration is an Integration name in this namespace. The trigger uses
	// that integration's trigger source. Set it instead of Source.
	Integration string `json:"integration,omitempty"`
	// EventType is the provider event type of a webhook trigger, or the
	// platform event type of an event trigger.
	EventType string `json:"eventType,omitempty"`
	// Match maps payload paths to the values each must equal, one of.
	Match map[string][]string `json:"match,omitempty"`
	// MatchContains maps payload paths to the values each must contain, one of.
	MatchContains     map[string][]string `json:"matchContains,omitempty"`
	SenderRestriction *SenderRestriction  `json:"senderRestriction,omitempty"`
	Coalesce          *Coalesce           `json:"coalesce,omitempty"`
	// AlertOver is what a trigger on alert.firing does when the alert is over:
	// tell sends the recovery to the open run of the alert, cancel also drops a
	// fire that has not started, ignore only records it. With it a repeat goes to
	// the open run too. Unset hears only the fires, and starts a run for each.
	AlertOver string `json:"alertOver,omitempty"`
	// IgnoreOwnRuns skips an event about a run this trigger started or
	// messaged. Event triggers only. Unset means true.
	IgnoreOwnRuns *bool `json:"ignoreOwnRuns,omitempty"`
	// Agent is the Agent name in this namespace whose runs the trigger starts.
	Agent   string   `json:"agent,omitempty"`
	Routing *Routing `json:"routing,omitempty"`
	// Message makes the trigger send a message and start no agent. Webhook and event triggers only. PromptTemplate is
	// then the text, and empty is the default one.
	Message        *Message  `json:"message,omitempty"`
	Schedule       *Schedule `json:"schedule,omitempty"`
	Manual         *Manual   `json:"manual,omitempty"`
	PromptTemplate string    `json:"promptTemplate,omitempty"`
	MaxParallel    *int16    `json:"maxParallel,omitempty"`
	Overflow       *string   `json:"overflow,omitempty"`
	MaxQueueDepth  *int16    `json:"maxQueueDepth,omitempty"`
	TimeoutSeconds *int16    `json:"timeoutSeconds,omitempty"`
	// IdleTimeoutSecs is how long a run this trigger starts may stay idle
	// before its session closes. Unset takes the install's
	// agents.idleTimeout.triggerSecs.
	IdleTimeoutSecs  *int  `json:"idleTimeoutSecs,omitempty"`
	DedupeEnabled    *bool `json:"dedupeEnabled,omitempty"`
	AutopauseEnabled *bool `json:"autopauseEnabled,omitempty"`
	// RunAgainOnLoss starts a delivery's run once more when the platform cut the first one off. Unset is off.
	RunAgainOnLoss *bool `json:"runAgainOnLoss,omitempty"`
	Enabled        bool  `json:"enabled"`
}

// Message is where a trigger sends a message. A web address is not offered here: it is a secret, and a file is no place
// for one.
type Message struct {
	Slack SlackMessage `json:"slack"`
}

// SlackMessage names a Slack integration in this namespace and the id of the channel it posts in.
type SlackMessage struct {
	Integration string `json:"integration"`
	Channel     string `json:"channel"`
}

// SenderRestriction limits a webhook trigger to listed sender ids or roles.
type SenderRestriction struct {
	IDs   []string `json:"ids,omitempty"`
	Roles []string `json:"roles,omitempty"`
}

// Coalesce folds deliveries with the same key inside the window into one.
type Coalesce struct {
	Key           string `json:"key"`
	WindowSeconds int32  `json:"windowSeconds"`
}

// Routing lets a router model pick among Agents. Candidates and Fallback
// are Agent names. A nil JoinRuns means on.
type Routing struct {
	// Candidates are Agent names in this namespace.
	Candidates []string `json:"candidates"`
	// Model is the VirtualModel that decides.
	Model ModelRef `json:"model"`
	// Router says how Model is asked: decision (the default) or chat, for a
	// language model.
	Router string `json:"router,omitempty"`
	// Multiple lets the router start up to 3 agents. Such a trigger joins no run.
	Multiple bool `json:"multiple,omitempty"`
	// Confidence is the probability the chosen Agent must reach. Unset means
	// balanced.
	Confidence string `json:"confidence,omitempty"`
	// Fallback is the candidate Agent that takes an event the model is unsure
	// about. Unset starts no run.
	Fallback string `json:"fallback,omitempty"`
	// JoinRuns lets an event join an open run. Unset means true.
	JoinRuns *bool  `json:"joinRuns,omitempty"`
	JoinKey  string `json:"joinKey,omitempty"`
}

// Schedule is a scheduled trigger's cron configuration.
type Schedule struct {
	// CronExpression is a standard five-field cron expression.
	CronExpression string `json:"cronExpression"`
	// Timezone is an IANA timezone name.
	Timezone string `json:"timezone,omitempty"`
	// CatchUp runs the ticks missed while the platform was down: the 10 newest, up to 7 days back.
	CatchUp bool `json:"catchUp,omitempty"`
	// Command runs in the agent's sandbox before the agent, which starts only when the command prints something. An
	// import from a repository cannot set it.
	Command string `json:"command,omitempty"`
	// CommandTimeoutSeconds is 60 when unset, and 600 at most.
	CommandTimeoutSeconds int `json:"commandTimeoutSeconds,omitempty"`
}

// Manual is a manual trigger's input form.
type Manual struct {
	Inputs []ManualInput `json:"inputs,omitempty"`
}

// ManualInput is one field a manual trigger accepts.
type ManualInput struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Label       string   `json:"label,omitempty"`
	Description string   `json:"description,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Default     string   `json:"default,omitempty"`
	Choices     []string `json:"choices,omitempty"`
}

// ─── PolicyRole ───────────────────────────────────────────────────────────────

// PolicyRole maps an identity provider role claim to scopes for the tenant
// whose namespace holds it.
type PolicyRole struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec PolicyRoleSpec `json:"spec"`
}

// RoleName is the role claim the resource defines: spec.role, or
// metadata.name when spec.role is empty.
func (r *PolicyRole) RoleName() string {
	if r.Spec.Role != "" {
		return r.Spec.Role
	}
	return r.Name
}

// PolicyRoleSpec mirrors the role upsert request. Tenant is set only on a
// PolicyRole in the system namespace; the config command refuses it elsewhere.
type PolicyRoleSpec struct {
	// Tenant is the tenant the role belongs to. Set it only on a PolicyRole in
	// the system namespace. Such a role may hold platform scopes.
	Tenant string `json:"tenant,omitempty"`
	// Role is the identity provider's role claim. Unset means metadata.name.
	Role   string      `json:"role,omitempty"`
	Scopes []string    `json:"scopes"`
	Budget *RoleBudget `json:"budget,omitempty"`
}

// RoleBudget is the budget every holder of the role gets, or shares when
// Pooled is set.
type RoleBudget struct {
	LimitUSD     float64 `json:"limitUSD"`
	ResetCadence string  `json:"resetCadence,omitempty"`
	Pooled       bool    `json:"pooled,omitempty"`
}

// ─── Grader ───────────────────────────────────────────────────────────────────

// Grader scores an Agent's runs against fixed questions that a model answers
// from the recorded trace.
type Grader struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec GraderSpec `json:"spec"`
}

// GraderSpec is the Grader resource. keelgate-agents checks the rules Validate
// does not, such as accept naming an existing option.
type GraderSpec struct {
	// Agent is the Agent name in this namespace whose runs the Grader scores.
	Agent string `json:"agent"`
	// Description is one line on what the Grader checks.
	Description string `json:"description"`
	// Model is a decision model on the System One API, or a chat model, which
	// states its own confidence.
	Model ModelRef `json:"model"`
	// Threshold is the default band for appliesWhen and every question.
	Threshold Threshold `json:"threshold,omitzero"`
	// MinPassRate is the share of graded runs that must pass, such as 90%.
	MinPassRate string `json:"minPassRate,omitempty"`
	// AppliesWhen is a yes/no question. Unset applies to every run.
	AppliesWhen string `json:"appliesWhen,omitempty"`
	// Questions are keyed by name. A repeated name is refused.
	Questions []GraderQuestion `json:"questions"`
}

// Threshold is a pass and fail band on a probability.
type Threshold struct {
	Pass float64 `json:"pass"`
	Fail float64 `json:"fail"`
}

// GraderQuestion asks one fact about a run.
type GraderQuestion struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Question string `json:"question"`
	// Expect is true when a yes answer is a pass and false when a no answer is.
	Expect *bool `json:"expect,omitempty"`
	// Options are the answers a choice can give. keelgate adds a none option.
	Options []GraderAnswer `json:"options,omitempty"`
	// Levels are the answers a scale can give, lowest first.
	Levels []GraderAnswer `json:"levels,omitempty"`
	// Accept lists the option or level names that count as a pass.
	Accept []string `json:"accept,omitempty"`
	// SkipOn lists the option or level names that mean the question has no
	// subject on a run.
	SkipOn []string `json:"skipOn,omitempty"`
	// Threshold overrides the Grader's threshold for this question.
	Threshold *Threshold `json:"threshold,omitempty"`
}

// GraderAnswer is one option or level. The model reads Description.
type GraderAnswer struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ─── SkillBundle ──────────────────────────────────────────────────────────────

// SkillBundle groups skills from the tenant's Marketplaces and imported plugins. metadata.name is
// the bundle slug.
type SkillBundle struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec SkillBundleSpec `json:"spec"`
}

// SkillBundleSpec is the SkillBundle resource.
type SkillBundleSpec struct {
	// Name is the bundle's display name.
	Name string `json:"name"`
	// Description says what the bundle is for.
	Description string `json:"description,omitempty"`
	// Skills are keyed by Marketplace and path. A repeated skill is refused.
	// Their order is the bundle's order. They may be empty when there are plugins.
	Skills []SkillBundleSkill `json:"skills,omitempty"`
	// Plugins are whole plugins of an imported source. A repeated one is refused.
	Plugins []SkillBundlePlugin `json:"plugins,omitempty"`
}

// SkillBundlePlugin names one plugin of an imported source.
type SkillBundlePlugin struct {
	// Source is the slug of the source in the console.
	Source string `json:"source"`
	// Name is the plugin's name in that source.
	Name string `json:"name"`
}

// SkillBundleSkill names one skill by its SkillMarketplace and folder.
type SkillBundleSkill struct {
	// Marketplace is a SkillMarketplace name in this namespace.
	Marketplace string `json:"marketplace"`
	// Path is the skill folder in the Marketplace repository, such as skills/pdf.
	Path string `json:"path"`
}
