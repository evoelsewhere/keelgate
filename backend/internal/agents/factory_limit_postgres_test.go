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
		for _, table := range []string{"factories", "factory_limits", "inference_usage"} {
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
	for id, want := range map[string]float64{f.ID: 6, imported: 40, "general": 0} {
		if got, err := store.FactoryMonthCost(ctx, tenant, id); err != nil || got != want {
			t.Errorf("%s cost %v, want %v, %v", id, got, want, err)
		}
	}

	if l, err := store.FactoryLimit(ctx, tenant, f.ID); err != nil || l != nil {
		t.Errorf("limit before = %+v, %v", l, err)
	}
	if err := store.FactoryAtBudget(ctx, tenant, f.ID); err != nil {
		t.Errorf("without a limit = %v", err)
	}
	for _, tc := range []struct {
		usd  float64
		over bool
	}{{6.01, false}, {6, true}, {5, true}, {0, false}} {
		limit := &policy.FactoryLimit{Skills: []string{}, Internet: policy.InternetNone, MonthlyUSD: tc.usd}
		if err := store.SetFactoryLimit(ctx, f, limit, "u"); err != nil {
			t.Fatal(err)
		}
		_, over := errors.AsType[*FactoryBudgetError](store.FactoryAtBudget(ctx, tenant, f.ID))
		if over != tc.over {
			t.Errorf("at a limit of %v = %v, want %v", tc.usd, over, tc.over)
		}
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
