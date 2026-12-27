package agents

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// The limit of a factory on a real store, with what its runs cost this month and whose cost counts.
func TestPostgres_FactoryLimit(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	store := NewRepositoryImportStore(r.pool)
	t.Cleanup(func() {
		for _, table := range []string{"factories", "factory_limits", "inference_usage", "grades", "eval_trials", "eval_cases"} {
			_, _ = r.pool.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id = $1`, tenant)
		}
	})
	f := Factory{ID: uuid.NewString(), TenantID: tenant, Name: "Support", CreatedAt: time.Now()}
	if err := store.InsertFactory(ctx, f, "u"); err != nil {
		t.Fatal(err)
	}
	imported := uuid.NewString()
	agent := func(slug, factoryID, uid, trialOf string) string {
		t.Helper()
		at := AgentType{ID: uuid.NewString(), TenantID: tenant, Name: slug, Slug: slug, State: AgentTypeStateActive, MaxConcurrentRuns: 1, GrantScopes: []string{}, Connectors: []Connector{}, MCPTools: []string{}, FactoryID: factoryID, ResourceUID: uid, TrialOf: trialOf}
		if uid != "" {
			at.Source = declarative.SourceDeclared
		}
		if err := r.CreateAgentType(ctx, at); err != nil {
			t.Fatal(err)
		}
		return at.ID
	}
	helper := agent("helper", f.ID, "", "")
	costs := func(agentID string, usd float64, at time.Time) {
		t.Helper()
		run := Run{ID: uuid.NewString(), TenantID: tenant, AgentTypeID: agentID}
		if _, _, err := r.CreateRun(ctx, run); err != nil {
			t.Fatal(err)
		}
		if _, err := r.pool.Exec(ctx, `INSERT INTO inference_usage (id, tenant_id, principal_id, principal_type, model_id, status, estimated_cost_usd, run_id, created_at)
			VALUES ($1, $2, 'p', 'AGENT', 'm', 'success', $3, $4, $5)`, uuid.NewString(), tenant, usd, run.ID, at); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	costs(helper, 3, now)
	costs(helper, 2, monthStart)
	costs(helper, 100, monthStart.Add(-time.Second)) // Last month.
	costs(agent("trial-of-helper", "", "", helper), 1, now)
	costs(agent("free", "", "", ""), 50, now)
	costs(agent("builder", f.ID, declarative.RepositoryUID(imported, declarative.KindAgents, "builder"), ""), 40, now) // The import wins.
	costsAre := func(when string, wants map[string]float64) {
		t.Helper()
		for id, want := range wants {
			if got, err := store.FactoryMonthCost(ctx, tenant, id); err != nil || got != want {
				t.Errorf("%s, %s cost %v, want %v, %v", when, id, got, want, err)
			}
		}
	}
	costsAre("by its runs", map[string]float64{f.ID: 6, imported: 40, "general": 0})

	// The calls of a grader name no run, so what they cost is read where it was noted.
	for _, g := range []struct {
		usd *float64
		at  time.Time
	}{{new(0.5), now}, {nil, now}, {new(100.0), monthStart.Add(-time.Second)}} {
		if _, err := r.pool.Exec(ctx, `INSERT INTO grades (id, tenant_id, grader_id, version, run_id, agent_type_id, run_outcome, run_started_at, graded_at, status, cost_usd)
			VALUES ($1, $2, 'g', 'v', $1, $3, 'completed', now(), $4, 'not_applicable', $5)`, uuid.NewString(), tenant, helper, g.at, g.usd); err != nil {
			t.Fatal(err)
		}
	}
	body := CaseBody{Name: "n", Message: "m", CheckCommand: "c", Questions: []CaseQuestion{}}
	c := EvalCase{ID: newEvalID("case"), TenantID: tenant, AgentTypeID: helper, CreatedBy: "u", CaseBody: body}
	trial := EvalTrial{ID: newEvalID("trial"), TenantID: tenant, AgentTypeID: helper, LimitUSD: 5, CreatedBy: "u", Cases: []TrialCase{}}
	if err := errors.Join(r.CreateEvalCase(ctx, c), r.CreateEvalTrial(ctx, trial)); err != nil {
		t.Fatal(err)
	}
	result := EvalResult{ID: newEvalID("result"), TenantID: tenant, TrialID: trial.ID, CaseID: c.ID, Revision: 1, VersionKey: "k", Side: sideBefore, Round: roundBase, RunID: uuid.NewString()}
	if begun, err := r.BeginEvalResult(ctx, result); err != nil || !begun {
		t.Fatalf("begun %t, %v", begun, err)
	}
	// Of the 3 dollars, 2.75 are the run's, whose usage counts already.
	result.State, result.CostUSD, result.questionsUSD = ResultDone, 3, 0.25
	if err := r.EndEvalResult(ctx, result); err != nil {
		t.Fatal(err)
	}
	costsAre("with its grading", map[string]float64{f.ID: 6.75, imported: 40, "general": 0})

	if l, err := store.FactoryLimit(ctx, tenant, f.ID); err != nil || l != nil {
		t.Errorf("limit before = %+v, %v", l, err)
	}
	if err := store.FactoryAtBudget(ctx, tenant, f.ID); err != nil {
		t.Errorf("without a limit = %v", err)
	}
	for _, tc := range []struct {
		usd  float64
		over bool
	}{{6.76, false}, {6.75, true}, {5, true}, {0, false}} {
		limit := &policy.FactoryLimit{Skills: []string{}, Internet: policy.InternetNone, MonthlyUSD: tc.usd}
		if err := store.SetFactoryLimit(ctx, f, limit, "u"); err != nil {
			t.Fatal(err)
		}
		_, over := errors.AsType[*FactoryBudgetError](store.FactoryAtBudget(ctx, tenant, f.ID))
		if over != tc.over {
			t.Errorf("at a limit of %v = %v, want %v", tc.usd, over, tc.over)
		}
	}
	// A cost that was just read is not read again, and one that is older is.
	if err := store.SetFactoryLimit(ctx, f, &policy.FactoryLimit{Internet: policy.InternetAny, MonthlyUSD: 7}, "u"); err != nil {
		t.Fatal(err)
	}
	costs(helper, 1, now)
	if err := store.FactoryAtBudget(ctx, tenant, f.ID); err != nil {
		t.Errorf("a moment after the last read = %v", err)
	}
	store.monthCosts.Store(tenant+"/"+f.ID, monthCost{usd: 6.75, read: now.Add(-monthCostFor)})
	if _, over := errors.AsType[*FactoryBudgetError](store.FactoryAtBudget(ctx, tenant, f.ID)); !over {
		t.Error("the cost is not read again")
	}
	if err := store.SetFactoryLimit(ctx, f, &policy.FactoryLimit{Skills: []string{}, Internet: policy.InternetNone}, "u"); err != nil {
		t.Fatal(err)
	}
	// A list that allows nothing is not one that allows everything.
	l, err := store.FactoryLimit(ctx, tenant, f.ID)
	if err != nil || l == nil || l.Skills == nil || len(l.Skills) != 0 || l.Models != nil || l.Internet != policy.InternetNone {
		t.Errorf("limit = %+v, %v", l, err)
	}
	if other, otherErr := store.FactoryLimit(ctx, "other-"+tenant, f.ID); otherErr != nil || other != nil {
		t.Errorf("another tenant reads %+v, %v", other, otherErr)
	}
	second := f
	second.ID = imported
	if err = store.SetFactoryLimit(ctx, second, &policy.FactoryLimit{Models: []string{"a/b"}, Internet: policy.InternetAny}, "u"); err != nil {
		t.Fatal(err)
	}
	all, err := store.FactoryLimitsOf(ctx, tenant)
	if err != nil || len(all) != 2 || all[imported].Skills != nil || all[f.ID].Models != nil {
		t.Errorf("limits = %+v, %v", all, err)
	}
	if err = store.DeleteFactory(ctx, tenant, f.ID, true); err != nil {
		t.Fatal(err)
	}
	if l, err = store.FactoryLimit(ctx, tenant, f.ID); err != nil || l != nil {
		t.Errorf("the limit of a deleted factory = %+v, %v", l, err)
	}
	if err = store.SetFactoryLimit(ctx, second, nil, "u"); err != nil {
		t.Fatal(err)
	}
	if all, err = store.FactoryLimitsOf(ctx, tenant); err != nil || len(all) != 0 {
		t.Errorf("limits after = %+v, %v", all, err)
	}
}
