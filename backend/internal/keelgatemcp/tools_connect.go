package keelgatemcp

import (
	"context"
	"encoding/json"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerConnectTools wires connections, MCP servers and OAuth clients. No tool takes a credential, because the text of
// a tool call reaches a model and a transcript: what needs one is made in the console. The APIs refuse a change that
// would send a stored credential to a new address.
func registerConnectTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	connections := b.Agents + "/api/v1/connections"
	servers := b.Agents + "/api/v1/mcp-servers"
	clients := b.Agents + "/api/v1/oauth-clients"

	forward(srv, "connections.update",
		"Change a connection added in the console. Its credential stays and cannot be sent here. A change that would send the "+
			"credential to a new address is refused. agents.connectors lists connections with their version.",
		func(ctx context.Context, a updateConnectionArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Patch(ctx, caller(ctx), connections, "/{name}", a.connectionChange, a.Name)
		})

	forward(srv, "connections.delete",
		"Delete a connection added in the console, with its credential. Refused while something uses it.",
		func(ctx context.Context, a itemNameArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), connections, "/{name}", nil, a.Name)
		})

	forward(srv, "connections.resources",
		"List what a connection reaches, such as the repositories of a GitHub connection, for resources of a connector.",
		func(ctx context.Context, a itemNameArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), b.Egress, "/api/v1/connections/{name}/resources", nil, a.Name)
		})

	forward(srv, "mcp_servers.list",
		"List the MCP servers of the tenant, with address, version and who manages each. It never shows a credential.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), servers, "", nil)
		})

	forward(srv, "mcp_servers.status",
		"List the MCP servers the tool gateway serves the tenant, with whether each answers.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), b.ToolGateway, "/v1/servers", nil)
		})

	forward(srv, "mcp_servers.create",
		"Add an MCP server that needs no credential. One that needs a credential is added in the console.",
		func(ctx context.Context, a createServerArgs) (json.RawMessage, error) {
			return jc.Post(ctx, caller(ctx), servers, "", a)
		})

	forward(srv, "mcp_servers.update",
		"Change an MCP server added in the console. Only the fields you supply change, and its credential stays. A change that "+
			"would send the credential to a new address is refused.",
		func(ctx context.Context, a updateServerArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Patch(ctx, caller(ctx), servers, "/{name}", a.serverChange, a.Name)
		})

	forward(srv, "mcp_servers.delete",
		"Delete an MCP server added in the console. Agents lose its tools.",
		func(ctx context.Context, a itemNameArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), servers, "/{name}", nil, a.Name)
		})

	forward(srv, "mcp_servers.test",
		"Connect to an MCP server and list its tools. Name a saved server, or give the endpoint of one that needs no "+
			"credential. Nothing is saved.",
		func(ctx context.Context, a testServerArgs) (json.RawMessage, error) {
			return jc.Post(ctx, caller(ctx), b.ToolGateway, "/v1/mcp/servers/test", a)
		})

	forward(srv, "oauth_clients.list",
		"List the OAuth clients that may sign people in to the tenant's MCP servers.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), clients, "", nil)
		})

	forward(srv, "oauth_clients.create",
		"Add an OAuth client. A client has no secret. People are sent to its redirect_uris after they sign in, so name only "+
			"addresses the tenant trusts.",
		func(ctx context.Context, a createClientArgs) (json.RawMessage, error) {
			return jc.Post(ctx, caller(ctx), clients, "", a)
		})

	forward(srv, "oauth_clients.update",
		"Change an OAuth client added in the console. Only the fields you supply change.",
		func(ctx context.Context, a updateClientArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Patch(ctx, caller(ctx), clients, "/{name}", a.clientChange, a.Name)
		})

	forward(srv, "oauth_clients.delete",
		"Delete an OAuth client added in the console. Its tools cannot sign in any more.",
		func(ctx context.Context, a itemNameArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), clients, "/{name}", nil, a.Name)
		})
}

// ── tool argument types ───────────────────────────────────────────────────────

type itemNameArgs struct {
	Name string `json:"name" jsonschema:"the name, from the list tool"`
}

type updateConnectionArgs struct {
	Name string `json:"name" jsonschema:"the connection to change"`
	connectionChange
}

type connectionChange struct {
	Version  int64              `json:"version" jsonschema:"the connection's version, from agents.connectors"`
	BaseHost *string            `json:"base_host,omitempty" jsonschema:"new host of the system"`
	CACert   *string            `json:"ca_cert,omitempty" jsonschema:"new CA certificate as PEM text; an empty string removes it"`
	Config   *connectionOptions `json:"config,omitempty" jsonschema:"new settings of an apikey connection; it replaces all of them"`
}

type connectionOptions struct {
	Headers        []credentialHeader `json:"headers,omitempty" jsonschema:"the headers that carry the credential"`
	PlaceholderEnv string             `json:"placeholder_env,omitempty" jsonschema:"the variable that holds a placeholder in the sandbox"`
	GitBasicUser   string             `json:"git_basic_user,omitempty" jsonschema:"the user name git signs in with"`
}

type credentialHeader struct {
	Name   string `json:"name" jsonschema:"the header's name"`
	Prefix string `json:"prefix,omitempty" jsonschema:"text before the credential, such as Bearer and a space"`
}

type serverHeader struct {
	Name  string `json:"name" jsonschema:"the header's name"`
	Value string `json:"value" jsonschema:"the header's value, never a secret"`
}

type createServerArgs struct {
	Name                string         `json:"name" jsonschema:"lowercase letters, digits and hyphens; it is part of each tool's scope and cannot change"`
	DisplayName         string         `json:"display_name,omitempty" jsonschema:"the server's name for people"`
	Endpoint            string         `json:"endpoint" jsonschema:"the server's address"`
	Headers             []serverHeader `json:"headers,omitempty" jsonschema:"fixed headers of each request"`
	ReintrospectSeconds *int           `json:"reintrospect_interval_seconds,omitempty" jsonschema:"how often its tools are read again"`
}

type updateServerArgs struct {
	Name string `json:"name" jsonschema:"the server to change"`
	serverChange
}

type serverChange struct {
	Version             int64           `json:"version" jsonschema:"the server's version, from mcp_servers.list"`
	DisplayName         *string         `json:"display_name,omitempty" jsonschema:"new name for people"`
	Endpoint            *string         `json:"endpoint,omitempty" jsonschema:"new address"`
	Headers             *[]serverHeader `json:"headers,omitempty" jsonschema:"replacement fixed headers; an empty array removes them"`
	ReintrospectSeconds *int            `json:"reintrospect_interval_seconds,omitempty" jsonschema:"how often its tools are read again"`
}

type testServerArgs struct {
	Server   string         `json:"server,omitempty" jsonschema:"a saved server"`
	Endpoint string         `json:"endpoint,omitempty" jsonschema:"the address of a server that is not saved"`
	Headers  []serverHeader `json:"headers,omitempty" jsonschema:"fixed headers for endpoint"`
}

type createClientArgs struct {
	Name         string   `json:"name" jsonschema:"lowercase letters, digits and hyphens"`
	ClientID     string   `json:"client_id" jsonschema:"the id the client sends"`
	ClientName   string   `json:"client_name,omitempty" jsonschema:"the name people see when they sign in"`
	RedirectURIs []string `json:"redirect_uris" jsonschema:"the addresses people may be sent back to"`
}

type updateClientArgs struct {
	Name string `json:"name" jsonschema:"the client to change"`
	clientChange
}

type clientChange struct {
	Version      int64    `json:"version" jsonschema:"the client's version, from oauth_clients.list"`
	ClientID     string   `json:"client_id,omitempty" jsonschema:"new client id"`
	ClientName   *string  `json:"client_name,omitempty" jsonschema:"new name people see"`
	RedirectURIs []string `json:"redirect_uris,omitempty" jsonschema:"replacement addresses"`
}
