package keelgatemcp

import (
	"context"
	"encoding/json"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerAgentVersionTools wires what runs were started with and the way back to an earlier version of an agent.
func registerAgentVersionTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Agents + "/api/v1"

	forward(srv, "runs.configuration",
		"Read what a run was started with: the agent's instructions, model, reasoning effort, harness and skills as they were "+
			"then, and what is different from the version its agent had before. kept is false for a run from before versions were "+
			"kept. The caller must be able to read the agent, not only the run.",
		func(ctx context.Context, a runIDArgs) (json.RawMessage, error) {
			if err := given("run_id", a.RunID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/runs/{id}/configuration", nil, a.RunID)
		})

	forward(srv, "agents.versions.list",
		"List the versions an agent's runs had, the one used last first: when, how many runs, and what changed after the "+
			"version before. in_use is the one the agent works like now.",
		func(ctx context.Context, a gradersListArgs) (json.RawMessage, error) {
			if err := given("agent_type_id", a.AgentTypeID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/agent-types/{id}/configurations", nil, a.AgentTypeID)
		})

	forward(srv, "agents.versions.restore",
		"Give an agent the instructions, model, reasoning effort and harness of an earlier version of its own. Its rights, "+
			"connections, skills and environments stay as they are now, and not_restored names those that differ. An agent "+
			"that comes from a file or a repository is changed there and not here.",
		func(ctx context.Context, a agentVersionArgs) (json.RawMessage, error) {
			if err := given("agent_type_id", a.AgentTypeID, "digest", a.Digest); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "/agent-types/{id}/configurations/{digest}/restore", nil, a.AgentTypeID, a.Digest)
		})
}

type agentVersionArgs struct {
	AgentTypeID string `json:"agent_type_id" jsonschema:"the agent type id; call the agents.list tool for ids"`
	Digest      string `json:"digest" jsonschema:"the version's digest, from agents.versions.list"`
}
