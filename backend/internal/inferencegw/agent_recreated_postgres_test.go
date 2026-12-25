package inferencegw

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
)

// insertAgent adds an agent, deleted when deletedAt is set.
func insertAgent(t *testing.T, pool *pgxpool.Pool, tenant, slug string, createdAt time.Time, deletedAt *time.Time) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO agent_types (id, tenant_id, name, slug, created_at, deleted_at) VALUES ($1, $2, $3, $3, $4, $5)`,
		uuid.NewString(), tenant, slug, createdAt, deletedAt); err != nil {
		t.Fatalf("insert agent: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM agent_types WHERE tenant_id = $1`, tenant)
	})
}

// recreated seeds "coder", deleted after it spent 3 and created again half an hour
// ago; "steady", which exists since long and spent 5; and "gone", deleted with a
// spend of 7 and not created again.
func recreated(t *testing.T) (*PostgresInferenceUsageRepository, *pgxpool.Pool, string, time.Time) {
	t.Helper()
	repo, pool, tenant := testUsageRepo(t)
	now := time.Now().UTC()
	old, deleted := now.AddDate(0, -3, 0), now.Add(-40*time.Minute)
	insertAgent(t, pool, tenant, "coder", old, &deleted)
	insertAgent(t, pool, tenant, "coder", now.Add(-30*time.Minute), nil)
	insertAgent(t, pool, tenant, "steady", old, nil)
	insertAgent(t, pool, tenant, "gone", old, &deleted)
	hourAgo := now.Add(-time.Hour)
	insertAgentRows(t, pool, tenant,
		agentRow{slug: "coder", model: "old", delegator: "alice", cost: 3, at: hourAgo},
		agentRow{slug: "steady", cost: 5, at: hourAgo},
		agentRow{slug: "gone", cost: 7, at: hourAgo},
	)
	return repo, pool, tenant, now
}

func TestPostgres_AgentFiguresStartAtTheAgentsCreation(t *testing.T) {
	repo, pool, tenant, now := recreated(t)
	ctx := context.Background()
	svc := newInsights(nil, nil)
	svc.usage = repo

	all, err := svc.Insights(ctx, tenant, usagewindow.Period7d, AgentFilter{All: true}, now.Add(time.Second))
	if err != nil {
		t.Fatalf("Insights: %v", err)
	}
	if len(all.Usage) != 2 || all.Usage[0].AgentSlug != "gone" || all.Usage[1].AgentSlug != "steady" || !near(all.Usage[1].EstimatedCostUSD, 5) {
		t.Errorf("usage = %+v, want gone and steady: the new coder has none", all.Usage)
	}
	if !near(all.TotalCostUSD, 15) {
		t.Errorf("total = %v, want 15: the tenant spent it, whoever has the slug now", all.TotalCostUSD)
	}

	insertAgentRows(t, pool, tenant, agentRow{slug: "coder", model: "new", cost: 1, at: now})
	one, err := svc.Insights(ctx, tenant, usagewindow.Period7d, AgentFilter{Slugs: []string{"coder"}}, now.Add(time.Second))
	if err != nil {
		t.Fatalf("Insights of one agent: %v", err)
	}
	var trend float64
	for _, p := range one.Trend {
		trend += p.CostUSD
	}
	if !near(one.TotalCostUSD, 1) || !near(trend, 1) || len(one.Models) != 1 || one.Models[0].ModelID != "new" {
		t.Errorf("coder = %+v, want its own 1 on its own model", one)
	}

	start := now.AddDate(0, 0, -1)
	spend, err := repo.AgentBudgetSpend(ctx, tenant, []string{"coder", "steady"}, start, start)
	if err != nil || len(spend) != 2 {
		t.Fatalf("AgentBudgetSpend = %+v, %v", spend, err)
	}
	for _, s := range spend {
		if want := map[string]float64{"coder": 1, "steady": 5}[s.AgentSlug]; !near(s.Month, want) {
			t.Errorf("budget spend of %s = %v, want %v", s.AgentSlug, s.Month, want)
		}
	}

	// The callers of Budgets and of Analytics. insertAgentRows names the principal by the slug.
	bySince, err := repo.GetSpendByPrincipalSince(ctx, tenant, start)
	if err != nil {
		t.Fatalf("GetSpendByPrincipalSince: %v", err)
	}
	if !near(bySince["AGENT:agent:example/coder"], 1) || !near(bySince["HUMAN:alice"], 3) {
		t.Errorf("spend by caller = %v, want coder 1, and alice still 3 for what the old one did for her", bySince)
	}
	callers, err := repo.ListPrincipalUsage(ctx, AnalyticsPrincipalsFilter{TenantID: tenant, Days: 7})
	if err != nil {
		t.Fatalf("ListPrincipalUsage: %v", err)
	}
	for _, c := range callers.Data {
		if c.PrincipalID == "agent:example/coder" && !near(c.EstimatedCostUSD, 1) {
			t.Errorf("coder in Analytics = %v, want 1", c.EstimatedCostUSD)
		}
	}
	id := "agent:example/coder"
	detail, err := repo.GetAnalytics(ctx, AnalyticsFilter{TenantID: tenant, PrincipalID: &id, Days: 7, Granularity: "daily"})
	if err != nil || !near(detail.KPIs.EstimatedCostUSD, 1) {
		t.Errorf("coder's page in Analytics = %v, %v; want 1", detail.KPIs.EstimatedCostUSD, err)
	}
}

// The running counter, too, starts at the agent's creation, whether Redis still
// holds the counter of the old agent or the new one is filled from the log.
func TestPostgres_AgentBudgetCounterStartsAtTheAgentsCreation(t *testing.T) {
	repo, pool, tenant := testUsageRepo(t)
	ctx, now := context.Background(), time.Now().UTC()
	id := token.AgentPrincipalID(tenant, "coder")
	spend := func(cost float64, at time.Time) {
		t.Helper()
		if _, err := pool.Exec(ctx, `
			INSERT INTO inference_usage (id, tenant_id, principal_id, principal_type, agent_slug, model_id, status, estimated_cost_usd, created_at)
			VALUES ($1, $2, $3, 'AGENT', 'coder', 'm', 'success', $4, $5)`, uuid.NewString(), tenant, id, cost, at); err != nil {
			t.Fatalf("insert usage: %v", err)
		}
	}
	counter := newBudgetCounter(newMemRedis(), repo)
	svc := newInsights(nil, nil)
	svc.usage, svc.budgetCounter = repo, counter
	svc.policy = &stubEvaluator{budgetCategories: []policy.BudgetCategory{{Source: "grant", ID: "g", ResetCadence: cadenceMonthly, LimitUSD: 3}}}
	monthly := func() float64 {
		t.Helper()
		scopes, _, _ := svc.budgetScopesFor(ctx, principal{TenantID: tenant, PrincipalID: id, PrincipalType: "AGENT"}, "")
		got, err := counter.GetSpends(ctx, scopes)
		if err != nil {
			t.Fatalf("GetSpends: %v", err)
		}
		return got.Principal[cadenceMonthly]
	}

	month := periodStart(cadenceMonthly, now)
	insertAgent(t, pool, tenant, "coder", month.AddDate(0, -2, 0), nil)
	spend(3, now)
	if got := monthly(); !near(got, 3) {
		t.Fatalf("an agent that exists since long = %v, want its 3", got)
	}

	if _, err := pool.Exec(ctx, `UPDATE agent_types SET deleted_at = now() WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	created := now.Add(time.Millisecond)
	insertAgent(t, pool, tenant, "coder", created, nil)
	if got := monthly(); got != 0 {
		t.Errorf("a new agent starts with %v spent, want 0", got)
	}
	spend(1, created.Add(time.Millisecond))
	svc.budgetCounter = newBudgetCounter(newMemRedis(), repo)
	counter = svc.budgetCounter.(*RedisBudgetCounter)
	if got := monthly(); !near(got, 1) {
		t.Errorf("filled from the log = %v, want 1", got)
	}
}

// Only an open run of the present agent counts as its run.
func TestPostgres_AgentHasRun(t *testing.T) {
	repo, pool, tenant, _ := recreated(t)
	ctx := context.Background()
	add := func(slug, state string, present bool) string {
		t.Helper()
		id := uuid.NewString()
		if _, err := pool.Exec(ctx, `
			INSERT INTO runs (id, tenant_id, agent_type_id, state)
			SELECT $1, $2, id, $3 FROM agent_types WHERE tenant_id = $2 AND slug = $4 AND (deleted_at IS NULL) = $5`,
			id, tenant, state, slug, present); err != nil {
			t.Fatalf("insert run: %v", err)
		}
		return id
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM runs WHERE tenant_id = $1`, tenant) })
	open := add("coder", "active", true)
	for _, tc := range []struct {
		name, tenant, run string
		want              bool
	}{
		{"an open run", tenant, open, true},
		{"a run that waits for its instance", tenant, add("coder", "pending", true), true},
		{"a run that starts", tenant, add("coder", "starting", true), true},
		{"a run that waits for a message", tenant, add("coder", "idle", true), true},
		{"a run that closes", tenant, add("coder", "completing", true), true},
		{"a run that completed", tenant, add("coder", "completed", true), false},
		{"a run that failed", tenant, add("coder", "failed", true), false},
		{"a run that reached its budget", tenant, add("coder", "budget_exhausted", true), false},
		{"a run that a person stopped", tenant, add("coder", "terminated", true), false},
		{"a run of another agent", tenant, add("steady", "active", true), false},
		{"a run of the deleted agent of that name", tenant, add("coder", "active", false), false},
		{"another tenant", "other-" + tenant, open, false},
		{"no such run", tenant, uuid.NewString(), false},
	} {
		if got, err := repo.AgentHasRun(ctx, tc.tenant, "coder", tc.run); err != nil || got != tc.want {
			t.Errorf("%s: AgentHasRun = %v, %v; want %v", tc.name, got, err, tc.want)
		}
	}
}
