package keelgatemcp

import (
	"context"
	"encoding/json"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type importSourceArgs struct {
	Connection string `json:"connection" jsonschema:"the GitHub connection the repository is read through, from agents.connectors"`
	Repository string `json:"repository" jsonschema:"owner/name, one of agents.environments.suggest_repositories"`
}

type importPreviewArgs struct {
	importSourceArgs
	Branch string `json:"branch,omitempty" jsonschema:"one of agents.imports.branches; omit for the default branch"`
}

type importCreateArgs struct {
	importPreviewArgs
	Commit        string   `json:"commit" jsonschema:"the commit agents.imports.preview answered with"`
	Follow        bool     `json:"follow,omitempty" jsonschema:"apply each later change of the branch by itself"`
	TakeOver      []string `json:"take_over,omitempty" jsonschema:"the previewed items with the action take_over that may be replaced, as kind/name such as agents/reviewer"`
	StartTriggers bool     `json:"start_triggers,omitempty" jsonschema:"create new triggers turned on; they start turned off otherwise"`
}

type importIDArgs struct {
	ID string `json:"id" jsonschema:"the import id, from agents.imports.list"`
}

type importSyncArgs struct {
	ID       string   `json:"id" jsonschema:"the import id, from agents.imports.list"`
	TakeOver []string `json:"take_over,omitempty" jsonschema:"items marked replaceable that may be replaced, as kind/name such as agents/reviewer"`
}

type importFollowArgs struct {
	ID     string `json:"id" jsonschema:"the import id, from agents.imports.list"`
	Follow *bool  `json:"follow" jsonschema:"true applies the branch now and each later change by itself, false stops that"`
}

// registerRepositoryImportTools wires the imports of environments, agents and triggers from a repository. The agents service
// checks the write scope of every item, and refuses an agent that acts for a person: an import outlives its run.
func registerRepositoryImportTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Agents + "/api/v1/repository-imports"

	addTool(srv, "agents.imports.list",
		"List the repositories the tenant imports environments, agents and triggers from: the branch, whether it is followed, "+
			"the last commit applied, whose rights bound it, what happened to each item, and the flow of the work when its keelgate.yml has one.",
		func(ctx context.Context, a listArgs) (*sdk.CallToolResult, error) {
			return listResult(a, "imports")(jc.Get(ctx, caller(ctx), base, "", nil))
		})

	forward(srv, "agents.imports.activity",
		"Say what the agents of an import did: the tickets of the last 30 days with the step each one is at and the way it took, "+
			"and for each step the runs, returns, median time and cost of the last 7 days. The steps are those of flow in "+
			"agents.imports.list, or the agents when it has none. An empty step is not known. Whether a check passed is not known "+
			"either. Only runs the caller may read count, and others_hidden says that there are others.",
		func(ctx context.Context, a importIDArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/{id}/activity", nil, a.ID)
		})

	forward(srv, "agents.imports.branches",
		"List the branches of a repository, for agents.imports.preview.",
		func(ctx context.Context, a importSourceArgs) (json.RawMessage, error) {
			if err := given("connection", a.Connection, "repository", a.Repository); err != nil {
				return nil, err
			}
			q := newQuery().str("connection", a.Connection).str("repository", a.Repository).values()
			return jc.Get(ctx, caller(ctx), base, "/branches", q)
		})

	forward(srv, "agents.imports.preview",
		"Read the keelgate.yml at the root of a repository and say what importing it would do with each environment, agent and "+
			"trigger: create, update, take_over, conflict or nothing. Changes nothing.",
		func(ctx context.Context, a importPreviewArgs) (json.RawMessage, error) {
			if err := given("connection", a.Connection, "repository", a.Repository); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "/preview", a)
		})

	forward(srv, "agents.imports.create",
		"Import a repository as agents.imports.preview showed it. Show the person the preview first. With follow, whoever can "+
			"merge into the branch can change these agents from then on, up to the rights the caller has now. Imported items "+
			"change only in the repository. It may take longer than this call waits: it goes on then, and agents.imports.list shows the result.",
		func(ctx context.Context, a importCreateArgs) (json.RawMessage, error) {
			if err := given("connection", a.Connection, "repository", a.Repository, "commit", a.Commit); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "", a)
		})

	forward(srv, "agents.imports.sync",
		"Apply the import's branch as it is now, with the caller's rights as the new limit. Items that left the repository are deleted. "+
			"When the call times out the sync goes on, and agents.imports.list shows the result.",
		func(ctx context.Context, a importSyncArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "/{id}/apply", map[string]any{"take_over": a.TakeOver}, a.ID)
		})

	forward(srv, "agents.imports.follow",
		"Turn the automatic sync of an import on or off.",
		func(ctx context.Context, a importFollowArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Patch(ctx, caller(ctx), base, "/{id}", map[string]any{"follow": a.Follow}, a.ID)
		})

	forward(srv, "agents.imports.disconnect",
		"Forget an import. Its items stay, no longer change with the repository and can be edited like any other.",
		func(ctx context.Context, a importIDArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), base, "/{id}", nil, a.ID)
		})
}
