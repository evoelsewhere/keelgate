package keelgatemcp

import (
	"context"
	"encoding/json"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerMemoryTools wires the notes that runs start with. An agent can read them here. It proposes one with the tool
// remember of its run, and no agent can write or accept one.
func registerMemoryTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Agents + "/api/v1"

	forward(srv, "memories.list",
		"List the memories of one agent or one repository: the proposals that wait for a person, those in use, the latest "+
			"retired ones, and the proposals that nobody decided within 30 days (undecided). Each says who wrote it, how far its source is trusted, when it ends, and how many runs called it "+
			"helpful or wrong.",
		func(ctx context.Context, a memoryOwnerArgs) (json.RawMessage, error) {
			q := newQuery().str("agent_type_id", a.AgentTypeID).str("repository", a.Repository)
			return jc.Get(ctx, caller(ctx), base, "/memories", q.values())
		})

	forward(srv, "memories.repositories",
		"List the repositories that have memories, with how many are in use and how many wait for a person.",
		func(ctx context.Context, _ struct{}) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/memories/repositories", nil)
		})

	forward(srv, "memories.waiting",
		"List the agents and repositories with proposals that wait for a person, the one that waits longest first: how many, "+
			"since when, and whether you may decide on them (can_decide). It holds only what you may read, 100 at most; total "+
			"counts all of those, and to_decide the proposals that you may decide on.",
		func(ctx context.Context, _ struct{}) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/memories/waiting", nil)
		})

	forward(srv, "memories.create",
		"Write a memory for an agent or a repository. Later runs of the agent, or runs that start on the repository, get it "+
			"with their instructions. Only a person may.",
		func(ctx context.Context, a createMemoryArgs) (json.RawMessage, error) {
			if err := given("text", a.Text); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "/memories", a)
		})

	forward(srv, "memories.change",
		"Edit a memory, or decide on it: accept or reject a proposal, retire one in use, restore a retired one. A proposal "+
			"that nobody decided within 30 days can only be rejected. Send "+
			"expires_in_days alone to keep one that is still true. Only a person may. Read it with memories.list first and "+
			"send its version.",
		func(ctx context.Context, a changeMemoryArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Patch(ctx, caller(ctx), base, "/memories/{id}", a, a.ID)
		})

	forward(srv, "memories.dreams.get",
		"Read the settings of the nightly tidying of memories and its latest nights: how many proposals each left and what it cost.",
		func(ctx context.Context, _ struct{}) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/memories/dreams", nil)
		})

	forward(srv, "memories.dreams.set",
		"Set the nightly tidying of memories in full. It reads the notes of every agent and repository, calls one model without "+
			"tools and only proposes: a person accepts each change. Only a person may.",
		func(ctx context.Context, a dreamSettingsArgs) (json.RawMessage, error) {
			return jc.Put(ctx, caller(ctx), base, "/memories/dreams", a)
		})

	forward(srv, "runs.memories",
		"Read the memories a run got, as they were then, what it said about them, and the one it proposed.",
		func(ctx context.Context, a runIDArgs) (json.RawMessage, error) {
			if err := given("run_id", a.RunID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/runs/{id}/memories", nil, a.RunID)
		})
}

type memoryOwnerArgs struct {
	AgentTypeID string `json:"agent_type_id,omitempty" jsonschema:"the agent type id; give this or repository"`
	Repository  string `json:"repository,omitempty" jsonschema:"the repository as owner/name; give this or agent_type_id"`
}

type createMemoryArgs struct {
	memoryOwnerArgs
	Text          string   `json:"text" jsonschema:"what is true, at most 500 characters"`
	Reason        string   `json:"reason,omitempty" jsonschema:"why, or how it was found out"`
	Sources       []string `json:"sources,omitempty" jsonschema:"links or paths that show it, at most 5"`
	ExpiresInDays int      `json:"expires_in_days,omitempty" jsonschema:"when it ends; 90 days when left out, 180 at most"`
}

type dreamSettingsArgs struct {
	Enabled  bool    `json:"enabled" jsonschema:"whether it runs each night"`
	Model    string  `json:"model" jsonschema:"the chat model it asks, family/name"`
	Hour     int     `json:"hour" jsonschema:"the hour of the day in UTC from which it may run, 0 to 23"`
	LimitUSD float64 `json:"limit_usd" jsonschema:"the most a night may cost, in USD"`
}

type changeMemoryArgs struct {
	ID            string    `json:"id" jsonschema:"the memory's id, from memories.list"`
	Version       int       `json:"version" jsonschema:"the version you read"`
	Decision      string    `json:"decision,omitempty" jsonschema:"accept, reject, retire or restore"`
	Text          *string   `json:"text,omitempty" jsonschema:"the new text"`
	Reason        *string   `json:"reason,omitempty" jsonschema:"the new reason"`
	Sources       *[]string `json:"sources,omitempty" jsonschema:"the new sources, which replace the old ones"`
	ExpiresInDays int       `json:"expires_in_days,omitempty" jsonschema:"when it ends, counted from now; 180 at most"`
}
