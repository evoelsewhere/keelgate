package keelgatemcp

import (
	"context"
	"encoding/json"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerAnalyticsTools wires the usage and cost figures the inference gateway serves. The gateway holds the figures of
// the tenant to platform:analytics:read, and those of agents and runs to what the caller may read.
func registerAnalyticsTools(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Inference + "/v1"

	forward(srv, "analytics.overview",
		"Read the model usage and cost of the whole tenant: totals, a series over time and cost by model.",
		func(ctx context.Context, a overviewArgs) (json.RawMessage, error) {
			q := a.query().str("model_id", a.ModelID).values()
			return jc.Get(ctx, caller(ctx), base, "/analytics", q)
		})

	forward(srv, "analytics.health",
		"Read how the model calls of the tenant went over a period: calls, failed calls, 95% latency and cache hit rate over "+
			"time and one period earlier, the models with the most failed calls of the last 24 hours, and the failed calls by "+
			"status. A figure is null when there was no call to take it from.",
		func(ctx context.Context, a periodArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/analytics/model-health", newQuery().str("period", a.Period).str("time_zone", a.TimeZone).values())
		})

	forward(srv, "analytics.me",
		"Read the caller's own model usage and cost: totals, a series over time and cost by model.",
		func(ctx context.Context, a usageWindowArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/analytics/me", a.query().values())
		})

	forward(srv, "analytics.principals.list",
		"List people, agents and services by model usage: cost, tokens, requests, error rate and latency. Highest cost first "+
			"unless sort_by and order say otherwise.",
		func(ctx context.Context, a principalUsageArgs) (json.RawMessage, error) {
			q := newQuery().num("days", a.Days).str("time_zone", a.TimeZone).num("page", a.Page).num("limit", a.Limit).str("sort_by", a.SortBy).str("order", a.Order)
			return jc.Get(ctx, caller(ctx), base, "/analytics/principals", q.values())
		})

	forward(srv, "analytics.principals.get",
		"Read the model usage and cost of one principal: totals, a series over time and cost by model.",
		func(ctx context.Context, a onePrincipalArgs) (json.RawMessage, error) {
			if err := given("principal_id", a.PrincipalID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/analytics/principals/{id}", a.query().values(), a.PrincipalID)
		})

	forward(srv, "analytics.started_by",
		"Read the model usage of trigger-started runs, grouped by the person whose event started them. "+
			"It returns up to 100 people with the highest cost over the last days (7, 30 or 90, default 30). "+
			"Runs with no linked person are left out.",
		func(ctx context.Context, a startedByArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/analytics/started-by", newQuery().num("days", a.Days).str("time_zone", a.TimeZone).values())
		})

	forward(srv, "analytics.agents",
		"Read the model usage and cost of the agents the caller may read, or of one agent with agent_slug. An agent's figures "+
			"start at its creation: those of a deleted agent with the same slug are only in the totals. "+
			"budgets is empty when no agent has one, and left out when the budgets cannot be read now.",
		func(ctx context.Context, a agentPeriodArgs) (json.RawMessage, error) {
			q := newQuery().str("period", a.Period).str("time_zone", a.TimeZone).values()
			if a.AgentSlug != "" {
				return jc.Get(ctx, caller(ctx), base, "/usage/agent-type/{slug}", q, a.AgentSlug)
			}
			return jc.Get(ctx, caller(ctx), base, "/usage/agent-insights", q)
		})

	forward(srv, "analytics.requests",
		"List model requests one by one, newest first, with agent, model, tokens, cost, status and latency: the caller's own, "+
			"or with scope tenant everyone's, for a caller who may read the tenant's analytics. The answer's scope says which "+
			"it holds. Page with limit and cursor.",
		func(ctx context.Context, a usageListArgs) (json.RawMessage, error) {
			q := newQuery().str("scope", a.Scope).str("agent_slug", a.AgentSlug).str("model_id", a.ModelID).str("model_family", a.ModelFamily).str("provider", a.Provider).
				str("api_dialect", a.APIDialect).str("status", a.Status).str("token_id", a.TokenID).str("from", a.From).str("to", a.To).
				num("limit", a.Limit).str("cursor", a.Cursor)
			return jc.Get(ctx, caller(ctx), base, "/usage", q.values())
		})

	forward(srv, "analytics.run",
		"Read the model usage and cost of one run.",
		func(ctx context.Context, a runIDArgs) (json.RawMessage, error) {
			if err := given("run_id", a.RunID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/usage/run/{runID}", nil, a.RunID)
		})

	forward(srv, "analytics.my_budget",
		"Read the caller's own budget: the limits, what is spent and when each period starts again. "+
			"An error means that the limits cannot be read now, not that none applies.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/usage/budget", nil)
		})

	forward(srv, "analytics.my_tokens",
		"Read how often each of the caller's API keys was used and when last.",
		func(ctx context.Context, _ noArgs) (json.RawMessage, error) {
			return jc.Get(ctx, caller(ctx), base, "/usage/stats", nil)
		})
}

type usageWindowArgs struct {
	Days        int    `json:"days,omitempty" jsonschema:"the window in days: 7, 30 or 90 (default 30)"`
	Granularity string `json:"granularity,omitempty" jsonschema:"one point of the series per daily, weekly or monthly (default daily)"`
	TokenID     string `json:"token_id,omitempty" jsonschema:"only the usage of this API key"`
	TimeZone    string `json:"time_zone,omitempty" jsonschema:"IANA time zone whose calendar days count, such as Europe/Paris (default UTC)"`
}

func (a usageWindowArgs) query() query {
	return newQuery().num("days", a.Days).str("granularity", a.Granularity).str("time_zone", a.TimeZone).str("token_id", a.TokenID)
}

type overviewArgs struct {
	usageWindowArgs
	ModelID string `json:"model_id,omitempty" jsonschema:"only the usage of this virtual model id"`
}

type onePrincipalArgs struct {
	PrincipalID string `json:"principal_id" jsonschema:"the principal's id, from analytics.principals.list"`
	usageWindowArgs
}

type principalUsageArgs struct {
	Days     int    `json:"days,omitempty" jsonschema:"the window in days: 7, 30 or 90 (default 30)"`
	Page     int    `json:"page,omitempty" jsonschema:"the page, from 1"`
	Limit    int    `json:"limit,omitempty" jsonschema:"principals per page (default 20)"`
	SortBy   string `json:"sort_by,omitempty" jsonschema:"cost (default), tokens, prompt_tokens, completion_tokens, requests, error_rate, avg_latency or last_active"`
	Order    string `json:"order,omitempty" jsonschema:"asc or desc (default)"`
	TimeZone string `json:"time_zone,omitempty" jsonschema:"IANA time zone whose calendar days count, such as Europe/Paris (default UTC)"`
}

type startedByArgs struct {
	Days     int    `json:"days,omitempty" jsonschema:"the window in days: 7, 30 or 90 (optional, default 30)"`
	TimeZone string `json:"time_zone,omitempty" jsonschema:"IANA time zone whose calendar days count, such as Europe/Paris (default UTC)"`
}

type agentPeriodArgs struct {
	AgentSlug string `json:"agent_slug,omitempty" jsonschema:"only this agent"`
	Period    string `json:"period,omitempty" jsonschema:"24h, 7d, 30d or 90d"`
	TimeZone  string `json:"time_zone,omitempty" jsonschema:"IANA time zone whose calendar days count, such as Europe/Paris (default UTC)"`
}

type usageListArgs struct {
	Scope       string `json:"scope,omitempty" jsonschema:"personal (default) or tenant"`
	AgentSlug   string `json:"agent_slug,omitempty" jsonschema:"only requests of this agent"`
	ModelID     string `json:"model_id,omitempty" jsonschema:"only this model"`
	ModelFamily string `json:"model_family,omitempty" jsonschema:"only this model family"`
	Provider    string `json:"provider,omitempty" jsonschema:"only this provider"`
	APIDialect  string `json:"api_dialect,omitempty" jsonschema:"only requests in this API format: openai or anthropic"`
	Status      string `json:"status,omitempty" jsonschema:"only requests with these statuses, comma-separated, such as timeout,provider_error; failed is every status but success"`
	TokenID     string `json:"token_id,omitempty" jsonschema:"only requests of this API key"`
	From        string `json:"from,omitempty" jsonschema:"only requests at or after this RFC 3339 timestamp"`
	To          string `json:"to,omitempty" jsonschema:"only requests before this RFC 3339 timestamp"`
	Limit       int    `json:"limit,omitempty" jsonschema:"requests per page"`
	Cursor      string `json:"cursor,omitempty" jsonschema:"the previous response's next cursor"`
}
