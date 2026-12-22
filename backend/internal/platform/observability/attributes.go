package observability

import "go.opentelemetry.io/otel/attribute"

// Span attribute keys outside the Go semconv package. Spans use these or a semconv constant: one key per identifier.
const (
	TenantIDKey                attribute.Key = "keelgate.tenant.id"
	RunIDKey                   attribute.Key = "keelgate.run.id"
	RunStateKey                attribute.Key = "keelgate.run.state"
	RunStateFromKey            attribute.Key = "keelgate.run.state_from"
	RunStateToKey              attribute.Key = "keelgate.run.state_to"
	RunStartedByKey            attribute.Key = "keelgate.run.started_by"
	PrincipalIDKey             attribute.Key = "keelgate.principal.id"
	PrincipalTypeKey           attribute.Key = "keelgate.principal.type"
	PrincipalIdentitySourceKey attribute.Key = "keelgate.principal.identity_source"
	AgentIDKey                 attribute.Key = "keelgate.agent.id"
	AgentIDsKey                attribute.Key = "keelgate.agent.ids"
	AgentIDCountKey            attribute.Key = "keelgate.agent.id_count"
	AgentSlugKey               attribute.Key = "keelgate.agent.slug"
	AgentUpdateKey             attribute.Key = "keelgate.agent.update"
	TriggerIDKey               attribute.Key = "keelgate.trigger.id"
	TriggerNameKey             attribute.Key = "keelgate.trigger.name"
	TriggerDeliveryIDKey       attribute.Key = "keelgate.trigger.delivery.id"
	EnvironmentIDKey           attribute.Key = "keelgate.environment.id"
	EnvironmentNameKey         attribute.Key = "keelgate.environment.name"
	EnvironmentReplaceKey      attribute.Key = "keelgate.environment.replace"
	DraftIDKey                 attribute.Key = "keelgate.draft.id"
	SandboxEndpointKey         attribute.Key = "keelgate.sandbox.endpoint"
	PageLimitKey               attribute.Key = "keelgate.page.limit"

	PATIDKey                attribute.Key = "keelgate.pat.id"
	PATNameKey              attribute.Key = "keelgate.pat.name"
	PATTTLDaysKey           attribute.Key = "keelgate.pat.ttl_days"
	SessionIDKey            attribute.Key = "keelgate.session.id"
	TokenJTIKey             attribute.Key = "keelgate.token.jti"
	TokenTTLSecondsKey      attribute.Key = "keelgate.token.ttl_seconds"
	TokenTTLMinutesKey      attribute.Key = "keelgate.token.ttl_minutes"
	TokenExpiresInKey       attribute.Key = "keelgate.token.expires_in"
	TokenExpiryKey          attribute.Key = "keelgate.token.expiry"
	TokenRefreshAttemptsKey attribute.Key = "keelgate.token.refresh_attempts"
	RefreshTokenIDKey       attribute.Key = "keelgate.refresh_token.id"
	RefreshTokenTTLDaysKey  attribute.Key = "keelgate.refresh_token.ttl_days"
	OAuthGrantTypeKey       attribute.Key = "keelgate.oauth.grant_type"
	OAuthTokenTypeKey       attribute.Key = "keelgate.oauth.token_type"
	OAuthErrorKey           attribute.Key = "keelgate.oauth.error"
	DelegationResultKey     attribute.Key = "keelgate.delegation.result"

	ErrorCodeKey            attribute.Key = "keelgate.error.code"
	ErrorMessageKey         attribute.Key = "keelgate.error.message"
	ErrorUpstreamBodyKey    attribute.Key = "keelgate.error.upstream_body"
	ErrorUpstreamMessageKey attribute.Key = "keelgate.error.upstream_message"

	AnalyticsScopeKey          attribute.Key = "keelgate.analytics.scope"
	AnalyticsDaysKey           attribute.Key = "keelgate.analytics.days"
	AnalyticsGranularityKey    attribute.Key = "keelgate.analytics.granularity"
	AnalyticsPrincipalsDaysKey attribute.Key = "keelgate.analytics.principals.days"
	AnalyticsPrincipalsPageKey attribute.Key = "keelgate.analytics.principals.page"
	InferenceRequestStreamKey  attribute.Key = "keelgate.inference.request.stream"

	// Metric label keys of the inference gateway usage counters. The values are
	// the Prometheus label names, kept short on purpose (FAC-47).
	UsageModelKey     attribute.Key = "model"
	UsageTokenTypeKey attribute.Key = "type"

	// Metric label key of the runtime instance gauge.
	RuntimeInstanceKindKey attribute.Key = "kind"
	// Metric label key of the host proxy's denial counter.
	ProxyDenialReasonKey attribute.Key = "keelgate.proxy.denial_reason"

	MCPServerKey   attribute.Key = "keelgate.mcp.server"
	MCPDecisionKey attribute.Key = "keelgate.mcp.decision"

	ConnectionNameKey          attribute.Key = "keelgate.connection.name"
	ConnectionAdapterKey       attribute.Key = "keelgate.connection.adapter"
	ConnectionRegisteredKey    attribute.Key = "keelgate.connection.registered"
	EgressActionKey            attribute.Key = "keelgate.egress.action"
	EgressQualifierKey         attribute.Key = "keelgate.egress.qualifier"
	EgressAllowedKey           attribute.Key = "keelgate.egress.allowed"
	EgressAlsoAuthorizedKey    attribute.Key = "keelgate.egress.also_authorized"
	EgressNodeIDCountKey       attribute.Key = "keelgate.egress.node_id_count"
	EgressRepositoryIDCountKey attribute.Key = "keelgate.egress.repository_id_count"
	RelayBytesSentKey          attribute.Key = "keelgate.relay.bytes_sent"
	RelayBytesReceivedKey      attribute.Key = "keelgate.relay.bytes_received"
	DBRowsAffectedKey          attribute.Key = "keelgate.db.rows_affected"

	// Run linking keys (docs/adr/2026-12-07-run-linking.md). Their values are
	// unbounded and stay on spans. They must never become metric dimensions.
	LinkChainIDKey     attribute.Key = "keelgate.run.link_chain.id"
	SourceKeysKey      attribute.Key = "keelgate.source.keys"
	SourceProvidersKey attribute.Key = "keelgate.source.providers"
	SourceOriginKey    attribute.Key = "keelgate.source.origin"
	IssueKeyKey        attribute.Key = "keelgate.issue.key"
)

// Semantic convention keys with development status, which the Go semconv
// package does not export.
const (
	GenAIOperationNameKey attribute.Key = "gen_ai.operation.name"
	GenAIRequestModelKey  attribute.Key = "gen_ai.request.model"
	GenAIToolNameKey      attribute.Key = "gen_ai.tool.name"

	GenAIResponseModelKey            attribute.Key = "gen_ai.response.model"
	GenAIUsageInputTokensKey         attribute.Key = "gen_ai.usage.input_tokens"
	GenAIUsageOutputTokensKey        attribute.Key = "gen_ai.usage.output_tokens"
	GenAIUsageCacheReadTokensKey     attribute.Key = "gen_ai.usage.cache_read.input_tokens"
	GenAIUsageCacheCreationTokensKey attribute.Key = "gen_ai.usage.cache_write.input_tokens"
	MCPMethodNameKey                 attribute.Key = "mcp.method.name"
)
