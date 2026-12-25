package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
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
	// The line of other tenants counts it, and the tests share the database.
	t.Cleanup(func() { _, _ = r.pool.Exec(context.Background(), `UPDATE runs SET wait_for=NULL WHERE id=$1`, id) })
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

// lineIDs is the tenant's line.
func lineIDs(t *testing.T, r *PostgresRepository, tenant string) []string {
	t.Helper()
	l, err := r.RunLine(context.Background(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(l.runs))
	for i, run := range l.runs {
		ids[i] = run.ID
	}
	return ids
}

// A moved run is the first of its tenant to be claimed and to take memory. A run of another tenant keeps as many runs before
// it as it had.
func TestPostgres_MoveRunToFront(t *testing.T) {
	r, tenant := testRunRepo(t)
	other := tenant + "-other"
	mine, theirs := seedRunAgentType(t, r, tenant, IdentityModeAutonomous), seedRunAgentType(t, r, other, IdentityModeAutonomous)
	ctx := context.Background()
	now := time.Now().UTC()
	past := now.Add(-2000 * time.Hour)
	add := func(tenant, agent string, minute int) string {
		at := past.Add(time.Duration(minute) * time.Minute)
		id := queueRun(t, r, tenant, agent, at, &at)
		waitForMemory(t, r, id, 6, now)
		return id
	}
	a, b, between, urgent := add(tenant, mine.ID, 1), add(tenant, mine.ID, 2), add(other, theirs.ID, 3), add(tenant, mine.ID, 4)
	aheadOfThem := func() int {
		t.Helper()
		ahead, err := r.RunsAhead(ctx, between)
		if err != nil {
			t.Fatal(err)
		}
		return len(slices.DeleteFunc(ahead, func(x runAhead) bool { return x.TenantID != tenant }))
	}
	if n := aheadOfThem(); n != 2 {
		t.Fatalf("%d runs ahead of the other tenant's, want 2", n)
	}

	if moved, err := r.MoveRunToFront(ctx, tenant, urgent); err != nil || !moved {
		t.Fatalf("moved = %v, %v", moved, err)
	}
	if got, want := lineIDs(t, r, tenant), []string{urgent, a, b}; !slices.Equal(got, want) {
		t.Fatalf("line = %v, want %v", got, want)
	}
	if n := aheadOfThem(); n != 2 {
		t.Errorf("%d runs ahead of the other tenant's after the move, want 2 as before", n)
	}
	setMaxRuns(t, r, mine.ID, 1)
	if got := runIDs(claimOwn(t, r, tenant, now)); !slices.Equal(got, []string{urgent}) {
		t.Errorf("claimed %v, want the moved run %s", got, urgent)
	}
	if moved, err := r.MoveRunToFront(ctx, tenant, urgent); err != nil || moved {
		t.Errorf("a second press moved = %v, %v, want nothing to do", moved, err)
	}
	if _, err := r.MoveRunToFront(ctx, tenant, between); !errors.Is(err, ErrRunNotQueued) {
		t.Errorf("a run of another tenant: %v, want ErrRunNotQueued", err)
	}
	if err := r.SetRunState(ctx, b, RunStatePending, RunStateFailed); err != nil {
		t.Fatal(err)
	}
	if _, err := r.MoveRunToFront(ctx, tenant, b); !errors.Is(err, ErrRunNotQueued) {
		t.Errorf("a failed run: %v, want ErrRunNotQueued", err)
	}
	var moves []string
	for _, e := range recorded(t, r, tenant) {
		if e.Type == events.RunMoved {
			moves = append(moves, e.Run)
		}
	}
	if !slices.Equal(moves, []string{urgent}) {
		t.Errorf("move events = %v, want one for %s", moves, urgent)
	}
}

// Moves at once each count, lose no run and pass nobody too often, while the scheduler claims and releases.
func TestPostgres_MovesAtOnce(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	past := time.Now().UTC().Add(-3000 * time.Hour)
	var ids []string
	for i := range 12 {
		due := past.Add(time.Duration(i) * time.Minute)
		ids = append(ids, queueRun(t, r, tenant, at.ID, due, &due))
	}
	var wg sync.WaitGroup
	for _, id := range ids[10:] {
		wg.Go(func() {
			if moved, err := r.MoveRunToFront(ctx, tenant, id); err != nil || !moved {
				t.Errorf("move %s: %v, %v", id, moved, err)
			}
		})
	}
	wg.Wait()
	got := lineIDs(t, r, tenant)
	if !slices.Equal(got[2:], ids[:10]) || !slices.Contains(got[:2], ids[10]) || !slices.Contains(got[:2], ids[11]) {
		t.Fatalf("line = %v, want the two moved runs first and the others as they were", got)
	}
	for _, id := range ids {
		wg.Go(func() {
			if _, err := r.MoveRunToFront(ctx, tenant, id); err != nil {
				t.Errorf("move %s: %v", id, err)
			}
		})
		wg.Go(func() {
			now := time.Now()
			for _, run := range claimOwn(t, r, tenant, now) {
				if err := r.ReleaseRunClaim(ctx, run.ID, now, past, nil); err != nil {
					t.Errorf("release %s: %v", run.ID, err)
				}
			}
		})
	}
	wg.Wait()
	got = lineIDs(t, r, tenant)
	slices.Sort(got)
	slices.Sort(ids)
	if !slices.Equal(got, ids) {
		t.Errorf("line = %v, want every run once", got)
	}
	var most int
	if err := r.pool.QueryRow(ctx, `SELECT MAX(times_passed) FROM runs WHERE tenant_id=$1`, tenant).Scan(&most); err != nil || most > maxTimesPassed {
		t.Errorf("a run was passed %d times (%v), want at most %d", most, err, maxTimesPassed)
	}
}

// setPause stores a pause of new runs that ends after d, and removes it with the test.
func setPause(t *testing.T, r *PostgresRepository, d time.Duration) {
	t.Helper()
	ctx := context.Background()
	t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM run_pause`) })
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO run_pause (reason, started_at, ends_at) VALUES ('deployment', now() - interval '1 day', now() + make_interval(secs => $1))
		ON CONFLICT (id) DO UPDATE SET ends_at = EXCLUDED.ends_at`, d.Seconds()); err != nil {
		t.Fatal(err)
	}
}

// Nothing is claimed while new runs are paused. A run that a worker holds already still starts, and once the end has
// passed the queue goes on with nobody turning it off.
func TestPostgres_APauseHoldsTheQueue(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)
	held := queueRun(t, r, tenant, at.ID, past, &past)
	claimedAt := time.Now()
	if got := runIDs(claimOwn(t, r, tenant, claimedAt)); !slices.Equal(got, []string{held}) {
		t.Fatalf("claimed %v, want %s", got, held)
	}
	waiting := queueRun(t, r, tenant, at.ID, past, &past)

	setPause(t, r, time.Hour)
	if got := claimOwn(t, r, tenant, time.Now()); len(got) != 0 {
		t.Fatalf("claimed %v during a pause", runIDs(got))
	}
	l, err := r.RunLine(ctx, tenant)
	if err != nil || l.pause == nil || l.pause.Reason != "deployment" || len(l.runs) != 2 || !l.runs[0].Claimed && !l.runs[1].Claimed {
		t.Errorf("line = %+v, %v, want the pause and the run that starts", l, err)
	}
	if err := r.AssignInstance(ctx, held, claimedAt, "inst-1"); err != nil {
		t.Errorf("a run that was starting when the pause began: %v", err)
	}

	setPause(t, r, -time.Second)
	if got := runIDs(claimOwn(t, r, tenant, time.Now())); !slices.Equal(got, []string{waiting}) {
		t.Errorf("claimed %v after the end of the pause, want %s", got, waiting)
	}
	if end, err := r.PauseEnd(ctx); err != nil || time.Since(end) < 0 || time.Since(end) > time.Minute {
		t.Errorf("end of the pause = %v, %v", end, err)
	}
	if l, err = r.RunLine(ctx, tenant); err != nil || l.pause != nil {
		t.Errorf("pause after its end = %+v, %v", l.pause, err)
	}
}
