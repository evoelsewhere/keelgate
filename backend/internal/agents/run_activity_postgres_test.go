package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
)

// seedEndedRun is a run that took a minute and ended at. code is the last run_error it recorded, after one of another
// code, and empty for none.
func seedEndedRun(t *testing.T, r *PostgresRepository, tenant, agentTypeID, by string, state RunState, at time.Time, code string) string {
	t.Helper()
	ctx := context.Background()
	run := Run{ID: uuid.NewString(), TenantID: tenant, AgentTypeID: agentTypeID, CreatedBy: by}
	if _, _, err := r.CreateRun(ctx, run); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE runs SET state=$1, created_at=$2, started_at=$2, completed_at=$3 WHERE id=$4`,
		string(state), at.Add(-time.Minute), at, run.ID); err != nil {
		t.Fatalf("end run: %v", err)
	}
	if code == "" {
		return run.ID
	}
	for _, c := range []string{events.RunErrorAgentError, code} {
		if _, err := r.AppendRunEvent(ctx, RunEvent{RunID: run.ID, EventType: "run_error", Payload: json.RawMessage(fmt.Sprintf(`{"code":%q}`, c)), CreatedAt: at}); err != nil {
			t.Fatalf("AppendRunEvent: %v", err)
		}
	}
	return run.ID
}

func TestPostgres_RunActivity(t *testing.T) {
	r, tenant := testRunRepo(t)
	a, del, hidden := seedRunAgentType(t, r, tenant, IdentityModeAutonomous), seedRunAgentType(t, r, tenant, IdentityModeDelegated), seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	loc := activityZone(t, "Asia/Ho_Chi_Minh")
	now := time.Date(2026, 12, 20, 15, 0, 0, 0, loc)
	w := usagewindow.For(usagewindow.Period7d, now)
	// Half past midnight there is still the day before in UTC.
	midnight := w.Buckets[3].Add(30 * time.Minute)
	seedEndedRun(t, r, tenant, a.ID, "bob", RunStateCompleted, midnight, "")
	seedEndedRun(t, r, tenant, a.ID, "bob", RunStateFailed, now.Add(-time.Minute), "")
	seedEndedRun(t, r, tenant, a.ID, "bob", RunStateBudgetExhausted, now.Add(-time.Minute), "")
	seedEndedRun(t, r, tenant, del.ID, "alice", RunStateCompleted, now.Add(-time.Minute), "")
	seedEndedRun(t, r, tenant, del.ID, "bob", RunStateCompleted, now.Add(-time.Minute), "")
	seedEndedRun(t, r, tenant, hidden.ID, "bob", RunStateFailed, now.Add(-time.Minute), "")
	seedEndedRun(t, r, tenant, a.ID, "bob", RunStateCompleted, w.PreviousStart.Add(time.Hour), "")
	seedEndedRun(t, r, tenant, a.ID, "bob", RunStateCompleted, w.PreviousEnd.Add(time.Hour), "")

	got, err := r.RunActivity(context.Background(), tenant, RunScope{AgentTypeIDs: []string{a.ID, del.ID}, Vis: RunVisibility{Subject: "alice"}}, w)
	if err != nil {
		t.Fatal(err)
	}
	if want := (RunEnds{Completed: 2, Failed: 1, BudgetExhausted: 1}); got.RunEnds != want {
		t.Errorf("total = %+v, want %+v", got.RunEnds, want)
	}
	if got.Buckets[3].Completed != 1 || got.Buckets[6].Completed != 1 || got.Buckets[6].Failed != 1 {
		t.Errorf("buckets = %+v", got.Buckets)
	}
	if want := (PreviousActivity{RunEnds: RunEnds{Completed: 1}, MedianMs: 60_000}); got.Previous != want {
		t.Errorf("previous = %+v, want %+v", got.Previous, want)
	}
	if len(got.Agents) != 2 || got.Agents[0].Agent.ID != a.ID || got.Agents[0].P95Ms != 60_000 || got.Agents[0].Trend[3] != 1 {
		t.Errorf("agents = %+v", got.Agents)
	}
}

func TestPostgres_RunFailuresAndTheErrorFilterAgree(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	a, hidden := seedRunAgentType(t, r, tenant, IdentityModeAutonomous), seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	now := time.Now().UTC().Truncate(time.Second)
	at := now.Add(-time.Hour)
	want := map[string][]string{
		events.RunErrorOutOfMemory:     {seedEndedRun(t, r, tenant, a.ID, "bob", RunStateFailed, at, events.RunErrorOutOfMemory)},
		events.RunErrorBudgetExhausted: {seedEndedRun(t, r, tenant, a.ID, "bob", RunStateBudgetExhausted, at, "")},
		events.RunErrorUnknown: {
			seedEndedRun(t, r, tenant, a.ID, "bob", RunStateFailed, at, ""),
			seedEndedRun(t, r, tenant, a.ID, "bob", RunStateFailed, at, "something_new"),
		},
	}
	seedEndedRun(t, r, tenant, a.ID, "bob", RunStateCompleted, at, events.RunErrorOutOfMemory)
	seedEndedRun(t, r, tenant, hidden.ID, "bob", RunStateFailed, at, events.RunErrorOutOfMemory)
	seedEndedRun(t, r, tenant, a.ID, "bob", RunStateFailed, now.Add(-48*time.Hour), events.RunErrorOutOfMemory)

	scope := RunScope{AgentTypeIDs: []string{a.ID}, Vis: RunVisibility{SeeAll: true}}
	from := now.Add(-24 * time.Hour)
	got, err := r.RunFailures(ctx, tenant, scope, from, now)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, reason := range got.Reasons {
		counts[reason.Error] = int(reason.Count)
	}
	if !reflect.DeepEqual(counts, map[string]int{events.RunErrorOutOfMemory: 1, events.RunErrorBudgetExhausted: 1, events.RunErrorUnknown: 2}) || got.Total != 4 {
		t.Errorf("failures = %+v", got)
	}
	for code, ids := range want {
		list := walkRepo(t, r, tenant, RunListQuery{Scope: scope, EndedAfter: from, EndedBefore: now, Error: code, Limit: 1})
		slices.Sort(list)
		slices.Sort(ids)
		if !slices.Equal(list, ids) {
			t.Errorf("the list of %s holds %v, want %v", code, list, ids)
		}
	}
}
