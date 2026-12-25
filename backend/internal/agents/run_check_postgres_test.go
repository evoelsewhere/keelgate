package agents

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPostgres_RunCheck(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	seed := func(state RunState) string {
		t.Helper()
		run := dedupRun(tenant, at.ID, "trig-1", uuid.NewString())
		run.InitialMessage = "prompt"
		if ins, _, err := r.CreateRun(ctx, run); err != nil || !ins {
			t.Fatalf("CreateRun = %v, %v", ins, err)
		}
		c := storedCheck{RunCheck: RunCheck{Command: "find", TimeoutSeconds: 90}, State: checkWaiting, Message: humanMessagePayload{Content: "prompt"}}
		if err := r.PutRunCheck(ctx, run.ID, c); err != nil {
			t.Fatal(err)
		}
		if _, err := r.pool.Exec(ctx, `UPDATE runs SET state = $2 WHERE id = $1`, run.ID, string(state)); err != nil {
			t.Fatal(err)
		}
		return run.ID
	}
	begin := func(id string) bool {
		t.Helper()
		ok, err := r.BeginRunCheck(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	if _, found, err := r.RunCheck(ctx, uuid.NewString()); err != nil || found {
		t.Errorf("a run without a command: %v, %v", found, err)
	}

	// Work: the message becomes the run's own.
	work := seed(RunStateStarting)
	if c, found, err := r.RunCheck(ctx, work); err != nil || !found || c.Command != "find" || c.TimeoutSeconds != 90 || c.Message.Content != "prompt" {
		t.Fatalf("RunCheck = %+v, %v, %v", c, found, err)
	}
	if !begin(work) || begin(work) {
		t.Error("the command began not once")
	}
	if err := r.EndRunCheck(ctx, work, checkWork, "prompt and output"); err != nil {
		t.Fatal(err)
	}
	if m, err := r.FirstMessage(ctx, work); err != nil || m.Content != "prompt and output" {
		t.Errorf("first message = %+v, %v; want the output with it", m, err)
	}
	if err := r.EndRunCheck(ctx, work, checkFailed, ""); !errors.Is(err, ErrConflict) {
		t.Errorf("a command that ended ended again: %v", err)
	}

	// No work: the run is out of the list, and one event says so in place of the completed one.
	idle := seed(RunStateStarting)
	begin(idle)
	if run, err := r.EndRunWithoutWork(ctx, idle); err != nil || run.State != RunStateCompleted || run.DeletedAt == nil {
		t.Fatalf("EndRunWithoutWork = %+v, %v", run, err)
	}
	if _, err := r.EndRunWithoutWork(ctx, idle); !errors.Is(err, ErrConflict) {
		t.Errorf("a second end: %v, want ErrConflict", err)
	}
	var types []string
	if err := r.pool.QueryRow(ctx, `SELECT array_agg(type) FROM event_outbox WHERE tenant_id = $1 AND envelope->'data'->'entity'->>'id' = $2
		AND type <> 'agents.run.created.v1'`, tenant, idle).Scan(&types); err != nil || !slices.Equal(types, []string{"agents.run.no_work.v1"}) {
		t.Errorf("events = %v, %v", types, err)
	}
	// A person stopped it first.
	if _, err := r.EndRunWithoutWork(ctx, seed(RunStateTerminated)); !errors.Is(err, ErrConflict) {
		t.Errorf("a stopped run: %v, want ErrConflict", err)
	}

	// Only a command that nobody vouches for is stale.
	left, alive := seed(RunStateStarting), seed(RunStateStarting)
	begin(left)
	begin(alive)
	if _, err := r.pool.Exec(ctx, `UPDATE run_checks SET beat_at = now() - interval '10 minutes' WHERE run_id = ANY($1)`, []string{left, alive}); err != nil {
		t.Fatal(err)
	}
	if err := r.BeatRunCheck(ctx, alive); err != nil {
		t.Fatal(err)
	}
	if stale, err := r.StaleRunChecks(ctx, time.Now().Add(-staleCheckAfter)); err != nil || !slices.Contains(stale, left) || slices.Contains(stale, alive) || slices.Contains(stale, work) {
		t.Errorf("stale = %v, %v; want %s", stale, err, left)
	}

	// The row goes when its time is over and its sandbox is gone, and with it the command. Other runs stay.
	exists := func(id string) bool {
		t.Helper()
		var ok bool
		if err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM runs WHERE id = $1)`, id).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if err := r.DropCheckedRuns(ctx, time.Now().Add(-checkedRunKeep)); err != nil || !exists(idle) {
		t.Errorf("a run without work went at once: %v", err)
	}
	if err := r.DropCheckedRuns(ctx, time.Now().Add(time.Minute)); err != nil || exists(idle) || !exists(work) || !exists(left) {
		t.Errorf("after its time: %v; idle there %v, work there %v", err, exists(idle), exists(work))
	}
}
