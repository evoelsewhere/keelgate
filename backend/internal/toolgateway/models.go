// Package toolgateway is the core of the MCP tool gateway. In publisher mode it
// reads the server registry `keelgate apply` writes, introspects each server's
// tool surface (initialize + tools/list) and publishes the discovered tools as
// mcp:<server>:<tool>:use scopes. In proxy mode it authorizes and forwards each
// tool call.
//
// See docs/adr/2026-06-29-mcp-server-registration-and-introspection.md.
package toolgateway

import (
	"encoding/json"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// callerIdentityForward is the caller_identity value meaning "forward the
// caller's bearer to the upstream" (valid only for global servers).
const callerIdentityForward = "forward"

// Server is one entry of the servers.json registry, the contract with
// `keelgate apply`. tenant_id is "" for a global (keelgate-system) server and
// the owning tenant for a tenant server.
type Server struct {
	TenantID                    string `json:"tenant_id"`
	Name                        string `json:"name"`
	DisplayName                 string `json:"display_name"`
	Description                 string `json:"description"`
	Endpoint                    string `json:"endpoint"`
	Transport                   string `json:"transport"`
	ReintrospectIntervalSeconds int    `json:"reintrospect_interval_seconds"`
	CallerIdentity              string `json:"caller_identity"`
	// AuthHeaders are static credential headers whose values are files in the
	// gateway's secrets directory.
	AuthHeaders []AuthHeader `json:"auth_headers,omitempty"`
	// AuthConnection names the connection of the server's tenant whose minted
	// token is sent as the Authorization bearer.
	AuthConnection string `json:"auth_connection,omitempty"`
	// Headers are headers with no secret value, sent on every request.
	Headers []StaticHeader `json:"headers,omitempty"`
	// IntegrationNamespace is set on a server an Integration projects. Its
	// endpoint must resolve to public addresses.
	IntegrationNamespace string `json:"integration_namespace,omitempty"`
	// Integration names the Integration that projects the server, "" for a standalone one.
	Integration string `json:"integration,omitempty"`
	// Origin is declarative.OriginConsole for a server made in the console,
	// whose address a person typed into a form.
	Origin string `json:"origin,omitempty"`
	// PlatformEndpoint is set by the gateway, never by the registry file, when
	// the endpoint is exactly one of the MCP servers keelgate itself runs. Such an
	// endpoint is on the control network and skips the declared endpoint
	// address check.
	PlatformEndpoint bool `json:"-"`
}

// declaredEndpoint reports whether the endpoint is one a declared Integration
// projects and is held to public addresses.
func (s Server) declaredEndpoint() bool {
	return s.IntegrationNamespace != "" && !s.PlatformEndpoint && s.Origin != declarative.OriginConsole
}

// guarded reports whether the endpoint is dialed with the check of console
// addresses, which the operator's setting opens to private ones: a self-hosted
// system connected in the console is on such an address.
func (s Server) guarded() bool {
	return s.Origin == declarative.OriginConsole && !s.PlatformEndpoint
}

// AuthHeader is one credential header: Name set to Prefix followed by the
// value stored under SecretKey.
type AuthHeader struct {
	Name      string `json:"name"`
	Prefix    string `json:"prefix,omitempty"`
	SecretKey string `json:"secret_key"`
}

// StaticHeader is one header the registry gives with its value.
type StaticHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Tool is one tool discovered on a server via tools/list. InputSchema is the
// raw JSON Schema the server advertises, retained for the catalog.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
	// RequiresScopes are platform scopes this tool needs upstream, declared by
	// a global server in the tool's _meta["keelgate/requires"].
	// Published on the leaf scope declaration so the effective grant confers them.
	// Always empty for a tenant server.
	RequiresScopes []string `json:"requires_scopes,omitempty"`
}

// ServerState is the introspection health of a server, as this gateway sees it.
type ServerState string

const (
	// StatePending means the server has not been introspected yet this lifetime.
	StatePending ServerState = "pending"
	// StateOK means the last introspection succeeded.
	StateOK ServerState = "ok"
	// StateDegraded means the last introspection failed; the server's prior
	// tools are retained in the keep-list and it is flagged in metrics/catalog.
	StateDegraded ServerState = "degraded"
)

// ServerSnapshot is the introspection result for one server: its registry
// entry, the tools last successfully discovered (retained across a failure),
// the current state, and — when degraded — the last error.
type ServerSnapshot struct {
	Server             Server
	Tools              []Tool
	State              ServerState
	LastErr            string
	LastIntrospectedAt time.Time
	// Reached is true once any introspection of this server has succeeded.
	Reached bool
	// Failed reports that the last attempt did not get an answer. A scope
	// conflict degrades a server that does answer.
	Failed bool
	// AnsweredAt is when the server last answered.
	AnsweredAt time.Time
}
