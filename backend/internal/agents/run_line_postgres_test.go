package agents

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
)

// The line of queued runs against real SQL; gated on KEELGATE_TEST_DB_URL (see testRunRepo).

// setMaxRuns sets how many runs of the agent may be at work at once.
func setMaxRuns(t *testing.T, r *PostgresRepository, agentTypeID string, n int) {
	t.Helper()
	if _, err := r.pool.Exec(context.Background(), `UPDATE agent_types SET max_concurrent_runs=$1 WHERE id=$2`, n, agentTypeID); err != nil {
		t.Fatal(err)
	}
}

// An agent with one free place gives it to its first run in line. The claim takes no more runs than there are places.
func TestPostgres_AFreePlaceGoesToTheFirstInLine(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	setMaxRuns(t, r, at.ID, 2)
	past := time.Now().UTC().Add(-time.Hour)
	// The one that waits longest was tried last, so it is the last to be due.
	due := past.Add(30 * time.Minute)
	first := queueRun(t, r, tenant, at.ID, past, &due)
	second := queueRun(t, r, tenant, at.ID, past.Add(time.Minute), &past)
	queueRun(t, r, tenant, at.ID, past.Add(2*time.Minute), &past)
	setRunState(t, r, queueRun(t, r, tenant, at.ID, past, &past), RunStateActive, "")

	if got := runIDs(claimOwn(t, r, tenant, time.Now())); !slices.Equal(got, []string{first}) {
		t.Fatalf("claimed %d runs %v, want only the first in line %s", len(got), got, first)
	}
	setRunState(t, r, first, RunStateActive, "")
	if got := claimOwn(t, r, tenant, time.Now()); len(got) != 0 {
		t.Fatalf("claimed %v of an agent at its limit", runIDs(got))
	}
	setRunState(t, r, first, RunStateCompleted, "")
	if got := runIDs(claimOwn(t, r, tenant, time.Now())); !slices.Equal(got, []string{second}) {
		t.Fatalf("claimed %v, want the next in line %s", got, second)
	}
}

// storedWait reads what a run waits for as stored.
func storedWait(t *testing.T, r *PostgresRepository, id string) (wait *RunWait, since *time.Time) {
	t.Helper()
	if err := r.pool.QueryRow(context.Background(), `SELECT wait_for, waiting_since FROM runs WHERE id=$1`, id).Scan(&wait, &since); err != nil {
		t.Fatal(err)
	}
	return wait, since
}

// What a run waits for is kept with its release, dates from when it began to wait for that, and goes once it is placed.
func TestPostgres_AReleaseStoresWhatTheRunWaitsFor(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)
	id := queueRun(t, r, tenant, at.ID, past, &past)
	release := func(wait *RunWait) (*RunWait, *time.Time) {
		t.Helper()
		claimedAt := time.Now()
		if got := claimOwn(t, r, tenant, claimedAt); len(got) != 1 {
			t.Fatalf("claimed %v, want the run", runIDs(got))
		}
		if err := r.ReleaseRunClaim(ctx, id, claimedAt, past, wait); err != nil {
			t.Fatal(err)
		}
		return storedWait(t, r, id)
	}
	if wait, _ := release(nil); wait != nil {
		t.Errorf("wait = %+v, want none for a run that waits for its turn", wait)
	}
	first, since := release(&RunWait{Reason: WaitMemory, Needed: 6, Sandbox: 5, Free: 1})
	if first == nil || *first != (RunWait{Reason: WaitMemory, Needed: 6, Sandbox: 5, Free: 1}) || since == nil {
		t.Fatalf("wait = %+v since %v", first, since)
	}
	if again, sinceThen := release(&RunWait{Reason: WaitMemory, Needed: 6, Sandbox: 5, Free: 3}); again.Free != 3 || !sinceThen.Equal(*since) {
		t.Errorf("wait = %+v since %v, want the new figure and the old time %v", again, sinceThen, since)
	}
	if other, sinceThen := release(&RunWait{Reason: WaitAgentFull}); *other != (RunWait{Reason: WaitAgentFull}) || !sinceThen.After(*since) {
		t.Errorf("wait = %+v since %v, want the other reason from now", other, sinceThen)
	}
	claimedAt := time.Now()
	claimOwn(t, r, tenant, claimedAt)
	if err := r.AssignInstance(ctx, id, claimedAt, "inst-1"); err != nil {
		t.Fatal(err)
	}
	if wait, sinceThen := storedWait(t, r, id); wait != nil || sinceThen != nil {
		t.Errorf("a placed run waits for %+v since %v", wait, sinceThen)
	}
	if err := r.ReleaseFailedStart(ctx, id, claimedAt, past, ""); err != nil {
		t.Fatal(err)
	}
	if wait, _ := storedWait(t, r, id); wait == nil || wait.Reason != WaitRetry {
		t.Errorf("wait after a failed start = %+v, want retry", wait)
	}
}

// waitForMemory stores that a run waits for memory, as an attempt at the given time found it.
func waitForMemory(t *testing.T, r *PostgresRepository, id string, needed int64, at time.Time) {
	t.Helper()
	if _, err := r.pool.Exec(context.Background(), `UPDATE runs SET wait_for=$2, waiting_since=$3, updated_at=$3 WHERE id=$1`,
		id, RunWait{Reason: WaitMemory, Needed: needed, Free: 1}, at); err != nil {
		t.Fatal(err)
	}
}

// Only runs that stand before the run, wait for memory and could take it now are ahead of it.
func TestPostgres_RunsAhead(t *testing.T) {
	r, tenant := testRunRepo(t)
	other := tenant + "-other"
	mine, busy, theirs := seedRunAgentType(t, r, tenant, IdentityModeAutonomous), seedRunAgentType(t, r, tenant, IdentityModeAutonomous), seedRunAgentType(t, r, other, IdentityModeAutonomous)
	now := time.Now().UTC().Truncate(time.Microsecond)
	past := now.Add(-time.Hour)
	add := func(tenant, agent string, minute int) string {
		return queueRun(t, r, tenant, agent, past.Add(time.Duration(minute)*time.Minute), &past)
	}
	second, first := add(other, theirs.ID, 2), add(tenant, mine.ID, 1)
	stale, limited, turn, me, later := add(tenant, mine.ID, 3), add(tenant, busy.ID, 4), add(tenant, mine.ID, 5), add(tenant, mine.ID, 6), add(tenant, mine.ID, 7)
	for _, id := range []string{first, second, limited, me, later} {
		waitForMemory(t, r, id, 6, now)
	}
	waitForMemory(t, r, stale, 6, now.Add(-waitStandsFor-time.Second))
	_ = turn
	setMaxRuns(t, r, busy.ID, 1)
	setRunState(t, r, add(tenant, busy.ID, 0), RunStateActive, "")

	all, err := r.RunsAhead(context.Background(), me)
	if err != nil {
		t.Fatal(err)
	}
	// Other tests share the database.
	got := slices.DeleteFunc(all, func(a runAhead) bool { return a.TenantID != tenant && a.TenantID != other })
	want := []runAhead{
		{ID: first, TenantID: tenant, AgentTypeID: mine.ID, Needed: 6, Free: 1, Since: now},
		{ID: second, TenantID: other, AgentTypeID: theirs.ID, Needed: 6, Free: 1, Since: now},
	}
	if len(got) != 2 || !got[0].Since.Equal(now) {
		t.Fatalf("ahead = %+v, want %+v", got, want)
	}
	for i := range got {
		got[i].Since = now
	}
	if !slices.Equal(got, want) {
		t.Errorf("ahead = %+v, want %+v", got, want)
	}
}

// A tenant reads its own queued runs and agents. Of other tenants it learns only that they hold memory or wait for it.
func TestPostgres_RunLine(t *testing.T) {
	r, tenant := testRunRepo(t)
	other := tenant + "-other"
	mine, theirs := seedRunAgentType(t, r, tenant, IdentityModeAutonomous), seedRunAgentType(t, r, other, IdentityModeAutonomous)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	// Before every run another test has queued.
	past := now.Add(-1000 * time.Hour)
	theirRun := queueRun(t, r, other, theirs.ID, past, &past)
	waitForMemory(t, r, theirRun, 9, now)
	second := queueRun(t, r, tenant, mine.ID, past.Add(2*time.Minute), &past)
	first := queueRun(t, r, tenant, mine.ID, past.Add(time.Minute), &past)
	queueRun(t, r, tenant, mine.ID, past, nil)
	setRunState(t, r, queueRun(t, r, tenant, mine.ID, past, &past), RunStateActive, "")
	waitForMemory(t, r, second, 6, now)
	for i, held := range [][3]string{{tenant, "agent", mine.ID}, {other, "agent", theirs.ID}} {
		if _, err := r.pool.Exec(ctx, `INSERT INTO runtime_instances (id, tenant_id, kind, agent_type_id, addr, state) VALUES ($1, $2, $3, $4, $5, 'bound')`,
			held[0]+"-inst", held[0], held[1], held[2], fmt.Sprintf("10.9.0.%d", i+1)); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM runtime_instances WHERE tenant_id = ANY($1)`, []string{tenant, other})
	})

	l, err := r.RunLine(ctx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.runs) != 2 || l.runs[0].ID != first || l.runs[1].ID != second {
		t.Fatalf("line = %+v, want the two queued runs in line", l.runs)
	}
	if q := l.runs[1]; q.Wait == nil || q.Wait.Needed != 6 || q.AtWork != 1 || q.MaxRuns != mine.MaxConcurrentRuns || !q.WaitingSince.Equal(now) {
		t.Errorf("second = wait %+v, %d of %d at work", q.Wait, q.AtWork, q.MaxRuns)
	}
	if want := []RunAgentRef{{ID: mine.ID, Slug: mine.Slug, Name: mine.Name}}; !slices.Equal(l.holders, want) {
		t.Errorf("holders = %+v, want only the tenant's own %+v", l.holders, want)
	}
	if !l.othersHold || !l.othersWaitFrom.Equal(past) {
		t.Errorf("others hold = %v, wait from %v, want true and %v", l.othersHold, l.othersWaitFrom, past)
	}
	if err := r.SetRunState(ctx, theirRun, RunStatePending, RunStateFailed); err != nil {
		t.Fatal(err)
	}
	if l, err = r.RunLine(ctx, tenant); err != nil || l.othersWaitFrom.Equal(past) {
		t.Errorf("a failed run still waits: %v, %v", l.othersWaitFrom, err)
	}
}
