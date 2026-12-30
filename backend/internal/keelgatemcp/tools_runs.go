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

// usageDescription documents the usage object that runs.list and runs.get return on every run.
const usageDescription = "Each run carries `usage`: cost_usd (estimated spend in US dollars), input_tokens, output_tokens and request_count, " +
	"summed over the run's inference requests. A run that has made none reads zero, and a live run reports its total so far."

// registerRunTools wires the runs domain: the lifecycle of an agent run (an
// execution of an agent type). Reads and writes forward the caller's token to
// keelgate-agents, which enforces the real platform scope. Event streaming (SSE) is
// intentionally not exposed as a tool — poll runs.get for status and summary.
func registerRunTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Agents + "/api/v1/runs"

	addTool(srv, "runs.list",
		"List agent runs in the caller's tenant, newest first, optionally filtered to one agent type, to run states, or to a time window. "+
			"created_after (inclusive) and created_before (exclusive) are RFC 3339 timestamps bounding when runs were created; "+
			"keep the same window while paging. "+
			"grader (a Grader name), question and verdict (pass, fail, uncertain, or skipped with question) filter to runs "+
			"by their grades, as on the REST runs list: question and verdict need grader, and a combination REST rejects is rejected here. "+
			"mine=true keeps runs the caller created or an integration started for the caller. "+
			"started_by_user keeps runs started from an integration by that user id, or by the caller for me. "+
			"Paginated: it returns at most `limit` runs plus `next_cursor`. Fetch the next page by calling again with "+
			"cursor = the previous next_cursor and the same filters; next_cursor is null on the last page. "+
			usageDescription,
		func(ctx context.Context, a listRunsArgs) (*sdk.CallToolResult, error) {
			return jsonResult(jc.Get(ctx, caller(ctx), base, "", listRunsQuery(a)))
		})

	addTool(srv, "runs.get",
		"Get a single run by id — its status, agent type, summary, and metadata. "+usageDescription,
		func(ctx context.Context, a runIDArgs) (*sdk.CallToolResult, error) {
			if a.RunID == "" {
				return toolError(errors.New("run_id is required")), nil
			}
			return jsonResult(jc.Get(ctx, caller(ctx), base, "/{runID}", nil, a.RunID))
		})

	addTool(srv, "runs.start",
		"Start a new run of an agent type. Provide agent_slug (preferred: the agent's slug, as agents.list shows) or agent_type_id, exactly one of them, and an optional initial_message. The run returns as pending. It becomes active once an instance takes it, or failed if it cannot start. Poll runs.get before sending messages: a message to a pending or starting run fails with \"run is starting\".",
		func(ctx context.Context, a startRunArgs) (*sdk.CallToolResult, error) {
			if a.AgentTypeID != "" && a.AgentSlug != "" {
				return toolError(errors.New("pass agent_slug or agent_type_id, not both")), nil
			}
			if a.AgentTypeID == "" && a.AgentSlug == "" {
				return toolError(errors.New("agent_slug or agent_type_id is required")), nil
			}
			id := a.AgentTypeID
			if id == "" {
				var err error
				if id, err = resolveActiveAgentSlug(ctx, jc, caller(ctx), b.Agents+"/api/v1/agent-types", a.AgentSlug); err != nil {
					return jsonResult(nil, err)
				}
			}
			return jsonResult(jc.Post(ctx, caller(ctx), base, "", startRunBody{AgentTypeID: id, InitialMessage: a.InitialMessage, ModelID: a.ModelID, ReasoningEffort: a.ReasoningEffort}))
		})

	addTool(srv, "runs.run_again",
		"Run a failed run again: start a new run of the same agent with the same first message. The new run belongs to the caller, "+
			"not to the trigger or person that started the first. Only a person may ask for it, so an agent's own call is refused. "+
			"While an earlier call's run is still open, that run is returned.",
		func(ctx context.Context, a runIDArgs) (*sdk.CallToolResult, error) {
			if a.RunID == "" {
				return toolError(errors.New("run_id is required")), nil
			}
			return jsonResult(jc.Post(ctx, caller(ctx), base, "/{runID}/run-again", nil, a.RunID))
		})

	addTool(srv, "runs.send_message",
		"Send a message to an active run (continue the conversation).",
		func(ctx context.Context, a sendMessageArgs) (*sdk.CallToolResult, error) {
			if a.RunID == "" || a.Content == "" {
				return toolError(errors.New("run_id and content are required")), nil
			}
			body := map[string]string{"content": a.Content}
			return jsonResult(jc.Post(ctx, caller(ctx), base, "/{runID}/messages", body, a.RunID))
		})

	addTool(srv, "runs.interrupt",
		"Interrupt an active run — stop the current turn without terminating the run.",
		func(ctx context.Context, a runIDArgs) (*sdk.CallToolResult, error) {
			if a.RunID == "" {
				return toolError(errors.New("run_id is required")), nil
			}
			return jsonResult(jc.Post(ctx, caller(ctx), base, "/{runID}/interrupt", nil, a.RunID))
		})

	addTool(srv, "runs.end",
		"End a queued, working or waiting run at once and free its sandbox and its place among the agent's runs. "+
			"The run stays in the lists with its history and takes no more messages.",
		func(ctx context.Context, a runIDArgs) (*sdk.CallToolResult, error) {
			if a.RunID == "" {
				return toolError(errors.New("run_id is required")), nil
			}
			return jsonResult(jc.Post(ctx, caller(ctx), base, "/{runID}/end", nil, a.RunID))
		})

	addTool(srv, "runs.terminate",
		"Terminate a run, tear down its sandbox and take the run out of the lists. To keep it there, use runs.end.",
		func(ctx context.Context, a runIDArgs) (*sdk.CallToolResult, error) {
			if a.RunID == "" {
				return toolError(errors.New("run_id is required")), nil
			}
			return jsonResult(jc.Delete(ctx, caller(ctx), base, "/{runID}", nil, a.RunID))
		})

	registerRunEventTools(srv, base, jc)
	registerRunReportTools(srv, b, jc)
	registerTicketTimeTool(srv, b, jc)
}

// registerRunEventTools wires runs.events and runs.event_get.
func registerRunEventTools(srv *sdk.Server, base string, jc *keelgatejson.Client) {
	addTool(srv, "runs.events",
		"Read a page of a run's recorded events - the conversation (human messages, agent replies), tool calls, and "+
			"state changes. Long runs have hundreds of events, so this is paginated: it returns at most `limit` events "+
			"plus `next_seq` and `has_more`, and the page is kept under 25 KB by dropping trailing events (has_more is then true). "+
			"Page forward by calling again with after_seq = the previous next_seq. "+
			"Tool inputs and results over 2 KB are cut, with a marker holding the original size; call runs.event_get with the "+
			"event's sequence_no for the full event. event_types (comma-separated, e.g. tool_use,tool_result) keeps only those "+
			"event types on the page; next_seq still advances over the whole page, so paging does not stall. "+
			"A note says so when the run's messages and events were deleted, which an install may do some days after a run ends.",
		func(ctx context.Context, a runEventsArgs) (*sdk.CallToolResult, error) {
			if a.RunID == "" {
				return toolError(errors.New("run_id is required")), nil
			}
			q := url.Values{}
			if a.AfterSeq > 0 {
				q.Set("after_seq", strconv.FormatInt(a.AfterSeq, 10))
			}
			if a.Limit > 0 {
				q.Set("limit", strconv.Itoa(a.Limit))
			}
			body, err := jc.Get(ctx, caller(ctx), base, "/{runID}/events", q, a.RunID)
			if err != nil {
				return jsonResult(body, err)
			}
			shaped, err := shapeRunEvents(body, a.AfterSeq, splitList(a.EventTypes))
			if err != nil {
				return toolError(err), nil
			}
			return jsonResult(shaped, nil)
		})

	addTool(srv, "runs.event_get",
		"Get one recorded event of a run by its sequence_no, untruncated (runs.events cuts long tool inputs and results). "+
			"The result is always valid JSON under 25 KB. An event that fits is returned whole. A longer event comes back as "+
			"{truncated, total_bytes, offset, next_offset, event_json}, where event_json is a slice of the event's JSON text; "+
			"call again with offset = next_offset until next_offset is null, and join the slices in order.",
		func(ctx context.Context, a runEventGetArgs) (*sdk.CallToolResult, error) {
			if a.RunID == "" || a.SequenceNo < 1 {
				return toolError(errors.New("run_id and a sequence_no of 1 or more are required")), nil
			}
			q := url.Values{"after_seq": {strconv.FormatInt(a.SequenceNo-1, 10)}, "limit": {"1"}}
			body, err := jc.Get(ctx, caller(ctx), base, "/{runID}/events", q, a.RunID)
			if err != nil {
				return jsonResult(body, err)
			}
			var page runEventsPage
			if err = json.Unmarshal(body, &page); err != nil {
				return toolError(fmt.Errorf("decode run events: %w", err)), nil
			}
			if len(page.Events) == 0 || shapedSeq(page.Events[0]) != a.SequenceNo {
				if page.RecordDeletedAt != "" {
					return toolError(fmt.Errorf("event not found: %s", page.recordDeletedNote())), nil
				}
				return toolError(fmt.Errorf("event not found: run %s has no event with sequence_no %d", a.RunID, a.SequenceNo)), nil
			}
			ev, err := chunkEvent(page.Events[0], a.Offset)
			if err != nil {
				return toolError(err), nil
			}
			return jsonResult(ev, nil)
		})
}

// registerRunReportTools wires what is known of runs after the fact: grades, links and counts.
func registerRunReportTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Agents + "/api/v1"

	forward(srv, "runs.grades",
		"Get the grades of a run: each Grader's verdict and its answer to every question.",
		func(ctx context.Context, a runIDArgs) (json.RawMessage, error) {
			if err := given("run_id", a.RunID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/runs/{runID}/grades", nil, a.RunID)
		})

	forward(srv, "runs.linked",
		"List the runs linked to a run, oldest first: runs about the same pull request, issue or thread, and runs it caused. "+
			"Each has its cost, and total has what all of them that the caller may read cost together. others_hidden says that "+
			"there are runs the caller may not read, whose cost is not in it.",
		func(ctx context.Context, a runIDArgs) (json.RawMessage, error) {
			if err := given("run_id", a.RunID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/runs/{runID}/link-chain", nil, a.RunID)
		})

	forward(srv, "runs.queue",
		"List the queued runs the caller may read, in line, each with what it waits for: `reason` is memory (needed_bytes, "+
			"free_bytes and the agents that hold the rest), agent_limit (running of limit), agent_full, container, agent_setup, "+
			"retry (failures and retry_at) or turn. `place` is the run's place among the tenant's runs that wait for the same. "+
			"Pass run_id for one run. At most 200 are listed, and total counts them all. A run that is not in the answer is not queued any more.",
		func(ctx context.Context, a runQueueArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/runs/queue", newQuery().str("run_id", a.RunID).values())
		})

	forward(srv, "runs.tickets",
		"List the tickets, which are the issues and pull requests with runs the caller may read: first those that wait for a "+
			"person's reply (group waiting), then those at work or in the queue (working), then the rest (resting), newest activity "+
			"first in each. Each has its objects, its stage and since when, the run that says where it is, and what the caller's "+
			"runs cost. stage_unknown says that its labels are not known. Pass run.id to runs.linked for all its runs.",
		func(ctx context.Context, a listTicketsArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/runs/tickets", newQuery().num("limit", a.Limit).str("cursor", a.Cursor).values())
		})

	forward(srv, "runs.move_to_front",
		"Move a queued run to the front of the tenant's queue. Only a person may, with the agents:runs:write scope. The run "+
			"changes places with the tenant's own runs and passes none that three moved runs have passed already. Returns "+
			"what it waits for now and whether it moved.",
		func(ctx context.Context, a runIDArgs) (json.RawMessage, error) {
			if err := given("run_id", a.RunID); err != nil {
				return nil, err
			}
			return jc.Post(ctx, caller(ctx), base, "/runs/{runID}/front", nil, a.RunID)
		})

	forward(srv, "runs.stats",
		"Count the runs of every agent the caller may read, or of one agent with agent_slug: how many, how they ended and "+
			"how long they took, over a period.",
		func(ctx context.Context, a agentPeriodArgs) (json.RawMessage, error) {
			q := newQuery().str("period", a.Period).str("time_zone", a.TimeZone).values()
			if a.AgentSlug != "" {
				return jc.Get(ctx, caller(ctx), base, "/run-stats/{slug}", q, a.AgentSlug)
			}
			return jc.Get(ctx, caller(ctx), base, "/runs/stats", q)
		})

	forward(srv, "runs.outcomes",
		"Count how the tenant's runs ended over a period.",
		func(ctx context.Context, a periodArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/run-outcomes", newQuery().str("period", a.Period).str("time_zone", a.TimeZone).values())
		})

	forward(srv, "runs.activity",
		"Count how the runs the caller may read ended over a period: completed, failed and stopped at a budget, by bucket and "+
			"by agent, with the same stretch one period earlier. The agents with the most unsuccessful runs come first.",
		func(ctx context.Context, a periodArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/runs/activity", newQuery().str("period", a.Period).str("time_zone", a.TimeZone).values())
		})

	forward(srv, "runs.failures",
		"Read why the runs the caller may read failed over a period: each reason with how many runs and which agents. Pass a "+
			"reason as error to runs.list for its runs. capped says that only the newest 2000 failed runs were read.",
		func(ctx context.Context, a periodArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/runs/failures", newQuery().str("period", a.Period).str("time_zone", a.TimeZone).values())
		})

	forward(srv, "runs.skill_usage",
		"Read how runs used one bundle, or one skill by marketplace and path: which runs had it, and how often each called it.",
		func(ctx context.Context, a skillUsageArgs) (json.RawMessage, error) {
			q := newQuery().str("bundle", a.Bundle).str("marketplace", a.Marketplace).str("path", a.Path).
				str("agent", a.Agent).str("skill", a.Skill).str("in_bundle", a.InBundle).str("calls", a.Calls).str("q", a.Q).
				str("period", a.Period).str("sort", a.Sort).str("dir", a.Dir).num("page", a.Page)
			return jc.Get(ctx, caller(ctx), base, "/runs/skill-usage", q.values())
		})
}

// shapedSeq reads an event's sequence_no.
func shapedSeq(ev map[string]json.RawMessage) int64 {
	var n int64
	_ = json.Unmarshal(ev["sequence_no"], &n)
	return n
}

// ── tool argument types (JSON schema is generated from these) ─────────────────

type runIDArgs struct {
	RunID string `json:"run_id" jsonschema:"the run id"`
}

type runQueueArgs struct {
	RunID string `json:"run_id,omitempty" jsonschema:"only this run (optional)"`
}

type listTicketsArgs struct {
	Cursor string `json:"cursor,omitempty" jsonschema:"the previous response's next_cursor, to fetch the next page"`
	Limit  int    `json:"limit,omitempty" jsonschema:"max tickets to return (default 50, max 200)"`
}

type periodArgs struct {
	Period   string `json:"period,omitempty" jsonschema:"24h, 7d, 30d or 90d"`
	TimeZone string `json:"time_zone,omitempty" jsonschema:"IANA time zone whose calendar days count, such as Europe/Paris (default UTC)"`
}

type skillUsageArgs struct {
	Bundle      string `json:"bundle,omitempty" jsonschema:"a bundle's slug; pass this or marketplace and path"`
	Marketplace string `json:"marketplace,omitempty" jsonschema:"a skill's marketplace"`
	Path        string `json:"path,omitempty" jsonschema:"a skill's path"`
	Agent       string `json:"agent,omitempty" jsonschema:"only runs of this agent, by its id or a key from the answer's agents"`
	Skill       string `json:"skill,omitempty" jsonschema:"with bundle, only runs that called this skill, by a key from the answer's skills"`
	InBundle    string `json:"in_bundle,omitempty" jsonschema:"with a skill, only runs that had it from this bundle, by the bundle's slug"`
	Calls       string `json:"calls,omitempty" jsonschema:"only runs that called it: none, one, multiple, repeated, used, unused or undelivered"`
	Period      string `json:"period,omitempty" jsonschema:"24h, 7d, 30d (default) or 90d"`
	Q           string `json:"q,omitempty" jsonschema:"only runs whose id contains this text, and for a skill also the agent's name or the run's title"`
	Sort        string `json:"sort,omitempty" jsonschema:"order the runs by at (their time, default) or calls"`
	Dir         string `json:"dir,omitempty" jsonschema:"asc or desc (default)"`
	Page        int    `json:"page,omitempty" jsonschema:"the page of runs, from 0"`
}

type listRunsArgs struct {
	AgentTypeID   string `json:"agent_type_id,omitempty" jsonschema:"filter runs to this agent type id (optional) — call the agents.list tool for ids"`
	State         string `json:"state,omitempty" jsonschema:"comma-separated run states to filter to (optional), e.g. pending,starting,active,completing"`
	CreatedAfter  string `json:"created_after,omitempty" jsonschema:"only runs created at or after this RFC 3339 timestamp (optional)"`
	CreatedBefore string `json:"created_before,omitempty" jsonschema:"only runs created before this RFC 3339 timestamp (optional)"`
	EndedAfter    string `json:"ended_after,omitempty" jsonschema:"only runs that ended at or after this RFC 3339 timestamp (optional)"`
	EndedBefore   string `json:"ended_before,omitempty" jsonschema:"only runs that ended before this RFC 3339 timestamp (optional)"`
	Error         string `json:"error,omitempty" jsonschema:"only runs that failed for this reason, such as out_of_memory or start_failed; runs.failures lists the reasons (optional)"`
	Grader        string `json:"grader,omitempty" jsonschema:"only runs graded by this Grader name (optional) — call graders.list for names"`
	Question      string `json:"question,omitempty" jsonschema:"only runs where this Grader question matches verdict (optional, needs grader)"`
	Verdict       string `json:"verdict,omitempty" jsonschema:"grade verdict to match: pass, fail or uncertain; skipped needs question (optional, needs grader)"`
	Q             string `json:"q,omitempty" jsonschema:"text to look for in the run's summary, agent and people (optional)"`
	TriggerKind   string `json:"trigger_kind,omitempty" jsonschema:"comma-separated kinds of the trigger that started the run: webhook, event, scheduled, manual, or none for no trigger (optional)"`
	StartedBy     string `json:"started_by,omitempty" jsonschema:"trigger keeps runs a trigger started (optional)"`
	CreatedBy     string `json:"created_by,omitempty" jsonschema:"me keeps runs the caller created (optional)"`
	Mine          bool   `json:"mine,omitempty" jsonschema:"only runs the caller created or an integration started for the caller (optional)"`
	StartedByUser string `json:"started_by_user,omitempty" jsonschema:"only runs started from an integration by this user id, or by the caller for me (optional)"`
	Cursor        string `json:"cursor,omitempty" jsonschema:"the previous response's next_cursor, to fetch the next page"`
	Limit         int    `json:"limit,omitempty" jsonschema:"max runs to return (default 50, max 200)"`
}

// listRunsQuery maps the runs.list arguments to the list endpoint's query
// parameters, leaving out the ones not set.
func listRunsQuery(a listRunsArgs) url.Values {
	q := url.Values{}
	for key, value := range map[string]string{
		"agent_type_id":   a.AgentTypeID,
		"state":           a.State,
		"created_after":   a.CreatedAfter,
		"created_before":  a.CreatedBefore,
		"ended_after":     a.EndedAfter,
		"ended_before":    a.EndedBefore,
		"error":           a.Error,
		"grader":          a.Grader,
		"question":        a.Question,
		"verdict":         a.Verdict,
		"started_by_user": a.StartedByUser,
		"cursor":          a.Cursor,
		"q":               a.Q,
		"trigger_kind":    a.TriggerKind,
		"started_by":      a.StartedBy,
		"created_by":      a.CreatedBy,
	} {
		if value != "" {
			q.Set(key, value)
		}
	}
	if a.Mine {
		q.Set("mine", "true")
	}
	if a.Limit != 0 {
		q.Set("limit", strconv.Itoa(a.Limit))
	}
	return q
}

type startRunArgs struct {
	AgentSlug       string `json:"agent_slug,omitempty" jsonschema:"the agent's slug (exact match among active agents) — preferred; pass this or agent_type_id, not both"`
	AgentTypeID     string `json:"agent_type_id,omitempty" jsonschema:"the agent type id, as an alternative to agent_slug — call the agents.list tool for ids"`
	InitialMessage  string `json:"initial_message,omitempty" jsonschema:"the first user message to send to the agent"`
	ModelID         string `json:"model_id,omitempty" jsonschema:"another model for this run alone. Only a person may choose one, and only where the agent's run_model_choice allows it"`
	ReasoningEffort string `json:"reasoning_effort,omitempty" jsonschema:"another reasoning effort for this run alone, under the same rule as model_id"`
}

// startRunBody is what keelgate-agents receives: the resolved id, never the slug.
type startRunBody struct {
	AgentTypeID     string `json:"agent_type_id"`
	InitialMessage  string `json:"initial_message,omitempty"`
	ModelID         string `json:"model_id,omitempty"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}

type sendMessageArgs struct {
	RunID   string `json:"run_id" jsonschema:"the run id to send the message to"`
	Content string `json:"content" jsonschema:"the message content"`
}

type runEventsArgs struct {
	RunID      string `json:"run_id" jsonschema:"the run id"`
	AfterSeq   int64  `json:"after_seq,omitempty" jsonschema:"return events after this sequence number (0 = from the start); pass the previous response's next_seq to page forward"`
	Limit      int    `json:"limit,omitempty" jsonschema:"max events to return (default 50, max 200)"`
	EventTypes string `json:"event_types,omitempty" jsonschema:"comma-separated event types to keep on the page, e.g. human_message,tool_use (optional)"`
}

type runEventGetArgs struct {
	RunID      string `json:"run_id" jsonschema:"the run id"`
	SequenceNo int64  `json:"sequence_no" jsonschema:"the event's sequence_no, from runs.events"`
	Offset     int    `json:"offset,omitempty" jsonschema:"byte offset into the event's JSON text, from the previous response's next_offset (0 = from the start)"`
}
