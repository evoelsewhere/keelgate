// Package check holds the rules of connections, MCP servers and OAuth clients
// that need no I/O. `keelgate apply`, config-sync and the console's forms call
// the same functions, so that a form refuses what the projection would refuse.
package check

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"

	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

const (
	// MaxCredentialSize bounds one credential value sent in a header.
	MaxCredentialSize = 4 << 10
	// MaxHeaderValueLength bounds a static MCP header value.
	MaxHeaderValueLength = 1024
)

// integrationOnlyAdapter reports an adapter whose connections exist only as the
// child of an Integration.
func integrationOnlyAdapter(adapter string) bool {
	return adapter == platformconns.AdapterGitHubApp || adapter == platformconns.AdapterSlackBot
}

// Connection returns what is wrong with a connection on its own, or "". owned
// says that an Integration projects it.
func Connection(spec v1.ConnectionSpec, owned bool) string {
	if integrationOnlyAdapter(spec.Adapter) && !owned {
		return fmt.Sprintf("A %s connection is part of an Integration. Declare an Integration instead.", spec.Adapter)
	}
	if spec.CommentTokenRef != nil && spec.Adapter != platformconns.AdapterGitHubApp {
		return fmt.Sprintf("A %s connection takes no commentTokenRef.", spec.Adapter)
	}
	if err := platformconns.ValidateBaseHost(spec.Adapter, spec.BaseHost); err != nil {
		return fmt.Sprintf("invalid baseHost: %v", err)
	}
	if spec.Adapter != platformconns.AdapterAPIKey {
		return ""
	}
	cfg, err := platformconns.ParseAPIKeyConfig(spec.Config)
	if err == nil {
		err = cfg.ValidatePlaceholderEnv()
	}
	if err != nil {
		return fmt.Sprintf("apikey connections: %v", err)
	}
	return ""
}

// ConnectionsConflict reports whether the egress gateway cannot tell a and b apart.
func ConnectionsConflict(a, b v1.ConnectionSpec) bool {
	return platformconns.Conflict(identity(a), identity(b))
}

func identity(c v1.ConnectionSpec) platformconns.Identity {
	return platformconns.Identity{Adapter: c.Adapter, BaseHost: c.BaseHost, Owner: platformconns.ConfigOwner(c.Config)}
}

// Server is what the rules of an MCPServer need beside its spec.
type Server struct {
	// System is set for a server of the system namespace, which is global.
	System bool
	// Owner names the Integration that projects the server, or "".
	Owner string
	// HasConnection reports whether a Connection of the name stands beside the server.
	HasConnection func(name string) bool
}

// MCPServer returns what is wrong with an MCPServer, or "".
func MCPServer(s v1.MCPServerSpec, server Server) string {
	if u, err := url.Parse(s.Endpoint); err != nil || u.User != nil || u.ForceQuery {
		return "spec.endpoint must be a URL with no userinfo and no empty query"
	}
	if u, _ := url.Parse(s.Endpoint); u != nil && u.RawQuery != "" && server.Owner == "" {
		return "spec.endpoint carries a query string, which only an Integration's server may"
	}
	if s.CallerIdentity == v1.CallerIdentityForward && !server.System {
		return "callerIdentity: forward is valid only on global (" + v1.SystemNamespace + ") servers"
	}
	if problem := mcpAuth(s, server); problem != "" {
		return problem
	}
	return mcpHeaders(s)
}

// usableHeaderName reports a header name of a valid form and length.
func usableHeaderName(name string) bool {
	return len(name) <= platformconns.MaxHeaderNameLength && platformconns.IsHeaderName(name)
}

func mcpAuth(s v1.MCPServerSpec, server Server) string {
	if s.Auth == nil {
		return ""
	}
	switch {
	case s.CallerIdentity == v1.CallerIdentityForward:
		return "spec.auth cannot be combined with callerIdentity: forward"
	case s.Auth.Connection != "" && len(s.Auth.Headers) > 0:
		return "spec.auth sets headers and connection: set one"
	case s.Auth.Connection != "":
		if !ownConnection(s.Auth.Connection, server) {
			return "spec.auth.connection is accepted only on the MCPServer an Integration projects beside that Connection"
		}
	case len(s.Auth.Headers) == 0 || len(s.Auth.Headers) > platformconns.MaxAPIKeyHeaders:
		return fmt.Sprintf("spec.auth.headers must list 1 to %d headers", platformconns.MaxAPIKeyHeaders)
	}
	for _, h := range s.Auth.Headers {
		if !usableHeaderName(h.Name) || platformconns.IsReservedHeader(h.Name) && !strings.EqualFold(h.Name, "authorization") {
			return fmt.Sprintf("spec.auth.headers: %q is not a usable header name", h.Name)
		}
	}
	return ""
}

// ownConnection reports the Connection of the server's own Integration.
func ownConnection(name string, server Server) bool {
	return server.Owner != "" && name == server.Owner && server.HasConnection != nil && server.HasConnection(name)
}

func mcpHeaders(s v1.MCPServerSpec) string {
	if len(s.Headers) > platformconns.MaxAPIKeyHeaders {
		return fmt.Sprintf("spec.headers lists more than %d headers", platformconns.MaxAPIKeyHeaders)
	}
	seen := map[string]bool{"authorization": true, "cookie": true}
	if s.Auth != nil {
		for _, h := range s.Auth.Headers {
			seen[strings.ToLower(h.Name)] = true
		}
	}
	for _, h := range s.Headers {
		switch {
		case !usableHeaderName(h.Name):
			return fmt.Sprintf("spec.headers: %q must be at most %d letters, digits and hyphens", h.Name, platformconns.MaxHeaderNameLength)
		case platformconns.IsReservedHeader(h.Name):
			return fmt.Sprintf("spec.headers: %q is reserved", h.Name)
		case seen[strings.ToLower(h.Name)]:
			return fmt.Sprintf("spec.headers: %q is a credential header or is listed twice", h.Name)
		case len(h.Value) > MaxHeaderValueLength || !platformconns.IsHeaderValue([]byte(h.Value)):
			return fmt.Sprintf("spec.headers: the value of %q is over %d characters or contains a control character", h.Name, MaxHeaderValueLength)
		}
		seen[strings.ToLower(h.Name)] = true
	}
	return ""
}

// Credential takes the one line break that an editor or echo puts at the end of
// a value off v and returns what is wrong with the rest, or "". Other white
// space is part of the value. The problem never holds the value.
func Credential(v []byte) (value []byte, problem string) {
	v = TrimLineBreak(v)
	switch {
	case len(v) == 0:
		return nil, "is empty"
	case len(v) > MaxCredentialSize:
		return nil, fmt.Sprintf("is over %d bytes", MaxCredentialSize)
	case !platformconns.IsHeaderValue(v):
		return nil, "contains a control character"
	}
	return v, ""
}

// TrimLineBreak removes one line break at the end of v.
func TrimLineBreak(v []byte) []byte {
	return bytes.TrimSuffix(bytes.TrimSuffix(v, []byte("\n")), []byte("\r"))
}

// RedirectURI reports a redirect address of an OAuth client: https, or http on
// a loopback host.
func RedirectURI(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	if u.Scheme == "http" {
		switch u.Hostname() {
		case "127.0.0.1", "localhost", "::1":
		default:
			return false
		}
	}
	return true
}
