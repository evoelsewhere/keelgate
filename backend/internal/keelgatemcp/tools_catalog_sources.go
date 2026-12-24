package keelgatemcp

import (
	"context"
	"encoding/json"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerCatalogSourceTools wires where skills and plugins come from: the sources and the import of a repository. An
// import accepts no program, so its hooks and local servers stay off until a person accepts them in the console.
func registerCatalogSourceTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Skills + "/v1"
	registerImportTools(srv, base+"/skill-drafts", jc)

	forward(srv, "catalogs.sources.list",
		"List the sources skills and plugins were imported from, with their version and whether an update waits.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/skill-sources", nil)
		})

	forward(srv, "catalogs.sources.get",
		"Get one source: its repository, commit, skills, plugins and the bundles that use them.",
		func(ctx context.Context, a catalogSourceArgs) (json.RawMessage, error) {
			if err := given("source", a.Source); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/skill-sources/{slug}", nil, a.Source)
		})

	forward(srv, "catalogs.sources.check",
		"Look for a new version of a source now. A source that has one answers with an update to accept.",
		func(ctx context.Context, a catalogSourceArgs) (json.RawMessage, error) {
			if err := given("source", a.Source); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "/skill-sources/{slug}/check", nil, a.Source)
		})

	forward(srv, "catalogs.sources.update",
		"Change a source's name, origin, branch or tag, or whether it follows its branch. Only the fields you supply change.",
		func(ctx context.Context, a updateCatalogSourceArgs) (json.RawMessage, error) {
			if err := given("source", a.Source); err != nil {
				return nil, err
			}
			return jc.Put(ctx, caller(ctx), base, "/skill-sources/{slug}", a.catalogSourceChange, a.Source)
		})

	forward(srv, "catalogs.sources.delete",
		"Delete a source with its skills and plugins. Refused while a bundle holds one of them.",
		func(ctx context.Context, a catalogSourceArgs) (json.RawMessage, error) {
			if err := given("source", a.Source); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), base, "/skill-sources/{slug}", nil, a.Source)
		})

	forward(srv, "catalogs.uploads.delete",
		"Delete one uploaded skill or plugin. kind is skill or plugin.",
		func(ctx context.Context, a uploadArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			if a.Kind == "plugin" {
				return jc.Delete(ctx, caller(ctx), base, "/skill-sources/uploads/plugins/{name}", nil, a.Name)
			}
			return jc.Delete(ctx, caller(ctx), base, "/skill-sources/uploads/skills/{name}", nil, a.Name)
		})

	forward(srv, "catalogs.marketplaces.list",
		"List the marketplaces skills are read from.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/marketplaces", nil)
		})

	forward(srv, "catalogs.skills.get",
		"Get one skill with its text and list of files, or the content of one file with file.",
		func(ctx context.Context, a skillArgs) (json.RawMessage, error) {
			if err := given("marketplace", a.Marketplace, "path", a.Path); err != nil {
				return nil, err
			}
			q := newQuery().str("file", a.File).values()
			return jc.Get(ctx, caller(ctx), base, "/marketplaces/{slug}/skills/{path}", q, a.Marketplace, a.Path)
		})

	forward(srv, "catalogs.plugins.file",
		"Read one file of a plugin, such as the program a hook runs.",
		func(ctx context.Context, a pluginFileArgs) (json.RawMessage, error) {
			if err := given("source", a.Source, "name", a.Name, "path", a.Path); err != nil {
				return nil, err
			}
			q := newQuery().str("path", a.Path).values()
			return jc.Get(ctx, caller(ctx), base, "/plugins/{source}/{name}/file", q, a.Source, a.Name)
		})

	forward(srv, "catalogs.plugins.set_options",
		"Fill in options of a plugin. null removes a value. A secret option is refused, and every accepted program of the "+
			"plugin has to be accepted again.",
		func(ctx context.Context, a pluginOptionsArgs) (json.RawMessage, error) {
			if err := given("source", a.Source, "name", a.Name); err != nil {
				return nil, err
			}
			return jc.Put(ctx, caller(ctx), base, "/plugins/{source}/{name}/options", map[string]any{"values": a.Values}, a.Source, a.Name)
		})

	forward(srv, "catalogs.plugins.disconnect_server",
		"Take a plugin's server apart from the MCP server it was connected to. The MCP server stays.",
		func(ctx context.Context, a pluginServerArgs) (json.RawMessage, error) {
			if err := given("source", a.Source, "name", a.Name, "server", a.Server); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), base, "/plugins/{source}/{name}/servers/{server}", nil, a.Source, a.Name, a.Server)
		})
}

// registerImportTools wires the import of a repository: a preview, its parts, and taking it.
func registerImportTools(srv *sdk.Server, drafts string, jc *keelgatejson.Client) {
	forward(srv, "catalogs.import.preview",
		"Read a GitHub repository and preview the skills and plugins it holds. Nothing is imported. Show the preview to a "+
			"person before catalogs.import.accept: a skill is text that agents follow.",
		func(ctx context.Context, a previewArgs) (json.RawMessage, error) {
			if err := given("address", a.Address); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), drafts, "", a)
		})

	forward(srv, "catalogs.import.get",
		"Get a preview again, by its id.",
		func(ctx context.Context, a draftArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), drafts, "/{id}", nil, a.ID)
		})

	forward(srv, "catalogs.import.plugin",
		"Get one plugin of a preview with its parts, or one file with file.",
		func(ctx context.Context, a draftPluginArgs) (json.RawMessage, error) {
			if err := given("id", a.ID, "name", a.Name); err != nil {
				return nil, err
			}
			if a.File != "" {
				q := newQuery().str("skill", a.Skill).str("file", a.File).values()
				return jc.Get(ctx, caller(ctx), drafts, "/{id}/plugins/{name}/file", q, a.ID, a.Name)
			}
			return jc.Get(ctx, caller(ctx), drafts, "/{id}/plugins/{name}", nil, a.ID, a.Name)
		})

	forward(srv, "catalogs.import.accept",
		"Import what a preview shows. plugins names what to take, whole or by skill. An update is taken whole. Hooks and "+
			"local servers stay off until a person accepts them in the console.",
		func(ctx context.Context, a acceptArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), drafts, "/{id}/accept", a.importChoice, a.ID)
		})
}

// ── tool argument types ───────────────────────────────────────────────────────

type catalogSourceArgs struct {
	Source string `json:"source" jsonschema:"the source's slug, from catalogs.sources.list"`
}

type updateCatalogSourceArgs struct {
	Source string `json:"source" jsonschema:"the source to change"`
	catalogSourceChange
}

type catalogSourceChange struct {
	Version int64   `json:"version" jsonschema:"the source's version, from catalogs.sources.get"`
	Name    *string `json:"name,omitempty" jsonschema:"new name"`
	Origin  *string `json:"origin,omitempty" jsonschema:"new origin"`
	Ref     *string `json:"ref,omitempty" jsonschema:"new branch or tag"`
	Follow  *bool   `json:"follow,omitempty" jsonschema:"whether new versions of the branch are looked for"`
}

type uploadArgs struct {
	Kind string `json:"kind" jsonschema:"skill or plugin"`
	Name string `json:"name" jsonschema:"the name of the uploaded skill or plugin"`
}

type skillArgs struct {
	skillRef
	File string `json:"file,omitempty" jsonschema:"return this file of the skill"`
}

type pluginFileArgs struct {
	pluginArgs
	Path string `json:"path" jsonschema:"the file's path in the plugin"`
}

type pluginOptionsArgs struct {
	pluginArgs
	Values map[string]any `json:"values" jsonschema:"option keys and their values"`
}

type pluginServerArgs struct {
	pluginArgs
	Server string `json:"server" jsonschema:"the plugin's server"`
}

type previewArgs struct {
	Address     string `json:"address" jsonschema:"owner/name, or the address of the repository or a folder of it on GitHub"`
	Catalog     string `json:"catalog,omitempty" jsonschema:"one of several catalogs of the repository, from catalogs of a preview"`
	Integration string `json:"integration,omitempty" jsonschema:"the GitHub integration a private repository is read through"`
}

type draftArgs struct {
	ID string `json:"id" jsonschema:"the preview's id"`
}

type draftPluginArgs struct {
	draftArgs
	Name  string `json:"name" jsonschema:"the plugin's name in the preview"`
	Skill string `json:"skill,omitempty" jsonschema:"the skill the file belongs to"`
	File  string `json:"file,omitempty" jsonschema:"return this file"`
}

type acceptArgs struct {
	draftArgs
	importChoice
}

type importChoice struct {
	Slug    string         `json:"slug,omitempty" jsonschema:"the slug of a new source"`
	Name    string         `json:"name,omitempty" jsonschema:"the name of a new source"`
	Follow  *bool          `json:"follow,omitempty" jsonschema:"whether new versions of the branch are looked for"`
	Plugins []pluginChoice `json:"plugins,omitempty" jsonschema:"what to take; left out for a preview without plugins and for an update"`
	Bundle  *bundleChoice  `json:"bundle,omitempty" jsonschema:"make one bundle of every chosen skill"`
}

type pluginChoice struct {
	Name   string   `json:"name" jsonschema:"the plugin's name in the preview"`
	Skills []string `json:"skills,omitempty" jsonschema:"paths of the skills to take; omit for the whole plugin"`
	Bundle *bool    `json:"bundle,omitempty" jsonschema:"false makes no bundle of a plugin taken whole"`
}

type bundleChoice struct {
	Slug string `json:"slug" jsonschema:"the bundle's slug"`
	Name string `json:"name" jsonschema:"the bundle's name"`
}
