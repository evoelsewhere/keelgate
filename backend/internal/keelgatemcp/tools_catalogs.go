package keelgatemcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerCatalogTools wires the catalog tools: the skills and plugins of the tenant, and the bundles that give them to agents.
// The skills service enforces skills:read and skills:bundles:write. No tool imports a skill or a plugin, accepts a
// plugin's programs or fills in its options: a person reads those first, in the console.
func registerCatalogTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Skills + "/v1"

	addTool(srv, "catalogs.skills.list",
		"List the skills agents can be given, with marketplace and path, which name a skill in a bundle. Filter with search "+
			"and marketplace; page with limit and offset.",
		func(ctx context.Context, a listSkillsArgs) (*sdk.CallToolResult, error) {
			q := url.Values{}
			setNonEmpty(q, "search", a.Search)
			setNonEmpty(q, "marketplace", a.Marketplace)
			if a.Limit > 0 {
				q.Set("limit", strconv.Itoa(a.Limit))
			}
			if a.Offset > 0 {
				q.Set("offset", strconv.Itoa(a.Offset))
			}
			return jsonResult(jc.Get(ctx, caller(ctx), base, "/marketplaces/skills", q))
		})

	addTool(srv, "catalogs.plugins.list",
		"List the imported plugins, with source and name, which name a plugin in a bundle, what each holds, and how many of "+
			"its programs and servers still wait for a person.",
		func(ctx context.Context, a listPluginsArgs) (*sdk.CallToolResult, error) {
			q := url.Values{}
			setNonEmpty(q, "search", a.Search)
			setNonEmpty(q, "source", a.Source)
			return jsonResult(jc.Get(ctx, caller(ctx), base, "/plugins", q))
		})

	addTool(srv, "catalogs.plugins.get",
		"Get one plugin: its skills, commands, agents, rules, hooks and MCP servers, which harness uses each, and the options "+
			"it asks for. The readme, the manifest and the list of files are left out.",
		func(ctx context.Context, a pluginArgs) (*sdk.CallToolResult, error) {
			if a.Source == "" || a.Name == "" {
				return toolError(errors.New("source and name are required")), nil
			}
			body, err := jc.Get(ctx, caller(ctx), base, "/plugins/{source}/{name}", nil, a.Source, a.Name)
			if err != nil {
				return jsonResult(nil, err)
			}
			return jsonResult(withoutFields(body, "readme", "manifest", "files", "omitted"))
		})

	addTool(srv, "catalogs.bundles.list",
		"List the bundles: named sets of skills and plugins. Use a bundle's slug in bundles of agents.create and agents.update.",
		func(ctx context.Context, a listArgs) (*sdk.CallToolResult, error) {
			return listResult(a, "bundles")(jc.Get(ctx, caller(ctx), base, "/bundles", nil))
		})

	addTool(srv, "catalogs.bundles.get",
		"Get one bundle by slug, with its skills and plugins.",
		func(ctx context.Context, a bundleSlugArgs) (*sdk.CallToolResult, error) {
			if a.Slug == "" {
				return toolError(errors.New("slug is required")), nil
			}
			return jsonResult(jc.Get(ctx, caller(ctx), base, "/bundles/{slug}", nil, a.Slug))
		})

	addTool(srv, "catalogs.bundles.create",
		"Create a bundle of skills and plugins. Call catalogs.skills.list and catalogs.plugins.list for what to name.",
		func(ctx context.Context, a createBundleArgs) (*sdk.CallToolResult, error) {
			if a.Slug == "" || a.Name == "" {
				return toolError(errors.New("slug and name are required")), nil
			}
			return jsonResult(jc.Post(ctx, caller(ctx), base, "/bundles", a))
		})

	addTool(srv, "catalogs.bundles.update",
		"Update a bundle by slug. Only the fields you supply change. skills and plugins replace the whole list; the add_ and "+
			"remove_ fields change single members and cannot be sent with the list they change. The change reaches the next "+
			"run of every agent that has the bundle.",
		func(ctx context.Context, a updateBundleArgs) (*sdk.CallToolResult, error) {
			if a.Slug == "" {
				return toolError(errors.New("slug is required")), nil
			}
			return jsonResult(jc.Patch(ctx, caller(ctx), base, "/bundles/{slug}", a.bundleChange, a.Slug))
		})

	addTool(srv, "catalogs.bundles.delete",
		"Delete a bundle by slug. The skills and plugins in it stay.",
		func(ctx context.Context, a bundleSlugArgs) (*sdk.CallToolResult, error) {
			if a.Slug == "" {
				return toolError(errors.New("slug is required")), nil
			}
			return jsonResult(jc.Delete(ctx, caller(ctx), base, "/bundles/{slug}", nil, a.Slug))
		})
}

func setNonEmpty(q url.Values, key, value string) {
	if value != "" {
		q.Set(key, value)
	}
}

// withoutFields drops top-level fields of a JSON object, for a view whose longest texts a tool does not need.
func withoutFields(body json.RawMessage, fields ...string) (json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(body, &object); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	for _, f := range fields {
		delete(object, f)
	}
	out, err := json.Marshal(object)
	if err != nil {
		return nil, fmt.Errorf("encode response: %w", err)
	}
	return out, nil
}

// ── tool argument types ───────────────────────────────────────────────────────

type listSkillsArgs struct {
	Search      string `json:"search,omitempty" jsonschema:"text to look for in names and descriptions"`
	Marketplace string `json:"marketplace,omitempty" jsonschema:"only the skills of this marketplace"`
	Limit       int    `json:"limit,omitempty" jsonschema:"most skills to return"`
	Offset      int    `json:"offset,omitempty" jsonschema:"skills to pass over"`
}

type listPluginsArgs struct {
	Search string `json:"search,omitempty" jsonschema:"text to look for in names and descriptions"`
	Source string `json:"source,omitempty" jsonschema:"only the plugins of this source"`
}

type pluginArgs struct {
	Source string `json:"source" jsonschema:"the plugin's source, from catalogs.plugins.list"`
	Name   string `json:"name" jsonschema:"the plugin's name, from catalogs.plugins.list"`
}

type skillRef struct {
	Marketplace string `json:"marketplace" jsonschema:"the skill's marketplace, from catalogs.skills.list"`
	Path        string `json:"path" jsonschema:"the skill's path, from catalogs.skills.list"`
}

type bundleSlugArgs struct {
	Slug string `json:"slug" jsonschema:"the bundle's slug"`
}

type createBundleArgs struct {
	Slug        string       `json:"slug" jsonschema:"unique slug within the tenant: lowercase letters, digits and hyphens; it cannot change"`
	Name        string       `json:"name" jsonschema:"the bundle's name for people"`
	Description string       `json:"description,omitempty" jsonschema:"what the bundle is for"`
	Skills      []skillRef   `json:"skills,omitempty" jsonschema:"the skills in the bundle, at most 50"`
	Plugins     []pluginArgs `json:"plugins,omitempty" jsonschema:"the plugins in the bundle, at most 20"`
}

type updateBundleArgs struct {
	Slug string `json:"slug" jsonschema:"the bundle to update"`
	bundleChange
}

type bundleChange struct {
	Name          *string       `json:"name,omitempty" jsonschema:"new name"`
	Description   *string       `json:"description,omitempty" jsonschema:"new description"`
	Skills        *[]skillRef   `json:"skills,omitempty" jsonschema:"replacement list of skills; an empty array removes all"`
	AddSkills     []skillRef    `json:"add_skills,omitempty" jsonschema:"skills to add"`
	RemoveSkills  []skillRef    `json:"remove_skills,omitempty" jsonschema:"skills to remove"`
	Plugins       *[]pluginArgs `json:"plugins,omitempty" jsonschema:"replacement list of plugins; an empty array removes all"`
	AddPlugins    []pluginArgs  `json:"add_plugins,omitempty" jsonschema:"plugins to add"`
	RemovePlugins []pluginArgs  `json:"remove_plugins,omitempty" jsonschema:"plugins to remove"`
}
