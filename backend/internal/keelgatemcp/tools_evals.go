package keelgatemcp

import (
	"context"
	"encoding/json"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerEvalTools wires the cases of agents and the comparisons of their versions. An agent can read them, and only a
// person changes a case or begins a comparison.
func registerEvalTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Agents + "/api/v1"

	forward(srv, "evals.get",
		"Read an agent's cases, its latest comparisons with their verdicts, and its gate. A verdict is worse, no_difference or "+
			"unsure. A few cases show that a version broke something. They do not show that one is slightly better or worse. "+
			"A case that is unstable counts for nothing, and with fewer than half that count the verdict is unsure.",
		func(ctx context.Context, a gradersListArgs) (json.RawMessage, error) {
			if err := given("agent_type_id", a.AgentTypeID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/agent-types/{id}/evals", nil, a.AgentTypeID)
		})

	forward(srv, "evals.cases.create",
		"Add a case: a message, commands that prepare the folder a trial starts in, and a command that passes with exit code 0. "+
			"prepare_command runs once with the agent's own access and fills the current folder. The trials reach nothing outside, "+
			"so the message must hold what the agent needs, such as the text of an issue. Only a person may.",
		func(ctx context.Context, a createCaseArgs) (json.RawMessage, error) {
			if err := given("agent_type_id", a.AgentTypeID, "name", a.Name); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "/agent-types/{id}/evals/cases", a, a.AgentTypeID)
		})

	forward(srv, "evals.cases.replace",
		"Replace the content of a case in full. Read it first and send its revision and updated_at. Its earlier results do not count any more "+
			"when the message or a command changed. Only a person may.",
		func(ctx context.Context, a replaceCaseArgs) (json.RawMessage, error) {
			if err := given("id", a.ID, "name", a.Name); err != nil {
				return nil, err
			}
			return jc.Put(ctx, caller(ctx), base, "/eval-cases/{id}", a, a.ID)
		})

	forward(srv, "evals.cases.prepare",
		"Prepare the folder of a case again, after it failed or when what it was made from changed. Only a person may.",
		func(ctx context.Context, a evalIDArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "/eval-cases/{id}/prepare", nil, a.ID)
		})

	forward(srv, "evals.cases.remove",
		"Take a case out of the set. The comparisons that used it keep their results. Only a person may.",
		func(ctx context.Context, a evalIDArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Delete(ctx, caller(ctx), base, "/eval-cases/{id}", nil, a.ID)
		})

	forward(srv, "evals.trials.start",
		"Compare the agent as it works now with another version, over all its cases, one run at a time and only while no other "+
			"run waits. Give the fields that differ, or the digest of a version from agents.versions.list. It spends up to "+
			"limit_usd and changes nothing about the agent. Only a person may.",
		func(ctx context.Context, a startTrialArgs) (json.RawMessage, error) {
			if err := given("agent_type_id", a.AgentTypeID); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "/agent-types/{id}/evals/trials", a, a.AgentTypeID)
		})

	forward(srv, "evals.trials.get",
		"Read a comparison with each of its runs: which version, which case, whether the check passed and what it wrote.",
		func(ctx context.Context, a evalIDArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/eval-trials/{id}", nil, a.ID)
		})

	forward(srv, "evals.trials.stop",
		"Stop a comparison and its run. It then says nothing about the versions. Only a person may.",
		func(ctx context.Context, a evalIDArgs) (json.RawMessage, error) {
			if err := given("id", a.ID); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "/eval-trials/{id}/stop", nil, a.ID)
		})

	forward(srv, "evals.set_gate",
		"Set what happens to a new version of an agent that no comparison tried: off, warn, or hold, which refuses to save it "+
			"until a comparison ends without a worse case or a person gives a reason. Only a person may.",
		func(ctx context.Context, a evalGateArgs) (json.RawMessage, error) {
			if err := given("agent_type_id", a.AgentTypeID, "gate", a.Gate); err != nil {
				return nil, err
			}
			return jc.Put(ctx, caller(ctx), base, "/agent-types/{id}/evals/gate", a, a.AgentTypeID)
		})
}

type evalIDArgs struct {
	ID string `json:"id" jsonschema:"the id, from evals.get"`
}

type evalGateArgs struct {
	AgentTypeID string `json:"agent_type_id" jsonschema:"the agent type id; call the agents.list tool for ids"`
	Gate        string `json:"gate" jsonschema:"off, warn or hold"`
}

type caseFields struct {
	Name           string         `json:"name" jsonschema:"what the case is about"`
	Message        string         `json:"message" jsonschema:"the first message of each trial, with all it needs from outside"`
	PrepareCommand string         `json:"prepare_command,omitempty" jsonschema:"shell commands that fill the current folder, such as a checkout of one commit"`
	CheckCommand   string         `json:"check_command" jsonschema:"a shell command that runs in the workspace when the agent is done; exit code 0 passes"`
	Questions      []caseQuestion `json:"questions,omitempty" jsonschema:"yes or no questions a model answers about the run; they advise and decide nothing"`
}

type caseQuestion struct {
	Question string `json:"question" jsonschema:"a yes or no question about the run"`
	Expect   bool   `json:"expect" jsonschema:"the right answer"`
}

type createCaseArgs struct {
	AgentTypeID string `json:"agent_type_id" jsonschema:"the agent type id; call the agents.list tool for ids"`
	FromRunID   string `json:"from_run_id,omitempty" jsonschema:"the run of this agent that the case comes from"`
	caseFields
}

type replaceCaseArgs struct {
	evalIDArgs
	Revision  int    `json:"revision" jsonschema:"the revision you read"`
	UpdatedAt string `json:"updated_at,omitempty" jsonschema:"the updated_at you read, unchanged; with it, a save over a newer edit is refused"`
	caseFields
}

type startTrialArgs struct {
	AgentTypeID     string  `json:"agent_type_id" jsonschema:"the agent type id; call the agents.list tool for ids"`
	Instructions    *string `json:"instructions,omitempty" jsonschema:"the instructions to try"`
	Model           *string `json:"model,omitempty" jsonschema:"the model to try, family/name"`
	ReasoningEffort *string `json:"reasoning_effort,omitempty" jsonschema:"the effort to try"`
	Framework       *string `json:"framework,omitempty" jsonschema:"the harness to try: claude-code, codex or evo"`
	Digest          string  `json:"digest,omitempty" jsonschema:"a version from agents.versions.list, in place of the fields above"`
	GraderModel     string  `json:"grader_model,omitempty" jsonschema:"the model that answers the questions of the cases, from graders.models"`
	LimitUSD        float64 `json:"limit_usd,omitempty" jsonschema:"the most the comparison may cost; 20 when left out"`
}
