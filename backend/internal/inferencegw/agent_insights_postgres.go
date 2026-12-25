package inferencegw

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
)

// agentTraffic is the one predicate behind every agent rollup: the tenant's
// rows that came from an agent. $1 is the tenant.
const agentTraffic = "u.tenant_id = $1 AND u.agent_slug IS NOT NULL"

// formerAgentRow is true for a usage row u of a deleted agent whose slug the
// present agent took over. Such a row stays in the tenant's figures and in no
// agent's, nor in its budget. Rows of a deleted agent whose slug is free are not
// former. agent_types belongs to keelgate-agents and is read at query time, as
// the migrations ADR permits.
const formerAgentRow = `EXISTS (
	SELECT 1 FROM agent_types a
	WHERE a.tenant_id = u.tenant_id AND a.slug = u.agent_slug AND a.deleted_at IS NULL
	  AND a.created_at > u.created_at)`

// scopeToAgent narrows an agentTraffic query to the present agents f names.
func scopeToAgent(where string, args []any, f AgentFilter) (string, []any) {
	if f.All {
		return where, args
	}
	slugs := f.Slugs
	if slugs == nil {
		slugs = []string{}
	}
	args = append(args, slugs)
	return fmt.Sprintf("%s AND u.agent_slug = ANY($%d) AND NOT %s", where, len(args), formerAgentRow), args
}

// Rollups run in exec mode so Postgres plans them with the actual window: the
// generic plan of a prepared statement reads most of the table through an index.
func execMode(args ...any) []any { return append([]any{pgx.QueryExecModeExec}, args...) }

// AgentUsage returns usage per agent and model over the window for the agents f
// selects. When f selects every agent, former agents have rows of their own.
func (r *PostgresInferenceUsageRepository) AgentUsage(ctx context.Context, tenantID string, w usagewindow.Window, f AgentFilter) ([]AgentModelUsage, error) {
	where, args := scopeToAgent(agentTraffic+" AND u.created_at >= $2 AND u.created_at < $3", []any{tenantID, w.Start, w.End}, f)
	rows, err := r.pool.Query(ctx, `
		SELECT u.agent_slug, u.model_id, COALESCE(u.created_at < a.created_at, false) AS former,
		       COALESCE(SUM(prompt_tokens), 0),
		       COALESCE(SUM(completion_tokens), 0),
		       COALESCE(SUM(cache_read_input_tokens), 0),
		       COALESCE(SUM(cache_creation_input_tokens), 0),
		       COALESCE(SUM(total_tokens), 0),
		       COALESCE(SUM(estimated_cost_usd), 0)
		FROM inference_usage u
		LEFT JOIN agent_types a ON a.tenant_id = u.tenant_id AND a.slug = u.agent_slug AND a.deleted_at IS NULL
		WHERE `+where+`
		GROUP BY u.agent_slug, u.model_id, former
		ORDER BY u.agent_slug, u.model_id, former`, execMode(args...)...)
	if err != nil {
		return nil, fmt.Errorf("agent usage: %w", err)
	}
	defer rows.Close()

	var out []AgentModelUsage
	for rows.Next() {
		var u AgentModelUsage
		if err := rows.Scan(&u.AgentSlug, &u.ModelID, &u.Former, &u.PromptTokens, &u.CompletionTokens, &u.CacheReadTokens,
			&u.CacheCreationTokens, &u.TotalTokens, &u.EstimatedCostUSD); err != nil {
			return nil, fmt.Errorf("scan agent usage: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// AgentSpendBuckets returns the previous window's total and each bucket's spend
// as FILTER sums over one scan, which measured faster than GROUP BY. f selects the agents.
func (r *PostgresInferenceUsageRepository) AgentSpendBuckets(ctx context.Context, tenantID string, w usagewindow.Window, f AgentFilter) (float64, []float64, error) {
	n := len(w.Buckets)
	args := []any{tenantID, w.PreviousStart, w.End, w.PreviousEnd}
	cols := []string{"COALESCE(SUM(estimated_cost_usd) FILTER (WHERE u.created_at < $4), 0)"}
	for i := range n {
		args = append(args, w.Buckets[i], w.BucketEnd(i))
		cols = append(cols, fmt.Sprintf("COALESCE(SUM(estimated_cost_usd) FILTER (WHERE u.created_at >= $%d AND u.created_at < $%d), 0)", len(args)-1, len(args)))
	}

	vals := make([]float64, n+1)
	dest := make([]any, n+1)
	for i := range vals {
		dest[i] = &vals[i]
	}
	where, args := scopeToAgent(agentTraffic+" AND u.created_at >= $2 AND u.created_at < $3", args, f)
	row := r.pool.QueryRow(ctx, "SELECT "+strings.Join(cols, ", ")+" FROM inference_usage u WHERE "+where, execMode(args...)...)
	if err := row.Scan(dest...); err != nil {
		return 0, nil, fmt.Errorf("agent spend buckets: %w", err)
	}
	return vals[0], vals[1:], nil
}

// AgentBudgetSpend returns each listed agent's spend since weekStart and since monthStart.
func (r *PostgresInferenceUsageRepository) AgentBudgetSpend(ctx context.Context, tenantID string, slugs []string, weekStart, monthStart time.Time) ([]AgentBudgetSpend, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT u.agent_slug,
		       COALESCE(SUM(estimated_cost_usd) FILTER (WHERE u.created_at >= $3), 0),
		       COALESCE(SUM(estimated_cost_usd) FILTER (WHERE u.created_at >= $4), 0)
		FROM inference_usage u
		WHERE `+agentTraffic+`
		  AND u.agent_slug = ANY($2)
		  AND u.created_at >= LEAST($3::timestamptz, $4::timestamptz)
		  AND NOT `+formerAgentRow+`
		GROUP BY u.agent_slug`, execMode(tenantID, slugs, weekStart, monthStart)...)
	if err != nil {
		return nil, fmt.Errorf("agent budget spend: %w", err)
	}
	defer rows.Close()

	var out []AgentBudgetSpend
	for rows.Next() {
		var b AgentBudgetSpend
		if err := rows.Scan(&b.AgentSlug, &b.Week, &b.Month); err != nil {
			return nil, fmt.Errorf("scan agent budget spend: %w", err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// GetAgentCreatedAt returns when the tenant's present agent with this slug was
// created, and the zero time when there is none.
func (r *PostgresInferenceUsageRepository) GetAgentCreatedAt(ctx context.Context, tenantID, slug string) (time.Time, error) {
	const q = `SELECT created_at FROM agent_types WHERE tenant_id = $1 AND slug = $2 AND deleted_at IS NULL`
	var at time.Time
	if err := r.pool.QueryRow(ctx, q, tenantID, slug).Scan(&at); err != nil && !isNoRows(err) {
		return time.Time{}, fmt.Errorf("get agent created at: %w", err)
	}
	return at, nil
}

// OpenRunStates are the states of a run that has not ended. It names the open ones, so that a state it does not know
// counts as ended. tests/architecture holds it to the states of the agents package, which this one cannot import.
func OpenRunStates() []string {
	return []string{"pending", "starting", "active", "idle", "completing"}
}

// AgentHasRun reports whether runID is a run of the tenant's present agent with
// this slug that has not ended.
func (r *PostgresInferenceUsageRepository) AgentHasRun(ctx context.Context, tenantID, slug, runID string) (bool, error) {
	const q = `
		SELECT EXISTS (
			SELECT 1
			FROM   runs r
			JOIN   agent_types a ON a.id = r.agent_type_id AND a.tenant_id = r.tenant_id
			WHERE  r.id = $1 AND r.tenant_id = $2
			  AND  r.state = ANY($4)
			  AND  a.slug = $3 AND a.deleted_at IS NULL
		)`
	var found bool
	if err := r.pool.QueryRow(ctx, q, runID, tenantID, slug, OpenRunStates()).Scan(&found); err != nil {
		return false, fmt.Errorf("find the agent's run: %w", err)
	}
	return found, nil
}
