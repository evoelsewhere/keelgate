package keelgatemcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerIdentityTools wires the identity domain: read-only user/profile lookups
// for access-audit workflows (who is in the tenant, who owns what). The caller
// needs identity:users:read for the directory; results are tenant-scoped.
func registerIdentityTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Identity + "/api/v1/identity/users"

	addTool(srv, "identity.users.list",
		"List the user profiles in the caller's tenant — id, display name, email. Optionally filter by a search "+
			"term and paginate. Use this to audit who has access.",
		func(ctx context.Context, a listUsersArgs) (*sdk.CallToolResult, error) {
			q := url.Values{}
			if a.Search != "" {
				q.Set("search", a.Search)
			}
			if a.Page > 0 {
				q.Set("page", strconv.Itoa(a.Page))
			}
			if a.Limit > 0 {
				q.Set("limit", strconv.Itoa(a.Limit))
			}
			return jsonResult(jc.Get(ctx, caller(ctx), base, "", q))
		})

	addTool(srv, "identity.users.get",
		"Get a single user profile by id — display name, email, and profile metadata.",
		func(ctx context.Context, a userIDArgs) (*sdk.CallToolResult, error) {
			if a.ID == "" {
				return toolError(errors.New("id is required")), nil
			}
			return jsonResult(jc.Get(ctx, caller(ctx), base, "/{id}", nil, a.ID))
		})

	delegations := b.Identity + "/api/v1/identity/delegation"

	forward(srv, "identity.delegations.list",
		"List the caller's active delegations: which agents act with the caller's access now, and until when.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), delegations, "", nil)
		})

	forward(srv, "identity.delegations.revoke",
		"Revoke one of the caller's delegations. The run that holds it loses the caller's access at once.",
		func(ctx context.Context, a delegationArgs) (json.RawMessage, error) {
			if err := given("jti", a.JTI); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), delegations, "/{jti}", nil, a.JTI)
		})
}

// ── tool argument types ───────────────────────────────────────────────────────

type userIDArgs struct {
	ID string `json:"id" jsonschema:"the user id"`
}

type delegationArgs struct {
	JTI string `json:"jti" jsonschema:"the delegation's id, from identity.delegations.list"`
}

type listUsersArgs struct {
	Search string `json:"search,omitempty" jsonschema:"filter by name/email substring"`
	Page   int    `json:"page,omitempty" jsonschema:"page number (1-based)"`
	Limit  int    `json:"limit,omitempty" jsonschema:"page size"`
}
