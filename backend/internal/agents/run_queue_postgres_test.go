package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
)

// The run scheduling queue against real SQL; gated on KEELGATE_TEST_DB_URL (see testRunRepo).

// queueRun writes a pending run with an initial message and sets its queue columns.
func queueRun(t *testing.T, r *PostgresRepository, tenant, agentTypeID string, createdAt time.Time, notBefore *time.Time) string {
	t.Helper()
	ctx := context.Background()
	run := Run{ID: uuid.NewString(), TenantID: tenant, AgentTypeID: agentTypeID, InitialMessage: "do " + createdAt.String()}
	if _, _, err := r.CreateRun(ctx, run); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE runs SET created_at=$1, not_before=$2 WHERE id=$3`, createdAt, notBefore, run.ID); err != nil {
		t.Fatalf("set queue columns: %v", err)
	}
	return run.ID
}

// claimOwn claims runs at now and keeps only this test's tenant, since the queue is shared.
func claimOwn(t *testing.T, r *PostgresRepository, tenant string, now time.Time) []Run {
	t.Helper()
	runs, err := r.ClaimPendingRuns(context.Background(), 1000, now)
	if err != nil {
		t.Fatalf("ClaimPendingRuns: %v", err)
	}
	return slices.DeleteFunc(runs, func(run Run) bool { return run.TenantID != tenant })
}

func runIDs(runs []Run) []string {
	ids := make([]string, len(runs))
	for i, run := range runs {
		ids[i] = run.ID
	}
	return ids
}

func TestPostgres_ClaimPendingRuns(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)
	future := time.Now().UTC().Add(time.Hour)

	older := queueRun(t, r, tenant, at.ID, past, &past)
	newer := queueRun(t, r, tenant, at.ID, past.Add(time.Minute), &past)
	queueRun(t, r, tenant, at.ID, past, &future)
	queueRun(t, r, tenant, at.ID, past, nil)
	active := queueRun(t, r, tenant, at.ID, past, &past)
	if _, err := r.pool.Exec(ctx, `UPDATE runs SET state='active' WHERE id=$1`, active); err != nil {
		t.Fatal(err)
	}

	got := claimOwn(t, r, tenant, time.Now())
	if want := []string{older, newer}; !slices.Equal(runIDs(got), want) {
		t.Fatalf("claimed %v, want %v", runIDs(got), want)
	}
	if got[0].InitialMessage != "do "+past.String() {
		t.Errorf("initial message = %q", got[0].InitialMessage)
	}
	if run, _ := r.GetRun(ctx, older); run.InitialMessage != "" {
		t.Errorf("GetRun read the initial message %q, want only the claim to", run.InitialMessage)
	}
	if again := claimOwn(t, r, tenant, time.Now()); len(again) != 0 {
		t.Errorf("claimed runs twice: %v", runIDs(again))
	}
}

// A released run gets a later not_before, so it goes behind the runs that are already due.
func TestPostgres_ClaimTriesReleasedRunsAfterDueOnes(t *testing.T) {
	r, tenant := testRunRepo(t)
	stuck := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	other := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	const slots = 4
	base := time.Now().UTC().Add(-time.Hour)
	for i := range slots {
		queueRun(t, r, tenant, stuck.ID, base.Add(time.Duration(i)*time.Second), &base)
	}
	due := base.Add(time.Minute)
	fresh := queueRun(t, r, tenant, other.ID, due, &due)

	now := time.Now().UTC()
	for range 2 {
		runs, err := r.ClaimPendingRuns(ctx, slots, now)
		if err != nil {
			t.Fatalf("ClaimPendingRuns: %v", err)
		}
		if slices.Contains(runIDs(runs), fresh) {
			return
		}
		for _, run := range runs {
			if err := r.ReleaseRunClaim(ctx, run.ID, now, now.Add(time.Second), nil); err != nil {
				t.Fatalf("ReleaseRunClaim: %v", err)
			}
		}
		now = now.Add(2 * time.Second)
	}
	t.Errorf("the run of the other agent was not claimed in 2 rounds behind %d runs that cannot start", slots)
}

// Replicas claiming at once never take the same run twice. This guards the claim's row lock (FOR UPDATE).
func TestPostgres_ClaimPendingRunsConcurrent(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	past := time.Now().UTC().Add(-time.Hour)
	want := make([]string, 0, 40)
	for range 40 {
		want = append(want, queueRun(t, r, tenant, at.ID, past, &past))
	}

	var mu sync.Mutex
	var got []string
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for {
				runs, err := r.ClaimPendingRuns(context.Background(), 3, time.Now())
				if err != nil {
					t.Errorf("ClaimPendingRuns: %v", err)
					return
				}
				if len(runs) == 0 {
					return
				}
				runs = slices.DeleteFunc(runs, func(run Run) bool { return run.TenantID != tenant })
				mu.Lock()
				got = append(got, runIDs(runs)...)
				mu.Unlock()
			}
		})
	}
	wg.Wait()

	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("claimed %d runs (%d unique), want each of %d once", len(got), len(slices.Compact(slices.Clone(got))), len(want))
	}
}

func TestPostgres_ReleaseRunClaim(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)
	id := queueRun(t, r, tenant, at.ID, past, &past)

	claimedAt := time.Now()
	if got := claimOwn(t, r, tenant, claimedAt); !slices.Equal(runIDs(got), []string{id}) {
		t.Fatalf("claimed %v, want %s", runIDs(got), id)
	}
	if err := r.AssignInstance(ctx, id, claimedAt, "pool-b"); err != nil {
		t.Fatalf("AssignInstance: %v", err)
	}
	if err := r.ReleaseRunClaim(ctx, id, claimedAt.Add(time.Second), past, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("release with another claim token: err = %v, want ErrConflict", err)
	}
	if err := r.ReleaseRunClaim(ctx, id, claimedAt, time.Now().UTC().Add(time.Hour), nil); err != nil {
		t.Fatalf("ReleaseRunClaim: %v", err)
	}
	run, err := r.GetRun(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if run.State != RunStatePending || run.InstanceID != "" || run.StartedAt != nil {
		t.Fatalf("released run = state %s, instance %q, started %v", run.State, run.InstanceID, run.StartedAt)
	}
	if got := claimOwn(t, r, tenant, time.Now()); len(got) != 0 {
		t.Fatalf("claimed a run before its not_before: %v", runIDs(got))
	}

	claimedAt = time.Now().Add(2 * time.Hour)
	if got := claimOwn(t, r, tenant, claimedAt); !slices.Equal(runIDs(got), []string{id}) {
		t.Fatalf("claimed %v after not_before, want %s", runIDs(got), id)
	}
	if err := r.SetRunState(ctx, id, RunStatePending, RunStateFailed); err != nil {
		t.Fatal(err)
	}
	if err := r.ReleaseRunClaim(ctx, id, claimedAt, past, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("release of a failed run: err = %v, want ErrConflict", err)
	}
}

func TestPostgres_ReclaimStaleRunClaims(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)
	stale := queueRun(t, r, tenant, at.ID, past, &past)
	starting := queueRun(t, r, tenant, at.ID, past, &past)
	claimOwn(t, r, tenant, past)
	if err := r.AssignInstance(ctx, starting, past, "pool-a"); err != nil {
		t.Fatalf("AssignInstance: %v", err)
	}
	fresh := queueRun(t, r, tenant, at.ID, past, &past)
	claimOwn(t, r, tenant, time.Now())

	// The cutoff releases stale claims of every tenant in the shared database, which no other test holds.
	reclaimed, err := r.ReclaimStaleRunClaims(ctx, time.Now().Add(-time.Minute))
	if err != nil {
		t.Fatalf("ReclaimStaleRunClaims: %v", err)
	}
	if !slices.Contains(reclaimed, stale) || slices.Contains(reclaimed, fresh) || slices.Contains(reclaimed, starting) {
		t.Fatalf("reclaimed %v, want %s and not %s or %s", reclaimed, stale, fresh, starting)
	}
	if got := claimOwn(t, r, tenant, time.Now()); !slices.Equal(runIDs(got), []string{stale}) {
		t.Fatalf("claimed %v after reclaim, want %s", runIDs(got), stale)
	}
}

// A new run is claimable only once QueueRun has run.
func TestPostgres_QueueRun(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	run := Run{ID: uuid.NewString(), TenantID: tenant, AgentTypeID: at.ID}
	if _, _, err := r.CreateRun(ctx, run); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if got := claimOwn(t, r, tenant, time.Now()); len(got) != 0 {
		t.Fatalf("claimed an unqueued run: %v", runIDs(got))
	}
	if err := r.QueueRun(ctx, run.ID, time.Now().Add(-time.Second)); err != nil {
		t.Fatalf("QueueRun: %v", err)
	}
	if got := claimOwn(t, r, tenant, time.Now()); !slices.Equal(runIDs(got), []string{run.ID}) {
		t.Fatalf("claimed %v, want %s", runIDs(got), run.ID)
	}
}

// A worker whose claim was reclaimed and taken by another cannot assign the run.
func TestPostgres_AssignInstanceFencedByClaim(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)
	id := queueRun(t, r, tenant, at.ID, past, &past)
	claimOwn(t, r, tenant, past)
	if _, err := r.ReclaimStaleRunClaims(ctx, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	second := time.Now()
	claimOwn(t, r, tenant, second)

	if err := r.AssignInstance(ctx, id, past, "pool-a"); !errors.Is(err, ErrConflict) {
		t.Fatalf("assign under the stale claim: err = %v, want ErrConflict", err)
	}
	if err := r.AssignInstance(ctx, id, second, "pool-a"); err != nil {
		t.Fatalf("assign under the current claim: %v", err)
	}
}

// The reaper fails a run that was recorded and never queued once the stale window passes.
func TestPostgres_ReapStalePendingRun(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	id := queueRun(t, r, tenant, at.ID, time.Now().Add(-time.Hour), nil)
	if _, err := r.pool.Exec(ctx, `UPDATE runs SET updated_at = now() - interval '1 hour' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	reaped, err := r.ReapStaleRuns(ctx, time.Minute, 0, time.Minute)
	if err != nil {
		t.Fatalf("ReapStaleRuns: %v", err)
	}
	run, _ := r.GetRun(ctx, id)
	if !slices.ContainsFunc(reaped, func(x Run) bool { return x.ID == id && x.State == RunStateFailed }) || run.State != RunStateFailed {
		t.Errorf("reaped %v, state %s, want %s failed", reaped, run.State, id)
	}
}

// reapIdleLimit is the idle limit the reaper runs with at its default stale window.
const reapIdleLimit = maxIdleTimeoutSecs*time.Second + 30*time.Minute

// The sweep removes the sandboxes of ended and deleted runs, and of no run that still lives.
func TestPostgres_EndedRunsWithSandbox(t *testing.T) {
	r, tenant := testRunRepo(t)
	other, otherTenant := testRunRepo(t)
	ctx := context.Background()
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	otherAt := seedRunAgentType(t, other, otherTenant, IdentityModeAutonomous)
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM runtime_instances WHERE tenant_id = ANY($1)`, []string{tenant, otherTenant})
	})
	prefix, addr := uuid.NewString(), 0
	sandbox := func(tenantID, runID, state string) {
		addr++
		if _, err := r.pool.Exec(ctx, `INSERT INTO runtime_instances (id, tenant_id, kind, run_id, addr, state) VALUES ($1, $2, 'sandbox', $3, $4, $5)`,
			fmt.Sprintf("%s-%d", prefix, addr), tenantID, runID, fmt.Sprintf("172.30.8.%d", addr), state); err != nil {
			t.Fatal(err)
		}
	}
	mk := func(tenantID, agentTypeID string, state RunState, deleted bool, row string) string {
		id := queueRun(t, r, tenantID, agentTypeID, time.Now(), nil)
		ageRun(t, r, id, state, 0)
		if deleted {
			if _, err := r.pool.Exec(ctx, `UPDATE runs SET deleted_at = now() WHERE id = $1`, id); err != nil {
				t.Fatal(err)
			}
		}
		sandbox(tenantID, id, row)
		return id
	}
	ended := mk(tenant, at.ID, RunStateCompleted, false, "ready")
	failed := mk(tenant, at.ID, RunStateFailed, false, "creating")
	deleted := mk(tenant, at.ID, RunStateTerminated, true, "draining")
	elsewhere := mk(otherTenant, otherAt.ID, RunStateCompleted, false, "ready")
	mk(tenant, at.ID, RunStateIdle, false, "ready")
	mk(tenant, at.ID, RunStateActive, false, "ready")
	mk(tenant, at.ID, RunStateCompleted, false, "lost")
	// A row of another tenant that names a run is not that run's sandbox.
	foreign := queueRun(t, r, tenant, at.ID, time.Now(), nil)
	ageRun(t, r, foreign, RunStateCompleted, 0)
	sandbox(otherTenant, foreign, "ready")

	runs, err := r.EndedRunsWithSandbox(ctx)
	if err != nil {
		t.Fatalf("EndedRunsWithSandbox: %v", err)
	}
	got := runIDs(slices.DeleteFunc(runs, func(run Run) bool { return run.TenantID != tenant && run.TenantID != otherTenant }))
	want := []string{ended, failed, deleted, elsewhere}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("runs = %v, want %v", got, want)
	}
}

// ageRun moves a run into state with its last change age ago.
func ageRun(t *testing.T, r *PostgresRepository, id string, state RunState, age time.Duration) {
	t.Helper()
	if _, err := r.pool.Exec(context.Background(), `UPDATE runs SET state = $2, updated_at = now() - make_interval(secs => $3) WHERE id = $1`,
		id, string(state), age.Seconds()); err != nil {
		t.Fatal(err)
	}
}

// Only a trigger run that finished and that nobody keeps open, and a run that a person stopped, may end early, the longest
// idle first.
func TestPostgres_FinishedRuns(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	mk := func(startedBy *StartedByTrigger, state RunState, idle time.Duration) string {
		run := Run{ID: uuid.NewString(), TenantID: tenant, AgentTypeID: at.ID, InitialMessage: "go", StartedBy: startedBy}
		if _, _, err := r.CreateRun(ctx, run); err != nil {
			t.Fatalf("CreateRun: %v", err)
		}
		ageRun(t, r, run.ID, state, idle)
		return run.ID
	}
	trigger := func(idleSecs int) *StartedByTrigger {
		return &StartedByTrigger{TriggerID: uuid.NewString(), TriggerName: "nightly", TriggerKind: "manual", DeliveryID: uuid.NewString(), IdleTimeoutSecs: idleSecs}
	}
	message := func(runID string, sender *MessageSender) {
		if _, err := r.AppendRunMessage(ctx, RunMessage{RunID: runID, TenantID: tenant, Content: "more", Sender: sender}); err != nil {
			t.Fatal(err)
		}
	}
	newer := mk(trigger(0), RunStateIdle, time.Minute)
	older := mk(trigger(0), RunStateIdle, time.Hour)
	mk(trigger(0), RunStateIdle, time.Second)
	mk(trigger(0), RunStateActive, time.Hour)
	mk(trigger(0), RunStateCompleted, time.Hour)
	ownTimeout := mk(trigger(900), RunStateIdle, 5*time.Minute)
	mk(trigger(900), RunStateIdle, time.Minute)
	mk(nil, RunStateIdle, time.Hour)
	message(mk(trigger(0), RunStateIdle, time.Hour), &MessageSender{ID: "ada", Type: "USER", Name: "Ada"})
	byAgent := mk(trigger(0), RunStateIdle, time.Minute)
	message(byAgent, &MessageSender{ID: "agent:1", Type: "AGENT", Name: "Helper"})
	ageRun(t, r, byAgent, RunStateIdle, 30*time.Second)

	stop := func(runID, reason string, ago time.Duration) string {
		if _, err := r.AppendRunEvent(ctx, RunEvent{RunID: runID, EventType: "turn_stopped",
			Payload: json.RawMessage(`{"reason":"` + reason + `"}`), CreatedAt: time.Now().Add(-ago)}); err != nil {
			t.Fatal(err)
		}
		return runID
	}
	person := &MessageSender{ID: "ada", Type: "USER", Name: "Ada"}
	stopped := stop(mk(nil, RunStateIdle, 2*time.Minute), "user", 2*time.Minute)
	stop(mk(nil, RunStateIdle, 40*time.Second), "user", 40*time.Second)
	stop(mk(trigger(0), RunStateIdle, 40*time.Second), "user", 40*time.Second)
	stoppedTrigger := stop(mk(trigger(900), RunStateIdle, 90*time.Second), "user", 90*time.Second)
	stop(mk(nil, RunStateIdle, time.Hour), "guardrail", time.Hour)
	answered := stop(mk(nil, RunStateIdle, time.Hour), "user", time.Hour)
	message(answered, person)
	ageRun(t, r, answered, RunStateIdle, time.Hour)
	stoppedAgain := mk(nil, RunStateIdle, time.Hour)
	message(stoppedAgain, person)
	if _, err := r.pool.Exec(ctx, `UPDATE run_messages SET created_at = now() - interval '2 hours' WHERE run_id = $1`, stoppedAgain); err != nil {
		t.Fatal(err)
	}
	ageRun(t, r, stop(stoppedAgain, "user", 50*time.Minute), RunStateIdle, 50*time.Minute)

	runs, err := r.FinishedRuns(ctx, time.Now().Add(-finishedRunGrace), time.Now().Add(-stoppedRunGrace), time.Now().Add(-ownTimeoutGrace))
	if err != nil {
		t.Fatal(err)
	}
	runs = slices.DeleteFunc(runs, func(run Run) bool { return run.TenantID != tenant })
	want := []string{older, stoppedAgain, stopped, stoppedTrigger, newer, byAgent, ownTimeout}
	if got := runIDs(runs); !slices.Equal(got, want) {
		t.Errorf("finished = %v, want %v", got, want)
	}
}

// An agent is short of places while due runs wait and its runs at work, the idle ones included, fill its total.
func TestPostgres_AgentsShortOfPlaces(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	past, later := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	agent := func(total int, live []RunState, waits ...*time.Time) string {
		at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
		if _, err := r.pool.Exec(ctx, `UPDATE agent_types SET max_concurrent_runs = $2 WHERE id = $1`, at.ID, total); err != nil {
			t.Fatal(err)
		}
		for _, state := range live {
			ageRun(t, r, queueRun(t, r, tenant, at.ID, past, nil), state, 0)
		}
		for _, due := range waits {
			queueRun(t, r, tenant, at.ID, past, due)
		}
		return at.ID
	}
	full := agent(1, []RunState{RunStateIdle}, &past)
	lowered := agent(1, []RunState{RunStateIdle, RunStateActive, RunStateCompleted}, &past, &past)
	agent(2, []RunState{RunStateActive}, &past)
	agent(1, []RunState{RunStateActive})
	agent(1, []RunState{RunStateIdle}, &later)

	own := func() map[string]agentShortage {
		short, err := r.AgentsShortOfPlaces(ctx)
		if err != nil {
			t.Fatal(err)
		}
		maps.DeleteFunc(short, func(id string, _ agentShortage) bool {
			at, err := r.GetAgentType(ctx, id)
			return err != nil || at.TenantID != tenant
		})
		return short
	}
	if got, want := own(), map[string]agentShortage{full: {Waiting: 1}, lowered: {Waiting: 2, Over: 1}}; !maps.Equal(got, want) {
		t.Errorf("short of places = %v, want %v", got, want)
	}
}

// The runs whose instance is asked for their session: idle for a while, and on an instance.
func TestPostgres_IdleRunsSince(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	mk := func(state RunState, inst string, age time.Duration) string {
		id := queueRun(t, r, tenant, at.ID, time.Now(), nil)
		setRunState(t, r, id, state, inst)
		ageRun(t, r, id, state, age)
		return id
	}
	want := mk(RunStateIdle, "inst-a", time.Hour)
	mk(RunStateIdle, "inst-a", time.Second)
	mk(RunStateIdle, "", time.Hour)
	mk(RunStateActive, "inst-a", time.Hour)
	mk(RunStateCompleted, "inst-a", time.Hour)

	runs, err := r.IdleRunsSince(ctx, time.Now().Add(-lostSessionAfter))
	if err != nil {
		t.Fatal(err)
	}
	runs = slices.DeleteFunc(runs, func(run Run) bool { return run.TenantID != tenant })
	if got := runIDs(runs); !slices.Equal(got, []string{want}) || runs[0].InstanceID != "inst-a" {
		t.Errorf("idle runs = %v, want %s on inst-a", got, want)
	}
}

// The session owns an idle run's timeout. The reaper ends one only past the longest timeout an agent can set.
func TestPostgres_ReapLeavesIdleRunsToTheirSession(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	if _, err := r.pool.Exec(ctx, `UPDATE agent_types SET idle_timeout_secs = 7200 WHERE id = $1`, at.ID); err != nil {
		t.Fatal(err)
	}
	mk := func(age time.Duration) string {
		id := queueRun(t, r, tenant, at.ID, time.Now().Add(-age), nil)
		ageRun(t, r, id, RunStateIdle, age)
		return id
	}
	inside := mk(time.Hour)
	past := mk(reapIdleLimit + time.Minute)

	if _, err := r.ReapStaleRuns(ctx, 30*time.Minute, 15*time.Minute, reapIdleLimit); err != nil {
		t.Fatalf("ReapStaleRuns: %v", err)
	}
	for id, want := range map[string]RunState{inside: RunStateIdle, past: RunStateCompleted} {
		run, err := r.GetRun(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if run.State != want {
			t.Errorf("run %s state = %s, want %s", id, run.State, want)
		}
	}
}

// A queued run waits for its agent's total without a time limit, and starts once another run ends.
func TestPostgres_ReapLeavesQueuedRunsToTheScheduler(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	if _, err := r.pool.Exec(ctx, `UPDATE agent_types SET max_concurrent_runs = 1 WHERE id = $1`, at.ID); err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().Add(-time.Hour)
	running := queueRun(t, r, tenant, at.ID, past, &past)
	ageRun(t, r, running, RunStateActive, 0)
	waiting := queueRun(t, r, tenant, at.ID, past, &past)
	ageRun(t, r, waiting, RunStatePending, time.Hour)

	if _, err := r.ReapStaleRuns(ctx, 30*time.Minute, 15*time.Minute, reapIdleLimit); err != nil {
		t.Fatalf("ReapStaleRuns: %v", err)
	}
	if run, err := r.GetRun(ctx, waiting); err != nil || run.State != RunStatePending {
		t.Fatalf("the run waiting at its agent's total: %+v, %v, want pending", run, err)
	}
	if got := claimOwn(t, r, tenant, time.Now()); len(got) != 0 {
		t.Fatalf("claimed %v while the agent is at its total", runIDs(got))
	}
	ageRun(t, r, running, RunStateCompleted, 0)
	if got := claimOwn(t, r, tenant, time.Now()); !slices.Equal(runIDs(got), []string{waiting}) {
		t.Errorf("claimed %v after the agent's run ended, want %s", runIDs(got), waiting)
	}
}

// An active run is reaped after the silence window; queued and idle runs have their own rules.
func TestPostgres_ReapSilentActiveRun(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	mk := func(state string, age time.Duration) string {
		id := queueRun(t, r, tenant, at.ID, time.Now().Add(-age), nil)
		if _, err := r.pool.Exec(ctx, `UPDATE runs SET state = $2, updated_at = now() - make_interval(secs => $3) WHERE id = $1`, id, state, age.Seconds()); err != nil {
			t.Fatal(err)
		}
		return id
	}
	silent := mk("active", 20*time.Minute)
	streaming := mk("active", 20*time.Minute)
	if _, err := r.AppendRunEvent(ctx, RunEvent{RunID: streaming, EventType: "text", Payload: []byte(`{}`), CreatedAt: time.Now().Add(-5 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	freshActive := mk("active", 5*time.Minute)
	pendingYoung := mk("pending", 20*time.Minute)
	pendingOld := mk("pending", 40*time.Minute)

	if _, err := r.ReapStaleRuns(ctx, 30*time.Minute, 15*time.Minute, reapIdleLimit); err != nil {
		t.Fatalf("ReapStaleRuns: %v", err)
	}
	for id, want := range map[string]RunState{
		silent: RunStateFailed, streaming: RunStateActive, freshActive: RunStateActive,
		pendingYoung: RunStatePending, pendingOld: RunStateFailed,
	} {
		run, err := r.GetRun(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if run.State != want {
			t.Errorf("run %s state = %s, want %s", id, run.State, want)
		}
	}
}

// A run ends with its instance: when the registry holds no row or a lost one, or the caller names it gone.
func TestPostgres_EndRunsWithoutInstance(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	prefix := uuid.NewString()
	t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM runtime_instances WHERE tenant_id = $1`, tenant) })
	for i, state := range []string{"bound", "bound", "draining", "lost"} {
		if _, err := r.pool.Exec(ctx, `INSERT INTO runtime_instances (id, tenant_id, kind, agent_type_id, addr, state) VALUES ($1, $2, 'agent', $3, $4, $5)`,
			fmt.Sprintf("%s-%d", prefix, i), tenant, at.ID, fmt.Sprintf("172.30.7.%d", i+1), state); err != nil {
			t.Fatal(err)
		}
	}
	mk := func(state, instance string) string {
		id := queueRun(t, r, tenant, at.ID, time.Now(), nil)
		if _, err := r.pool.Exec(ctx, `UPDATE runs SET state = $2, instance_id = NULLIF($3, '') WHERE id = $1`, id, state, instance); err != nil {
			t.Fatal(err)
		}
		return id
	}
	want := map[string]RunState{
		mk("active", prefix+"-0"):       RunStateActive,
		mk("active", prefix+"-1"):       RunStateFailed,
		mk("active", prefix+"-2"):       RunStateActive,
		mk("active", prefix+"-3"):       RunStateFailed,
		mk("active", prefix+"-gone"):    RunStateFailed,
		mk("idle", prefix+"-gone"):      RunStateCompleted,
		mk("starting", prefix+"-gone"):  RunStateStarting,
		mk("completed", prefix+"-gone"): RunStateCompleted,
		mk("pending", ""):               RunStatePending,
	}
	ended, err := r.EndRunsWithoutInstance(withFailureCode(ctx, events.RunErrorSubprocessExit), prefix+"-1")
	if err != nil {
		t.Fatalf("EndRunsWithoutInstance: %v", err)
	}
	if n := len(slices.DeleteFunc(ended, func(x Run) bool { return x.TenantID != tenant })); n != 4 {
		t.Errorf("ended %d runs of the tenant, want 4", n)
	}
	for id, state := range want {
		run, err := r.GetRun(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if run.State != state {
			t.Errorf("run on %q: state = %s, want %s", run.InstanceID, run.State, state)
		}
	}
	if again, err := r.EndRunsWithoutInstance(ctx); err != nil || slices.ContainsFunc(again, func(x Run) bool { return x.TenantID == tenant }) {
		t.Errorf("second pass ended %v, %v", again, err)
	}
}

func TestPostgres_RunTraceParent(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	const sampled = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	const unsampled = "00-5bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00"

	ids := map[string]string{}
	for _, tp := range []string{sampled, unsampled, ""} {
		run := Run{ID: uuid.NewString(), TenantID: tenant, AgentTypeID: at.ID, TraceParent: tp}
		if _, _, err := r.CreateRun(ctx, run); err != nil {
			t.Fatalf("CreateRun: %v", err)
		}
		if err := r.QueueRun(ctx, run.ID, time.Now().UTC()); err != nil {
			t.Fatalf("QueueRun: %v", err)
		}
		ids[run.ID] = tp
	}
	claimed := claimOwn(t, r, tenant, time.Now().UTC().Add(time.Second))
	if len(claimed) != len(ids) {
		t.Fatalf("claimed %d runs, want %d", len(claimed), len(ids))
	}
	for _, run := range claimed {
		if run.TraceParent != ids[run.ID] {
			t.Errorf("claimed TraceParent = %q, want %q", run.TraceParent, ids[run.ID])
		}
		got, err := r.GetRun(ctx, run.ID)
		if err != nil {
			t.Fatalf("GetRun: %v", err)
		}
		wantID := ids[run.ID] == sampled
		if (got.TraceID != nil) != wantID || (wantID && *got.TraceID != "4bf92f3577b34da6a3ce929d0e0e4736") {
			t.Errorf("run with traceparent %q: TraceID = %v", ids[run.ID], got.TraceID)
		}
	}
}

// setRunState sets the run's state and instance. An empty instance leaves the run with none.
func setRunState(t *testing.T, r *PostgresRepository, id string, state RunState, inst string) {
	t.Helper()
	if _, err := r.pool.Exec(context.Background(), `UPDATE runs SET state=$2, instance_id=NULLIF($3, '') WHERE id=$1`, id, string(state), inst); err != nil {
		t.Fatal(err)
	}
}

func TestPostgres_AgentRunCounts(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)

	for _, s := range []struct {
		state RunState
		inst  string
	}{
		{RunStatePending, ""}, {RunStatePending, ""},
		{RunStateStarting, "pool-1"}, {RunStateStarting, "pool-1"}, {RunStateStarting, "pool-0"},
		{RunStateActive, "pool-0"}, {RunStateIdle, "pool-1"}, {RunStateCompleting, "pool-0"},
		{RunStateCompleted, "pool-0"}, {RunStateFailed, "pool-1"}, {RunStateTerminated, "pool-0"},
	} {
		setRunState(t, r, queueRun(t, r, tenant, at.ID, past, &past), s.state, s.inst)
	}

	// Another agent's runs do not count.
	otherAgent := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	setRunState(t, r, queueRun(t, r, tenant, otherAgent.ID, past, &past), RunStateStarting, "pool-1")
	setRunState(t, r, queueRun(t, r, tenant, otherAgent.ID, past, &past), RunStateActive, "pool-0")

	counts, err := r.AgentRunCounts(ctx, at.ID)
	if err != nil {
		t.Fatalf("AgentRunCounts: %v", err)
	}
	if want := (AgentRunCounts{Pending: 2, Starting: 3, Active: 3}); counts != want {
		t.Errorf("counts = %+v, want %+v", counts, want)
	}
	starting, err := r.StartingRunsPerInstance(ctx, at.ID, time.Now())
	if err != nil {
		t.Fatalf("StartingRunsPerInstance: %v", err)
	}
	if starting["pool-0"] != 1 || starting["pool-1"] != 2 || len(starting) != 2 {
		t.Errorf("starting per instance = %v, want map[pool-0:1 pool-1:2]", starting)
	}

	// A live run assigned after the cutoff counts as starting; an ended one does not.
	cutoff := time.Now().UTC().Add(-10 * time.Second)
	for _, s := range []struct {
		state RunState
		inst  string
	}{{RunStateActive, "pool-0"}, {RunStateIdle, "pool-2"}, {RunStateCompleted, "pool-2"}} {
		id := queueRun(t, r, tenant, at.ID, past, &past)
		setRunState(t, r, id, s.state, s.inst)
		if _, err := r.pool.Exec(ctx, `UPDATE runs SET started_at=now() WHERE id=$1`, id); err != nil {
			t.Fatal(err)
		}
	}
	starting, err = r.StartingRunsPerInstance(ctx, at.ID, cutoff)
	if err != nil {
		t.Fatalf("StartingRunsPerInstance: %v", err)
	}
	if starting["pool-0"] != 2 || starting["pool-1"] != 2 || starting["pool-2"] != 1 || len(starting) != 3 {
		t.Errorf("starting per instance with recent runs = %v, want map[pool-0:2 pool-1:2 pool-2:1]", starting)
	}
}

// A run beyond the agent's total is not claimed, and is claimed once a live run ends.
func TestPostgres_ClaimHoldsAgentTotal(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)
	if _, err := r.pool.Exec(ctx, `UPDATE agent_types SET max_concurrent_runs=2 WHERE id=$1`, at.ID); err != nil {
		t.Fatal(err)
	}
	idle := queueRun(t, r, tenant, at.ID, past, &past)
	setRunState(t, r, idle, RunStateIdle, "pool-0")
	setRunState(t, r, queueRun(t, r, tenant, at.ID, past, &past), RunStateStarting, "pool-1")
	waiting := queueRun(t, r, tenant, at.ID, past, &past)
	// Another agent at its own total does not hold this agent back, nor this agent it.
	otherAgent := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	otherWaiting := queueRun(t, r, tenant, otherAgent.ID, past.Add(time.Minute), &past)

	if got := claimOwn(t, r, tenant, time.Now()); !slices.Equal(runIDs(got), []string{otherWaiting}) {
		t.Fatalf("claimed %v with the agent at its total, want only the other agent's [%s]", runIDs(got), otherWaiting)
	}
	setRunState(t, r, idle, RunStateCompleted, "pool-0")
	if got := claimOwn(t, r, tenant, time.Now()); !slices.Equal(runIDs(got), []string{waiting}) {
		t.Errorf("claimed %v after a slot freed, want [%s]", runIDs(got), waiting)
	}
}

// The agent lock admits one holder per agent, and another agent's lock does not wait for it.
func TestPostgres_AgentLock(t *testing.T) {
	r, _ := testRunRepo(t)
	ctx := context.Background()
	agent, other := uuid.NewString(), uuid.NewString()

	held, release := make(chan struct{}), make(chan struct{})
	go func() {
		_ = r.WithAgentLock(ctx, agent, func(context.Context) error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held

	if err := r.WithAgentLock(ctx, other, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("lock another agent: %v", err)
	}
	waited := make(chan struct{})
	go func() {
		_ = r.WithAgentLock(ctx, agent, func(context.Context) error { close(waited); return nil })
	}()
	select {
	case <-waited:
		t.Fatal("a second holder took the agent lock while it was held")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	select {
	case <-waited:
	case <-time.After(5 * time.Second):
		t.Fatal("the agent lock was not released")
	}
}

// The scaler's lock is the placement lock: it is refused when placement holds it past the timeout, and
// taken when placement releases it within the wait.
func TestPostgres_WaitWithAgentLockSharesPlacementLock(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()

	held, release := make(chan struct{}), make(chan struct{})
	done := make(chan error)
	go func() {
		done <- r.WithAgentLock(ctx, at.ID, func(context.Context) error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	ran, err := r.WaitWithAgentLock(ctx, at.ID, 100*time.Millisecond, func(context.Context) error { return nil })
	if err != nil || ran {
		t.Errorf("lock held past the timeout: ran %v, err %v; want refused", ran, err)
	}
	time.AfterFunc(200*time.Millisecond, func() { close(release) })
	ran, err = r.WaitWithAgentLock(ctx, at.ID, 5*time.Second, func(context.Context) error { return nil })
	if err != nil || !ran {
		t.Errorf("lock released within the wait: ran %v, err %v; want taken", ran, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	// The wait's timeout is lifted once the lock is held, so fn's statements run under the default.
	var timeout string
	if _, err := r.WaitWithAgentLock(ctx, at.ID, time.Second, func(ctx context.Context) error {
		return r.pool.QueryRow(ctx, `SHOW lock_timeout`).Scan(&timeout)
	}); err != nil {
		t.Fatal(err)
	}
	if timeout != "0" {
		t.Errorf("lock_timeout inside the lock = %q, want the default 0", timeout)
	}
}

// LastRunCompletedAt reads the agent's latest completion, and zero with none. idx_runs_agent_completed exists.
func TestPostgres_LastRunCompletedAt(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	other := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	if got, err := r.LastRunCompletedAt(ctx, at.ID); err != nil || !got.IsZero() {
		t.Fatalf("with no run = %v, %v; want zero", got, err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	for _, c := range []struct {
		agent     string
		completed *time.Time
	}{
		{at.ID, new(now.Add(-time.Hour))},
		{at.ID, new(now.Add(-time.Minute))},
		{at.ID, nil},
		{other.ID, new(now)},
	} {
		id := queueRun(t, r, tenant, c.agent, now.Add(-2*time.Hour), nil)
		if _, err := r.pool.Exec(ctx, `UPDATE runs SET completed_at=$1 WHERE id=$2`, c.completed, id); err != nil {
			t.Fatal(err)
		}
	}
	got, err := r.LastRunCompletedAt(ctx, at.ID)
	if err != nil || !got.Equal(now.Add(-time.Minute)) {
		t.Errorf("LastRunCompletedAt = %v, %v; want %v", got, err, now.Add(-time.Minute))
	}
	var indexed bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE tablename = 'runs' AND indexname = 'idx_runs_agent_completed')`).Scan(&indexed); err != nil || !indexed {
		t.Errorf("idx_runs_agent_completed exists = %v, %v; want true", indexed, err)
	}
}

// A run that ends budget_exhausted stamps completed_at, so it resets the scaler's idle clock.
func TestPostgres_BudgetExhaustedStampsCompletedAt(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	id := queueRun(t, r, tenant, at.ID, time.Now().UTC(), nil)
	setRunState(t, r, id, RunStateActive, "pool-0")
	if err := r.SetRunState(ctx, id, RunStateActive, RunStateBudgetExhausted); err != nil {
		t.Fatal(err)
	}
	got, err := r.LastRunCompletedAt(ctx, at.ID)
	if err != nil || got.IsZero() {
		t.Errorf("LastRunCompletedAt after budget_exhausted = %v, %v; want a time", got, err)
	}
}

func TestPostgres_ReleaseFailedStartCountsTheFailure(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)
	id := queueRun(t, r, tenant, at.ID, past, &past)

	for want := range 3 {
		claimedAt := time.Now()
		got := claimOwn(t, r, tenant, claimedAt)
		if len(got) != 1 || got[0].StartFailures != want || (want > 0 && got[0].StartInstance != "inst-a") {
			t.Fatalf("claimed %+v, want %s with %d failures", got, id, want)
		}
		if err := r.ReleaseFailedStart(ctx, id, claimedAt.Add(time.Second), past, ""); !errors.Is(err, ErrConflict) {
			t.Fatalf("release with another claim token: err = %v, want ErrConflict", err)
		}
		if err := r.ReleaseFailedStart(ctx, id, claimedAt, past, "inst-a"); err != nil {
			t.Fatalf("ReleaseFailedStart: %v", err)
		}
	}
}

func TestPostgres_TouchActiveRunKeepsASilentRunFromTheReaper(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)
	ids := make([]string, 2)
	for i := range ids {
		ids[i] = queueRun(t, r, tenant, at.ID, past, &past)
	}
	claimOwn(t, r, tenant, past)
	for _, id := range ids {
		if err := r.AssignInstance(ctx, id, past, "pool-a"); err != nil {
			t.Fatalf("AssignInstance: %v", err)
		}
		if err := r.SetRunState(ctx, id, RunStateStarting, RunStateActive); err != nil {
			t.Fatal(err)
		}
		if _, err := r.pool.Exec(ctx, `UPDATE runs SET updated_at = $2 WHERE id = $1`, id, past); err != nil {
			t.Fatal(err)
		}
		if _, err := r.pool.Exec(ctx, `UPDATE run_events SET created_at = $2 WHERE run_id = $1`, id, past); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.TouchActiveRun(ctx, ids[0]); err != nil {
		t.Fatalf("TouchActiveRun: %v", err)
	}

	if _, err := r.ReapStaleRuns(ctx, 30*time.Minute, 15*time.Minute, 24*time.Hour); err != nil {
		t.Fatalf("ReapStaleRuns: %v", err)
	}

	for i, want := range []RunState{RunStateActive, RunStateFailed} {
		run, err := r.GetRun(ctx, ids[i])
		if err != nil {
			t.Fatal(err)
		}
		if run.State != want {
			t.Errorf("run %d state = %s, want %s", i, run.State, want)
		}
	}
}

func TestPostgres_EndedRuns(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	var ids, want []string
	for _, state := range AllRunStates() {
		id := queueRun(t, r, tenant, at.ID, time.Now(), nil)
		ageRun(t, r, id, state, 0)
		ids = append(ids, id)
		if state.Terminal() {
			want = append(want, id)
		}
	}
	got, err := r.EndedRuns(context.Background(), append(ids, uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) || len(want) == 0 {
		t.Errorf("ended = %v, want %v", got, want)
	}
}

func TestPostgres_HostInstances(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM runtime_instances WHERE tenant_id = $1`, tenant) })
	add := func(n int, kind, state string) string {
		id := fmt.Sprintf("%s-%d", tenant, n)
		if _, err := r.pool.Exec(ctx, `INSERT INTO runtime_instances (id, tenant_id, kind, addr, state) VALUES ($1, $2, $3, $4, $5)`,
			id, tenant, kind, fmt.Sprintf("172.30.7.%d", n), state); err != nil {
			t.Fatal(err)
		}
		return id
	}
	want := []string{add(1, "agent", "bound"), add(2, "agent", "draining")}
	add(3, "agent", "lost")
	add(4, "pool", "ready")
	add(5, "sandbox", "ready")
	got, err := r.HostInstances(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got = slices.DeleteFunc(got, func(id string) bool { return !strings.HasPrefix(id, tenant) })
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("instances = %v, want %v", got, want)
	}
}
