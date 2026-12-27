package keelgatemcp

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerIntegrationTools wires Integrations and the accounts linked to them. No tool connects one: that takes a
// credential or a sign-in in the browser.
func registerIntegrationTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Agents + "/api/v1/integrations"
	identity := b.Identity + "/api/v1/identity"

	addTool(srv, "integrations.list",
		"List the integrations in the caller's workspace. Each connects GitHub, Slack, Plane, GitLab or Atlassian and owns a trigger source, "+
			"a connection and an MCP server, or ServiceNow and owns an MCP server alone. One is connected in the console.",
		func(ctx context.Context, _ noArgs) (*sdk.CallToolResult, error) {
			return jsonResult(jc.Get(ctx, caller(ctx), base, "", nil))
		})

	addTool(srv, "integrations.get",
		"Get one integration by name, with its status and what it owns. fault names a problem a person has to deal with. "+
			"A GitHub integration is checked every 5 minutes by using it: check says when that last got an answer.",
		func(ctx context.Context, a integrationNameArgs) (*sdk.CallToolResult, error) {
			if a.Name == "" {
				return toolError(errors.New("name is required")), nil
			}
			return jsonResult(jc.Get(ctx, caller(ctx), base, "/{name}", nil, a.Name))
		})

	forward(srv, "integrations.update",
		"Change an integration connected in the console: its name, and whether agents get its tools, whether results are "+
			"posted back and whether people may link their accounts. Its credentials stay.",
		func(ctx context.Context, a updateIntegrationArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Put(ctx, caller(ctx), base, "/{name}", a.integrationChange, a.Name)
		})

	forward(srv, "integrations.delete",
		"Disconnect an integration connected in the console, with its trigger source, connection and MCP server.",
		func(ctx context.Context, a integrationNameArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), base, "/{name}", nil, a.Name)
		})

	forward(srv, "integrations.members",
		"List the tenant's people with the account each linked to an integration.",
		func(ctx context.Context, a integrationMembersArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			q := newQuery().str("search", a.Search).str("state", a.State).num("page", a.Page).num("limit", a.Limit).values()
			return jc.Get(ctx, caller(ctx), identity, "/integrations/{name}/members", q, a.Name)
		})

	forward(srv, "integrations.link_counts",
		"Count the people linked to each integration.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), identity, "/integration-link-counts", nil)
		})

	forward(srv, "integrations.my_links",
		"List the accounts the caller linked to integrations.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), identity, "/integration-links", nil)
		})

	forward(srv, "integrations.unlink",
		"Remove the caller's own link to an integration.",
		func(ctx context.Context, a integrationNameArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), identity, "/integration-links/{name}", nil, a.Name)
		})
}

type updateIntegrationArgs struct {
	Name string `json:"name" jsonschema:"the integration to change"`
	integrationChange
}

type integrationChange struct {
	Version        int64  `json:"version" jsonschema:"the integration's version, from integrations.get"`
	DisplayName    string `json:"display_name" jsonschema:"the name people see; send the current one to keep it"`
	Tools          *bool  `json:"tools,omitempty" jsonschema:"whether its MCP server is offered to agents"`
	Feedback       *bool  `json:"feedback,omitempty" jsonschema:"whether a run's progress is posted back where it started"`
	AccountLinking *bool  `json:"account_linking,omitempty" jsonschema:"whether people may link their accounts"`
}

type integrationMembersArgs struct {
	integrationNameArgs
	Search string `json:"search,omitempty" jsonschema:"text to look for in names and emails"`
	State  string `json:"state,omitempty" jsonschema:"linked or not_linked"`
	Page   int    `json:"page,omitempty" jsonschema:"the page, from 1"`
	Limit  int    `json:"limit,omitempty" jsonschema:"people per page"`
}

type integrationNameArgs struct {
	Name string `json:"name" jsonschema:"the integration name, from integrations.list"`
}
