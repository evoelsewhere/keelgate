package events

import (
	"maps"
	"reflect"
	"slices"
	"strings"
)

// Type is a versioned event type of the form <domain>.<entity>.<event>.v<N>.
type Type string

// The v1 catalog.
const (
	RunCreated         Type = "agents.run.created.v1"
	RunPlaced          Type = "agents.run.placed.v1"
	RunStarted         Type = "agents.run.started.v1"
	RunMoved           Type = "agents.run.moved.v1"
	RunResumed         Type = "agents.run.resumed.v1"
	RunCompleted       Type = "agents.run.completed.v1"
	RunNoWork          Type = "agents.run.no_work.v1"
	RunFailed          Type = "agents.run.failed.v1"
	RunBudgetExhausted Type = "agents.run.budget_exhausted.v1"
	RunTerminated      Type = "agents.run.terminated.v1"
	RunIdle            Type = "agents.run.idle.v1"
	RunInterrupted     Type = "agents.run.interrupted.v1"
	RunErrored         Type = "agents.run.errored.v1"
	RunGuardrailWarned Type = "agents.run.guardrail_warned.v1"
	RunGuardrailPaused Type = "agents.run.guardrail_paused.v1"
	RunMessageReceived Type = "agents.run.message_received.v1"
	RunSummarized      Type = "agents.run.summarized.v1"
	RunLinked          Type = "agents.run.linked.v1"

	SandboxCreated  Type = "agents.sandbox.created.v1"
	SandboxReplaced Type = "agents.sandbox.replaced.v1"
	SandboxReady    Type = "agents.sandbox.ready.v1"
	SandboxFailed   Type = "agents.sandbox.failed.v1"
	SandboxDeleted  Type = "agents.sandbox.deleted.v1"

	AgentCreated       Type = "agents.agent.created.v1"
	AgentUpdated       Type = "agents.agent.updated.v1"
	AgentDeleted       Type = "agents.agent.deleted.v1"
	EnvironmentCreated Type = "agents.environment.created.v1"
	EnvironmentUpdated Type = "agents.environment.updated.v1"
	EnvironmentDeleted Type = "agents.environment.deleted.v1"
	// EnvironmentSetupCleared records that a person cleared what the environment's setup script kept.
	EnvironmentSetupCleared Type = "agents.environment.setup_cleared.v1"
	// FactoryCreated and the two after it are about factories that no repository holds.
	FactoryCreated Type = "agents.factory.created.v1"
	FactoryUpdated Type = "agents.factory.updated.v1"
	FactoryDeleted Type = "agents.factory.deleted.v1"
	GraderCreated  Type = "agents.grader.created.v1"
	GraderUpdated  Type = "agents.grader.updated.v1"
	GraderDeleted  Type = "agents.grader.deleted.v1"
	MemoryCreated  Type = "agents.memory.created.v1"
	MemoryUpdated  Type = "agents.memory.updated.v1"

	AgentDefaultsUpdated Type = "agents.defaults.updated.v1"

	DeliveryFailed    Type = "triggers.delivery.failed.v1"
	DeliveryDenied    Type = "triggers.delivery.denied.v1"
	DeliveryOverLimit Type = "triggers.delivery.over_limit.v1"
	TriggerAutopaused Type = "triggers.trigger.autopaused.v1"
	TriggerCreated    Type = "triggers.trigger.created.v1"
	TriggerUpdated    Type = "triggers.trigger.updated.v1"
	TriggerDeleted    Type = "triggers.trigger.deleted.v1"
	SourceCreated     Type = "triggers.source.created.v1"
	SourceUpdated     Type = "triggers.source.updated.v1"
	SourceDeleted     Type = "triggers.source.deleted.v1"
	FeedbackWrite     Type = "triggers.feedback.write.v1"

	BudgetThresholdCrossed Type = "inference.budget.threshold_crossed.v1"
	BudgetExceeded         Type = "inference.budget.exceeded.v1"

	SessionCreated   Type = "identity.session.created.v1"
	PATCreated       Type = "identity.pat.created.v1"
	PATRevoked       Type = "identity.pat.revoked.v1"
	PATUpdated       Type = "identity.pat.updated.v1"
	DelegationIssued Type = "identity.delegation.issued.v1"
	TenantSwitched   Type = "identity.tenant.switched.v1"

	IntegrationLinkCreated Type = "identity.integration_link.created.v1"
	IntegrationLinkRemoved Type = "identity.integration_link.removed.v1"

	GrantCreated        Type = "policy.grant.created.v1"
	GrantUpdated        Type = "policy.grant.updated.v1"
	GrantDeleted        Type = "policy.grant.deleted.v1"
	RoleCreated         Type = "policy.role.created.v1"
	RoleUpdated         Type = "policy.role.updated.v1"
	RoleDeleted         Type = "policy.role.deleted.v1"
	TenantBudgetCreated Type = "policy.tenant_budget.created.v1"
	TenantBudgetUpdated Type = "policy.tenant_budget.updated.v1"
	TenantBudgetDeleted Type = "policy.tenant_budget.deleted.v1"
	TicketLimitCreated  Type = "policy.ticket_limit.created.v1"
	TicketLimitUpdated  Type = "policy.ticket_limit.updated.v1"
	TicketLimitDeleted  Type = "policy.ticket_limit.deleted.v1"

	SkillBundleCreated Type = "skills.bundle.created.v1"
	SkillBundleUpdated Type = "skills.bundle.updated.v1"
	SkillBundleDeleted Type = "skills.bundle.deleted.v1"

	SkillPluginUpdated Type = "skills.plugin.updated.v1"

	SkillSourceCreated         Type = "skills.source.created.v1"
	SkillSourceUpdated         Type = "skills.source.updated.v1"
	SkillSourceUpdateAvailable Type = "skills.source.update_available.v1"
	SkillSourceDeleted         Type = "skills.source.deleted.v1"

	ProviderCreated Type = "inference.provider.created.v1"
	ProviderUpdated Type = "inference.provider.updated.v1"
	ProviderDeleted Type = "inference.provider.deleted.v1"

	IntegrationCreated Type = "agents.integration.created.v1"
	IntegrationUpdated Type = "agents.integration.updated.v1"
	IntegrationDeleted Type = "agents.integration.deleted.v1"

	ConnectionCreated      Type = "agents.connection.created.v1"
	ConnectionUpdated      Type = "agents.connection.updated.v1"
	ConnectionDeleted      Type = "agents.connection.deleted.v1"
	MCPServerCreated       Type = "agents.mcp_server.created.v1"
	MCPServerUpdated       Type = "agents.mcp_server.updated.v1"
	MCPServerDeleted       Type = "agents.mcp_server.deleted.v1"
	OAuthClientCreated     Type = "agents.oauth_client.created.v1"
	OAuthClientUpdated     Type = "agents.oauth_client.updated.v1"
	OAuthClientDeleted     Type = "agents.oauth_client.deleted.v1"
	SandboxImageCreated    Type = "platform.sandbox_image.created.v1"
	SandboxImageUpdated    Type = "platform.sandbox_image.updated.v1"
	SandboxImageDeleted    Type = "platform.sandbox_image.deleted.v1"
	SandboxServiceCreated  Type = "platform.sandbox_service.created.v1"
	SandboxServiceUpdated  Type = "platform.sandbox_service.updated.v1"
	SandboxServiceDeleted  Type = "platform.sandbox_service.deleted.v1"
	PlatformSettingUpdated Type = "platform.setting.updated.v1"
	PlatformSettingReset   Type = "platform.setting.reset.v1"
	ThemeAssetUploaded     Type = "platform.theme_asset.uploaded.v1"
	RunsPaused             Type = "platform.runs.paused.v1"
	RunsResumed            Type = "platform.runs.resumed.v1"

	DeclaredResourceFailed Type = "declarative.resource.failed.v1"
)

// entry is a catalog type's payload struct and its description.
type entry struct {
	payload     reflect.Type
	description string
}

func kind[T any]() reflect.Type { return reflect.TypeFor[T]() }

var catalog = map[Type]entry{
	RunCreated:         {kind[RunPayload](), "A run was created and queued."},
	RunPlaced:          {kind[RunPayload](), "A run was placed on an agent instance."},
	RunStarted:         {kind[RunPayload](), "A run began executing."},
	RunMoved:           {kind[RunPayload](), "A person moved a queued run to the front of the line."},
	RunResumed:         {kind[RunPayload](), "An idle run began a new turn."},
	RunCompleted:       {kind[RunPayload](), "A run finished, including a run that ended after its idle timeout."},
	RunNoWork:          {kind[RunPayload](), "The command that a schedule runs first found no work, so the agent did not start."},
	RunFailed:          {kind[RunPayload](), "A run failed."},
	RunBudgetExhausted: {kind[RunPayload](), "A budget ran out and stopped a run."},
	RunTerminated:      {kind[RunPayload](), "A person or the platform terminated a run."},
	RunIdle:            {kind[RunPayload](), "A run finished its turn and is waiting for input."},
	RunInterrupted:     {kind[RunPayload](), "A person stopped the run's turn."},
	RunErrored:         {kind[RunPayload](), "A turn ended in an error and the run continued."},
	RunGuardrailWarned: {kind[RunPayload](), "The loop guard warned the agent."},
	RunGuardrailPaused: {kind[RunPayload](), "The loop guard paused the run."},
	RunMessageReceived: {kind[RunPayload](), "A person or a trigger sent the run a message."},
	RunSummarized:      {kind[RunPayload](), "A run's task summary was set."},
	RunLinked:          {kind[RunPayload](), "A run joined a link chain or gained outside objects."},

	SandboxCreated:  {kind[SandboxPayload](), "A sandbox was provisioned for a run."},
	SandboxReplaced: {kind[SandboxPayload](), "A run's sandbox was replaced with a different environment or image."},
	SandboxReady:    {kind[SandboxPayload](), "A sandbox finished provisioning."},
	SandboxFailed:   {kind[SandboxPayload](), "A sandbox failed to provision."},
	SandboxDeleted:  {kind[SandboxPayload](), "A run's sandbox was removed."},

	AgentCreated:            {kind[AgentPayload](), "An agent was created."},
	AgentUpdated:            {kind[AgentPayload](), "An agent was changed."},
	AgentDeleted:            {kind[AgentPayload](), "An agent was deleted."},
	EnvironmentCreated:      {kind[EnvironmentPayload](), "An environment was created."},
	EnvironmentUpdated:      {kind[EnvironmentPayload](), "An environment was changed."},
	EnvironmentDeleted:      {kind[EnvironmentPayload](), "An environment was deleted."},
	FactoryCreated:          {kind[FactoryPayload](), "A factory was made in the console."},
	FactoryUpdated:          {kind[FactoryPayload](), "The name, description or limit of a factory was changed."},
	FactoryDeleted:          {kind[FactoryPayload](), "A factory was deleted. Its agents went to General."},
	EnvironmentSetupCleared: {kind[EnvironmentPayload](), "What an environment's setup script kept was cleared."},
	GraderCreated:           {kind[GraderPayload](), "A Grader was created."},
	GraderUpdated:           {kind[GraderPayload](), "A Grader was changed."},
	GraderDeleted:           {kind[GraderPayload](), "A Grader was deleted."},
	MemoryCreated:           {kind[MemoryPayload](), "A person wrote a memory, or a run proposed one."},
	MemoryUpdated:           {kind[MemoryPayload](), "A memory was accepted, rejected, retired or changed."},

	AgentDefaultsUpdated: {kind[AgentDefaultsPayload](), "The settings the tenant's agents take by default were saved."},

	DeliveryFailed:    {kind[DeliveryPayload](), "A fire could not start its run."},
	DeliveryDenied:    {kind[DeliveryPayload](), "A fire was refused for lack of permission."},
	DeliveryOverLimit: {kind[DeliveryPayload](), "A fire started no run, as its ticket or the factory of its agent is at its limit. The reason says which."},
	TriggerAutopaused: {kind[TriggerPayload](), "A trigger paused itself after repeated failures."},
	TriggerCreated:    {kind[TriggerPayload](), "A trigger was created."},
	TriggerUpdated:    {kind[TriggerPayload](), "A trigger was changed."},
	TriggerDeleted:    {kind[TriggerPayload](), "A trigger was deleted."},
	SourceCreated:     {kind[SourcePayload](), "A webhook source was created."},
	SourceUpdated:     {kind[SourcePayload](), "A webhook source was changed."},
	SourceDeleted:     {kind[SourcePayload](), "A webhook source was deleted."},
	FeedbackWrite:     {kind[FeedbackWritePayload](), "The state of a delivery's runs failed to write to the item the delivery came from."},

	BudgetThresholdCrossed: {kind[BudgetPayload](), "Spend against a budget passed 50%, 80% or 100% of its limit."},
	BudgetExceeded:         {kind[BudgetPayload](), "An exhausted budget refused a request."},

	SessionCreated:   {kind[SessionPayload](), "A person signed in."},
	PATCreated:       {kind[PATPayload](), "A personal access token was issued."},
	PATRevoked:       {kind[PATPayload](), "A personal access token was revoked."},
	PATUpdated:       {kind[PATPayload](), "A personal access token's scopes changed."},
	DelegationIssued: {kind[DelegationPayload](), "A person delegated to an agent."},
	TenantSwitched:   {kind[TenantSwitchPayload](), "A person switched tenant."},

	IntegrationLinkCreated: {kind[IntegrationLinkPayload](), "An outside account was linked to a person."},
	IntegrationLinkRemoved: {kind[IntegrationLinkPayload](), "An outside account was unlinked from a person."},

	GrantCreated:        {kind[GrantPayload](), "A grant was created."},
	GrantUpdated:        {kind[GrantPayload](), "A grant was changed."},
	GrantDeleted:        {kind[GrantPayload](), "A grant was deleted."},
	RoleCreated:         {kind[RolePayload](), "A role was created."},
	RoleUpdated:         {kind[RolePayload](), "A role was changed."},
	RoleDeleted:         {kind[RolePayload](), "A role was deleted."},
	TenantBudgetCreated: {kind[TenantBudgetPayload](), "The tenant budget was set."},
	TenantBudgetUpdated: {kind[TenantBudgetPayload](), "The tenant budget was changed."},
	TenantBudgetDeleted: {kind[TenantBudgetPayload](), "The tenant budget was removed."},
	TicketLimitCreated:  {kind[TicketLimitPayload](), "The ticket limit was set."},
	TicketLimitUpdated:  {kind[TicketLimitPayload](), "The ticket limit was changed."},
	TicketLimitDeleted:  {kind[TicketLimitPayload](), "The ticket limit was removed."},

	SkillBundleCreated: {kind[SkillBundlePayload](), "A bundle of skills and plugins was created."},
	SkillBundleUpdated: {kind[SkillBundlePayload](), "A bundle of skills and plugins was changed."},
	SkillBundleDeleted: {kind[SkillBundlePayload](), "A bundle of skills and plugins was deleted."},

	SkillPluginUpdated: {kind[SkillPluginPayload](), "A program of a plugin was accepted or taken back, an option was set, or a server was connected."},

	SkillSourceCreated:         {kind[SkillSourcePayload](), "Skills or plugins were imported or uploaded as a new source."},
	SkillSourceUpdated:         {kind[SkillSourcePayload](), "A source of skills and plugins was changed, or a version of it was accepted."},
	SkillSourceUpdateAvailable: {kind[SkillSourcePayload](), "A source of skills and plugins has a newer version that nobody has accepted."},
	SkillSourceDeleted:         {kind[SkillSourcePayload](), "A source of skills and plugins was removed."},

	ProviderCreated: {kind[InferenceProviderPayload](), "A model provider was added in the console."},
	ProviderUpdated: {kind[InferenceProviderPayload](), "A model provider or its API key was changed in the console."},
	ProviderDeleted: {kind[InferenceProviderPayload](), "A model provider was deleted in the console."},

	IntegrationCreated: {kind[IntegrationPayload](), "An integration was connected in the console."},
	IntegrationUpdated: {kind[IntegrationPayload](), "An integration or one of its credentials was changed in the console."},
	IntegrationDeleted: {kind[IntegrationPayload](), "An integration was disconnected in the console."},

	ConnectionCreated:      {kind[ConnectionPayload](), "A connection was added in the console."},
	ConnectionUpdated:      {kind[ConnectionPayload](), "A connection or its credential was changed in the console."},
	ConnectionDeleted:      {kind[ConnectionPayload](), "A connection was deleted in the console."},
	MCPServerCreated:       {kind[MCPServerPayload](), "An MCP server was added in the console."},
	MCPServerUpdated:       {kind[MCPServerPayload](), "An MCP server or its credentials were changed in the console."},
	MCPServerDeleted:       {kind[MCPServerPayload](), "An MCP server was deleted in the console."},
	OAuthClientCreated:     {kind[OAuthClientPayload](), "An OAuth client was added in the console."},
	OAuthClientUpdated:     {kind[OAuthClientPayload](), "An OAuth client was changed in the console."},
	OAuthClientDeleted:     {kind[OAuthClientPayload](), "An OAuth client was deleted in the console."},
	SandboxImageCreated:    {kind[SandboxImagePayload](), "A sandbox image was added in the console."},
	SandboxImageUpdated:    {kind[SandboxImagePayload](), "A sandbox image or its registry credentials were changed in the console."},
	SandboxImageDeleted:    {kind[SandboxImagePayload](), "A sandbox image was deleted in the console."},
	SandboxServiceCreated:  {kind[SandboxServicePayload](), "A service of the team was added in the console."},
	SandboxServiceUpdated:  {kind[SandboxServicePayload](), "A service of the team or its registry credentials were changed in the console."},
	SandboxServiceDeleted:  {kind[SandboxServicePayload](), "A service of the team was deleted in the console."},
	PlatformSettingUpdated: {kind[PlatformSettingPayload](), "A setting of the install was changed in the console."},
	PlatformSettingReset:   {kind[PlatformSettingPayload](), "A setting of the install went back to its default."},
	ThemeAssetUploaded:     {kind[ThemeAssetPayload](), "A logo, favicon or font was uploaded for the theme in the console."},
	RunsPaused:             {kind[RunPausePayload](), "A person paused new runs of the whole install, or changed the pause."},
	RunsResumed:            {kind[RunPausePayload](), "A person ended the pause of new runs."},

	DeclaredResourceFailed: {kind[DeclaredResourcePayload](), "A declared resource could not be applied."},
}

// hiddenChanges lists the fields an update can change that a payload does not
// carry. An event's changed list names them and never carries their values.
var hiddenChanges = map[reflect.Type][]string{
	kind[RunPayload](): {"instance_id", "summary"},
	kind[AgentPayload](): {"description", "system_prompt", "framework", "grant_scopes", "connectivity", "connectors",
		"mcp_tools", "guardrails", "max_concurrent_runs", "repository", "idle_timeout_secs", "reasoning_effort", "run_model_choice", "repository_content", "factory_id"},
	kind[FactoryPayload]():     {"description", "limit"},
	kind[EnvironmentPayload](): {"description", "egress_hosts", "connectors", "repository", "variables", "setup_script"},
	kind[TriggerPayload](): {"message_address", "match_condition", "match_contains", "prompt_template", "manual_config", "sender_restriction",
		"coalesce", "routing"},
	kind[SourcePayload]():         {"config"},
	kind[IntegrationPayload]():    {"account_linking", "credential_updated_at", "feedback", "tools"},
	kind[ConnectionPayload]():     {"ca_cert", "config"},
	kind[MCPServerPayload]():      {"auth_headers", "headers", "reintrospect_interval_seconds"},
	kind[SandboxImagePayload]():   {"credential_updated_at"},
	kind[SandboxServicePayload](): {"command", "credential_updated_at", "env", "tmpfs", "usage", "variables", "volumes"},
}

// Types lists the catalog in name order.
func Types() []Type {
	return slices.Sorted(maps.Keys(catalog))
}

// Known reports whether t is in the catalog.
func (t Type) Known() bool { _, ok := catalog[t]; return ok }

// Description is what an event of type t records.
func (t Type) Description() string { return catalog[t].description }

// Category is the <domain>.<entity> prefix of t.
func (t Type) Category() string {
	parts := strings.SplitN(string(t), ".", 3)
	if len(parts) < 3 {
		return string(t)
	}
	return parts[0] + "." + parts[1]
}

// ZeroPayload is the zero value of type t's payload struct, nil for a type outside the catalog.
func ZeroPayload(t Type) any {
	e, ok := catalog[t]
	if !ok {
		return nil
	}
	return reflect.Zero(e.payload).Interface()
}
