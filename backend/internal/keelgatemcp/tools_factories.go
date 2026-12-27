package keelgatemcp

import (
	"context"
	"encoding/json"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type factoryIDArgs struct {
	ID string `json:"id" jsonschema:"the factory id, from factories.list; general for the agents that are in no other factory"`
}

type factoryCreateArgs struct {
	Name        string `json:"name" jsonschema:"what the factory is called, at most 80 characters"`
	Description string `json:"description,omitempty" jsonschema:"one sentence on what its agents do together, at most 200 characters"`
}

type factoryUpdateArgs struct {
	ID          string  `json:"id" jsonschema:"the factory id, from factories.list"`
	Name        *string `json:"name,omitempty" jsonschema:"the new name; omit to keep it"`
	Description *string `json:"description,omitempty" jsonschema:"the new description; omit to keep it"`
}

type factoryDeleteArgs struct {
	ID         string `json:"id" jsonschema:"the factory id, from factories.list"`
	KeepAgents bool   `json:"agents_to_general,omitempty" jsonschema:"let the agents it holds go to General; without it a factory that holds agents is not deleted"`
}

type factoryPersonArgs struct {
	ID          string `json:"id" jsonschema:"the factory id, from factories.list; General has no people of its own"`
	PrincipalID string `json:"principal_id" jsonschema:"the user id of the person, from identity.users.list"`
}

type factoryRoleArgs struct {
	ID          string `json:"id" jsonschema:"the factory id, from factories.list; General has no people of its own"`
	PrincipalID string `json:"principal_id" jsonschema:"the user id of the person, from identity.users.list"`
	Role        string `json:"role" jsonschema:"viewer sees the factory with its agents, triggers, deliveries, runs and spend; runner also starts and messages its agents and fires its manual triggers; builder also turns its triggers on and off and writes its delegated agents; manager does everything, its autonomous agents, triggers, settings and people included"`
}

type factoryLimitArgs struct {
	ID          string    `json:"id" jsonschema:"the factory id, from factories.list; General has no limit"`
	Remove      bool      `json:"remove,omitempty" jsonschema:"take the limit away; the other fields are then not read"`
	Connections *[]string `json:"connections,omitempty" jsonschema:"the connections and integrations its agents and triggers may use; omit for any, and give an empty list for none"`
	Tools       *[]string `json:"tools,omitempty" jsonschema:"the MCP servers its agents may use, or single tools as server:tool; omit for any"`
	Models      *[]string `json:"models,omitempty" jsonschema:"the models as family/name, or family/* for a whole family; omit for any"`
	Skills      *[]string `json:"skills,omitempty" jsonschema:"the slugs of skill bundles; omit for any"`
	Internet    string    `json:"internet,omitempty" jsonschema:"any (default), hosts for those in hosts, or none; the hosts of an allowed connection are always reached"`
	Hosts       []string  `json:"hosts,omitempty" jsonschema:"with internet hosts: host names, or *.example.com for those below it"`
	MonthlyUSD  float64   `json:"monthly_usd,omitempty" jsonschema:"what its runs may cost in a calendar month before no more start; omit for no limit"`
	StopAgents  bool      `json:"stop_agents,omitempty" jsonschema:"agree that the agents over the limit start no run until they are changed; without it such a limit is refused with their names"`
}

type factoryFilesArgs struct {
	ID            string `json:"id" jsonschema:"the factory id, from factories.list; not General, and not one that a repository holds"`
	Folder        string `json:"folder,omitempty" jsonschema:"the folder for the agents, triggers and environments; leave it out for the usual one"`
	ForRepository bool   `json:"for_repository,omitempty" jsonschema:"the files as factories.export would propose them: what another repository holds is left out"`
}

type factoryExportArgs struct {
	ID         string `json:"id" jsonschema:"the factory id, from factories.list"`
	Connection string `json:"connection" jsonschema:"the GitHub connection that opens the pull request and reads the repository later"`
	Repository string `json:"repository" jsonschema:"owner/name on github.com. It has no keelgate.yml yet"`
	Branch     string `json:"branch" jsonschema:"the branch to merge into, which the factory then follows"`
	Folder     string `json:"folder,omitempty" jsonschema:"the folder for the agents, triggers and environments; leave it out for the usual one"`
}

type factoryProposeArgs struct {
	ID     string         `json:"id" jsonschema:"the factory id, from factories.list; one that comes from a repository"`
	Kind   string         `json:"kind" jsonschema:"what to change"`
	ItemID string         `json:"item_id" jsonschema:"the id of the agent or the trigger"`
	Change map[string]any `json:"change" jsonschema:"the fields to change, as agents.update or triggers.update takes them, without the id"`
	Title  string         `json:"title,omitempty" jsonschema:"the title of the pull request; leave it out for one that names the item"`
	OnTop  bool           `json:"on_top,omitempty" jsonschema:"agree to a change of something that moved on in the branch since the last sync; what changed there stays"`
}

// registerFactoryTools wires the factories: which agents and triggers work together, whether or not a repository holds them.
func registerFactoryTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Agents + "/api/v1/factories"
	people := b.Policy + "/api/v1/policy/factories"

	addTool(srv, "factories.list",
		"List the factories: teams of agents with the triggers that start them. Every agent is in one, and General holds those that "+
			"are in no other. import is set for one that comes from a repository, whose agents change only there. A trigger marked "+
			"shared starts agents of several factories.",
		func(ctx context.Context, a listArgs) (*sdk.CallToolResult, error) {
			return listResult(a, "factories")(jc.Get(ctx, caller(ctx), base, "", nil))
		})

	forward(srv, "factories.activity",
		"Say what the agents of a factory did: the tickets of the last 30 days with the step each one is at and the way it took, and "+
			"for each step the runs, returns, median time and cost of the last 7 days. The steps are those of flow in factories.list, or "+
			"the agents when it has none. An empty step is not known. Whether a check passed is not known either. Only runs the caller "+
			"may read count, and others_hidden says that there are others.",
		func(ctx context.Context, a factoryIDArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/{id}/activity", nil, a.ID)
		})

	forward(srv, "factories.create",
		"Make an empty factory in keelgate. agents.imports.create makes one from a repository.",
		func(ctx context.Context, a factoryCreateArgs) (json.RawMessage, error) {
			if err := given("name", a.Name); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "", a)
		})

	forward(srv, "factories.update",
		"Rename or describe a factory that no repository holds.",
		func(ctx context.Context, a factoryUpdateArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Patch(ctx, caller(ctx), base, "/{id}", map[string]any{"name": a.Name, "description": a.Description}, a.ID)
		})

	forward(srv, "factories.delete",
		"Delete a factory that no repository holds. No agent, trigger or run is deleted with it.",
		func(ctx context.Context, a factoryDeleteArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			q := newQuery()
			if a.KeepAgents {
				q = q.str("agents", "general")
			}
			return jc.Delete(ctx, caller(ctx), base, "/{id}", q.values(), a.ID)
		})

	forward(srv, "factories.people",
		"Say who has which access to a factory. people were given a role in this factory. wider are people whose access comes from "+
			"another grant, and groups are the roles of the tenant that bring access. Those two change with grants and roles.",
		func(ctx context.Context, a factoryIDArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), people, "/{id}/people", nil, a.ID)
		})

	addEnumTool(srv, "factories.set_role",
		"Give a person a role in a factory, or change it. The caller must hold what they give. It follows the factory: an agent that "+
			"joins is theirs to see, and one that leaves is not.",
		map[string][]any{"role": {"viewer", "runner", "builder", "manager"}},
		func(ctx context.Context, a factoryRoleArgs) (*sdk.CallToolResult, error) {
			if err := given("id", a.ID, "principal_id", a.PrincipalID, "role", a.Role); err != nil {
				return toolError(err), nil
			}
			return jsonResult(jc.Put(ctx, caller(ctx), people, "/{id}/people/{principalID}", map[string]any{"role": a.Role}, a.ID, a.PrincipalID))
		})

	forward(srv, "factories.remove_role",
		"Take a person's role in a factory away. What they hold by other grants and roles stays.",
		func(ctx context.Context, a factoryPersonArgs) (json.RawMessage, error) {
			if err := given("id", a.ID, "principal_id", a.PrincipalID); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), people, "/{id}/people/{principalID}", nil, a.ID, a.PrincipalID)
		})

	registerFactoryLimitTools(srv, jc, base)
	registerFactoryExportTools(srv, jc, base)
}

// registerFactoryLimitTools wires what the agents of a factory may use and cost.
func registerFactoryLimitTools(srv *sdk.Server, jc *keelgatejson.Client, base string) {
	forward(srv, "factories.limit",
		"Get what the agents of a factory may use and cost, what its runs have cost this month, and the agents that are stopped "+
			"because they use more. A list that is null allows everything of its kind.",
		func(ctx context.Context, a factoryIDArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/{id}/limit", nil, a.ID)
		})

	addEnumTool(srv, "factories.set_limit",
		"Set what the agents of a factory may use and cost, beside what their maker holds. It takes the place of the limit there "+
			"is, so give every part of it. It holds for a sync from a repository too.",
		map[string][]any{"internet": {"any", "hosts", "none"}},
		func(ctx context.Context, a factoryLimitArgs) (*sdk.CallToolResult, error) {
			if err := given("id", a.ID); err != nil {
				return toolError(err), nil
			}
			body := map[string]any{"limit": nil, "stop_agents": a.StopAgents}
			if !a.Remove {
				body["limit"] = map[string]any{
					"connections": a.Connections, "tools": a.Tools, "models": a.Models, "skills": a.Skills,
					"internet": a.Internet, "hosts": a.Hosts, "monthly_usd": a.MonthlyUSD,
				}
			}
			return jsonResult(jc.Put(ctx, caller(ctx), base, "/{id}/limit", body, a.ID))
		})
}

// registerFactoryExportTools wires the way of a factory into a repository.
func registerFactoryExportTools(srv *sdk.Server, jc *keelgatejson.Client, base string) {
	forward(srv, "factories.files",
		"Get the files that hold a factory: keelgate.yml with its agents, triggers and environments, as an import reads them. "+
			"left_out names what a file cannot hold, with the reason.",
		func(ctx context.Context, a factoryFilesArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			q := newQuery().str("folder", a.Folder)
			if a.ForRepository {
				q = q.str("for", "repository")
			}
			return jc.Get(ctx, caller(ctx), base, "/{id}/export", q.values(), a.ID)
		})

	addTool(srv, "factories.export",
		"Open a pull request that puts a factory into a repository. Once it is merged, the factory follows the branch and is "+
			"changed there. Look at factories.files with for_repository first.",
		func(ctx context.Context, a factoryExportArgs) (*sdk.CallToolResult, error) {
			if err := given("id", a.ID, "connection", a.Connection, "repository", a.Repository, "branch", a.Branch); err != nil {
				return toolError(err), nil
			}
			body := map[string]any{"connection": a.Connection, "repository": a.Repository, "branch": a.Branch, "folder": a.Folder}
			return jsonResult(jc.Post(ctx, caller(ctx), base, "/{id}/export", body, a.ID))
		})

	addTool(srv, "factories.cancel_export",
		"Stop waiting for the pull request of a factory. It stays open on GitHub, and merging it does nothing here.",
		func(ctx context.Context, a factoryIDArgs) (*sdk.CallToolResult, error) {
			if err := given("id", a.ID); err != nil {
				return toolError(err), nil
			}
			return jsonResult(jc.Delete(ctx, caller(ctx), base, "/{id}/export", nil, a.ID))
		})

	addEnumTool(srv, "factories.propose_change",
		"Open a pull request that changes an agent or a trigger of a factory from a repository, in the file that holds it. Nothing "+
			"changes until it is merged and synced. proposals in factories.list are those that are open.",
		map[string][]any{"kind": {"agents", "triggers"}},
		func(ctx context.Context, a factoryProposeArgs) (*sdk.CallToolResult, error) {
			if err := given("id", a.ID, "item_id", a.ItemID); err != nil {
				return toolError(err), nil
			}
			body := map[string]any{"kind": a.Kind, "item_id": a.ItemID, "change": a.Change, "title": a.Title, "on_top": a.OnTop}
			return jsonResult(jc.Post(ctx, caller(ctx), base, "/{id}/proposals", body, a.ID))
		})
}
