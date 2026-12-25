package agents

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
)

// spendOf records one call of a run, as the gateway does.
func spendOf(t *testing.T, r *PostgresRepository, tenant, runID, status string, cost float64) {
	t.Helper()
	ctx := context.Background()
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO inference_usage (id, tenant_id, principal_id, principal_type, model_id, estimated_cost_usd, status, run_id)
		VALUES ($1, $2, 'p', 'AGENT', 'm', $3, $4, $5)`, uuid.NewString(), tenant, cost, status, runID); err != nil {
		t.Fatalf("insert usage: %v", err)
	}
	t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM inference_usage WHERE run_id=$1`, runID) })
}

// The ids behind a chain's total: every run in scope past any cap, the count of all runs, also after two chains became
// one and after a pull request was linked to its issue.
func TestPostgres_LinkChainRunIDs(t *testing.T) {
	r, tenant := testRunRepo(t)
	_, other := testRunRepo(t)
	ctx := context.Background()
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	del := seedRunAgentType(t, r, tenant, IdentityModeDelegated)
	otherAt := seedRunAgentType(t, r, other, IdentityModeAutonomous)
	issue := linkSource(RunSourceIssue, "atlassian:acme.atlassian.net/KEELGATE-12", true)
	second := linkSource(RunSourceIssue, "atlassian:acme.atlassian.net/KEELGATE-13", true)
	pr := linkSource(RunSourcePullRequest, "github:github.com/o/r#7", true)

	build := startLinked(t, r, tenant, at.ID, issue)
	person := startLinked(t, r, tenant, del.ID, issue)
	review := startLinked(t, r, tenant, at.ID, pr)
	startLinked(t, r, other, otherAt.ID, issue)
	seesAll := RunScope{AgentTypeIDs: []string{at.ID, del.ID}, Vis: RunVisibility{SeeAll: true}}
	bob := RunScope{AgentTypeIDs: []string{at.ID, del.ID}, Vis: RunVisibility{Subject: "bob"}}

	check := func(name string, scope RunScope, wantAll int, want ...string) {
		t.Helper()
		ids, all, err := r.linkChainRunIDs(ctx, tenant, reread(t, r, build.ID).LinkChainID, scope)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		slices.Sort(ids)
		slices.Sort(want)
		if !slices.Equal(ids, want) || all != wantAll {
			t.Errorf("%s: %d of %d runs, want %d of %d", name, len(ids), all, len(want), wantAll)
		}
	}
	check("a delegated run is hidden", bob, 2, build.ID)
	check("all runs", seesAll, 2, build.ID, person.ID)
	check("no agent in scope", RunScope{Vis: RunVisibility{SeeAll: true}}, 2)

	// The issue's run opened the pull request: its review joins the ticket.
	observed := pr
	observed.Origin = RunSourceObserved
	if linkErr, err := r.LinkRunSources(ctx, tenant, build.ID, []RunSource{observed}); err != nil || linkErr != nil {
		t.Fatalf("LinkRunSources: %v, link %v", err, linkErr)
	}
	check("a pull request linked later", seesAll, 3, build.ID, person.ID, review.ID)

	// A run that holds two tickets makes them one.
	a, b := startLinked(t, r, tenant, at.ID, second), startLinked(t, r, tenant, at.ID, second)
	both := startLinked(t, r, tenant, at.ID, issue, second)
	want := []string{build.ID, person.ID, review.ID, a.ID, b.ID, both.ID}
	check("two tickets that became one", seesAll, 6, want...)

	// The figures are those of the run list, estimated and failed calls included.
	spendOf(t, r, tenant, build.ID, "success", 1)
	spendOf(t, r, tenant, build.ID, "canceled", 0.5)
	spendOf(t, r, tenant, a.ID, "provider_error", 0.25)
	usage, err := r.RunUsageTotals(ctx, tenant, want)
	if err != nil {
		t.Fatal(err)
	}
	if sum := usage[build.ID].CostUSD + usage[a.ID].CostUSD; sum != 1.75 {
		t.Errorf("the ticket cost %v, want 1.75", sum)
	}

	if _, err := r.pool.Exec(ctx, `
		INSERT INTO runs (id, tenant_id, agent_type_id, state, created_by, created_at, updated_at, link_chain_id)
		SELECT gen_random_uuid()::text, $1, $2, 'completed', 'trigger:t', now(), now(), $3::uuid FROM generate_series(1, $4)`,
		tenant, at.ID, reread(t, r, build.ID).LinkChainID, maxLinkChainRuns); err != nil {
		t.Fatal(err)
	}
	ids, all, err := r.linkChainRunIDs(ctx, tenant, reread(t, r, build.ID).LinkChainID, seesAll)
	if err != nil || len(ids) != maxLinkChainRuns+6 || all != maxLinkChainRuns+6 {
		t.Errorf("past the cap: %d of %d runs, %v; want %d", len(ids), all, err, maxLinkChainRuns+6)
	}
	if ids, all, err := r.linkChainRunIDs(ctx, other, reread(t, r, build.ID).LinkChainID, seesAll); err != nil || len(ids) != 0 || all != 0 {
		t.Errorf("another tenant read %d of %d runs, %v", len(ids), all, err)
	}
}
