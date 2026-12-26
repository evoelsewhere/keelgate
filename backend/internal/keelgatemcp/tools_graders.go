package keelgatemcp

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerGraderTools wires an agent type's Graders and their results. The tools forward the caller's token to
// keelgate-agents, which applies the same rules as REST, so an agent the caller cannot see is not found, and one that
// comes from a file cannot be written.
func registerGraderTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Agents + "/api/v1/agent-types"

	addTool(srv, "graders.list",
		"List the Graders of an agent type, with their results. Returns what GET /api/v1/agent-types/{id}/graders returns. "+
			"To list the runs a Grader passed or failed, call runs.list with grader and verdict.",
		func(ctx context.Context, a gradersListArgs) (*sdk.CallToolResult, error) {
			if a.AgentTypeID == "" {
				return toolError(errors.New("agent_type_id is required")), nil
			}
			return jsonResult(jc.Get(ctx, caller(ctx), base, "/{id}/graders", nil, a.AgentTypeID))
		})

	addTool(srv, "graders.get",
		"Get one Grader of an agent type by name, with its results. Returns what GET /api/v1/agent-types/{id}/graders/{name} returns. "+
			"configurations holds the pass rate for each of the agent's latest configurations. It is not a controlled comparison, "+
			"since each configuration did other work, and enough_runs is false for one with few graded runs.",
		func(ctx context.Context, a gradersGetArgs) (*sdk.CallToolResult, error) {
			if a.AgentTypeID == "" || a.Name == "" {
				return toolError(errors.New("agent_type_id and name are required")), nil
			}
			return jsonResult(jc.Get(ctx, caller(ctx), base, "/{id}/graders/{name}", nil, a.AgentTypeID, a.Name))
		})

	forward(srv, "graders.models",
		"List the models a Grader of an agent type may ask. kind is decision for a model that answers with probabilities, and chat "+
			"for a chat model, which states its own confidence instead.",
		func(ctx context.Context, a gradersListArgs) (json.RawMessage, error) {
			if err := given("agent_type_id", a.AgentTypeID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/{id}/grader-models", nil, a.AgentTypeID)
		})

	forward(srv, "graders.create",
		"Add a Grader to an agent type: questions a model answers about each finished run, and which answers pass.",
		func(ctx context.Context, a createGraderArgs) (json.RawMessage, error) {
			if err := given("agent_type_id", a.AgentTypeID, "name", a.Name); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "/{id}/graders", a, a.AgentTypeID)
		})

	forward(srv, "graders.replace",
		"Replace a Grader in full. Every field you omit is cleared. Fetch it first with graders.get and send its revision.",
		func(ctx context.Context, a replaceGraderArgs) (json.RawMessage, error) {
			if err := given("agent_type_id", a.AgentTypeID, "name", a.Name); err != nil {
				return nil, err
			}
			return jc.Put(ctx, caller(ctx), base, "/{id}/graders/{name}", a, a.AgentTypeID, a.Name)
		})

	forward(srv, "graders.delete",
		"Delete a Grader. The grades it gave stay with their runs.",
		func(ctx context.Context, a gradersGetArgs) (json.RawMessage, error) {
			if err := given("agent_type_id", a.AgentTypeID, "name", a.Name); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), base, "/{id}/graders/{name}", nil, a.AgentTypeID, a.Name)
		})
}

type createGraderArgs struct {
	gradersGetArgs
	graderFields
}

type replaceGraderArgs struct {
	createGraderArgs
	Revision int64 `json:"revision" jsonschema:"the Grader's revision, from graders.get"`
}

type graderFields struct {
	Description string           `json:"description" jsonschema:"what the Grader checks"`
	Model       string           `json:"model" jsonschema:"the decision model or chat model, from graders.models"`
	MinPassRate *int             `json:"min_pass_rate,omitempty" jsonschema:"percent of runs that should pass"`
	Threshold   *graderThreshold `json:"threshold,omitempty" jsonschema:"how sure the model must be, for every question"`
	AppliesWhen string           `json:"applies_when,omitempty" jsonschema:"a yes or no question; the Grader skips runs it answers no for"`
	Questions   []graderQuestion `json:"questions" jsonschema:"the questions"`
}

type graderThreshold struct {
	Pass float64 `json:"pass" jsonschema:"probability from which an answer passes"`
	Fail float64 `json:"fail" jsonschema:"probability below which an answer fails; between the two it is uncertain"`
}

type graderQuestion struct {
	Name      string           `json:"name" jsonschema:"the question's name"`
	Type      string           `json:"type" jsonschema:"boolean (needs expect), choice (needs options and accept) or scale (needs levels and accept)"`
	Question  string           `json:"question" jsonschema:"what the model is asked about the run"`
	Expect    *bool            `json:"expect,omitempty" jsonschema:"the answer that passes, for a yes or no question"`
	Options   []graderAnswer   `json:"options,omitempty" jsonschema:"the answers to choose from"`
	Levels    []graderAnswer   `json:"levels,omitempty" jsonschema:"the levels, from lowest to highest"`
	Accept    []string         `json:"accept,omitempty" jsonschema:"names of the options or levels that pass"`
	SkipOn    []string         `json:"skip_on,omitempty" jsonschema:"names of the options that skip the question"`
	Threshold *graderThreshold `json:"threshold,omitempty" jsonschema:"how sure the model must be, for this question"`
}

type graderAnswer struct {
	Name        string `json:"name" jsonschema:"the answer"`
	Description string `json:"description,omitempty" jsonschema:"when it is the right one"`
}

type gradersListArgs struct {
	AgentTypeID string `json:"agent_type_id" jsonschema:"the agent type id — call the agents.list tool for ids"`
}

type gradersGetArgs struct {
	AgentTypeID string `json:"agent_type_id" jsonschema:"the agent type id — call the agents.list tool for ids"`
	Name        string `json:"name" jsonschema:"the Grader name — call graders.list for names"`
}
