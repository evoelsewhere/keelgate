package agents

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/cmd/keelgate-agents/migrations"
	"github.com/google/uuid"
)

func dedupRun(tenant, agentID, trigger, delivery string) Run {
	r := Run{ID: uuid.NewString(), TenantID: tenant, AgentTypeID: agentID, CreatedBy: "trigger:" + trigger}
	if trigger != "" {
		r.StartedBy = &StartedByTrigger{TriggerID: trigger, TriggerName: "T", DeliveryID: delivery}
	}
	return r
}

func TestPostgres_StartRunDedupesOnDelivery(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)

	first := dedupRun(tenant, at.ID, "trig-1", "deliv-1")
	if ins, _, err := r.CreateRun(ctx, first); err != nil || !ins {
		t.Fatalf("first CreateRun = %v, %v; want inserted", ins, err)
	}
	if ins, _, err := r.CreateRun(ctx, dedupRun(tenant, at.ID, "trig-1", "deliv-1")); err != nil || ins {
		t.Fatalf("duplicate CreateRun = %v, %v; want not inserted", ins, err)
	}
	got, err := r.GetRunByDelivery(ctx, tenant, "trig-1", "deliv-1", at.ID, 1)
	if err != nil || got.ID != first.ID {
		t.Fatalf("GetRunByDelivery = %v, %v; want %s", got, err, first.ID)
	}

	// A released delivery (failed start) frees the key for a new run.
	if err := r.ReleaseRunDelivery(ctx, first.ID); err != nil {
		t.Fatalf("ReleaseRunDelivery: %v", err)
	}
	if ins, _, err := r.CreateRun(ctx, dedupRun(tenant, at.ID, "trig-1", "deliv-1")); err != nil || !ins {
		t.Errorf("after release = %v, %v; want inserted", ins, err)
	}

	// Another agent of a router, same trigger and delivery: inserts once.
	second := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	for i, want := range []bool{true, false} {
		if ins, _, err := r.CreateRun(ctx, dedupRun(tenant, second.ID, "trig-1", "deliv-1")); err != nil || ins != want {
			t.Errorf("second agent #%d = %v, %v; want %v", i, ins, err, want)
		}
	}
	// Different trigger, same delivery: both insert.
	if ins, _, err := r.CreateRun(ctx, dedupRun(tenant, at.ID, "trig-2", "deliv-1")); err != nil || !ins {
		t.Errorf("other trigger = %v, %v; want inserted", ins, err)
	}
	// No delivery id: both insert.
	for i := range 2 {
		if ins, _, err := r.CreateRun(ctx, dedupRun(tenant, at.ID, "trig-1", "")); err != nil || !ins {
			t.Errorf("no delivery #%d = %v, %v; want inserted", i, ins, err)
		}
	}
	// Same trigger and delivery in another tenant: inserts.
	other := tenant + "-b"
	atB := seedRunAgentType(t, r, other, IdentityModeAutonomous)
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM runs WHERE tenant_id=$1`, other)
		_, _ = r.pool.Exec(ctx, `DELETE FROM agent_types WHERE tenant_id=$1`, other)
	})
	if ins, _, err := r.CreateRun(ctx, dedupRun(other, atB.ID, "trig-1", "deliv-1")); err != nil || !ins {
		t.Errorf("other tenant = %v, %v; want inserted", ins, err)
	}
}

// Only a run that was never queued gives its delivery up, and a start that is still on its way then cannot queue it.
func TestPostgres_DiscardUnqueuedRun(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	create := func(delivery string) string {
		t.Helper()
		run := dedupRun(tenant, at.ID, "trig-1", delivery)
		if ins, _, err := r.CreateRun(ctx, run); err != nil || !ins {
			t.Fatalf("CreateRun = %v, %v; want inserted", ins, err)
		}
		return run.ID
	}
	unqueued, failed, queued := create("cut-short"), create("failed"), create("queued")
	if err := r.MarkRunFailed(ctx, failed); err != nil {
		t.Fatal(err)
	}
	if err := r.QueueRun(ctx, queued, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		id, delivery string
		want         bool
		state        RunState
	}{
		{unqueued, "cut-short", true, RunStateFailed},
		{failed, "failed", true, RunStateFailed},
		{queued, "queued", false, RunStatePending},
	} {
		if got, err := r.DiscardUnqueuedRun(ctx, tt.id); err != nil || got != tt.want {
			t.Errorf("%s: discarded = %v, %v; want %v", tt.delivery, got, err, tt.want)
		}
		if run, err := r.GetRun(ctx, tt.id); err != nil || run.State != tt.state {
			t.Errorf("%s: run = %+v, %v; want %s", tt.delivery, run, err, tt.state)
		}
		if _, err := r.GetRunByDelivery(ctx, tenant, "trig-1", tt.delivery, at.ID, 1); errors.Is(err, ErrNotFound) != tt.want {
			t.Errorf("%s: the run of the delivery: err = %v", tt.delivery, err)
		}
	}
	if err := r.QueueRun(ctx, unqueued, time.Now()); !errors.Is(err, ErrConflict) {
		t.Errorf("QueueRun of a discarded run = %v, want ErrConflict", err)
	}
}

// The migration must apply on a database that already holds duplicate runs for one delivery:
// the oldest run keeps the delivery id, the others lose it, and no run is deleted.
func TestPostgres_RunsUniqueDeliveryMigrationCleansDuplicates(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)

	// Return to the pre-migration shape so duplicates can exist.
	if _, err := r.pool.Exec(ctx, `ALTER TABLE runs DROP CONSTRAINT runs_trigger_delivery_key`); err != nil {
		t.Fatalf("drop constraint: %v", err)
	}
	t.Cleanup(func() {
		// Leave the schema as the migration defines it, whatever the test did.
		_, _ = r.pool.Exec(ctx, `ALTER TABLE runs ADD CONSTRAINT runs_trigger_delivery_key UNIQUE (tenant_id, trigger_id, delivery_id, agent_type_id, attempt)`)
	})

	oldest, newer := uuid.NewString(), uuid.NewString()
	insert := func(id string, age string) {
		t.Helper()
		if _, err := r.pool.Exec(ctx, `
			INSERT INTO runs (id, tenant_id, agent_type_id, state, created_by, created_at, updated_at,
				trigger_id, trigger_name, trigger_kind, delivery_id)
			VALUES ($1,$2,$3,'pending','trigger:trig-1', now() - $4::interval, now(), 'trig-1','T','webhook','deliv-1')`,
			id, tenant, at.ID, age); err != nil {
			t.Fatalf("seed run: %v", err)
		}
	}
	insert(newer, "1 minute")
	insert(oldest, "1 hour")

	body, err := fs.ReadFile(migrations.FS, "20261117021108_runs_unique_delivery.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	up, _, _ := strings.Cut(string(body), "-- +goose Down")
	if _, err := r.pool.Exec(ctx, up); err != nil {
		t.Fatalf("apply migration over duplicates: %v", err)
	}

	var kept, total int
	if err := r.pool.QueryRow(ctx,
		`SELECT count(*) FILTER (WHERE delivery_id='deliv-1'), count(*) FROM runs WHERE tenant_id=$1 AND trigger_id='trig-1'`,
		tenant).Scan(&kept, &total); err != nil {
		t.Fatalf("count: %v", err)
	}
	if kept != 1 || total != 2 {
		t.Fatalf("runs keeping delivery id = %d of %d, want 1 of 2", kept, total)
	}
	got, err := r.GetRunByDelivery(ctx, tenant, "trig-1", "deliv-1", at.ID, 1)
	if err != nil || got.ID != oldest {
		t.Fatalf("GetRunByDelivery = %v, %v; want oldest %s", got, err, oldest)
	}

	// The upgrade that keys runs on the agent too applies over those rows.
	body, err = fs.ReadFile(migrations.FS, "20261223134422_runs_unique_delivery_agent.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	up, _, _ = strings.Cut(string(body), "-- +goose Down")
	if _, err := r.pool.Exec(ctx, up); err != nil {
		t.Fatalf("apply the upgrade over old rows: %v", err)
	}
	second := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	if ins, _, err := r.CreateRun(ctx, dedupRun(tenant, second.ID, "trig-1", "deliv-1")); err != nil || !ins {
		t.Fatalf("second agent after the upgrade = %v, %v; want inserted", ins, err)
	}
	if ins, _, err := r.CreateRun(ctx, dedupRun(tenant, at.ID, "trig-1", "deliv-1")); err != nil || ins {
		t.Fatalf("first agent again = %v, %v; want not inserted", ins, err)
	}
	// Remove the two-agent delivery so the cleanup can restore the schema.
	if _, err := r.pool.Exec(ctx, `DELETE FROM runs WHERE tenant_id=$1`, tenant); err != nil {
		t.Fatalf("clear runs: %v", err)
	}
	if _, err := r.pool.Exec(ctx, `ALTER TABLE runs DROP CONSTRAINT runs_trigger_delivery_key`); err != nil {
		t.Fatalf("drop constraint: %v", err)
	}
}
