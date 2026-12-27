package v1alpha1

import (
	"encoding/json"
	"strings"
)

// ─── Integration ─────────────────────────────────────────────────────────────

// Integration connects the tenant whose namespace holds it to one GitHub
// organization, one Slack workspace, one Plane workspace, one GitLab group,
// one Atlassian Cloud site or one ServiceNow instance. The config command projects it into a
// TriggerSource, a Connection and an MCPServer of the same name.
type Integration struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec IntegrationSpec `json:"spec"`
}

// IntegrationSpec declares the outside account and the Secrets that hold its
// credentials. Every Secret reference names a Secret in this namespace that
// carries the label keelgate.evoelsewhere.asia/trigger-source=true.
type IntegrationSpec struct {
	Provider string `json:"provider"`
	// DisplayName is the account label the console shows. It defaults to
	// github.owner, plane.workspaceSlug, gitlab.group, atlassian.site or servicenow.instance, and a
	// Slack integration requires it.
	DisplayName string                 `json:"displayName,omitempty"`
	GitHub      *IntegrationGitHub     `json:"github,omitempty"`
	Slack       *IntegrationSlack      `json:"slack,omitempty"`
	Plane       *IntegrationPlane      `json:"plane,omitempty"`
	GitLab      *IntegrationGitLab     `json:"gitlab,omitempty"`
	Atlassian   *IntegrationAtlassian  `json:"atlassian,omitempty"`
	ServiceNow  *IntegrationServiceNow `json:"servicenow,omitempty"`
	Tools       *IntegrationTools      `json:"tools,omitempty"`
	// AccountLinking is the sign-in client people link their account with.
	// Omitting it turns account linking off.
	AccountLinking *IntegrationAccountLinking `json:"accountLinking,omitempty"`
	Endpoints      IntegrationEndpoints       `json:"endpoints"`
	// Feedback writes the state of the runs a delivery started back to the
	// item the event came from.
	Feedback *IntegrationFeedback `json:"feedback,omitempty"`
}

// IntegrationFeedback switches feedback for every trigger on the integration.
type IntegrationFeedback struct {
	// Enabled false writes nothing back to the outside system.
	Enabled *bool `json:"enabled,omitempty"`
}

// IntegrationGitHub is a GitHub App installation on one organization or user.
type IntegrationGitHub struct {
	AppID            string       `json:"appId"`
	InstallationID   int64        `json:"installationId"`
	Owner            string       `json:"owner"`
	PrivateKeyRef    SecretKeyRef `json:"privateKeyRef"`
	WebhookSecretRef SecretKeyRef `json:"webhookSecretRef"`
	// CommentTokenRef holds a user account's token. New issue and pull request
	// comments are posted with it. Without it the App posts them.
	CommentTokenRef *SecretKeyRef `json:"commentTokenRef,omitempty"`
	// Permissions is the ceiling on the installation tokens the connection mints.
	Permissions map[string]string `json:"permissions,omitempty"`
}

// IntegrationSlack is a Slack app installed in one workspace.
type IntegrationSlack struct {
	TeamID           string       `json:"teamId"`
	SigningSecretRef SecretKeyRef `json:"signingSecretRef"`
	// BotTokenRef is required when accountLinking.emailMatching is true.
	BotTokenRef *SecretKeyRef `json:"botTokenRef,omitempty"`
}

// IntegrationPlane is one Plane workspace, reached with a workspace API token.
type IntegrationPlane struct {
	// WorkspaceSlug is the workspace's slug in its Plane URLs.
	WorkspaceSlug string `json:"workspaceSlug"`
	// APITokenRef is the workspace API token. Agents, the tool gateway and
	// identity call Plane with it.
	APITokenRef SecretKeyRef `json:"apiTokenRef"`
	// WebhookSecretRef is the secret Plane shows for the workspace webhook.
	WebhookSecretRef SecretKeyRef `json:"webhookSecretRef"`
}

// IntegrationGitLab is one GitLab group, reached with a group service
// account's personal access token: fine-grained, or legacy with the mcp scope.
type IntegrationGitLab struct {
	// Group is the group's full path, such as example-org/platform.
	Group string `json:"group"`
	// TokenRef is the service account's token. Agents, git, the tool gateway
	// and identity call GitLab with it.
	TokenRef SecretKeyRef `json:"tokenRef"`
	// WebhookSecretRef is the webhooks' Standard Webhooks signing token (whsec_).
	WebhookSecretRef SecretKeyRef `json:"webhookSecretRef"`
	// MCPToolsets replaces the MCP server's default toolsets
	// (core, merge_requests, work_items, repository, ci).
	MCPToolsets []string `json:"mcpToolsets,omitempty"`
}

// IntegrationAtlassian is one Atlassian Cloud site, reached with a service
// account's API key.
type IntegrationAtlassian struct {
	// Site is the site's host, such as example-org.atlassian.net.
	Site string `json:"site"`
	// CloudID is the site's cloud id, a lower-case UUID.
	CloudID string `json:"cloudId"`
	// APIKeyRef is the service account's API key. Agents, the tool gateway
	// and identity call Atlassian with it.
	APIKeyRef SecretKeyRef `json:"apiKeyRef"`
	// WebhookSecretRef is the secret set on the site's Jira admin webhooks.
	WebhookSecretRef SecretKeyRef `json:"webhookSecretRef"`
}

// IntegrationServiceNow is one ServiceNow instance, reached with an OAuth
// client that acts as one ServiceNow user.
type IntegrationServiceNow struct {
	// Instance is the instance's host, such as example.service-now.com.
	Instance string `json:"instance"`
	// ClientID is the OAuth client's id. Its grant type is client credentials.
	ClientID string `json:"clientId"`
	// ClientSecretRef is the OAuth client's secret.
	ClientSecretRef SecretKeyRef `json:"clientSecretRef"`
}

// IntegrationTools configures the projected MCPServer.
type IntegrationTools struct {
	// Enabled false projects no MCPServer.
	Enabled *bool `json:"enabled,omitempty"`
	// Auth is the static credential the tool gateway sends to the MCP server.
	// It takes headers. The config command sets auth.connection itself.
	Auth *MCPServerAuth `json:"auth,omitempty"`
}

// IntegrationAccountLinking is the OAuth client of the outside system's sign-in.
type IntegrationAccountLinking struct {
	ClientID        string       `json:"clientId"`
	ClientSecretRef SecretKeyRef `json:"clientSecretRef"`
	// EmailMatching matches an unlinked sender by verified email.
	EmailMatching bool `json:"emailMatching,omitempty"`
}

// IntegrationEndpoints overrides the outside system's endpoints for
// self-hosted, enterprise and data-residency installs. Each is an https URL
// to a public host name.
type IntegrationEndpoints struct {
	API            string `json:"api,omitempty"`
	OAuthAuthorize string `json:"oauthAuthorize,omitempty"`
	OAuthToken     string `json:"oauthToken,omitempty"`
	MCP            string `json:"mcp,omitempty"`
}

// ─── MCPServer ───────────────────────────────────────────────────────────────

// callerIdentity modes — whether the gateway conveys the CALLER's identity to
// the upstream on a tool call.
const (
	// CallerIdentityNone (default): the caller's token is NEVER forwarded; the
	// server acts as itself with its own backend credential.
	CallerIdentityNone = "none"
	// CallerIdentityForward: the gateway forwards the caller's bearer so the
	// server acts AS the caller against first-party keelgate APIs. Valid ONLY on
	// global (keelgate-system) servers.
	CallerIdentityForward = "forward"
)

// TransportStreamableHTTP is the only MCP transport supported in the MVP.
const TransportStreamableHTTP = "streamable-http"

// MCPServer declares one MCP server keelgate governs. Declare it in keelgate-system for a
// platform-global server or in a tenant namespace for a tenant's own server.
// The config command writes every MCPServer into the registry file the
// tool-gateway reads. The gateway introspects each server's tools and
// registers them as mcp:<server>:<tool>:use scopes. metadata.name is the stable
// server slug used in the scope path.
type MCPServer struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec MCPServerSpec `json:"spec"`
}

// MCPServerSpec is the declared intent for one MCP server.
type MCPServerSpec struct {
	// DisplayName for the catalog UI.
	DisplayName string `json:"displayName,omitempty"`

	// Description is a one-line summary of what the server does, shown in the
	// catalog UI.
	Description string `json:"description,omitempty"`

	// Endpoint is the URL of the MCP server (Streamable HTTP).
	Endpoint string `json:"endpoint"`

	// Transport selects the MCP transport. MVP: "streamable-http" (the default
	// when empty).
	Transport string `json:"transport,omitempty"`

	// ReintrospectIntervalSeconds is read by the gateway's introspection worker
	// to re-sync the tool surface on a timer (besides on registry reload).
	// 0 = on-reload only.
	ReintrospectIntervalSeconds int `json:"reintrospectIntervalSeconds,omitempty"`

	// CallerIdentity controls whether the gateway conveys the CALLER's identity
	// to this upstream. Default "none". "forward" is ENFORCED GLOBAL-ONLY: the
	// config command refuses a server in a tenant namespace that sets it.
	CallerIdentity string `json:"callerIdentity,omitempty"`

	// Auth declares static credentials the tool-gateway sends to the server.
	Auth *MCPServerAuth `json:"auth,omitempty"`

	// Headers are request headers with no secret value, sent on every request,
	// such as a workspace selector. A credential belongs in auth.headers.
	// Authorization, Cookie and a header auth sets are refused.
	Headers []MCPServerHeader `json:"headers,omitempty"`
}

// MCPServerHeader is one request header and its literal value.
type MCPServerHeader struct {
	// Name is the header name. Letters, digits and hyphens only.
	Name string `json:"name"`
	// Value is sent as written. The registry file holds it in plain text.
	Value string `json:"value"`
}

// MCPServerAuth is the credential sent on every upstream request: static
// headers, or a token minted from a Connection. The config command refuses a
// server that sets both or neither.
type MCPServerAuth struct {
	// Headers are the request headers, each set to the prefix followed by a Secret value.
	Headers []MCPServerAuthHeader `json:"headers,omitempty"`
	// Connection names the Connection whose minted token is sent as the
	// Authorization bearer. The config command accepts it only on the MCPServer an
	// Integration projects beside that Connection.
	Connection string `json:"connection,omitempty"`
}

// MCPServerAuthHeader is one header set to Prefix followed by a Secret value.
type MCPServerAuthHeader struct {
	// Name is the header name, e.g. Authorization or x-api-key. Letters, digits and hyphens only.
	Name string `json:"name"`
	// Prefix is sent before the value, e.g. "Bearer ".
	Prefix string `json:"prefix,omitempty"`
	// SecretRef is the Secret and key holding the value, in the server's namespace.
	SecretRef MCPServerSecretRef `json:"secretRef"`
}

// MCPServerSecretRef names a key in a Secret in the server's namespace.
type MCPServerSecretRef struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

// ─── OAuthClient ─────────────────────────────────────────────────────────────

// OAuthClient pre-registers a public OAuth client (a hosted web app) with the
// identity authorization server. It lives in the tenant namespace.
type OAuthClient struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec OAuthClientSpec `json:"spec"`
}

// OAuthClientSpec declares the public-client identity the authorization server
// enforces at the authorize endpoint. There is no secret and no grant/scope
// vocabulary here: authorization of the resulting human token is owned by the
// policy service, exactly as with Connection under Amendment 3.
type OAuthClientSpec struct {
	// ClientID is the stable, human-readable client identifier the app presents
	// at the authorize and token endpoints (e.g. "example-app"). It MUST be
	// unique across the whole authorization server — the identity service looks
	// clients up by client_id alone, not scoped by tenant.
	ClientID string `json:"clientId"`

	// ClientName is the display name shown on the consent screen. Optional.
	ClientName string `json:"clientName,omitempty"`

	// RedirectURIs is the exact list of permitted redirect URIs for this client.
	// The authorize endpoint requires an exact string match against this list
	// (no prefix or wildcard matching), which is the security gate that makes
	// non-loopback redirect URIs safe. At least one is required.
	RedirectURIs []string `json:"redirectUris"`
}

// ─── SkillMarketplace ────────────────────────────────────────────────────────

// SkillMarketplace registers a GitHub repository as a skill Marketplace for
// the tenant that owns its namespace.
//
// The name is the Marketplace slug and part of its credential file's name.
type SkillMarketplace struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec SkillMarketplaceSpec `json:"spec"`
}

// SkillMarketplaceSpec is the declared Marketplace.
type SkillMarketplaceSpec struct {
	// Origin states whether the content is the organization's own (internal)
	// or third-party (external), whatever the repository's visibility.
	Origin string `json:"origin"`

	// GitHub is the repository to read skills from and the App that reads it.
	GitHub SkillMarketplaceGitHub `json:"github"`
}

// SkillMarketplaceGitHub names a GitHub repository and its App.
type SkillMarketplaceGitHub struct {
	// Owner is the organization or user account that owns the repository.
	Owner string `json:"owner"`

	// Repo is the repository name.
	Repo string `json:"repo"`

	// Ref selects what is served. A 40-character hex value pins a commit SHA,
	// any other value tracks a branch, and no value tracks the default branch.
	Ref string `json:"ref,omitempty"`

	// App is the GitHub App installation that reads the repository.
	App SkillMarketplaceApp `json:"app"`
}

// SkillMarketplaceApp is a GitHub App installation and its private key.
type SkillMarketplaceApp struct {
	// AppID is the GitHub App ID.
	AppID string `json:"appID"`

	// InstallationID is the App's installation on the repository owner.
	InstallationID int64 `json:"installationID"`

	// PrivateKeySecretRef is the App private key in a Secret in this namespace.
	PrivateKeySecretRef SkillMarketplaceSecretRef `json:"privateKeySecretRef"`
}

// SkillMarketplaceSecretRef names one key of a Secret in the Marketplace's
// namespace.
type SkillMarketplaceSecretRef struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

// repoKey is the lowercase owner/repo. GitHub treats both names
// case-insensitively, so comparisons use this form.
func (g SkillMarketplaceGitHub) repoKey() string {
	return strings.ToLower(g.Owner + "/" + g.Repo)
}

// ─── Connection ──────────────────────────────────────────────────────────────

// Connection declares the credential-source identity of one external service
// the egress gateway brokers for a tenant. It lives in the tenant namespace.
// metadata.name is the agent-facing connection name.
type Connection struct {
	TypeMeta   `json:",inline"`
	ObjectMeta `json:"metadata"`

	Spec ConnectionSpec `json:"spec"`
}

// ConnectionSpec carries credential-source identity only. Per Amendment 3 the
// grantable action vocabulary, the agent grant/PDP authorization, and the
// repos/permissions the token can reach are owned by other authorities and are
// deliberately not restated here.
type ConnectionSpec struct {
	// Adapter selects the credential mechanism (e.g. "github_app",
	// "apikey"). The gateway's adapter registry validates it at resolve
	// time, so an unknown adapter is not refused here.
	Adapter string `json:"adapter"`

	// BaseHost is the upstream the gateway terminates and re-originates, e.g.
	// "github.com". Optional for adapters that do not key on a single host.
	BaseHost string `json:"baseHost,omitempty"`

	// SecretRef is the name of a Secret in this namespace holding the
	// connection's secret material (e.g. the GitHub App private key). A name,
	// never a value.
	SecretRef string `json:"secretRef"`

	// SecretKey is which data key inside the referenced Secret holds the
	// material. Optional — when empty and the Secret has exactly one key, that
	// key is used.
	SecretKey string `json:"secretKey,omitempty"`

	// CommentTokenRef holds the token of the account that posts new comments.
	// Only a github_app connection takes one.
	CommentTokenRef *SecretKeyRef `json:"commentTokenRef,omitempty"`

	// CACert is the PEM certificate authority the gateway verifies this
	// upstream against, for an upstream not signed by a public root. It
	// belongs to the connection rather than to any adapter: the gateway owns
	// the outbound TLS leg, and no adapter dials the upstream.
	CACert string `json:"caCert,omitempty"`

	// Config is the connection's adapter-specific configuration, passed
	// through to the gateway verbatim. For github_app the adapter parses
	// app_id (string) and installation_id (number); snake_case is required.
	Config json.RawMessage `json:"config,omitempty"`
}
