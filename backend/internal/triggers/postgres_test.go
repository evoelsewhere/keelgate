package triggers

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// Postgres integration tests for the Triggers repository. They run only when
// KEELGATE_TEST_DB_URL points at a database with the trigger tables migrated
// (e.g. the local docker-compose Postgres after `make migrate-up`); otherwise
// they skip. Each test isolates itself under a random tenant id and cleans up.
//
//	KEELGATE_TEST_DB_URL='postgres://keelgate:keelgate@localhost:5432/keelgate_test?sslmode=disable' \
//	  go test ./internal/triggers/ -run Postgres
func testRepo(t *testing.T) (*postgresRepository, string) {
	t.Helper()
	dsn := os.Getenv("KEELGATE_TEST_DB_URL")
	if dsn == "" {
		t.Skip("set KEELGATE_TEST_DB_URL to run Triggers Postgres integration tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Skipf("database unreachable: %v", err)
	}
	tenant := "test-" + uuid.NewString()
	t.Cleanup(func() {
		// Triggers outlive their source; deliveries have no FK.
		// A claimed fire left behind reads as stranded to the tests of the stale claims, a quarter of an hour later.
		_, _ = pool.Exec(ctx, `DELETE FROM trigger_pending_deliveries WHERE tenant_id=$1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM triggers WHERE tenant_id=$1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM webhook_sources WHERE tenant_id=$1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM trigger_deliveries WHERE tenant_id=$1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM event_outbox WHERE tenant_id=$1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM events WHERE tenant_id=$1`, tenant)
		pool.Close()
	})
	return &postgresRepository{pool: storage.NewPool(pool)}, tenant
}

func seedSource(t *testing.T, r *postgresRepository, tenant string) *WebhookSource {
	t.Helper()
	gid := "grant-" + uuid.NewString()
	s := &WebhookSource{
		ID:               uuid.NewString(),
		TenantID:         tenant,
		Name:             "src-" + uuid.NewString()[:8],
		Provider:         ProviderGitHub,
		PrincipalID:      "trigger-source:x",
		GrantID:          &gid,
		Config:           map[string]any{"k": "v"},
		Enabled:          true,
		SecretCiphertext: "ciphertext",
	}
	if err := r.CreateSource(context.Background(), s); err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	// The stored row, as an edit reads it: a write is refused without its updated_at.
	stored, err := r.GetSource(context.Background(), tenant, s.ID)
	if err != nil {
		t.Fatalf("GetSource: %v", err)
	}
	return stored
}

func TestPostgres_SourceCRUD(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	got, err := r.GetSource(ctx, tenant, s.ID)
	if err != nil {
		t.Fatalf("GetSource: %v", err)
	}
	if got.Name != s.Name || got.SecretCiphertext != "ciphertext" || got.Config["k"] != "v" {
		t.Errorf("round-trip mismatch: %+v", got)
	}

	if _, err := r.GetSource(ctx, "other-tenant", s.ID); err != ErrSourceNotFound {
		t.Errorf("cross-tenant GetSource = %v, want ErrSourceNotFound", err)
	}
	if _, err := r.GetSourceByID(ctx, s.ID); err != nil {
		t.Errorf("GetSourceByID: %v", err)
	}

	list, err := r.ListSources(ctx, tenant)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListSources: %v (n=%d)", err, len(list))
	}

	s.Enabled = false
	s.SecretCiphertext = "rotated"
	if err := r.UpdateSource(ctx, s); err != nil {
		t.Fatalf("UpdateSource: %v", err)
	}
	got, _ = r.GetSource(ctx, tenant, s.ID)
	if got.Enabled || got.SecretCiphertext != "rotated" {
		t.Errorf("update not applied: %+v", got)
	}

	if err := r.DeleteSource(ctx, tenant, s.ID); err != nil {
		t.Fatalf("DeleteSource: %v", err)
	}
	if _, err := r.GetSource(ctx, tenant, s.ID); err != ErrSourceNotFound {
		t.Errorf("after delete GetSource = %v, want ErrSourceNotFound", err)
	}
}

func TestPostgres_SourceNameTaken(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	first := seedSource(t, r, tenant)

	dup := *first
	dup.ID = uuid.NewString()
	if err := r.CreateSource(ctx, &dup); !errors.Is(err, ErrSourceNameTaken) {
		t.Errorf("create with a taken name = %v, want ErrSourceNameTaken", err)
	}

	second := seedSource(t, r, tenant)
	second.Name = first.Name
	if err := r.UpdateSource(ctx, second); !errors.Is(err, ErrSourceNameTaken) {
		t.Errorf("rename to a taken name = %v, want ErrSourceNameTaken", err)
	}
}

func TestPostgres_TriggerCRUD(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	tr := &Trigger{
		ID:             uuid.NewString(),
		TenantID:       tenant,
		Kind:           KindWebhook,
		SourceID:       s.ID,
		Name:           "review",
		AgentTypeID:    "at-1",
		AgentSlug:      "code-reviewer",
		EventType:      "pull_request",
		MatchCondition: map[string][]string{"action": {"opened"}},
		PromptTemplate: "review {{ pr.number }}",
		Enabled:        true,
	}
	admissionDefaults(tr)
	if err := r.CreateTrigger(ctx, tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}

	got, err := r.GetTrigger(ctx, tenant, tr.ID)
	if err != nil {
		t.Fatalf("GetTrigger: %v", err)
	}
	if got.MatchCondition["action"][0] != "opened" {
		t.Errorf("match_condition round-trip failed: %+v", got.MatchCondition)
	}

	byAgent, _ := r.ListTriggers(ctx, tenant, "at-1")
	if len(byAgent) != 1 {
		t.Errorf("ListTriggers by agent = %d, want 1", len(byAgent))
	}
	if none, _ := r.ListTriggers(ctx, tenant, "other"); len(none) != 0 {
		t.Errorf("ListTriggers other agent = %d, want 0", len(none))
	}

	matchable, _ := r.ListMatchableTriggersForSource(ctx, s.ID)
	if len(matchable) != 1 {
		t.Errorf("ListMatchableTriggersForSource = %d, want 1", len(matchable))
	}

	tr.Enabled = false
	if err := r.UpdateTrigger(ctx, asRead(ctx, t, r, tr), true, false); err != nil {
		t.Fatalf("UpdateTrigger: %v", err)
	}
	if got, _ := r.ListMatchableTriggersForSource(ctx, s.ID); len(got) != 0 {
		t.Errorf("a manually disabled trigger must not be matchable")
	}

	// An auto-paused trigger IS matchable: it reaches admission, which records
	// 'paused' against the delivery. Without it, an auto-paused trigger looks
	// exactly like a deleted one in the history.
	if err := r.AutoPause(ctx, tr.ID); err != nil {
		t.Fatalf("AutoPause: %v", err)
	}
	if got, _ := r.ListMatchableTriggersForSource(ctx, s.ID); len(got) != 1 {
		t.Errorf("an auto-paused trigger must stay matchable, got %d", len(got))
	}

	// Re-enabling clears the marker through UpdateTrigger, not only through
	// AutoPause: a re-enabled trigger that kept auto_paused_at would be refused
	// by admission forever while showing as enabled.
	tr.Enabled = true
	tr.AutoPausedAt = nil
	if err := r.UpdateTrigger(ctx, asRead(ctx, t, r, tr), true, false); err != nil {
		t.Fatalf("UpdateTrigger(re-enable): %v", err)
	}
	if got, _ := r.GetTrigger(ctx, tenant, tr.ID); got.AutoPausedAt != nil {
		t.Errorf("re-enable must clear auto_paused_at, got %v", got.AutoPausedAt)
	}

	tr.Enabled = false
	if err := r.UpdateTrigger(ctx, asRead(ctx, t, r, tr), true, false); err != nil {
		t.Fatalf("UpdateTrigger(disable): %v", err)
	}
}

// Deleting a source keeps its triggers with a null source_id, read back as
// source missing and never matched again.
func TestPostgres_DeleteSourceKeepsTriggers(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	tr := &Trigger{
		ID:             uuid.NewString(),
		TenantID:       tenant,
		Kind:           KindWebhook,
		SourceID:       s.ID,
		Name:           "review",
		AgentTypeID:    "at-1",
		AgentSlug:      "code-reviewer",
		EventType:      "pull_request",
		PromptTemplate: "review",
		Enabled:        true,
	}
	admissionDefaults(tr)
	if err := r.CreateTrigger(ctx, tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	if got, _ := r.GetTrigger(ctx, tenant, tr.ID); got.SourceMissing {
		t.Fatal("a trigger with its source must not report source missing")
	}

	if err := r.DeleteSource(ctx, tenant, s.ID); err != nil {
		t.Fatalf("DeleteSource: %v", err)
	}

	var sourceID *string
	if err := r.pool.QueryRow(ctx, `SELECT source_id FROM triggers WHERE id=$1`, tr.ID).Scan(&sourceID); err != nil {
		t.Fatalf("trigger should survive its source: %v", err)
	}
	if sourceID != nil {
		t.Errorf("source_id = %q, want NULL", *sourceID)
	}
	got, err := r.GetTrigger(ctx, tenant, tr.ID)
	if err != nil {
		t.Fatalf("GetTrigger: %v", err)
	}
	if got.SourceID != "" || !got.SourceMissing {
		t.Errorf("got source_id %q, source_missing %v; want empty and true", got.SourceID, got.SourceMissing)
	}
	listed, err := r.ListTriggers(ctx, tenant, "")
	if err != nil || len(listed) != 1 || !listed[0].SourceMissing {
		t.Errorf("ListTriggers = %+v, %v; want the one trigger, source missing", listed, err)
	}
	if matchable, _ := r.ListMatchableTriggersForSource(ctx, s.ID); len(matchable) != 0 {
		t.Errorf("a sourceless trigger must not match, got %d", len(matchable))
	}
}

// TestPostgres_ScheduledAndManualTriggerCRUD exercises the scheduled/manual
// creation path directly against Postgres: no webhook_sources row (source_id
// is NULL), a trigger-owned principal_id, and — for scheduled — kind_config
// carrying the cron schedule. This is the path createScheduledTrigger and
// createManualTrigger exercise in service.go.
func TestPostgres_ScheduledAndManualTriggerCRUD(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM triggers WHERE tenant_id=$1`, tenant)
	})

	scheduled := &Trigger{
		ID:             uuid.NewString(),
		TenantID:       tenant,
		Kind:           KindScheduled,
		Name:           "daily-digest",
		AgentTypeID:    "at-1",
		AgentSlug:      "digest-bot",
		PromptTemplate: "Summarize {{ var.date }}",
		ScheduleConfig: &ScheduleConfig{CronExpression: "0 9 * * *", Timezone: "UTC"},
		PrincipalID:    "trigger:" + uuid.NewString(),
		Enabled:        true,
	}
	admissionDefaults(scheduled)
	if err := r.CreateTrigger(ctx, scheduled); err != nil {
		t.Fatalf("CreateTrigger (scheduled): %v", err)
	}
	got, err := r.GetTrigger(ctx, tenant, scheduled.ID)
	if err != nil {
		t.Fatalf("GetTrigger (scheduled): %v", err)
	}
	if got.SourceID != "" {
		t.Errorf("scheduled trigger SourceID = %q, want empty", got.SourceID)
	}
	if got.PrincipalID != scheduled.PrincipalID {
		t.Errorf("PrincipalID = %q, want %q", got.PrincipalID, scheduled.PrincipalID)
	}
	if got.ScheduleConfig == nil || got.ScheduleConfig.CronExpression != "0 9 * * *" {
		t.Errorf("ScheduleConfig round-trip failed: %+v", got.ScheduleConfig)
	}

	manual := &Trigger{
		ID:             uuid.NewString(),
		TenantID:       tenant,
		Kind:           KindManual,
		Name:           "on-demand",
		AgentTypeID:    "at-1",
		AgentSlug:      "digest-bot",
		PromptTemplate: "Process {{ var.input }}",
		PrincipalID:    "trigger:" + uuid.NewString(),
		Enabled:        true,
	}
	admissionDefaults(manual)
	if err := r.CreateTrigger(ctx, manual); err != nil {
		t.Fatalf("CreateTrigger (manual): %v", err)
	}
	if _, err := r.GetTrigger(ctx, tenant, manual.ID); err != nil {
		t.Fatalf("GetTrigger (manual): %v", err)
	}

	// A manual fire's delivery has no source_id and no scheduled_at, only
	// trigger_id + fired_by.
	triggerID := manual.ID
	d := &Delivery{
		ID:        uuid.NewString(),
		TenantID:  tenant,
		TriggerID: &triggerID,
		Kind:      KindManual,
		Status:    StatusVerified,
		FiredBy:   "human:someone",
	}
	inserted, err := r.InsertDelivery(ctx, d)
	if err != nil {
		t.Fatalf("InsertDelivery (manual): %v", err)
	}
	if !inserted {
		t.Error("manual delivery should insert (no dedup key)")
	}
}

func TestPostgres_DeliveryDedupAndOutcome(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	d := &Delivery{ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, ProviderDeliveryID: "gh-1", EventType: "pull_request", Status: StatusVerified}
	inserted, err := r.InsertDelivery(ctx, d)
	if err != nil || !inserted {
		t.Fatalf("first insert: inserted=%v err=%v", inserted, err)
	}

	// Same provider delivery id on the same source → deduped.
	dup := &Delivery{ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, ProviderDeliveryID: "gh-1", Status: StatusVerified}
	if inserted, _ := r.InsertDelivery(ctx, dup); inserted {
		t.Error("redelivery of the same provider id must be deduped")
	}

	// Empty provider delivery id is outside the partial unique index → never deduped.
	for range 2 {
		e := &Delivery{ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, ProviderDeliveryID: "", Status: StatusVerified}
		if inserted, _ := r.InsertDelivery(ctx, e); !inserted {
			t.Error("empty-provider-id deliveries must always insert")
		}
	}

	run := "run-1"
	if err := r.UpdateDeliveryOutcome(ctx, d.ID, StatusDispatched, &s.ID, &run, nil); err != nil {
		t.Fatalf("UpdateDeliveryOutcome: %v", err)
	}

	list, _, err := r.ListDeliveries(ctx, tenant, DeliveryFilter{SourceID: s.ID, Limit: 10})
	if err != nil {
		t.Fatalf("ListDeliveries: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("expected 3 deliveries, got %d", len(list))
	}
	var found bool
	for _, dd := range list {
		if dd.ID == d.ID {
			found = true
			if dd.Status != StatusDispatched || dd.RunID == nil || *dd.RunID != "run-1" {
				t.Errorf("outcome not persisted: %+v", dd)
			}
		}
	}
	if !found {
		t.Error("dispatched delivery missing from list")
	}
}

// A row naming the delivery it descends from is lineage, not an original
// arrival: the unique index must let it in, and the original must still resolve
// to one row afterwards.
func TestPostgres_DeliveryLineage(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	original := &Delivery{
		ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, Kind: KindWebhook,
		ProviderDeliveryID: "gh-lineage-1", EventType: "pull_request",
		Status: StatusVerified, Payload: []byte(`{"a":1}`), PayloadBytes: 7,
	}
	if inserted, err := r.InsertDelivery(ctx, original); err != nil || !inserted {
		t.Fatalf("insert original: inserted=%v err=%v", inserted, err)
	}

	// Two lineage rows carrying the same provider delivery id: a recorded
	// duplicate and an operator-requested replay. Both must insert.
	for _, status := range []string{StatusDuplicate, StatusVerified} {
		lineage := &Delivery{
			ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, Kind: KindWebhook,
			ProviderDeliveryID: original.ProviderDeliveryID, Status: status,
			RedeliveryOf: &original.ID,
		}
		inserted, err := r.InsertDelivery(ctx, lineage)
		if err != nil || !inserted {
			t.Fatalf("insert lineage (%s): inserted=%v err=%v", status, inserted, err)
		}
	}

	// A second ORIGINAL is still refused: that guarantee is unchanged.
	repeat := &Delivery{
		ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID,
		ProviderDeliveryID: original.ProviderDeliveryID, Status: StatusVerified,
	}
	if inserted, _ := r.InsertDelivery(ctx, repeat); inserted {
		t.Error("a second original for the same provider delivery id must be deduped")
	}

	// The provider id resolves to the one original, not to a lineage row.
	got, err := r.GetDeliveryByProviderID(ctx, s.ID, original.ProviderDeliveryID)
	if err != nil {
		t.Fatalf("GetDeliveryByProviderID: %v", err)
	}
	if got.ID != original.ID {
		t.Errorf("resolved %s, want the original %s", got.ID, original.ID)
	}

	byID, err := r.GetDelivery(ctx, tenant, original.ID)
	if err != nil || byID.PayloadBytes != 7 || string(byID.Payload) != `{"a":1}` {
		t.Errorf("GetDelivery = %+v, err = %v", byID, err)
	}
	if _, err := r.GetDelivery(ctx, "someone-else", original.ID); !errors.Is(err, ErrDeliveryNotFound) {
		t.Errorf("cross-tenant GetDelivery = %v, want ErrDeliveryNotFound", err)
	}
}

// An arrival-level status survives a later run outcome: what a duplicate IS does
// not change because a trigger with dedupe off acted on it.
func TestPostgres_UpdateDeliveryOutcome_PreservesArrivalStatus(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	d := &Delivery{
		ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, Kind: KindWebhook,
		ProviderDeliveryID: "gh-dup-status", Status: StatusDuplicate,
	}
	if _, err := r.InsertDelivery(ctx, d); err != nil {
		t.Fatalf("InsertDelivery: %v", err)
	}
	run := "run-9"
	if err := r.UpdateDeliveryOutcome(ctx, d.ID, StatusDispatched, nil, &run, nil); err != nil {
		t.Fatalf("UpdateDeliveryOutcome: %v", err)
	}
	got, err := r.GetDelivery(ctx, tenant, d.ID)
	if err != nil {
		t.Fatalf("GetDelivery: %v", err)
	}
	if got.Status != StatusDuplicate {
		t.Errorf("status = %q, want it to stay %q", got.Status, StatusDuplicate)
	}
	if got.RunID == nil || *got.RunID != run {
		t.Errorf("run id = %v, want it recorded alongside the arrival status", got.RunID)
	}
}

// Retention: absence of a row is meaningful and must survive the round trip,
// and the upsert must be an upsert rather than a duplicate-key failure.
func TestPostgres_Retention(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM trigger_retention_settings WHERE tenant_id = $1`, tenant)
	})

	if _, configured, err := r.GetRetention(ctx, tenant); err != nil || configured {
		t.Fatalf("unset retention: configured=%v err=%v, want not configured", configured, err)
	}

	if err := r.SetRetention(ctx, tenant, 7); err != nil {
		t.Fatalf("SetRetention: %v", err)
	}
	if err := r.SetRetention(ctx, tenant, 14); err != nil {
		t.Fatalf("SetRetention(upsert): %v", err)
	}
	days, configured, err := r.GetRetention(ctx, tenant)
	if err != nil || !configured || days != 14 {
		t.Errorf("GetRetention = (%d, %v, %v), want (14, true, nil)", days, configured, err)
	}
}

// The catalog's observed half reads distinct non-empty event types for one
// source, and no other source's.
func TestPostgres_ObservedEventTypes(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	other := seedSource(t, r, tenant)

	seed := []struct {
		source, event, providerID string
	}{
		{s.ID, "pull_request", "gh-o-1"},
		{s.ID, "pull_request", "gh-o-2"}, // distinct, not counted twice
		{s.ID, "release", "gh-o-3"},
		{s.ID, "", "gh-o-4"}, // empty is not a catalog entry
		{other.ID, "issues", "gh-o-5"},
	}
	for _, sd := range seed {
		if _, err := r.InsertDelivery(ctx, &Delivery{
			ID: uuid.NewString(), TenantID: tenant, SourceID: sd.source, Kind: KindWebhook,
			ProviderDeliveryID: sd.providerID, EventType: sd.event, Status: StatusSkipped,
		}); err != nil {
			t.Fatalf("InsertDelivery: %v", err)
		}
	}

	got, err := r.ObservedEventTypes(ctx, s.ID)
	if err != nil {
		t.Fatalf("ObservedEventTypes: %v", err)
	}
	if len(got) != 2 || got[0] != "pull_request" || got[1] != "release" {
		t.Errorf("observed = %v, want [pull_request release]", got)
	}
}

// PendingStats answers depth and staleness in one round trip: it is polled on
// the metrics collection interval, and three queries per scrape is a cost the
// thing being measured did not have.
func TestPostgres_PendingStats(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	tr := seedPendingTrigger(t, r, tenant, s.ID, "stats", defaultMaxParallel)

	before, err := r.PendingStats(ctx)
	if err != nil {
		t.Fatalf("PendingStats: %v", err)
	}

	for range 2 {
		if err := r.EnqueuePending(ctx, newPending(tenant, tr.ID)); err != nil {
			t.Fatalf("EnqueuePending: %v", err)
		}
	}

	after, err := r.PendingStats(ctx)
	if err != nil {
		t.Fatalf("PendingStats: %v", err)
	}
	if after.Waiting-before.Waiting != 2 {
		t.Errorf("waiting delta = %d, want 2", after.Waiting-before.Waiting)
	}
	if after.OldestUnclaimedAge <= 0 {
		t.Error("a queue with waiting rows must report a non-zero oldest age")
	}

	if _, err := r.ClaimPending(ctx, 1); err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	claimed, err := r.PendingStats(ctx)
	if err != nil {
		t.Fatalf("PendingStats after claim: %v", err)
	}
	if claimed.Claimed-before.Claimed != 1 {
		t.Errorf("claimed delta = %d, want 1: in-flight work is not backlog", claimed.Claimed-before.Claimed)
	}
}

// The captured trigger name round-trips on both the delivery and its fan-out,
// and survives the trigger being deleted — which a join could not do, and is the
// entire reason it is stored rather than looked up.
func TestPostgres_TriggerNameSurvivesDeletion(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	tr := seedPendingTrigger(t, r, tenant, s.ID, "PR reviewer", defaultMaxParallel)

	d := &Delivery{
		ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, Kind: KindWebhook,
		ProviderDeliveryID: "gh-name-1", TriggerID: &tr.ID, TriggerName: tr.Name,
		EventType: "pull_request", Status: StatusDispatched,
	}
	if _, err := r.InsertDelivery(ctx, d); err != nil {
		t.Fatalf("InsertDelivery: %v", err)
	}
	if err := r.InsertDeliveryRun(ctx, &DeliveryRun{
		ID: uuid.NewString(), TenantID: tenant, DeliveryID: d.ID,
		TriggerID: tr.ID, TriggerName: tr.Name, Status: RunStatusDispatched,
	}); err != nil {
		t.Fatalf("InsertDeliveryRun: %v", err)
	}

	// Delete the trigger. The delivery has no FK to it precisely so history
	// survives; the name has to survive with it.
	if err := r.DeleteTrigger(ctx, tenant, tr.ID); err != nil {
		t.Fatalf("DeleteTrigger: %v", err)
	}

	got, err := r.GetDelivery(ctx, tenant, d.ID)
	if err != nil {
		t.Fatalf("GetDelivery: %v", err)
	}
	if got.TriggerName != "PR reviewer" {
		t.Errorf("delivery trigger_name = %q, want it to survive the deletion", got.TriggerName)
	}

	runs, err := r.ListDeliveryRunsForDeliveries(ctx, tenant, []string{d.ID})
	if err != nil {
		t.Fatalf("ListDeliveryRunsForDeliveries: %v", err)
	}
	if len(runs[d.ID]) != 1 || runs[d.ID][0].TriggerName != "PR reviewer" {
		t.Errorf("fan-out = %+v, want the captured name", runs[d.ID])
	}
}

// A row written without a name (the trigger could not be read) stores NULL and
// reads back empty, rather than an empty string masquerading as a name.
func TestPostgres_DeliveryRunWithoutTriggerName(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	d := &Delivery{
		ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, Kind: KindWebhook,
		ProviderDeliveryID: "gh-noname-1", Status: StatusFailed,
	}
	if _, err := r.InsertDelivery(ctx, d); err != nil {
		t.Fatalf("InsertDelivery: %v", err)
	}
	if err := r.InsertDeliveryRun(ctx, &DeliveryRun{
		ID: uuid.NewString(), TenantID: tenant, DeliveryID: d.ID,
		TriggerID: "gone", Status: RunStatusDropped,
	}); err != nil {
		t.Fatalf("InsertDeliveryRun: %v", err)
	}

	runs, err := r.ListDeliveryRunsForDeliveries(ctx, tenant, []string{d.ID})
	if err != nil {
		t.Fatalf("ListDeliveryRunsForDeliveries: %v", err)
	}
	if len(runs[d.ID]) != 1 || runs[d.ID][0].TriggerName != "" {
		t.Errorf("fan-out = %+v, want an empty name", runs[d.ID])
	}
}

// admissionDefaults stamps the admission settings the service writes at create.
//
// The repository stores what it is given and no longer substitutes defaults, so
// a row built by hand in a test has to carry the same values a real create
// would, or it fails the column check constraints.
func admissionDefaults(t *Trigger) *Trigger {
	t.MaxParallel = defaultMaxParallel
	t.MaxQueueDepth = defaultMaxQueueDepth
	t.TimeoutSeconds = defaultTimeoutSeconds
	t.Overflow = DefaultOverflowForKind(t.Kind)
	return t
}

// seedPendingTrigger stores an enabled trigger to hang pending rows off.
func seedPendingTrigger(t *testing.T, r *postgresRepository, tenant, sourceID, name string, maxParallel int16) *Trigger {
	t.Helper()
	tr := &Trigger{
		ID: uuid.NewString(), TenantID: tenant, Kind: KindWebhook, SourceID: sourceID,
		Name: name, AgentTypeID: "at-1", AgentSlug: "a", PromptTemplate: "p",
		Enabled: true,
	}
	admissionDefaults(tr)
	tr.MaxParallel = maxParallel
	if err := r.CreateTrigger(context.Background(), tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	t.Cleanup(func() {
		_, _ = r.pool.Exec(context.Background(), `DELETE FROM trigger_pending_deliveries WHERE trigger_id = $1`, tr.ID)
	})
	return tr
}

// newPending is the minimal queue row; everything else about a pending
// delivery is context the queue never reads.
func newPending(tenant, triggerID string) *PendingDelivery {
	return &PendingDelivery{ID: uuid.NewString(), TenantID: tenant, TriggerID: triggerID, DeliveryID: uuid.NewString()}
}

// The row a dead worker left behind: claimed, never dispatched, never released.
// Nothing else in the system will ever give that fire a dispatch.
func TestPostgres_ReclaimStalePending(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 4)

	p := newPending(tenant, tr.ID)
	if err := r.EnqueuePending(ctx, p); err != nil {
		t.Fatalf("EnqueuePending: %v", err)
	}
	claimed, err := r.ClaimPending(ctx, 10)
	if err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	if len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1", len(claimed))
	}
	// While claimed, it is invisible to the claim path — this is the strand.
	if again, _ := r.ClaimPending(ctx, 10); len(again) != 0 {
		t.Fatal("a claimed row must not be re-claimable")
	}

	// A fresh claim is left alone: reclaiming a live dispatch would run the
	// same fire twice.
	if reclaimed, err := r.ReclaimStalePending(ctx, StaleClaimWindow); err != nil || len(reclaimed) != 0 {
		t.Fatalf("reclaimed %v (%v), want a fresh claim untouched", reclaimed, err)
	}

	backdateClaim(t, r, p.ID, StaleClaimWindow+time.Minute)

	reclaimed, err := r.ReclaimStalePending(ctx, StaleClaimWindow)
	if err != nil {
		t.Fatalf("ReclaimStalePending: %v", err)
	}
	if len(reclaimed) != 1 || reclaimed[0] != p.ID {
		t.Fatalf("reclaimed = %v, want [%s]", reclaimed, p.ID)
	}

	// And it is claimable again, which is the whole point: the fire finally runs.
	after, err := r.ClaimPending(ctx, 10)
	if err != nil {
		t.Fatalf("ClaimPending after reclaim: %v", err)
	}
	if len(after) != 1 || after[0].ID != p.ID {
		t.Errorf("re-claimed = %+v, want the reclaimed fire", after)
	}
}

// A stranded claim must not permanently cost its trigger a parallel slot, in
// either place the ceiling is evaluated.
func TestPostgres_StrandedClaimReleasesItsSlot(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 1)

	stranded := newPending(tenant, tr.ID)
	if err := r.EnqueuePending(ctx, stranded); err != nil {
		t.Fatalf("EnqueuePending: %v", err)
	}
	if claimed, _ := r.ClaimPending(ctx, 10); len(claimed) != 1 {
		t.Fatalf("claimed %d, want 1", len(claimed))
	}

	if n, err := r.InFlightCount(ctx, tr.ID); err != nil || n != 1 {
		t.Fatalf("in-flight with a fresh claim = %d (%v), want 1", n, err)
	}

	// A second fire cannot be claimed: the ceiling is 1 and the claim holds it.
	next := newPending(tenant, tr.ID)
	if err := r.EnqueuePending(ctx, next); err != nil {
		t.Fatalf("EnqueuePending: %v", err)
	}
	if claimed, _ := r.ClaimPending(ctx, 10); len(claimed) != 0 {
		t.Fatal("the ceiling should hold while the claim is live")
	}

	backdateClaim(t, r, stranded.ID, StaleClaimWindow+time.Minute)

	if n, err := r.InFlightCount(ctx, tr.ID); err != nil || n != 0 {
		t.Errorf("in-flight with a stranded claim = %d (%v), want 0", n, err)
	}
	// The claim path agrees: the slot is free again even before the reaper runs.
	claimed, err := r.ClaimPending(ctx, 10)
	if err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	if len(claimed) != 1 || claimed[0].ID != next.ID {
		t.Errorf("claimed = %+v, want the waiting fire to get the freed slot", claimed)
	}
}

// seedRun stores an agent type and a run in the given state, so the ceiling
// queries have a real row to join against. The runs table is owned by
// keelgate-agents; the triggers repository reads it, so the test writes it the same
// way — directly, with the FK the schema demands.
func seedRun(t *testing.T, r *postgresRepository, tenant, state string) string {
	t.Helper()
	ctx := context.Background()
	agentTypeID := uuid.NewString()
	runID := uuid.NewString()
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO agent_types (id, tenant_id, name, slug) VALUES ($1, $2, 'ceiling', $3)
	`, agentTypeID, tenant, "ceiling-"+agentTypeID[:8]); err != nil {
		t.Fatalf("insert agent type: %v", err)
	}
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO runs (id, tenant_id, agent_type_id, state) VALUES ($1, $2, $3, $4)
	`, runID, tenant, agentTypeID, state); err != nil {
		t.Fatalf("insert run: %v", err)
	}
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM runs WHERE id = $1`, runID)
		_, _ = r.pool.Exec(ctx, `DELETE FROM agent_types WHERE id = $1`, agentTypeID)
	})
	return runID
}

// An idle run does not hold a parallel slot.
//
// A trigger-started run has nobody on the other end to send it the next message,
// so 'idle' is where it stops, not a pause on the way to somewhere else. Counting
// it as in flight until the 30-minute reaper collects it throttles a healthy
// frequent trigger to zero and then evicts real work at the backlog ceiling — the
// exact failure the ceiling exists to prevent. The complement is asserted in the
// same test, because "idle is settled" is only correct if 'active' still isn't:
// a fix that freed every slot would pass the first half alone.
func TestPostgres_IdleRunDoesNotHoldAParallelSlot(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 1)
	runID := seedRun(t, r, tenant, "active")

	d := &Delivery{ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, ProviderDeliveryID: "gh-idle-1", Status: StatusVerified}
	if _, err := r.InsertDelivery(ctx, d); err != nil {
		t.Fatalf("InsertDelivery: %v", err)
	}
	dr := &DeliveryRun{
		ID: uuid.NewString(), TenantID: tenant, DeliveryID: d.ID,
		TriggerID: tr.ID, RunID: &runID, Status: RunStatusDispatched,
	}
	if err := r.InsertDeliveryRun(ctx, dr); err != nil {
		t.Fatalf("InsertDeliveryRun: %v", err)
	}

	waiting := newPending(tenant, tr.ID)
	if err := r.EnqueuePending(ctx, waiting); err != nil {
		t.Fatalf("EnqueuePending: %v", err)
	}

	// The complement first: an active run holds the only slot, in both places
	// the ceiling is evaluated.
	if n, err := r.InFlightCount(ctx, tr.ID); err != nil || n != 1 {
		t.Fatalf("in-flight with an active run = %d (%v), want 1", n, err)
	}
	if claimed, err := r.ClaimPending(ctx, 10); err != nil || len(claimed) != 0 {
		t.Fatalf("ClaimPending = %v (%v), want nothing claimed while the slot is held", claimed, err)
	}

	if _, err := r.pool.Exec(ctx, `UPDATE runs SET state = 'idle' WHERE id = $1`, runID); err != nil {
		t.Fatalf("set run idle: %v", err)
	}

	if n, err := r.InFlightCount(ctx, tr.ID); err != nil || n != 0 {
		t.Errorf("in-flight with an idle run = %d (%v), want 0", n, err)
	}
	claimed, err := r.ClaimPending(ctx, 10)
	if err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	if len(claimed) != 1 || claimed[0].ID != waiting.ID {
		t.Errorf("claimed = %+v, want the waiting fire to take the freed slot", claimed)
	}
}

// seedStarted records a dispatched outcome of the trigger for the run, age old.
func seedStarted(t *testing.T, r *postgresRepository, tenant, sourceID, triggerID, runID string, age time.Duration) {
	t.Helper()
	ctx := context.Background()
	d := &Delivery{ID: uuid.NewString(), TenantID: tenant, SourceID: sourceID, ProviderDeliveryID: uuid.NewString(), Status: StatusVerified}
	if _, err := r.InsertDelivery(ctx, d); err != nil {
		t.Fatalf("InsertDelivery: %v", err)
	}
	dr := &DeliveryRun{
		ID: uuid.NewString(), TenantID: tenant, DeliveryID: d.ID,
		TriggerID: triggerID, RunID: &runID, Status: RunStatusDispatched,
	}
	if err := r.InsertDeliveryRun(ctx, dr); err != nil {
		t.Fatalf("InsertDeliveryRun: %v", err)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE trigger_delivery_runs SET created_at = now() - make_interval(secs => $2) WHERE id = $1`, dr.ID, age.Seconds()); err != nil {
		t.Fatalf("backdate outcome: %v", err)
	}
}

// fillSlots takes n of the trigger's slots with running runs and returns them.
func fillSlots(t *testing.T, r *postgresRepository, tenant, sourceID, triggerID string, n int) []string {
	t.Helper()
	var runs []string
	for range n {
		runID := seedRun(t, r, tenant, "active")
		seedStarted(t, r, tenant, sourceID, triggerID, runID, time.Minute)
		runs = append(runs, runID)
	}
	return runs
}

// Replace and a full backlog drop a fire only when no slot is free for it: the
// worker polls each second, so two fires in one second both find the first one
// waiting although it starts next.
func TestPostgres_OverflowLeavesWhatAFreeSlotTakes(t *testing.T) {
	for _, tc := range []struct {
		name        string
		maxParallel int16
		taken       int
		want        []int // the fires that wait at the end, of 1, 2 and 3
	}{
		{"one free slot", 1, 0, []int{1, 3}},
		{"two free slots", 3, 1, []int{1, 2, 3}},
		{"no free slot", 1, 1, []int{3}},
	} {
		for name, admit := range map[string]func(r *postgresRepository, p *PendingDelivery) error{
			"replace": func(r *postgresRepository, p *PendingDelivery) error {
				_, err := r.SupersedeAndEnqueue(context.Background(), p)
				return err
			},
			"wait with a backlog of one": func(r *postgresRepository, p *PendingDelivery) error {
				if _, err := r.TrimPending(context.Background(), p.TriggerID, 1); err != nil {
					return err
				}
				return r.EnqueuePending(context.Background(), p)
			},
		} {
			t.Run(tc.name+", "+name, func(t *testing.T) {
				r, tenant := testRepo(t)
				ctx := context.Background()
				s := seedSource(t, r, tenant)
				tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", tc.maxParallel)
				fillSlots(t, r, tenant, s.ID, tr.ID, tc.taken)
				var fires []string
				for range 3 {
					p := newPending(tenant, tr.ID)
					if err := admit(r, p); err != nil {
						t.Fatalf("admit: %v", err)
					}
					fires = append(fires, p.ID)
				}

				rows, err := r.pool.Query(ctx, `SELECT id FROM trigger_pending_deliveries WHERE trigger_id = $1 ORDER BY enqueued_at`, tr.ID)
				if err != nil {
					t.Fatalf("read the queue: %v", err)
				}
				ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
				if err != nil {
					t.Fatalf("read the queue: %v", err)
				}
				var got []int
				for _, id := range ids {
					got = append(got, slices.Index(fires, id)+1)
				}
				if !slices.Equal(got, tc.want) {
					t.Errorf("waiting fires = %v, want %v", got, tc.want)
				}
			})
		}
	}
}

// A run that has not settled holds its slot however old it is. Only a start
// whose run row is gone gives its slot back after an hour.
func TestPostgres_LongRunKeepsItsSlot(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state string // "" for a run row that is gone
		age   time.Duration
		want  int
	}{
		{"active for a day", "active", 24 * time.Hour, 1},
		{"waiting for a machine for hours", "pending", 5 * time.Hour, 1},
		{"settled", "completed", 2 * time.Hour, 0},
		{"gone, just started", "", time.Minute, 1},
		{"gone, started long ago", "", 2 * time.Hour, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, tenant := testRepo(t)
			ctx := context.Background()
			s := seedSource(t, r, tenant)
			tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 1)
			runID := uuid.NewString()
			if tc.state != "" {
				runID = seedRun(t, r, tenant, tc.state)
			}
			seedStarted(t, r, tenant, s.ID, tr.ID, runID, tc.age)
			if err := r.EnqueuePending(ctx, newPending(tenant, tr.ID)); err != nil {
				t.Fatalf("EnqueuePending: %v", err)
			}

			if n, err := r.InFlightCount(ctx, tr.ID); err != nil || n != tc.want {
				t.Errorf("in-flight = %d (%v), want %d", n, err, tc.want)
			}
			if claimed, err := r.ClaimPending(ctx, 10); err != nil || len(claimed) != 1-tc.want {
				t.Errorf("claimed %d (%v), want %d", len(claimed), err, 1-tc.want)
			}
		})
	}
}

// pending_count answers "how many fires are waiting", and waiting means
// unclaimed: a claimed row is mid-dispatch.
func TestPostgres_TriggerPendingCount(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 4)
	other := seedPendingTrigger(t, r, tenant, s.ID, "pending", 4)

	got, err := r.GetTrigger(ctx, tenant, tr.ID)
	if err != nil {
		t.Fatalf("GetTrigger: %v", err)
	}
	if got.PendingCount != 0 {
		t.Errorf("idle pending_count = %d, want 0", got.PendingCount)
	}

	for range 3 {
		if err := r.EnqueuePending(ctx, newPending(tenant, tr.ID)); err != nil {
			t.Fatalf("EnqueuePending: %v", err)
		}
	}
	// Another trigger's backlog must not leak into this one's count.
	if err := r.EnqueuePending(ctx, newPending(tenant, other.ID)); err != nil {
		t.Fatalf("EnqueuePending: %v", err)
	}

	got, err = r.GetTrigger(ctx, tenant, tr.ID)
	if err != nil {
		t.Fatalf("GetTrigger: %v", err)
	}
	if got.PendingCount != 3 {
		t.Errorf("pending_count = %d, want 3", got.PendingCount)
	}

	// The list query shares the projection, so it has to agree.
	listed, err := r.ListTriggers(ctx, tenant, "")
	if err != nil {
		t.Fatalf("ListTriggers: %v", err)
	}
	for _, lt := range listed {
		want := map[string]int{tr.ID: 3, other.ID: 1}[lt.ID]
		if lt.PendingCount != want {
			t.Errorf("listed %s pending_count = %d, want %d", lt.ID, lt.PendingCount, want)
		}
	}

	if _, err := r.ClaimPending(ctx, 1); err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	got, err = r.GetTrigger(ctx, tenant, tr.ID)
	if err != nil {
		t.Fatalf("GetTrigger: %v", err)
	}
	if got.PendingCount != 2 {
		t.Errorf("pending_count = %d after one claim, want 2 still waiting", got.PendingCount)
	}
}

// The purge honours the tenant's own window when they have one and the platform
// default when they do not, and takes only the payload: every other column
// survives, because the retention promise is about third-party payload data, not
// about erasing history.
func TestPostgres_PurgePayloads(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM trigger_retention_settings WHERE tenant_id = $1`, tenant)
	})

	insert := func(providerID string, ageDays int) string {
		id := uuid.NewString()
		if _, err := r.InsertDelivery(ctx, &Delivery{
			ID: id, TenantID: tenant, SourceID: s.ID, Kind: KindWebhook,
			ProviderDeliveryID: providerID, Status: StatusDispatched,
			Payload: []byte(`{"a":1}`), PayloadBytes: 7,
		}); err != nil {
			t.Fatalf("InsertDelivery: %v", err)
		}
		if _, err := r.pool.Exec(ctx,
			`UPDATE trigger_deliveries SET received_at = now() - make_interval(days => $2) WHERE id = $1`,
			id, ageDays); err != nil {
			t.Fatalf("backdate delivery: %v", err)
		}
		return id
	}

	old := insert("gh-purge-old", 40)
	recent := insert("gh-purge-recent", 2)

	if _, err := r.PurgePayloads(ctx, DefaultPayloadRetentionDays); err != nil {
		t.Fatalf("PurgePayloads: %v", err)
	}

	purged, err := r.GetDelivery(ctx, tenant, old)
	if err != nil {
		t.Fatalf("GetDelivery(old): %v", err)
	}
	if purged.Payload != nil || !purged.PayloadPurged {
		t.Errorf("old delivery = payload %v purged %v, want the body gone and flagged", purged.Payload, purged.PayloadPurged)
	}
	if purged.Status != StatusDispatched || purged.ProviderDeliveryID != "gh-purge-old" {
		t.Error("the purge must take the payload only, leaving the history intact")
	}
	kept, err := r.GetDelivery(ctx, tenant, recent)
	if err != nil {
		t.Fatalf("GetDelivery(recent): %v", err)
	}
	if kept.Payload == nil {
		t.Error("a delivery inside the window must keep its payload")
	}

	// A tenant that shortens its window brings the recent one into scope.
	if err := r.SetRetention(ctx, tenant, 1); err != nil {
		t.Fatalf("SetRetention: %v", err)
	}
	if _, err := r.PurgePayloads(ctx, DefaultPayloadRetentionDays); err != nil {
		t.Fatalf("PurgePayloads: %v", err)
	}
	kept, err = r.GetDelivery(ctx, tenant, recent)
	if err != nil {
		t.Fatalf("GetDelivery(recent): %v", err)
	}
	if kept.Payload != nil {
		t.Error("a shortened tenant window must apply to payloads already stored")
	}
}

// backdateClaim ages a row's claim to stand in for a worker that died holding it.
func backdateClaim(t *testing.T, r *postgresRepository, pendingID string, by time.Duration) {
	t.Helper()
	_, err := r.pool.Exec(context.Background(), `
		UPDATE trigger_pending_deliveries
		SET    claimed_at = now() - make_interval(secs => $2)
		WHERE  id = $1
	`, pendingID, by.Seconds())
	if err != nil {
		t.Fatalf("backdate claim: %v", err)
	}
}

func TestPostgres_DeliveryRuns(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	d := &Delivery{ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, ProviderDeliveryID: "gh-runs-1", Status: StatusVerified}
	if _, err := r.InsertDelivery(ctx, d); err != nil {
		t.Fatalf("InsertDelivery: %v", err)
	}

	run := "run-ok"
	failMsg := "start run: boom"
	ok := &DeliveryRun{ID: uuid.NewString(), TenantID: tenant, DeliveryID: d.ID, TriggerID: "trig-a", RunID: &run, Status: RunStatusDispatched}
	bad := &DeliveryRun{ID: uuid.NewString(), TenantID: tenant, DeliveryID: d.ID, TriggerID: "trig-b", Status: RunStatusFailed, Error: &failMsg}
	if err := r.InsertDeliveryRun(ctx, ok); err != nil {
		t.Fatalf("InsertDeliveryRun(ok): %v", err)
	}
	if err := r.InsertDeliveryRun(ctx, bad); err != nil {
		t.Fatalf("InsertDeliveryRun(bad): %v", err)
	}

	byDelivery, err := r.ListDeliveryRunsForDeliveries(ctx, tenant, []string{d.ID})
	if err != nil {
		t.Fatalf("ListDeliveryRunsForDeliveries: %v", err)
	}
	runs := byDelivery[d.ID]
	if len(runs) != 2 {
		t.Fatalf("expected 2 runs for delivery, got %d", len(runs))
	}
	var sawOK, sawFailed bool
	for _, dr := range runs {
		switch dr.TriggerID {
		case "trig-a":
			sawOK = true
			if dr.Status != RunStatusDispatched || dr.RunID == nil || *dr.RunID != "run-ok" || dr.Error != nil {
				t.Errorf("dispatched run not persisted correctly: %+v", dr)
			}
		case "trig-b":
			sawFailed = true
			if dr.Status != RunStatusFailed || dr.RunID != nil || dr.Error == nil {
				t.Errorf("failed run not persisted correctly: %+v", dr)
			}
		}
	}
	if !sawOK || !sawFailed {
		t.Error("both dispatched and failed run records expected")
	}

	// Tenant scoping: another tenant sees nothing for this delivery id.
	if other, _ := r.ListDeliveryRunsForDeliveries(ctx, "test-"+uuid.NewString(), []string{d.ID}); len(other) != 0 {
		t.Error("delivery runs must be tenant-scoped")
	}

	// FK cascade: deleting the delivery removes its run records.
	if _, err := r.pool.Exec(ctx, `DELETE FROM trigger_deliveries WHERE id=$1`, d.ID); err != nil {
		t.Fatalf("delete delivery: %v", err)
	}
	if after, _ := r.ListDeliveryRunsForDeliveries(ctx, tenant, []string{d.ID}); len(after) != 0 {
		t.Error("deleting a delivery must cascade-delete its run records")
	}
}

// ─── Findings from the pre-merge security and correctness review ─────────────

// A batch is claimed in one statement and dispatched serially, each row up to
// its trigger's own timeout. Without a re-stamp the last row of a batch carries
// a claim stamped before the first row's dispatch began, which can be far past
// the reaper's window while the work is still live — and another replica would
// take it back and start the same fire twice.
func TestPostgres_TouchPendingClaimResetsTheStaleWindow(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 4)

	p := newPending(tenant, tr.ID)
	if err := r.EnqueuePending(ctx, p); err != nil {
		t.Fatalf("EnqueuePending: %v", err)
	}
	if claimed, err := r.ClaimPending(ctx, 10); err != nil || len(claimed) != 1 {
		t.Fatalf("ClaimPending = %v, %v", claimed, err)
	}
	backdateClaim(t, r, p.ID, StaleClaimWindow+time.Minute)

	if err := r.TouchPendingClaims(ctx, []string{p.ID}); err != nil {
		t.Fatalf("TouchPendingClaim: %v", err)
	}
	reclaimed, err := r.ReclaimStalePending(ctx, StaleClaimWindow)
	if err != nil {
		t.Fatalf("ReclaimStalePending: %v", err)
	}
	if len(reclaimed) != 0 {
		t.Errorf("reclaimed %v, want the re-stamped claim treated as live work", reclaimed)
	}
}

// Draining a trigger must leave a row a worker is dispatching right now: two
// outcomes for one fire is a delivery history that contradicts itself.
func TestPostgres_DrainPendingLeavesClaimedRows(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 4)

	waiting := newPending(tenant, tr.ID)
	claimed := newPending(tenant, tr.ID)
	for _, p := range []*PendingDelivery{claimed, waiting} {
		if err := r.EnqueuePending(ctx, p); err != nil {
			t.Fatalf("EnqueuePending: %v", err)
		}
	}
	if got, err := r.ClaimPending(ctx, 1); err != nil || len(got) != 1 || got[0].ID != claimed.ID {
		t.Fatalf("ClaimPending = %v, %v; want the oldest row claimed", got, err)
	}

	drained, err := r.DrainPending(ctx, tr.ID)
	if err != nil {
		t.Fatalf("DrainPending: %v", err)
	}
	if len(drained) != 1 || drained[0].ID != waiting.ID {
		t.Fatalf("drained = %+v, want only the waiting row", drained)
	}
}

// A fire admitted between a disable committing and its drain running is
// claimable by nobody and reapable by nobody. This is what collects it.
func TestPostgres_DrainOrphanedPending(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	live := seedPendingTrigger(t, r, tenant, s.ID, "pending", 4)
	off := seedPendingTrigger(t, r, tenant, s.ID, "pending", 4)
	off.Enabled = false
	if err := r.UpdateTrigger(ctx, asRead(ctx, t, r, off), true, false); err != nil {
		t.Fatalf("UpdateTrigger: %v", err)
	}

	stays := newPending(tenant, live.ID)
	goes := newPending(tenant, off.ID)
	for _, p := range []*PendingDelivery{stays, goes} {
		if err := r.EnqueuePending(ctx, p); err != nil {
			t.Fatalf("EnqueuePending: %v", err)
		}
	}

	orphans, err := r.DrainOrphanedPending(ctx, 100)
	if err != nil {
		t.Fatalf("DrainOrphanedPending: %v", err)
	}
	var found *OrphanedPending
	for i := range orphans {
		if orphans[i].ID == goes.ID {
			found = &orphans[i]
		}
		if orphans[i].ID == stays.ID {
			t.Error("collected a fire waiting on an enabled trigger")
		}
	}
	if found == nil {
		t.Fatal("the disabled trigger's fire was not collected")
	}
	if !found.TriggerExists || found.TriggerName != off.Name {
		t.Errorf("orphan = %+v, want the trigger named so the dropped row is recognizable", found)
	}
}

// max_queue_depth is the ceiling including the fire being admitted, so trimming
// leaves depth-1 behind and the insert brings it to exactly depth.
func TestPostgres_TrimPendingLeavesRoomForTheIncomingFire(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 1)
	fillSlots(t, r, tenant, s.ID, tr.ID, 1)

	for range 5 {
		p := newPending(tenant, tr.ID)
		if err := r.EnqueuePending(ctx, p); err != nil {
			t.Fatalf("EnqueuePending: %v", err)
		}
	}

	if _, err := r.TrimPending(ctx, tr.ID, 3); err != nil {
		t.Fatalf("TrimPending: %v", err)
	}
	n, err := r.UnclaimedPendingCount(ctx, tr.ID)
	if err != nil {
		t.Fatalf("UnclaimedPendingCount: %v", err)
	}
	if n != 2 {
		t.Errorf("backlog after trim = %d, want depth-1 (2) so the incoming fire lands on exactly 3", n)
	}
}

// The delivery id is not part of what a provider signs, so a captured body
// replays with a fresh id forever unless the body itself is remembered. A retry
// under the SAME id is an ordinary duplicate and must still get through.
func TestPostgres_ClaimReplayKey(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM trigger_delivery_replay_keys WHERE source_id = $1`, s.ID)
	})
	hash := bodyFingerprint([]byte(`{"a":1}`))

	claim := func(id string, window time.Duration) string {
		t.Helper()
		known, err := r.ClaimReplayKey(ctx, s.ID, hash, id, window)
		if err != nil {
			t.Fatal(err)
		}
		return known
	}
	for range 2 {
		if known := claim("delivery-1", time.Hour); known != "delivery-1" {
			t.Fatalf("an arrival and its retry are known as %q, want delivery-1", known)
		}
	}
	if known := claim("a-fresh-id", time.Hour); known != "delivery-1" {
		t.Errorf("replay under a new id is known as %q, want delivery-1", known)
	}

	// Past the window it is a new arrival again, which is why this is a window
	// and not a permanent ledger.
	if known := claim("much-later", 0); known != "much-later" {
		t.Errorf("past the window the body is known as %q, want much-later", known)
	}
	if known := claim("again", time.Hour); known != "much-later" {
		t.Errorf("a replay of the later one is known as %q, want much-later", known)
	}

	if _, err := r.PruneReplayKeys(ctx, 0); err != nil {
		t.Fatalf("PruneReplayKeys: %v", err)
	}
}

// A source that says where the id of an event is puts that id on the delivery
// row, and the unique index on (source_id, provider_delivery_id) has no window:
// a sender that retries a day later, past the replay window, is still a repeat.
func TestPostgres_NamedEventIDDedupOutlivesTheReplayWindow(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM trigger_delivery_replay_keys WHERE source_id = $1`, s.ID)
	})

	body, id := []byte(`{"id":"evt_1","data":{"title":"Disk full"}}`), "evt_1"
	claim := func(window time.Duration) string {
		t.Helper()
		known, err := r.ClaimReplayKey(ctx, s.ID, deliveryFingerprint(id, body), id, window)
		if err != nil {
			t.Fatal(err)
		}
		return known
	}
	original := &Delivery{ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, ProviderDeliveryID: claim(replayWindow), EventType: "webhook", Status: StatusVerified}
	if inserted, err := r.InsertDelivery(ctx, original); err != nil || !inserted {
		t.Fatalf("first insert: inserted=%v err=%v", inserted, err)
	}

	// A day later the replay key has expired and is claimed afresh, under the
	// same id, which is what the unique index then recognises.
	known := claim(0)
	if known != id {
		t.Fatalf("past the window the body is known as %q, want %q", known, id)
	}
	stored, err := r.GetDeliveryByProviderID(ctx, s.ID, known)
	if err != nil || stored.ID != original.ID {
		t.Fatalf("GetDeliveryByProviderID = %v, %v; want the delivery already stored", stored, err)
	}
	repeat := &Delivery{ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, ProviderDeliveryID: known, Status: StatusVerified}
	if inserted, _ := r.InsertDelivery(ctx, repeat); inserted {
		t.Error("a delivery with a known event id must be deduped however late it comes")
	}
}

// A sender that reuses an event id for a different event loses the run, not
// the event. The repeat is a row like any other, but it is the one row that
// carries a payload a repeat never used to fill, so this is asserted against the
// real store and not a mock: the body has to survive the insert, read back, and
// still be replayable into the run the event should have started.
func TestPostgres_AReusedEventIDKeepsTheEventItSwallows(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	const token = "bearer-token-for-a-reused-id"
	s := seedGenericEventIDSource(t, r, tenant, token)
	tr := admissionDefaults(&Trigger{
		ID: uuid.NewString(), TenantID: tenant, Kind: KindWebhook, SourceID: s.ID, Name: "hook-" + uuid.NewString()[:8],
		AgentTypeID: "at-1", AgentSlug: "a", EventType: genericEventTypeDefault,
		PromptTemplate: "Handle {{ data.title }}", Enabled: true, DedupeEnabled: true,
	})
	if err := r.CreateTrigger(ctx, tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM trigger_pending_deliveries WHERE trigger_id = $1`, tr.ID)
		_, _ = r.pool.Exec(ctx, `DELETE FROM trigger_delivery_replay_keys WHERE source_id = $1`, s.ID)
	})
	svc := pgService(t, &faultyRepo{postgresRepository: r})
	auth := http.Header{"Authorization": {"Bearer " + token}}

	first := []byte(`{"id":"evt_1","data":{"title":"Disk full on db-1"}}`)
	second := []byte(`{"id":"evt_1","data":{"title":"CPU on fire on web-9"}}`)
	if out, err := svc.Ingest(ctx, s.ID, auth, first); err != nil || out.Outcome != IngestAccepted {
		t.Fatalf("first arrival = %v, %v; want accepted", out.Outcome, err)
	}
	if out, err := svc.Ingest(ctx, s.ID, auth, second); err != nil || out.Outcome != IngestDuplicate {
		t.Fatalf("the reused id = %v, %v; want a duplicate", out.Outcome, err)
	}

	var id, reason, redeliveryOf string
	var payload []byte
	if err := r.pool.QueryRow(ctx, `
		SELECT id, payload, coalesce(reason, ''), coalesce(redelivery_of::text, '')
		FROM trigger_deliveries WHERE tenant_id = $1 AND status = 'duplicate'`, tenant).Scan(&id, &payload, &reason, &redeliveryOf); err != nil {
		t.Fatalf("the swallowed event's row: %v", err)
	}
	if !strings.Contains(string(payload), "CPU on fire on web-9") {
		t.Errorf("stored payload = %q, want the event that started nothing", payload)
	}
	if !strings.Contains(reason, "already used here for a different event") {
		t.Errorf("reason = %q, want one that says the id was reused with different content", reason)
	}
	if redeliveryOf == "" {
		t.Error("the row points at no original, so nothing says which event first used the id")
	}

	// And the event is still recoverable, which is the whole point of keeping it.
	if _, err := svc.Redeliver(ctx, tenant, id, RedeliverRequest{}, "user:1", true); err != nil {
		t.Fatalf("Redeliver: %v", err)
	}
	if n := pgCount(t, r, countDeliveries, tenant); n != 3 {
		t.Errorf("deliveries after the replay = %d, want the first, the swallowed one and its replay", n)
	}
}

// Retention nulls the body of a delivery and keeps every other column, so a
// repeat that arrives afterwards has less to be compared with. Two events of one
// length that begin alike are the case the platform cannot settle, and the purge
// here is the real one.
func TestPostgres_APurgedBodyLeavesTheRepeatItCannotCompare(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	const token = "bearer-token-for-a-purged-original"
	s := seedGenericEventIDSource(t, r, tenant, token)
	tr := admissionDefaults(&Trigger{
		ID: uuid.NewString(), TenantID: tenant, Kind: KindWebhook, SourceID: s.ID, Name: "hook-" + uuid.NewString()[:8],
		AgentTypeID: "at-1", AgentSlug: "a", EventType: genericEventTypeDefault,
		PromptTemplate: "Handle {{ data.title }}", Enabled: true, DedupeEnabled: true,
	})
	if err := r.CreateTrigger(ctx, tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM trigger_pending_deliveries WHERE trigger_id = $1`, tr.ID)
		_, _ = r.pool.Exec(ctx, `DELETE FROM trigger_delivery_replay_keys WHERE source_id = $1`, s.ID)
	})
	svc := pgService(t, &faultyRepo{postgresRepository: r})
	auth := http.Header{"Authorization": {"Bearer " + token}}

	// One id, two events of 601 bytes that agree on their first 512.
	first, second := eventBody(601, `AAA`), eventBody(601, `BBB`)
	if out, err := svc.Ingest(ctx, s.ID, auth, []byte(first)); err != nil || out.Outcome != IngestAccepted {
		t.Fatalf("first arrival = %v, %v; want accepted", out.Outcome, err)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE trigger_deliveries SET received_at = now() - interval '40 days' WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatalf("age the first delivery: %v", err)
	}
	if n, err := r.PurgePayloads(ctx, DefaultPayloadRetentionDays); err != nil || n != 1 {
		t.Fatalf("PurgePayloads = %d, %v; want the one body purged", n, err)
	}
	var stored []byte
	var purged bool
	if err := r.pool.QueryRow(ctx, `SELECT payload, payload_purged FROM trigger_deliveries WHERE tenant_id = $1`, tenant).Scan(&stored, &purged); err != nil {
		t.Fatalf("read the purged delivery: %v", err)
	}
	if stored != nil || !purged {
		t.Fatalf("the first delivery = payload %d bytes, purged %v; want the body gone", len(stored), purged)
	}

	if out, err := svc.Ingest(ctx, s.ID, auth, []byte(second)); err != nil || out.Outcome != IngestDuplicate {
		t.Fatalf("the reused id = %v, %v; want a duplicate", out.Outcome, err)
	}
	var id, reason string
	var payload []byte
	var storedBytes int
	if err := r.pool.QueryRow(ctx, `
		SELECT id, payload, coalesce(payload_bytes, 0), coalesce(reason, '')
		FROM trigger_deliveries WHERE tenant_id = $1 AND status = 'duplicate'`, tenant).Scan(&id, &payload, &storedBytes, &reason); err != nil {
		t.Fatalf("the repeat's row: %v", err)
	}
	if !strings.Contains(string(payload), "BBB") || storedBytes != len(second) {
		t.Errorf("stored payload = %d bytes of %d, want the event the platform could not settle", len(payload), storedBytes)
	}
	if !strings.Contains(reason, "cannot be compared") || strings.Contains(reason, "redelivered") {
		t.Errorf("reason = %q, want one that admits the two could not be compared", reason)
	}
	// The event is recoverable from the row, which is why the body is kept.
	if _, err := svc.Redeliver(ctx, tenant, id, RedeliverRequest{}, "user:1", true); err != nil {
		t.Fatalf("Redeliver: %v", err)
	}
	if n := pgCount(t, r, countDeliveries, tenant); n != 3 {
		t.Errorf("deliveries after the replay = %d, want the first, the repeat and its replay", n)
	}
}

// seedGenericEventIDSource stores a bearer source that reads the id of an event
// from the `id` field of the body.
func seedGenericEventIDSource(t *testing.T, r *postgresRepository, tenant, token string) *WebhookSource {
	t.Helper()
	cipher, err := newSecretCipher(testCipherKey)
	if err != nil {
		t.Fatalf("newSecretCipher: %v", err)
	}
	ciphertext, err := cipher.encrypt(token)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	s := &WebhookSource{
		ID: uuid.NewString(), TenantID: tenant, Name: "src-" + uuid.NewString()[:8], Provider: ProviderGeneric,
		PrincipalID: "trigger-source:x", Enabled: true, SecretCiphertext: ciphertext,
		Config: map[string]any{
			"verification": map[string]any{"method": genericBearer},
			"event_id":     map[string]any{"path": "id"},
		},
	}
	if err := r.CreateSource(context.Background(), s); err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	return s
}

// The date moves when the secret does, and only then: an ordinary enable/disable
// must not invalidate every replay of an older payload.
func TestPostgres_SecretRotatedAtTracksTheSecret(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	created, err := r.GetSource(ctx, tenant, s.ID)
	if err != nil {
		t.Fatalf("GetSource: %v", err)
	}
	if created.SecretRotatedAt == nil {
		t.Fatal("a new source has no secret date; every replay would then be refused")
	}

	created.Enabled = false
	if err := r.UpdateSource(ctx, created); err != nil {
		t.Fatalf("UpdateSource: %v", err)
	}
	afterToggle, err := r.GetSource(ctx, tenant, s.ID)
	if err != nil {
		t.Fatalf("GetSource: %v", err)
	}
	if !afterToggle.SecretRotatedAt.Equal(*created.SecretRotatedAt) {
		t.Errorf("disabling a source moved the secret date from %v to %v",
			created.SecretRotatedAt, afterToggle.SecretRotatedAt)
	}

	afterToggle.SecretCiphertext = "rotated-ciphertext"
	if err := r.UpdateSource(ctx, afterToggle); err != nil {
		t.Fatalf("UpdateSource: %v", err)
	}
	rotated, err := r.GetSource(ctx, tenant, s.ID)
	if err != nil {
		t.Fatalf("GetSource: %v", err)
	}
	if !rotated.SecretRotatedAt.After(*created.SecretRotatedAt) {
		t.Errorf("rotating the secret left the date at %v", rotated.SecretRotatedAt)
	}
}

// The counter that makes rejection_count readable.
func TestPostgres_RecordAccepted(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	for range 3 {
		if err := r.RecordAccepted(ctx, s.ID); err != nil {
			t.Fatalf("RecordAccepted: %v", err)
		}
	}
	got, err := r.GetSource(ctx, tenant, s.ID)
	if err != nil {
		t.Fatalf("GetSource: %v", err)
	}
	if got.LastAcceptedAt == nil {
		t.Error("last_accepted_at is not set")
	}
	if got.AcceptedCount != 3 {
		t.Errorf("accepted_count = %d, want 3", got.AcceptedCount)
	}
}

// Replays are bounded per original, so the endpoint cannot become an unbounded
// run generator for anyone who can reach it.
func TestPostgres_CountRedeliveries(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	original := &Delivery{ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, Kind: KindWebhook,
		ProviderDeliveryID: uuid.NewString(), Status: StatusVerified}
	if _, err := r.InsertDelivery(ctx, original); err != nil {
		t.Fatalf("InsertDelivery: %v", err)
	}
	// Two replays a person asked for, and three repeats the sender sent.
	for _, firedBy := range []string{"user:1", "user:2", "", "", ""} {
		dup := &Delivery{ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, Kind: KindWebhook,
			ProviderDeliveryID: original.ProviderDeliveryID, Status: StatusVerified, RedeliveryOf: &original.ID, FiredBy: firedBy}
		if _, err := r.InsertDelivery(ctx, dup); err != nil {
			t.Fatalf("InsertDelivery(lineage): %v", err)
		}
	}

	n, err := r.CountRedeliveries(ctx, original.ID)
	if err != nil {
		t.Fatalf("CountRedeliveries: %v", err)
	}
	if n != 2 {
		t.Errorf("redeliveries = %d, want 2", n)
	}
}

// The refuse ceiling admits exactly one when ten callers go for the last slot.
//
// What this proves: EnqueueWithinCeiling's real SQL runs, the transaction and
// the FOR UPDATE are syntactically and semantically valid against the real
// schema, and ten parallel callers end up with one row and nine refusals that
// left nothing behind. That is the part a mock cannot check.
//
// What it does NOT prove: that the lock is load-bearing. Removing FOR UPDATE
// still passes, because each transaction finishes faster than the jitter in
// waking ten goroutines, so they never actually interleave however they are
// released. Making it fail needs a delay injected between the count and the
// insert, which would be testing the injected delay.
//
// So the lock is currently unguarded by any test, and saying so here is more
// use than a test that appears to guard it and does not.
func TestPostgres_EnqueueWithinCeiling_HoldsUnderConcurrency(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 1)

	// A start barrier, because without one the callers do not actually overlap:
	// ten fast local queries run to completion in turn, the race never happens,
	// and the test passes whether or not the lock is there. Every caller blocks
	// on the same channel and is released at once.
	const callers = 10
	admitted := make(chan bool, callers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			<-start
			ok, err := r.EnqueueWithinCeiling(ctx, newPending(tenant, tr.ID), 1)
			if err != nil {
				t.Errorf("EnqueueWithinCeiling: %v", err)
				return
			}
			admitted <- ok
		})
	}
	close(start)
	wg.Wait()
	close(admitted)

	got := 0
	for ok := range admitted {
		if ok {
			got++
		}
	}
	if got != 1 {
		t.Errorf("admitted %d of %d concurrent fires, want exactly 1", got, callers)
	}

	// And the queue agrees with what the callers were told.
	n, err := r.UnclaimedPendingCount(ctx, tr.ID)
	if err != nil {
		t.Fatalf("UnclaimedPendingCount: %v", err)
	}
	if n != 1 {
		t.Errorf("waiting fires = %d, want 1: a refused caller must not have left a row", n)
	}
}

// Replace keeps only the newest waiting fire, and hands back the ones it
// displaced so their outcomes can be recorded.
//
// Returning the rows is the part worth pinning: a DELETE that reported only a
// count would leave the displaced fires with no outcome, and a fire the platform
// accepted and then dropped silently is the one thing the delivery history is
// there to prevent.
func TestPostgres_SupersedePendingReturnsWhatItDisplaced(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 1)
	fillSlots(t, r, tenant, s.ID, tr.ID, 1)

	var enqueued []string
	for range 3 {
		p := newPending(tenant, tr.ID)
		if err := r.EnqueuePending(ctx, p); err != nil {
			t.Fatalf("EnqueuePending: %v", err)
		}
		enqueued = append(enqueued, p.DeliveryID)
	}

	replacement := newPending(tenant, tr.ID)
	displaced, err := r.SupersedeAndEnqueue(ctx, replacement)
	if err != nil {
		t.Fatalf("SupersedeAndEnqueue: %v", err)
	}
	if len(displaced) != 3 {
		t.Fatalf("displaced %d rows, want all 3 so each can be recorded", len(displaced))
	}
	seen := map[string]bool{}
	for _, d := range displaced {
		seen[d.DeliveryID] = true
	}
	for _, id := range enqueued {
		if !seen[id] {
			t.Errorf("delivery %s was removed from the queue but not returned", id)
		}
	}
	// Exactly the replacement remains: the supersede and the enqueue are one
	// transaction, so the trigger is never left empty (supersede without its
	// replacement) nor holding two.
	if n, err := r.UnclaimedPendingCount(ctx, tr.ID); err != nil || n != 1 {
		t.Errorf("waiting after supersede+enqueue = %d (%v), want 1 (the replacement)", n, err)
	}
}

// Concurrent replace fires on one trigger must collapse to a single waiting row:
// the FOR UPDATE on the trigger serializes them, so two cannot each supersede
// the other's nothing and both enqueue.
func TestPostgres_SupersedeAndEnqueue_SerializesConcurrentReplaces(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 1)
	fillSlots(t, r, tenant, s.ID, tr.ID, 1)

	const callers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			<-start
			if _, err := r.SupersedeAndEnqueue(ctx, newPending(tenant, tr.ID)); err != nil {
				t.Errorf("SupersedeAndEnqueue: %v", err)
			}
		})
	}
	close(start)
	wg.Wait()

	if n, err := r.UnclaimedPendingCount(ctx, tr.ID); err != nil || n != 1 {
		t.Errorf("waiting after %d concurrent replaces = %d (%v), want exactly 1", callers, n, err)
	}
}

// Refuse turns a fire away at the ceiling and leaves no row behind, so the
// sender's 429 and the queue agree.
//
// Waiting fires count toward the ceiling as well as running ones: in-flight
// alone sees only what a worker has already picked up, and the worker polls on
// an interval.
func TestPostgres_EnqueueWithinCeilingRefusesAtTheCeiling(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 1)

	first := newPending(tenant, tr.ID)
	admitted, err := r.EnqueueWithinCeiling(ctx, first, 1)
	if err != nil || !admitted {
		t.Fatalf("first fire admitted = %v (%v), want true against an empty queue", admitted, err)
	}

	second := newPending(tenant, tr.ID)
	admitted, err = r.EnqueueWithinCeiling(ctx, second, 1)
	if err != nil {
		t.Fatalf("EnqueueWithinCeiling: %v", err)
	}
	if admitted {
		t.Error("second fire was admitted at max_parallel=1 with one already waiting")
	}
	if n, err := r.UnclaimedPendingCount(ctx, tr.ID); err != nil || n != 1 {
		t.Errorf("waiting = %d (%v), want 1: a refused fire must not leave a row", n, err)
	}
}

// A delivery's status is derived from its fan-out, never set directly, so the
// precedence in that one statement decides what every delivery reads as.
//
// Four cases, and the interesting ones are the last two. 'filtered' is not a
// failure: a trigger that declined an event via its own match_condition worked
// exactly as configured, so a delivery whose only outcomes are filtered is
// 'skipped' rather than 'failed'. And an arrival-level verdict describes the
// arrival rather than a fan-out, so re-deriving must not overwrite it.
func TestPostgres_DeriveDeliveryStatus(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 4)

	// newDelivery stores an arrival at the given status and returns its id.
	newDelivery := func(t *testing.T, arrival string) string {
		t.Helper()
		d := &Delivery{
			ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, Kind: KindWebhook,
			ProviderDeliveryID: uuid.NewString(), Status: arrival,
		}
		if _, err := r.InsertDelivery(ctx, d); err != nil {
			t.Fatalf("InsertDelivery: %v", err)
		}
		return d.ID
	}
	addRun := func(t *testing.T, deliveryID, status string) {
		t.Helper()
		if err := r.InsertDeliveryRun(ctx, &DeliveryRun{
			ID: uuid.NewString(), TenantID: tenant, DeliveryID: deliveryID,
			TriggerID: tr.ID, Status: status,
		}); err != nil {
			t.Fatalf("InsertDeliveryRun: %v", err)
		}
	}
	derived := func(t *testing.T, deliveryID string) string {
		t.Helper()
		if err := r.DeriveDeliveryStatus(ctx, deliveryID); err != nil {
			t.Fatalf("DeriveDeliveryStatus: %v", err)
		}
		got, err := r.GetDelivery(ctx, tenant, deliveryID)
		if err != nil {
			t.Fatalf("GetDelivery: %v", err)
		}
		return got.Status
	}

	t.Run("a cancelled outcome alone is skipped", func(t *testing.T) {
		id := newDelivery(t, StatusVerified)
		addRun(t, id, RunStatusCancelled)
		if got := derived(t, id); got != StatusSkipped {
			t.Errorf("status = %q, want skipped", got)
		}
	})
	t.Run("a failed outcome still wins over cancelled", func(t *testing.T) {
		id := newDelivery(t, StatusVerified)
		addRun(t, id, RunStatusCancelled)
		addRun(t, id, RunStatusFailed)
		if got := derived(t, id); got != StatusFailed {
			t.Errorf("status = %q, want failed", got)
		}
	})

	t.Run("one dispatched outcome wins over failures", func(t *testing.T) {
		id := newDelivery(t, StatusVerified)
		addRun(t, id, RunStatusFailed)
		addRun(t, id, RunStatusDispatched)
		addRun(t, id, RunStatusDropped)
		if got := derived(t, id); got != StatusDispatched {
			t.Errorf("status = %q, want %q: something did run", got, StatusDispatched)
		}
	})

	t.Run("failures with nothing dispatched are a failed delivery", func(t *testing.T) {
		for _, bad := range []string{RunStatusFailed, RunStatusDenied, RunStatusDropped} {
			id := newDelivery(t, StatusVerified)
			addRun(t, id, bad)
			if got := derived(t, id); got != StatusFailed {
				t.Errorf("only %q outcome: status = %q, want %q", bad, got, StatusFailed)
			}
		}
	})

	t.Run("filtered is not a failure", func(t *testing.T) {
		id := newDelivery(t, StatusVerified)
		addRun(t, id, RunStatusFiltered)
		if got := derived(t, id); got != StatusSkipped {
			t.Errorf("status = %q, want %q: a trigger declining an event is not a failure", got, StatusSkipped)
		}
	})

	t.Run("no outcomes at all is skipped", func(t *testing.T) {
		id := newDelivery(t, StatusVerified)
		if got := derived(t, id); got != StatusSkipped {
			t.Errorf("status = %q, want %q: nothing matched", got, StatusSkipped)
		}
	})

	t.Run("an arrival verdict is not overwritten", func(t *testing.T) {
		for _, arrival := range []string{StatusDuplicate, StatusMissed} {
			id := newDelivery(t, arrival)
			addRun(t, id, RunStatusDispatched)
			if got := derived(t, id); got != arrival {
				t.Errorf("status = %q, want %q kept: it describes the arrival, not the fan-out", got, arrival)
			}
		}
	})
}

// TestPostgres_UpdateDeliveryOutcome_PreservesRunID covers the fan-out case
// where one trigger dispatches (setting the delivery's run_id) and a later
// trigger on the same delivery fails. The failure records no run, and must not
// null the run link the successful dispatch already wrote.
func TestPostgres_UpdateDeliveryOutcome_PreservesRunID(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	d := &Delivery{ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, ProviderDeliveryID: "gh-runid", EventType: "pull_request", Status: StatusVerified}
	if inserted, err := r.InsertDelivery(ctx, d); err != nil || !inserted {
		t.Fatalf("insert: inserted=%v err=%v", inserted, err)
	}

	// Trigger A dispatches: the delivery gets its run link.
	run := "run-A"
	if err := r.UpdateDeliveryOutcome(ctx, d.ID, StatusDispatched, &s.ID, &run, nil); err != nil {
		t.Fatalf("dispatch outcome: %v", err)
	}

	// Trigger B, on the same delivery, fails to start: no run id, an error.
	msg := "start run: boom"
	if err := r.UpdateDeliveryOutcome(ctx, d.ID, StatusFailed, nil, nil, &msg); err != nil {
		t.Fatalf("failure outcome: %v", err)
	}

	got, err := r.GetDelivery(ctx, tenant, d.ID)
	if err != nil {
		t.Fatalf("get delivery: %v", err)
	}
	if got.RunID == nil || *got.RunID != run {
		t.Errorf("run_id = %v, want it preserved as %q after a later trigger's failure", got.RunID, run)
	}
}

// A worker claims a row while a trim wants to evict it. The trim leaves the row
// and does not wait: deleting it would give one fire both a 'dropped' (evicted)
// and a live worker's 'dispatched'.
func TestPostgres_TrimPending_LeavesAConcurrentlyClaimedRow(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 1)
	fillSlots(t, r, tenant, s.ID, tr.ID, 1)

	// Three waiting rows, inserted oldest-first. TrimPending(depth=2) targets the
	// two oldest for eviction.
	oldest := newPending(tenant, tr.ID)
	if err := r.EnqueuePending(ctx, oldest); err != nil {
		t.Fatalf("enqueue oldest: %v", err)
	}
	for range 2 {
		if err := r.EnqueuePending(ctx, newPending(tenant, tr.ID)); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}

	// The claim is not committed, so the trim still sees the oldest row waiting.
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin claim tx: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx,
		`UPDATE trigger_pending_deliveries SET claimed_at = now() WHERE id = $1`, oldest.ID); err != nil {
		t.Fatalf("claim oldest: %v", err)
	}
	trimCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	evicted, err := r.TrimPending(trimCtx, tr.ID, 2)
	if err != nil {
		t.Fatalf("TrimPending waited for the claim: %v", err)
	}
	if len(evicted) != 1 || evicted[0].ID == oldest.ID {
		t.Errorf("evicted %+v, want the one row that nobody claims", evicted)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatalf("commit claim: %v", err)
	}
	var alive bool
	if err = r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM trigger_pending_deliveries WHERE id = $1)`, oldest.ID).Scan(&alive); err != nil {
		t.Fatalf("check survival: %v", err)
	}
	if !alive {
		t.Error("TrimPending deleted a row a concurrent worker had already claimed")
	}
}

// A batch re-stamp keeps its rows out of the reaper's reach: the worker calls
// this on the rows still waiting behind a dispatch so a slow batch cannot let
// them age into a double-dispatch.
func TestPostgres_TouchPendingClaims_FreshensTheWaitingBatch(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "pending", 4)

	var ids []string
	for range 3 {
		p := newPending(tenant, tr.ID)
		if err := r.EnqueuePending(ctx, p); err != nil {
			t.Fatalf("EnqueuePending: %v", err)
		}
		ids = append(ids, p.ID)
	}

	claimed, err := r.ClaimPending(ctx, 10)
	if err != nil || len(claimed) != 3 {
		t.Fatalf("ClaimPending = %d (%v), want 3", len(claimed), err)
	}
	// Age every claim to the edge of the stale window, as a slow batch would.
	for _, p := range claimed {
		backdateClaim(t, r, p.ID, StaleClaimWindow+time.Minute)
	}

	// Re-stamping the batch must lift all of them back inside the window.
	if err := r.TouchPendingClaims(ctx, ids); err != nil {
		t.Fatalf("TouchPendingClaims: %v", err)
	}
	reclaimed, err := r.ReclaimStalePending(ctx, StaleClaimWindow)
	if err != nil {
		t.Fatalf("ReclaimStalePending: %v", err)
	}
	if len(reclaimed) != 0 {
		t.Errorf("re-stamped claims were reclaimed anyway: %d rows", len(reclaimed))
	}
}

// A webhook trigger's sender restriction round-trips through kind_config, and
// clearing it writes the empty config back.
func TestPostgres_WebhookSenderRestriction(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	tr := &Trigger{
		ID: uuid.NewString(), TenantID: tenant, Kind: KindWebhook, SourceID: s.ID,
		Name: "restricted", AgentTypeID: "at-1", AgentSlug: "code-reviewer",
		EventType: "issue_comment", PromptTemplate: "{{ comment.body }}", Enabled: true,
		SenderRestriction: &SenderRestriction{IDs: []string{"alice"}, Roles: []string{"MEMBER"}},
	}
	admissionDefaults(tr)
	if err := r.CreateTrigger(ctx, tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	got, err := r.GetTrigger(ctx, tenant, tr.ID)
	if err != nil {
		t.Fatalf("GetTrigger: %v", err)
	}
	if got.SenderRestriction == nil || got.SenderRestriction.IDs[0] != "alice" || got.SenderRestriction.Roles[0] != "MEMBER" {
		t.Fatalf("restriction round-trip = %+v", got.SenderRestriction)
	}
	// The row keeps the keys earlier builds wrote, so a rollback reads it.
	var stored string
	if err := r.pool.QueryRow(ctx, `SELECT kind_config->>'sender_restriction' FROM triggers WHERE id = $1`, tr.ID).Scan(&stored); err != nil {
		t.Fatalf("read kind_config: %v", err)
	}
	if stored != `{"logins": ["alice"], "associations": ["MEMBER"]}` {
		t.Errorf("stored sender_restriction = %s, want the logins and associations keys", stored)
	}

	got.SenderRestriction = nil
	if err := r.UpdateTrigger(ctx, got, false, false); err != nil {
		t.Fatalf("UpdateTrigger: %v", err)
	}
	cleared, _ := r.GetTrigger(ctx, tenant, tr.ID)
	if cleared.SenderRestriction != nil {
		t.Errorf("restriction after clearing = %+v, want nil", cleared.SenderRestriction)
	}
}

func TestPostgres_WebhookMatchContains(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	tr := &Trigger{
		ID: uuid.NewString(), TenantID: tenant, Kind: KindWebhook, SourceID: s.ID,
		Name: "mentions", AgentTypeID: "at-1", AgentSlug: "code-reviewer",
		EventType: "issue_comment", PromptTemplate: "{{ comment.body }}", Enabled: true,
		MatchContains:     map[string][]string{"comment.body": {"@keelgate-agent"}},
		SenderRestriction: &SenderRestriction{Roles: []string{"MEMBER"}},
	}
	admissionDefaults(tr)
	if err := r.CreateTrigger(ctx, tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	got, err := r.GetTrigger(ctx, tenant, tr.ID)
	if err != nil {
		t.Fatalf("GetTrigger: %v", err)
	}
	if got.MatchContains["comment.body"][0] != "@keelgate-agent" || got.SenderRestriction == nil {
		t.Fatalf("round-trip = %+v, %+v", got.MatchContains, got.SenderRestriction)
	}

	got.MatchContains = nil
	if err := r.UpdateTrigger(ctx, got, false, false); err != nil {
		t.Fatalf("UpdateTrigger: %v", err)
	}
	cleared, _ := r.GetTrigger(ctx, tenant, tr.ID)
	if cleared.MatchContains != nil || cleared.SenderRestriction == nil {
		t.Errorf("after clearing contains = %+v, restriction = %+v", cleared.MatchContains, cleared.SenderRestriction)
	}
}

func TestPostgres_ListDeliveriesTimeAndPayload(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	var ids []string
	for i := range 4 {
		d := &Delivery{
			ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, ProviderDeliveryID: fmt.Sprintf("gh-t%d", i),
			EventType: "push", Status: StatusVerified, Payload: []byte(`{"big":"body"}`), PayloadExcerpt: "excerpt",
			ReceivedAt: base.Add(-time.Duration(i) * time.Minute),
		}
		if inserted, err := r.InsertDelivery(ctx, d); err != nil || !inserted {
			t.Fatalf("insert: inserted=%v err=%v", inserted, err)
		}
		// The insert takes received_at from the database clock.
		if _, err := r.pool.Exec(ctx, `UPDATE trigger_deliveries SET received_at = $2 WHERE id = $1`, d.ID, d.ReceivedAt); err != nil {
			t.Fatalf("set received_at: %v", err)
		}
		ids = append(ids, d.ID)
	}
	idsOf := func(f DeliveryFilter) []string {
		f.SourceID, f.Limit = s.ID, 10
		list, _, err := r.ListDeliveries(ctx, tenant, f)
		if err != nil {
			t.Fatalf("ListDeliveries: %v", err)
		}
		var out []string
		for _, d := range list {
			out = append(out, d.ID)
		}
		return out
	}
	// ids[0] is newest. received_after is inclusive.
	if got := idsOf(DeliveryFilter{ReceivedAfter: base.Add(-2 * time.Minute)}); !slices.Equal(got, ids[:3]) {
		t.Errorf("received_after = %v, want %v", got, ids[:3])
	}

	full, _, err := r.ListDeliveries(ctx, tenant, DeliveryFilter{SourceID: s.ID, Limit: 1})
	if err != nil || len(full) != 1 || len(full[0].Payload) == 0 {
		t.Fatalf("default listing = %+v, %v; want the payload", full, err)
	}
	slim, _, err := r.ListDeliveries(ctx, tenant, DeliveryFilter{SourceID: s.ID, Limit: 1, OmitPayload: true})
	if err != nil || len(slim) != 1 {
		t.Fatalf("OmitPayload listing = %+v, %v", slim, err)
	}
	if len(slim[0].Payload) != 0 || slim[0].PayloadExcerpt != "excerpt" || slim[0].Status != StatusVerified {
		t.Errorf("OmitPayload delivery = %+v; want no payload, excerpt and status kept", slim[0])
	}
}

// coalescePending is a queue row carrying a coalescing key and a payload marker.
func coalescePending(tenant, triggerID, key, marker string) *PendingDelivery {
	p := newPending(tenant, triggerID)
	p.CoalesceKey = key
	p.Fields = map[string]string{"marker": marker}
	return p
}

// waitingFor reads the waiting rows for a trigger and key.
type waitingRow struct {
	id, deliveryID, marker string
	dispatchAfter          time.Time
}

func waitingFor(t *testing.T, r *postgresRepository, triggerID, key string) []waitingRow {
	t.Helper()
	rows, err := r.pool.Query(context.Background(), `
		SELECT id, delivery_id, COALESCE(fields->>'marker', ''), dispatch_after
		FROM   trigger_pending_deliveries
		WHERE  trigger_id = $1 AND coalesce_key = $2 AND claimed_at IS NULL
		ORDER  BY enqueued_at`, triggerID, key)
	if err != nil {
		t.Fatalf("read waiting rows: %v", err)
	}
	defer rows.Close()
	var out []waitingRow
	for rows.Next() {
		var w waitingRow
		if err := rows.Scan(&w.id, &w.deliveryID, &w.marker, &w.dispatchAfter); err != nil {
			t.Fatalf("scan waiting row: %v", err)
		}
		out = append(out, w)
	}
	return out
}

// closeWindow moves a row's dispatch time into the past, so the window test does
// not have to sleep.
func closeWindow(t *testing.T, r *postgresRepository, pendingID string) {
	t.Helper()
	if _, err := r.pool.Exec(context.Background(),
		`UPDATE trigger_pending_deliveries SET dispatch_after = now() - interval '1 second' WHERE id = $1`, pendingID); err != nil {
		t.Fatalf("close window: %v", err)
	}
}

// A second fire with the same key inside the window takes the first one's place:
// the newest payload wins, the first delivery is handed back to be recorded as
// superseded, and the window stays where the first fire put it.
func TestPostgres_EnqueueCoalescing_ReplacesInsideTheWindow(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "coalesce", 4)

	first := coalescePending(tenant, tr.ID, "org/repo#7", "first")
	if replaced, err := r.EnqueueCoalescing(ctx, first, time.Minute); err != nil || replaced != "" {
		t.Fatalf("first fire: replaced %q, err %v; want a new window", replaced, err)
	}
	opened := waitingFor(t, r, tr.ID, "org/repo#7")
	if len(opened) != 1 {
		t.Fatalf("waiting rows after the first fire = %d, want 1", len(opened))
	}
	// The window end comes from the database clock, which can run slightly ahead of the host.
	if d := time.Until(opened[0].dispatchAfter); d < 50*time.Second || d > time.Minute+5*time.Second {
		t.Errorf("window ends in %s, want about a minute from the first fire", d)
	}

	// A much longer window on the second call must not move the end: the window
	// is fixed from the first fire.
	second := coalescePending(tenant, tr.ID, "org/repo#7", "second")
	replaced, err := r.EnqueueCoalescing(ctx, second, time.Hour)
	if err != nil {
		t.Fatalf("second fire: %v", err)
	}
	if replaced != first.DeliveryID {
		t.Errorf("replaced %q, want the first delivery %q", replaced, first.DeliveryID)
	}

	rows := waitingFor(t, r, tr.ID, "org/repo#7")
	if len(rows) != 1 {
		t.Fatalf("waiting rows after the second fire = %d, want 1", len(rows))
	}
	if rows[0].deliveryID != second.DeliveryID || rows[0].marker != "second" {
		t.Errorf("row holds delivery %q payload %q, want the second fire's", rows[0].deliveryID, rows[0].marker)
	}
	if !rows[0].dispatchAfter.Equal(opened[0].dispatchAfter) {
		t.Errorf("window end moved from %s to %s, want it fixed", opened[0].dispatchAfter, rows[0].dispatchAfter)
	}
}

// Different keys, and the same key on different triggers, never touch each other.
func TestPostgres_EnqueueCoalescing_DistinctKeysStayApart(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	a := seedPendingTrigger(t, r, tenant, s.ID, "a", 4)
	b := seedPendingTrigger(t, r, tenant, s.ID, "b", 4)

	for _, c := range []struct{ trigger, key string }{{a.ID, "k1"}, {a.ID, "k2"}, {b.ID, "k1"}} {
		replaced, err := r.EnqueueCoalescing(ctx, coalescePending(tenant, c.trigger, c.key, "x"), time.Minute)
		if err != nil || replaced != "" {
			t.Fatalf("fire %v: replaced %q, err %v; want an independent window", c, replaced, err)
		}
	}
	for _, c := range []struct{ trigger, key string }{{a.ID, "k1"}, {a.ID, "k2"}, {b.ID, "k1"}} {
		if n := len(waitingFor(t, r, c.trigger, c.key)); n != 1 {
			t.Errorf("trigger %s key %s has %d waiting rows, want 1", c.trigger, c.key, n)
		}
	}
}

// A fire after the window closes opens its own window instead of replacing a row
// that is already due, and a row a worker has claimed is never replaced.
func TestPostgres_EnqueueCoalescing_WindowBoundary(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "boundary", 4)

	first := coalescePending(tenant, tr.ID, "k", "first")
	if _, err := r.EnqueueCoalescing(ctx, first, time.Minute); err != nil {
		t.Fatalf("first fire: %v", err)
	}
	closeWindow(t, r, first.ID)

	late := coalescePending(tenant, tr.ID, "k", "late")
	replaced, err := r.EnqueueCoalescing(ctx, late, time.Minute)
	if err != nil || replaced != "" {
		t.Fatalf("late fire: replaced %q, err %v; want its own window", replaced, err)
	}
	rows := waitingFor(t, r, tr.ID, "k")
	if len(rows) != 2 {
		t.Fatalf("waiting rows = %d, want the due row and the new window", len(rows))
	}

	// The due row dispatches on its own; the new window keeps holding.
	claimed, err := r.ClaimPending(ctx, 10)
	if err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	if len(claimed) != 1 || claimed[0].DeliveryID != first.DeliveryID {
		t.Fatalf("claimed %+v, want only the first fire", claimed)
	}

	// Another fire inside the new window replaces the late one, not the claimed one.
	third := coalescePending(tenant, tr.ID, "k", "third")
	replaced, err = r.EnqueueCoalescing(ctx, third, time.Minute)
	if err != nil {
		t.Fatalf("third fire: %v", err)
	}
	if replaced != late.DeliveryID {
		t.Errorf("replaced %q, want the late fire %q and never the claimed one", replaced, late.DeliveryID)
	}
}

// Concurrent fires with one key leave exactly one waiting row. Every other fire
// is handed back once, so each can be recorded as superseded, and the survivor is
// the one fire nobody reported as replaced.
func TestPostgres_EnqueueCoalescing_ConcurrentInsertsOfOneKey(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "concurrent", 4)

	for round := range 3 {
		key := fmt.Sprintf("k%d", round)
		const callers = 10

		var mu sync.Mutex
		var replacedIDs, fired []string
		start := make(chan struct{})
		var wg sync.WaitGroup
		for range callers {
			p := coalescePending(tenant, tr.ID, key, "x")
			fired = append(fired, p.DeliveryID)
			wg.Go(func() {
				<-start
				replaced, err := r.EnqueueCoalescing(ctx, p, time.Minute)
				if err != nil {
					t.Errorf("EnqueueCoalescing: %v", err)
					return
				}
				if replaced != "" {
					mu.Lock()
					replacedIDs = append(replacedIDs, replaced)
					mu.Unlock()
				}
			})
		}
		close(start)
		wg.Wait()

		rows := waitingFor(t, r, tr.ID, key)
		if len(rows) != 1 {
			t.Fatalf("round %d: %d waiting rows for one key, want exactly 1", round, len(rows))
		}
		if len(replacedIDs) != callers-1 {
			t.Errorf("round %d: %d fires reported replaced, want %d", round, len(replacedIDs), callers-1)
		}
		seen := map[string]bool{rows[0].deliveryID: true}
		for _, id := range replacedIDs {
			if seen[id] {
				t.Errorf("round %d: delivery %s reported replaced but also survived or repeated", round, id)
			}
			seen[id] = true
		}
		for _, id := range fired {
			if !seen[id] {
				t.Errorf("round %d: delivery %s neither survived nor was reported replaced", round, id)
			}
		}
	}
}

// A row inside its window cannot be claimed, and a held row does not take a
// parallel slot from a fire that is due.
func TestPostgres_ClaimPending_HoldsRowsInsideTheWindow(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "held", 1)

	held := coalescePending(tenant, tr.ID, "k", "held")
	if _, err := r.EnqueueCoalescing(ctx, held, time.Minute); err != nil {
		t.Fatalf("EnqueueCoalescing: %v", err)
	}
	claimed, err := r.ClaimPending(ctx, 10)
	if err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	if len(claimed) != 0 {
		t.Fatalf("claimed %d rows inside the window, want none", len(claimed))
	}

	// An ordinary fire queued after the held one. max_parallel is 1 and the held
	// row is ahead of it in the queue, so it would be starved if held rows ranked.
	plain := newPending(tenant, tr.ID)
	if err := r.EnqueuePending(ctx, plain); err != nil {
		t.Fatalf("EnqueuePending: %v", err)
	}
	claimed, err = r.ClaimPending(ctx, 10)
	if err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	if len(claimed) != 1 || claimed[0].DeliveryID != plain.DeliveryID {
		t.Fatalf("claimed %+v, want the ordinary fire", claimed)
	}
	if err := r.ReleasePending(ctx, plain.ID); err != nil {
		t.Fatalf("ReleasePending: %v", err)
	}

	closeWindow(t, r, held.ID)
	claimed, err = r.ClaimPending(ctx, 10)
	if err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	if len(claimed) != 1 || claimed[0].DeliveryID != held.DeliveryID {
		t.Fatalf("claimed %+v after the window closed, want the held fire", claimed)
	}
}

// A long window must not read as a stalled worker: the oldest-waiting age counts
// from the moment a row became claimable.
func TestPostgres_PendingStats_AgeExcludesTheHold(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "age", 4)

	// PendingStats reads the whole table, so rows left by anything else would
	// swamp the figures asserted below.
	before, err := r.PendingStats(ctx)
	if err != nil {
		t.Fatalf("PendingStats: %v", err)
	}
	if before.OldestUnclaimedAge > 30*time.Second {
		t.Skipf("the queue holds unrelated rows %s old", before.OldestUnclaimedAge)
	}

	p := coalescePending(tenant, tr.ID, "k", "x")
	if _, err := r.EnqueueCoalescing(ctx, p, 300*time.Second); err != nil {
		t.Fatalf("EnqueueCoalescing: %v", err)
	}
	// Enqueued 200 seconds ago, so a stat that ignored the hold would report 200s.
	if _, err := r.pool.Exec(ctx,
		`UPDATE trigger_pending_deliveries SET enqueued_at = now() - interval '200 seconds' WHERE id = $1`, p.ID); err != nil {
		t.Fatalf("backdate enqueue: %v", err)
	}
	held, err := r.PendingStats(ctx)
	if err != nil {
		t.Fatalf("PendingStats: %v", err)
	}
	if held.OldestUnclaimedAge > 60*time.Second {
		t.Errorf("oldest age %s while held, want the hold excluded", held.OldestUnclaimedAge)
	}

	// Due for 100 seconds: the age now counts from then.
	if _, err := r.pool.Exec(ctx,
		`UPDATE trigger_pending_deliveries SET dispatch_after = now() - interval '100 seconds' WHERE id = $1`, p.ID); err != nil {
		t.Fatalf("close window: %v", err)
	}
	due, err := r.PendingStats(ctx)
	if err != nil {
		t.Fatalf("PendingStats: %v", err)
	}
	if due.OldestUnclaimedAge < 95*time.Second || due.OldestUnclaimedAge > 110*time.Second {
		t.Errorf("oldest age %s after the window closed, want about 100s", due.OldestUnclaimedAge)
	}
}

// The rendered key is stored per delivery and trigger, readable by tenant, and a
// too-long key stores no text.
func TestPostgres_DeliveryKeys(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	d := &Delivery{
		ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, Kind: KindWebhook,
		ProviderDeliveryID: uuid.NewString(), Status: StatusVerified,
	}
	if ok, err := r.InsertDelivery(ctx, d); err != nil || !ok {
		t.Fatalf("InsertDelivery: %v %v", ok, err)
	}

	keys := []*DeliveryKey{
		{DeliveryID: d.ID, TenantID: tenant, TriggerID: "t-a", Key: "org/repo#7"},
		{DeliveryID: d.ID, TenantID: tenant, TriggerID: "t-b", KeyTooLong: true},
	}
	for _, k := range keys {
		if err := r.InsertDeliveryKey(ctx, k); err != nil {
			t.Fatalf("InsertDeliveryKey: %v", err)
		}
	}
	// A repeat write for the same pair is a no-op, not an error.
	if err := r.InsertDeliveryKey(ctx, &DeliveryKey{DeliveryID: d.ID, TenantID: tenant, TriggerID: "t-a", Key: "other"}); err != nil {
		t.Fatalf("repeat InsertDeliveryKey: %v", err)
	}

	got, err := r.ListDeliveryKeysForDeliveries(ctx, tenant, []string{d.ID})
	if err != nil {
		t.Fatalf("ListDeliveryKeysForDeliveries: %v", err)
	}
	byTrigger := map[string]DeliveryKey{}
	for _, k := range got[d.ID] {
		byTrigger[k.TriggerID] = k
	}
	if len(byTrigger) != 2 {
		t.Fatalf("got %d keys, want 2: %+v", len(byTrigger), got[d.ID])
	}
	if k := byTrigger["t-a"]; k.Key != "org/repo#7" || k.KeyTooLong {
		t.Errorf("t-a key = %+v, want org/repo#7", k)
	}
	if k := byTrigger["t-b"]; k.Key != "" || !k.KeyTooLong {
		t.Errorf("t-b key = %+v, want a too-long marker with no text", k)
	}

	if other, _ := r.ListDeliveryKeysForDeliveries(ctx, "test-"+uuid.NewString(), []string{d.ID}); len(other) != 0 {
		t.Errorf("another tenant read %d keys, want none", len(other))
	}

	// The schema refuses a key over the cap and an inconsistent too-long marker.
	long := &DeliveryKey{DeliveryID: d.ID, TenantID: tenant, TriggerID: "t-c", Key: strings.Repeat("k", MaxCoalesceKeyBytes+1)}

	if err := r.InsertDeliveryKey(ctx, long); err == nil {
		t.Error("stored a key over the byte cap")
	}
	if err := r.InsertDeliveryKey(ctx, &DeliveryKey{DeliveryID: d.ID, TenantID: tenant, TriggerID: "t-d", Key: "k", KeyTooLong: true}); err == nil {
		t.Error("stored a key that is also marked too long")
	}
}

// A superseded outcome names the delivery that replaced it, and the pointer
// survives the round trip through the delivery run listing.
func TestPostgres_DeliveryRunSupersededBy(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "superseded", 4)

	var ids []string
	for range 2 {
		d := &Delivery{
			ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, Kind: KindWebhook,
			ProviderDeliveryID: uuid.NewString(), Status: StatusVerified,
		}
		if ok, err := r.InsertDelivery(ctx, d); err != nil || !ok {
			t.Fatalf("InsertDelivery: %v %v", ok, err)
		}
		ids = append(ids, d.ID)
	}
	if err := r.InsertDeliveryRun(ctx, &DeliveryRun{
		ID: uuid.NewString(), TenantID: tenant, DeliveryID: ids[0], TriggerID: tr.ID,
		Status: RunStatusSuperseded, SupersededBy: &ids[1],
	}); err != nil {
		t.Fatalf("InsertDeliveryRun: %v", err)
	}
	if err := r.InsertDeliveryRun(ctx, &DeliveryRun{
		ID: uuid.NewString(), TenantID: tenant, DeliveryID: ids[1], TriggerID: tr.ID, Status: RunStatusFiltered,
	}); err != nil {
		t.Fatalf("InsertDeliveryRun: %v", err)
	}

	runs, err := r.ListDeliveryRunsForDeliveries(ctx, tenant, ids)
	if err != nil {
		t.Fatalf("ListDeliveryRunsForDeliveries: %v", err)
	}
	if got := runs[ids[0]]; len(got) != 1 || got[0].SupersededBy == nil || *got[0].SupersededBy != ids[1] {
		t.Errorf("superseded run = %+v, want it to point at %s", got, ids[1])
	}
	if got := runs[ids[1]]; len(got) != 1 || got[0].SupersededBy != nil {
		t.Errorf("ordinary run = %+v, want no pointer", got)
	}
}

// The coalesce setting lives in kind_config and survives a round trip, and
// clearing it removes it. A sender restriction beside it is left alone.
func TestPostgres_WebhookCoalesce(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)

	tr := &Trigger{
		ID: uuid.NewString(), TenantID: tenant, Kind: KindWebhook, SourceID: s.ID,
		Name: "coalescing", AgentTypeID: "at-1", AgentSlug: "code-reviewer",
		EventType: "pull_request", PromptTemplate: "p", Enabled: true,
		Coalesce:          &CoalesceConfig{Key: "{{ repository.full_name }}#{{ pull_request.number }}", WindowSeconds: 45},
		SenderRestriction: &SenderRestriction{IDs: []string{"alice"}},
	}
	admissionDefaults(tr)
	if err := r.CreateTrigger(ctx, tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	got, err := r.GetTrigger(ctx, tenant, tr.ID)
	if err != nil {
		t.Fatalf("GetTrigger: %v", err)
	}
	if got.Coalesce == nil || *got.Coalesce != *tr.Coalesce {
		t.Fatalf("coalesce round-trip = %+v, want %+v", got.Coalesce, tr.Coalesce)
	}

	got.Coalesce = nil
	if err := r.UpdateTrigger(ctx, got, false, false); err != nil {
		t.Fatalf("UpdateTrigger: %v", err)
	}
	cleared, _ := r.GetTrigger(ctx, tenant, tr.ID)
	if cleared.Coalesce != nil {
		t.Errorf("coalesce after clearing = %+v, want nil", cleared.Coalesce)
	}
	if cleared.SenderRestriction == nil {
		t.Error("clearing coalesce dropped the sender restriction")
	}
}

// Admission over the real queue: the second fire replaces the first in the
// database, the first delivery gets a superseded outcome that points at the
// second, and both keys are on record.
func TestPostgres_Admission_Coalesces(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "coalescing", 4)
	tr.Coalesce = &CoalesceConfig{Key: "{{ k }}", WindowSeconds: 60}
	adm := NewAdmission(r, silentLogger())

	var ids []string
	for range 2 {
		d := &Delivery{
			ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, Kind: KindWebhook,
			ProviderDeliveryID: uuid.NewString(), Status: StatusVerified,
		}
		if ok, err := r.InsertDelivery(ctx, d); err != nil || !ok {
			t.Fatalf("InsertDelivery: %v %v", ok, err)
		}
		ids = append(ids, d.ID)
		res, err := adm.Admit(ctx, *tr, d.ID, map[string]string{"k": "acme#7"})
		if err != nil || res != AdmitEnqueued {
			t.Fatalf("Admit: %v, %v", res, err)
		}
	}

	rows := waitingFor(t, r, tr.ID, "acme#7")
	if len(rows) != 1 || rows[0].deliveryID != ids[1] {
		t.Fatalf("waiting rows = %+v, want only the second delivery", rows)
	}
	runs, err := r.ListDeliveryRunsForDeliveries(ctx, tenant, ids)
	if err != nil {
		t.Fatalf("ListDeliveryRunsForDeliveries: %v", err)
	}
	if got := runs[ids[0]]; len(got) != 1 || got[0].Status != RunStatusSuperseded || got[0].SupersededBy == nil || *got[0].SupersededBy != ids[1] {
		t.Errorf("first delivery outcomes = %+v, want superseded by %s", got, ids[1])
	}
	if len(runs[ids[1]]) != 0 {
		t.Errorf("second delivery has outcomes %+v while it still waits", runs[ids[1]])
	}
	keys, err := r.ListDeliveryKeysForDeliveries(ctx, tenant, ids)
	if err != nil {
		t.Fatalf("ListDeliveryKeysForDeliveries: %v", err)
	}
	for _, id := range ids {
		if len(keys[id]) != 1 || keys[id][0].Key != "acme#7" {
			t.Errorf("delivery %s keys = %+v, want acme#7", id, keys[id])
		}
	}
	first, _ := r.GetDelivery(ctx, tenant, ids[0])
	if first.Status != StatusSkipped {
		t.Errorf("superseded delivery status = %q, want skipped", first.Status)
	}
}

// Declared rows carry source 'declared' and their resource UID. API rows default to 'api'.
func TestPostgres_DeclaredColumns(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	apiSrc := seedSource(t, r, tenant)
	if got, _ := r.GetSource(ctx, tenant, apiSrc.ID); got.Source != declarative.SourceAPI || got.ResourceUID != "" {
		t.Errorf("API source = %q %q, want api and no UID", got.Source, got.ResourceUID)
	}

	gid := "grant-" + uuid.NewString()
	src := &WebhookSource{
		ID: uuid.NewString(), TenantID: tenant, Name: "github-org", Provider: ProviderGitHub,
		PrincipalID: "trigger-source:y", GrantID: &gid, Enabled: true, SecretCiphertext: "c",
		Source: declarative.SourceDeclared, ResourceUID: "uid-s", Repository: "github.com/acme/triggers",
	}
	if err := r.CreateSource(ctx, src); err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	byName, err := r.GetSourceByName(ctx, tenant, "github-org")
	if err != nil || byName.ID != src.ID || byName.Source != declarative.SourceDeclared || byName.ResourceUID != "uid-s" || byName.Repository != "github.com/acme/triggers" {
		t.Fatalf("GetSourceByName = %+v, %v", byName, err)
	}
	if declared, _ := r.ListDeclaredSources(ctx, tenant); !slices.Equal(declared, []declarative.Declared{{Name: "github-org", UID: "uid-s"}}) {
		t.Errorf("ListDeclaredSources = %+v", declared)
	}

	tr := &Trigger{
		ID: uuid.NewString(), TenantID: tenant, Kind: KindWebhook, TargetKind: TargetKindAgent, SourceID: src.ID,
		Name: "review-on-pr", AgentTypeID: "at-1", AgentSlug: "code-reviewer", EventType: "pull_request",
		PromptTemplate: "p", GrantID: &gid, Enabled: true, Source: declarative.SourceDeclared, ResourceUID: "uid-t",
		Repository: "github.com/acme/triggers",
	}
	admissionDefaults(tr)
	if err := r.CreateTrigger(ctx, tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	stored, err := r.GetDeclaredTrigger(ctx, tenant, "review-on-pr")
	if err != nil || stored.ID != tr.ID || stored.ResourceUID != "uid-t" {
		t.Fatalf("GetDeclaredTrigger = %+v, %v", stored, err)
	}
	// The declared write path compares against the row read back, so an unchanged resync writes nothing.
	if !sameDeclared(stored, tr) {
		t.Errorf("a stored declared trigger does not match its spec:\n stored %+v\n spec   %+v", stored, tr)
	}
	if taken, _ := r.TriggerNameTaken(ctx, tenant, "review-on-pr", declarative.SourceDeclared); !taken {
		t.Error("TriggerNameTaken(declared) = false")
	}
	if taken, _ := r.TriggerNameTaken(ctx, tenant, "review-on-pr", declarative.SourceAPI); taken {
		t.Error("TriggerNameTaken(api) = true")
	}
	if all, _ := r.ListDeclaredTriggers(ctx, tenant); !slices.Equal(all, []declarative.Declared{{Name: "review-on-pr", UID: "uid-t"}}) {
		t.Errorf("ListDeclaredTriggers = %+v", all)
	}

	// The declared write moves the agent and the source. An auto-pause and the
	// failure count survive it.
	if _, err := r.pool.Exec(ctx, `UPDATE triggers SET consecutive_failures = 4 WHERE id = $1`, tr.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.AutoPause(ctx, tr.ID); err != nil {
		t.Fatalf("AutoPause: %v", err)
	}
	tr.AgentTypeID, tr.AgentSlug, tr.SourceID, tr.Enabled, tr.Repository = "at-2", "fixer", apiSrc.ID, true, ""
	if err := r.UpdateDeclaredTrigger(ctx, asRead(ctx, t, r, tr)); err != nil {
		t.Fatalf("UpdateDeclaredTrigger: %v", err)
	}
	got, _ := r.GetTrigger(ctx, tenant, tr.ID)
	if got.AgentTypeID != "at-2" || got.AgentSlug != "fixer" || got.SourceID != apiSrc.ID || got.Repository != "" {
		t.Errorf("declared write = %+v", got)
	}
	if got.Enabled || got.AutoPausedAt == nil || got.ConsecutiveFailures != 4 {
		t.Errorf("auto-pause after a declared write: enabled=%v paused=%v failures=%d", got.Enabled, got.AutoPausedAt, got.ConsecutiveFailures)
	}
}

// Scheduled, manual and routed declared triggers read back equal to their spec, so a resync writes nothing.
func TestPostgres_DeclaredRoundTrip(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	gid := "grant-" + uuid.NewString()
	joinRuns := true
	cases := map[string]*Trigger{
		"scheduled": {Kind: KindScheduled, TargetKind: TargetKindAgent, AgentTypeID: "at-1", AgentSlug: "a",
			ScheduleConfig: &ScheduleConfig{CronExpression: "0 2 * * *", Timezone: "UTC", CatchUp: true}, PrincipalID: "trigger:x"},
		"manual": {Kind: KindManual, TargetKind: TargetKindAgent, AgentTypeID: "at-1", AgentSlug: "a",
			ManualConfig: &ManualConfig{Inputs: []InputField{{Name: "repo", Type: InputTypeChoice, Choices: []string{"a", "b"}}}}, PrincipalID: "trigger:y"},
		"routed": {Kind: KindWebhook, TargetKind: TargetKindRouted, SourceID: src.ID, EventType: "push",
			Routing: &RoutingConfig{Candidates: []string{"at-1", "at-2"}, Model: "liquid/d1", Confidence: ConfidenceBalanced,
				JoinRuns: &joinRuns, candidateSlugs: map[string]string{"at-1": "a", "at-2": "b"}}},
	}
	for name, tr := range cases {
		tr.ID, tr.TenantID, tr.Name, tr.PromptTemplate = uuid.NewString(), tenant, name, "p"
		tr.GrantID, tr.Enabled, tr.Source, tr.ResourceUID = &gid, true, declarative.SourceDeclared, "uid-"+name
		admissionDefaults(tr)
		if err := r.CreateTrigger(ctx, tr); err != nil {
			t.Fatalf("%s: CreateTrigger: %v", name, err)
		}
		stored, err := r.GetDeclaredTrigger(ctx, tenant, name)
		if err != nil {
			t.Fatalf("%s: GetDeclaredTrigger: %v", name, err)
		}
		if !sameDeclared(stored, tr) {
			t.Errorf("%s: stored %+v does not match spec %+v", name, stored, tr)
		}
	}
}

// A name is held by API triggers or by one declared trigger, never both.
func TestPostgres_TriggerNameAcrossSources(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	trigger := func(name, source string) *Trigger {
		gid := "grant-" + uuid.NewString()
		uid := ""
		if source == declarative.SourceDeclared {
			uid = "uid-" + name
		}
		return admissionDefaults(&Trigger{
			ID: uuid.NewString(), TenantID: tenant, Kind: KindWebhook, TargetKind: TargetKindAgent, SourceID: src.ID,
			Name: name, AgentTypeID: "at-1", AgentSlug: "a", EventType: "push", PromptTemplate: "p",
			GrantID: &gid, Enabled: true, Source: source, ResourceUID: uid,
		})
	}
	for _, tc := range []struct {
		name, source string
		want         error
	}{
		{"shared", declarative.SourceAPI, nil},
		{"shared", declarative.SourceAPI, nil},
		{"shared", declarative.SourceDeclared, ErrAPINameTaken},
		{"declared", declarative.SourceDeclared, nil},
		{"declared", declarative.SourceAPI, ErrDeclaredNameTaken},
	} {
		if err := r.CreateTrigger(ctx, trigger(tc.name, tc.source)); !errors.Is(err, tc.want) {
			t.Errorf("create %s %s: err = %v, want %v", tc.source, tc.name, err, tc.want)
		}
	}
	api := trigger("renamed", declarative.SourceAPI)
	if err := r.CreateTrigger(ctx, api); err != nil {
		t.Fatal(err)
	}
	api.Name = "declared"
	if err := r.UpdateTrigger(ctx, api, false, false); !errors.Is(err, ErrDeclaredNameTaken) {
		t.Errorf("rename onto a declared name: err = %v", err)
	}
}

// A coalesced or superseding replacement carries the newest fire's traceparent.
func TestPostgres_PendingTraceParent(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	plain := seedPendingTrigger(t, r, tenant, s.ID, "plain", 4)
	coalesced := seedPendingTrigger(t, r, tenant, s.ID, "coalesced", 4)
	replaced := seedPendingTrigger(t, r, tenant, s.ID, "replaced", 1)
	running := fillSlots(t, r, tenant, s.ID, replaced.ID, 1)[0]
	const first = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	const second = "00-5bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"

	p := newPending(tenant, plain.ID)
	p.TraceParent = first
	if err := r.EnqueuePending(ctx, p); err != nil {
		t.Fatalf("EnqueuePending: %v", err)
	}
	c1 := coalescePending(tenant, coalesced.ID, "k", "first")
	c1.TraceParent = first
	if _, err := r.EnqueueCoalescing(ctx, c1, time.Millisecond*500); err != nil {
		t.Fatalf("first coalescing fire: %v", err)
	}
	c2 := coalescePending(tenant, coalesced.ID, "k", "second")
	c2.TraceParent = second
	if _, err := r.EnqueueCoalescing(ctx, c2, time.Hour); err != nil {
		t.Fatalf("second coalescing fire: %v", err)
	}
	old := newPending(tenant, replaced.ID)
	old.TraceParent = first
	if err := r.EnqueuePending(ctx, old); err != nil {
		t.Fatalf("EnqueuePending: %v", err)
	}
	replacement := newPending(tenant, replaced.ID)
	replacement.TraceParent = second
	displaced, err := r.SupersedeAndEnqueue(ctx, replacement)
	if err != nil {
		t.Fatalf("SupersedeAndEnqueue: %v", err)
	}
	if len(displaced) != 1 || displaced[0].TraceParent != first {
		t.Errorf("displaced %+v, want the superseded fire with its own traceparent", displaced)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE runs SET state = 'completed' WHERE id = $1`, running); err != nil {
		t.Fatalf("settle the run: %v", err)
	}
	time.Sleep(time.Second)

	claimed, err := r.ClaimPending(ctx, 100)
	if err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	want := map[string]string{plain.ID: first, coalesced.ID: second, replaced.ID: second}
	got := map[string]string{}
	for _, c := range claimed {
		if _, ok := want[c.TriggerID]; ok {
			got[c.TriggerID] = c.TraceParent
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("claimed traceparents = %v, want %v", got, want)
	}
}

// faultyRepo is the real repository with statements that fail, so that a test
// sees what Postgres keeps of the transaction around them.
type faultyRepo struct {
	*postgresRepository
	// failOutcomes fails every per-trigger outcome write. refuseFireOf fails the
	// enqueue of one trigger's fire.
	failOutcomes bool
	refuseFireOf string
}

func (f *faultyRepo) failStatement(ctx context.Context) error {
	_, err := f.pool.Exec(ctx, `SELECT 1/0`)
	return err
}

func (f *faultyRepo) InsertDeliveryRun(ctx context.Context, dr *DeliveryRun) error {
	if f.failOutcomes {
		return f.failStatement(ctx)
	}
	return f.postgresRepository.InsertDeliveryRun(ctx, dr)
}

func (f *faultyRepo) EnqueuePending(ctx context.Context, p *PendingDelivery) error {
	if p.TriggerID == f.refuseFireOf {
		return f.failStatement(ctx)
	}
	return f.postgresRepository.EnqueuePending(ctx, p)
}

// pgService is the pipeline over the real repository. Its agents client talks to
// the stub, which a replay asks for the caller's run access.
func pgService(t *testing.T, repo *faultyRepo) *Service {
	t.Helper()
	cipher, err := newSecretCipher(testCipherKey)
	if err != nil {
		t.Fatalf("newSecretCipher: %v", err)
	}
	as := newAgentsStub()
	t.Cleanup(as.server.Close)
	return NewService(repo, mustRegistry(), cipher, nil, nil, agentsclient.NewClient(as.server.URL, silentLogger()), nil, nil,
		NewAdmission(repo, silentLogger()), brand.MustNew("keelgate"), silentLogger(), nil)
}

const pgHookSecret = "hook-secret"

// seedSignedSource stores a source that takes deliveries signed with pgHookSecret.
func seedSignedSource(t *testing.T, r *postgresRepository, tenant string) *WebhookSource {
	t.Helper()
	cipher, err := newSecretCipher(testCipherKey)
	if err != nil {
		t.Fatalf("newSecretCipher: %v", err)
	}
	ciphertext, err := cipher.encrypt(pgHookSecret)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	s := &WebhookSource{
		ID: uuid.NewString(), TenantID: tenant, Name: "src-" + uuid.NewString()[:8], Provider: ProviderGitHub,
		PrincipalID: "trigger-source:x", Enabled: true, SecretCiphertext: ciphertext,
		Source: declarative.SourceDeclared, ResourceUID: uuid.NewString(),
	}
	if err := r.CreateSource(context.Background(), s); err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	return s
}

// seedHookTrigger stores a pull_request trigger of the source. base, when set,
// limits it to pull requests into that branch.
func seedHookTrigger(t *testing.T, r *postgresRepository, tenant, sourceID, id, base string) *Trigger {
	t.Helper()
	tr := admissionDefaults(&Trigger{
		ID: id, TenantID: tenant, Kind: KindWebhook, SourceID: sourceID, Name: "hook-" + id,
		AgentTypeID: "at-1", AgentSlug: "a", EventType: "pull_request", PromptTemplate: "p",
		Enabled: true, DedupeEnabled: true,
	})
	if base != "" {
		tr.MatchCondition = map[string][]string{"pull_request.base.ref": {base}}
	}
	if err := r.CreateTrigger(context.Background(), tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	t.Cleanup(func() {
		_, _ = r.pool.Exec(context.Background(), `DELETE FROM trigger_pending_deliveries WHERE trigger_id = $1`, tr.ID)
	})
	return tr
}

func pgCount(t *testing.T, r *postgresRepository, query, tenant string) int {
	t.Helper()
	var n int
	if err := r.pool.QueryRow(context.Background(), query, tenant).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

const (
	countDeliveries = `SELECT count(*) FROM trigger_deliveries WHERE tenant_id = $1`
	countPending    = `SELECT count(*) FROM trigger_pending_deliveries WHERE tenant_id = $1`
)

// A delivery, its outcomes and its fires commit together, so a failure keeps
// none of them and the sender's retry is a first arrival.
func TestPostgres_IngestKeepsNothingOfAFailedFanOut(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSignedSource(t, r, tenant)
	seedHookTrigger(t, r, tenant, s.ID, uuid.NewString(), "")
	seedHookTrigger(t, r, tenant, s.ID, uuid.NewString(), "release")
	faulty := &faultyRepo{postgresRepository: r, failOutcomes: true}
	svc := pgService(t, faulty)
	body := prBody("opened", "main")
	h := sign(pgHookSecret, body)

	if _, err := svc.Ingest(ctx, s.ID, h, body); err == nil {
		t.Fatal("Ingest = nil, want the storage failure")
	}
	if d, p := pgCount(t, r, countDeliveries, tenant), pgCount(t, r, countPending, tenant); d != 0 || p != 0 {
		t.Fatalf("after the failure: %d deliveries, %d fires, want none", d, p)
	}

	faulty.failOutcomes = false
	out, err := svc.Ingest(ctx, s.ID, h, body)
	if err != nil || out.Outcome != IngestAccepted {
		t.Fatalf("retry = %v, %v, want accepted", out.Outcome, err)
	}
	if d, p := pgCount(t, r, countDeliveries, tenant), pgCount(t, r, countPending, tenant); d != 1 || p != 1 {
		t.Errorf("after the retry: %d deliveries, %d fires, want one of each", d, p)
	}
}

// One refused fire costs its trigger a dropped outcome and leaves the rest.
func TestPostgres_IngestRecordsARefusedFireAsDropped(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSignedSource(t, r, tenant)
	refused := seedHookTrigger(t, r, tenant, s.ID, "a-"+uuid.NewString(), "")
	taken := seedHookTrigger(t, r, tenant, s.ID, "b-"+uuid.NewString(), "")
	svc := pgService(t, &faultyRepo{postgresRepository: r, refuseFireOf: refused.ID})
	body := prBody("opened", "main")

	out, err := svc.Ingest(ctx, s.ID, sign(pgHookSecret, body), body)
	if err != nil || out.Outcome != IngestAccepted {
		t.Fatalf("Ingest = %v, %v, want accepted", out.Outcome, err)
	}
	if n := pgCount(t, r, countDeliveries, tenant); n != 1 {
		t.Fatalf("deliveries = %d, want 1", n)
	}
	var queuedFor, dropped, reason string
	if err := r.pool.QueryRow(ctx, `SELECT trigger_id FROM trigger_pending_deliveries WHERE tenant_id = $1`, tenant).Scan(&queuedFor); err != nil {
		t.Fatalf("the other fire: %v", err)
	}
	if err := r.pool.QueryRow(ctx, `SELECT trigger_id, error FROM trigger_delivery_runs WHERE tenant_id = $1 AND status = 'dropped'`, tenant).Scan(&dropped, &reason); err != nil {
		t.Fatalf("the dropped outcome: %v", err)
	}
	if queuedFor != taken.ID || dropped != refused.ID || reason == "" {
		t.Errorf("queued for %s, dropped %s (%q), want queued %s and dropped %s with a reason", queuedFor, dropped, reason, taken.ID, refused.ID)
	}
}

// A repeat and a replay are stored whole or not at all, as a first arrival is.
func TestPostgres_RepeatAndReplayKeepNothingOfAFailedFanOut(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSignedSource(t, r, tenant)
	// Dedupe off, so a repeat fires again. The second trigger records a filtered outcome.
	open := seedHookTrigger(t, r, tenant, s.ID, uuid.NewString(), "")
	if _, err := r.pool.Exec(ctx, `UPDATE triggers SET dedupe_enabled = false WHERE id = $1`, open.ID); err != nil {
		t.Fatal(err)
	}
	filtering := seedHookTrigger(t, r, tenant, s.ID, uuid.NewString(), "release")
	if _, err := r.pool.Exec(ctx, `UPDATE triggers SET dedupe_enabled = false WHERE id = $1`, filtering.ID); err != nil {
		t.Fatal(err)
	}
	faulty := &faultyRepo{postgresRepository: r}
	svc := pgService(t, faulty)
	body := prBody("opened", "main")
	h := sign(pgHookSecret, body)
	if _, err := svc.Ingest(ctx, s.ID, h, body); err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	var original string
	if err := r.pool.QueryRow(ctx, `SELECT id FROM trigger_deliveries WHERE tenant_id = $1`, tenant).Scan(&original); err != nil {
		t.Fatal(err)
	}
	faulty.failOutcomes = true

	if _, err := svc.Ingest(ctx, s.ID, h, body); err == nil {
		t.Error("the repeat = nil, want the storage failure")
	}
	if _, err := svc.Redeliver(ctx, tenant, original, RedeliverRequest{}, "user:1", true); err == nil {
		t.Error("the replay = nil, want the storage failure")
	}
	if d, p := pgCount(t, r, countDeliveries, tenant), pgCount(t, r, countPending, tenant); d != 1 || p != 1 {
		t.Errorf("after the failures: %d deliveries, %d fires, want only the first arrival's", d, p)
	}
}

// Admission locks each trigger's row, so two deliveries of one source must lock
// them in the same order.
func TestPostgres_MatchableTriggersAreListedInIDOrder(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSignedSource(t, r, tenant)
	prefix := uuid.NewString()[:8]
	want := []string{prefix + "-a", prefix + "-b", prefix + "-c"}
	for _, i := range []int{2, 0, 1} {
		seedHookTrigger(t, r, tenant, s.ID, want[i], "")
		event := admissionDefaults(&Trigger{
			ID: "ev-" + want[i], TenantID: tenant, Kind: KindEvent, Name: "ev-" + want[i], AgentTypeID: "at-1", AgentSlug: "a",
			EventType: "agents.run.failed.v1", PromptTemplate: "p", PrincipalID: "trigger:ev-" + want[i], Enabled: true,
		})
		if err := r.CreateTrigger(ctx, event); err != nil {
			t.Fatalf("CreateTrigger: %v", err)
		}
	}

	forSource, err := r.ListMatchableTriggersForSource(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	forEvent, err := r.ListMatchableEventTriggers(ctx, tenant, "agents.run.failed.v1")
	if err != nil {
		t.Fatal(err)
	}
	ids := func(ts []Trigger) []string {
		out := make([]string, len(ts))
		for i, tr := range ts {
			out[i] = strings.TrimPrefix(tr.ID, "ev-")
		}
		return out
	}
	if got := ids(forSource); !slices.Equal(got, want) {
		t.Errorf("triggers for the source = %v, want %v", got, want)
	}
	if got := ids(forEvent); !slices.Equal(got, want) {
		t.Errorf("event triggers = %v, want %v", got, want)
	}
}

// Postgres refuses a NUL in jsonb and in text: admission removes it from what
// the queue row, the coalescing key and the join key are built from.
func TestPostgres_AdmitQueuesValuesHoldingNUL(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSignedSource(t, r, tenant)
	admission := NewAdmission(r, silentLogger())
	deliver := func(tr *Trigger) string {
		t.Helper()
		d := &Delivery{ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, Kind: KindWebhook,
			ProviderDeliveryID: uuid.NewString(), Status: StatusVerified}
		if _, err := r.InsertDelivery(ctx, d); err != nil {
			t.Fatalf("InsertDelivery: %v", err)
		}
		if _, err := admission.Admit(ctx, *tr, d.ID, map[string]string{"comment.body": "a\x00b"}); err != nil {
			t.Fatalf("Admit: %v", err)
		}
		return d.ID
	}
	stored := func(deliveryID string) (body, key string) {
		t.Helper()
		if err := r.pool.QueryRow(ctx, `SELECT fields->>'comment.body', COALESCE(coalesce_key, '') FROM trigger_pending_deliveries WHERE delivery_id = $1`, deliveryID).Scan(&body, &key); err != nil {
			t.Fatalf("pending row: %v", err)
		}
		return body, key
	}

	coalescing := seedHookTrigger(t, r, tenant, s.ID, uuid.NewString(), "")
	coalescing.Coalesce = &CoalesceConfig{Key: "{{ comment.body }}", WindowSeconds: 60}
	id := deliver(coalescing)
	if body, key := stored(id); body != "ab" || key != "ab" {
		t.Errorf("queued value = %q, key = %q, want ab for both", body, key)
	}
	keys, err := r.ListDeliveryKeysForDeliveries(ctx, tenant, []string{id})
	if err != nil || len(keys[id]) != 1 || keys[id][0].Key != "ab" {
		t.Errorf("recorded coalescing keys = %+v, %v, want ab", keys[id], err)
	}

	routed := seedHookTrigger(t, r, tenant, s.ID, uuid.NewString(), "")
	id = deliver(routed)
	body, _ := stored(id)
	joinKey, ok := renderJoinKey(&RoutingConfig{JoinKey: "{{ comment.body }}"}, map[string]string{"comment.body": body})
	if !ok || joinKey != "ab" {
		t.Fatalf("join key = %q, %v, want ab", joinKey, ok)
	}
	if _, err := r.InsertRoutingDecision(ctx, &RoutingDecision{DeliveryID: id, TriggerID: routed.ID, TenantID: tenant,
		QuestionVersion: routingQuestionsVersion, Outcome: RouteOutcomeNoRun, JoinKey: &joinKey}); err != nil {
		t.Errorf("InsertRoutingDecision: %v", err)
	}
}

// A tick that could not be queued leaves its minute empty, so the next pass
// finds it and records or fires it.
func TestPostgres_TickWithAFailedAdmissionIsFoundMissed(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	trig := admissionDefaults(&Trigger{
		ID: uuid.NewString(), TenantID: tenant, Kind: KindScheduled, Name: "nightly", AgentTypeID: "at-1", AgentSlug: "a",
		PromptTemplate: "p", PrincipalID: "trigger:" + uuid.NewString(), Enabled: true,
		ScheduleConfig: &ScheduleConfig{CronExpression: "* * * * *", Timezone: "UTC"},
	})
	// "wait" enqueues through EnqueuePending, which the fault hooks.
	trig.Overflow = OverflowWait
	if err := r.CreateTrigger(ctx, trig); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	t.Cleanup(func() {
		_, _ = r.pool.Exec(context.Background(), `DELETE FROM trigger_pending_deliveries WHERE trigger_id = $1`, trig.ID)
	})
	faulty := &faultyRepo{postgresRepository: r, refuseFireOf: trig.ID}
	svc := pgService(t, faulty)
	minute := time.Now().UTC().Truncate(time.Minute).Add(-2 * time.Minute)

	svc.TickScheduled(ctx, ScheduledTick{Trigger: *trig, ScheduledAt: minute})
	if d := pgCount(t, r, countDeliveries, tenant); d != 0 {
		t.Fatalf("deliveries after the failed tick = %d, want none", d)
	}

	faulty.refuseFireOf = ""
	sched, loc, err := ParseSchedule(trig.ScheduleConfig)
	if err != nil {
		t.Fatal(err)
	}
	changed := *trig
	changed.UpdatedAt = minute.Add(-time.Minute)
	NewScheduler(svc, r, silentLogger(), nil).reconcileMissed(ctx, changed, sched, loc, time.Now().UTC())

	var status string
	if err := r.pool.QueryRow(ctx, `SELECT status FROM trigger_deliveries WHERE trigger_id = $1 AND scheduled_at = $2`, trig.ID, minute).Scan(&status); err != nil {
		t.Fatalf("the missed minute: %v", err)
	}
	if status != StatusMissed {
		t.Errorf("status = %q, want %q", status, StatusMissed)
	}
	// The look back starts at the newest minute on record, zero for none.
	if last, err := r.LastScheduledMinute(ctx, trig.ID); err != nil || last.Before(minute) {
		t.Errorf("last scheduled minute = %s (%v), want %s or later", last, err, minute)
	}
	if last, err := r.LastScheduledMinute(ctx, "none"); err != nil || !last.IsZero() {
		t.Errorf("last scheduled minute of no trigger = %s (%v), want zero", last, err)
	}
}

// The write is of the whole row, so one made from an earlier read is refused.
func TestPostgres_UpdateSource_RefusesAStaleRow(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	read := func() *WebhookSource {
		got, err := r.GetSource(ctx, tenant, s.ID)
		if err != nil {
			t.Fatalf("GetSource: %v", err)
		}
		return got
	}
	stale, current := read(), read()
	current.SecretCiphertext = "rotated"
	if err := r.UpdateSource(ctx, current); err != nil {
		t.Fatalf("UpdateSource: %v", err)
	}

	stale.Enabled = false
	err := r.UpdateSource(ctx, stale)

	if !errors.Is(err, ErrSourceConflict) {
		t.Errorf("UpdateSource with a stale row = %v, want ErrSourceConflict", err)
	}
	if got := read(); !got.Enabled || got.SecretCiphertext != "rotated" {
		t.Errorf("after the refused write: enabled = %v, secret = %q", got.Enabled, got.SecretCiphertext)
	}
}

// Both writes of a whole trigger row are refused from an earlier read.
func TestPostgres_UpdateTrigger_RefusesAStaleRow(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	tr := &Trigger{
		ID: uuid.NewString(), TenantID: tenant, Kind: KindWebhook, SourceID: src.ID, Name: "review",
		AgentTypeID: "at-1", AgentSlug: "code-reviewer", PromptTemplate: "p", Enabled: true,
	}
	admissionDefaults(tr)
	if err := r.CreateTrigger(ctx, tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	read := func() *Trigger {
		got, err := r.GetTrigger(ctx, tenant, tr.ID)
		if err != nil {
			t.Fatalf("GetTrigger: %v", err)
		}
		return got
	}
	stale, current := read(), read()
	current.MatchCondition = map[string][]string{"env": {"staging"}}
	if err := r.UpdateTrigger(ctx, current, false, false); err != nil {
		t.Fatalf("UpdateTrigger: %v", err)
	}

	stale.Name = "renamed"
	for name, write := range map[string]func() error{
		"UpdateTrigger":         func() error { return r.UpdateTrigger(ctx, stale, false, false) },
		"UpdateDeclaredTrigger": func() error { return r.UpdateDeclaredTrigger(ctx, stale) },
	} {
		if err := write(); !errors.Is(err, ErrTriggerConflict) {
			t.Errorf("%s with a stale row = %v, want ErrTriggerConflict", name, err)
		}
	}
	if got := read(); got.Name != "review" || len(got.MatchCondition["env"]) != 1 {
		t.Errorf("after the refused writes: name = %q, filter = %v", got.Name, got.MatchCondition)
	}
}

// asRead gives tr the updated_at of its row, as an edit that has just read it
// holds. A write of a row changed since is refused.
func asRead(ctx context.Context, t *testing.T, r *postgresRepository, tr *Trigger) *Trigger {
	t.Helper()
	stored, err := r.GetTrigger(ctx, tr.TenantID, tr.ID)
	if err != nil {
		t.Fatalf("GetTrigger: %v", err)
	}
	tr.UpdatedAt = stored.UpdatedAt
	return tr
}

func TestPostgres_TakeOverAndReleaseTrigger(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, src.ID, "nightly", 1)
	uid := declarative.RepositoryUID("imp-1", declarative.KindTriggers, tr.Name)
	// Another factory has a trigger with the same name.
	twin := seedPendingTrigger(t, r, tenant, src.ID, "nightly", 1)
	if ids, err := r.APITriggersNamed(ctx, tenant, tr.Name); err != nil || len(ids) != 2 {
		t.Errorf("triggers of the name = %v, %v", ids, err)
	}
	stale := *asRead(ctx, t, r, tr)
	stale.UpdatedAt = stale.UpdatedAt.Add(-time.Second)
	if err := r.TakeOverTrigger(ctx, &stale, uid); !errors.Is(err, ErrTriggerConflict) {
		t.Errorf("a trigger that changed since it was read = %v", err)
	}
	if err := r.TakeOverTrigger(ctx, tr, uid); err != nil {
		t.Fatal(err)
	}
	if err := r.TakeOverTrigger(ctx, asRead(ctx, t, r, tr), "other"); !errors.Is(err, ErrTriggerConflict) {
		t.Errorf("taken over twice = %v", err)
	}
	// The other one can still be changed, and nobody new gets the name.
	twin = asRead(ctx, t, r, twin)
	twin.PromptTemplate = "other"
	if err := r.UpdateTrigger(ctx, twin, false, false); err != nil {
		t.Errorf("an edit of the other trigger = %v", err)
	}
	third := *twin
	third.ID = uuid.NewString()
	if err := r.CreateTrigger(ctx, &third); !errors.Is(err, ErrDeclaredNameTaken) {
		t.Errorf("a new trigger with the name = %v", err)
	}
	if err := r.DeleteTrigger(ctx, tenant, twin.ID); err != nil {
		t.Fatal(err)
	}
	got, err := r.GetDeclaredTrigger(ctx, tenant, tr.Name)
	if err != nil || got.ID != tr.ID || got.ResourceUID != uid {
		t.Fatalf("taken over = %+v, %v", got, err)
	}
	if !got.Imported {
		t.Error("the trigger does not say that an import holds it")
	}
	if err := r.ReleaseTriggers(ctx, tenant, strings.TrimSuffix(uid, "y")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.GetDeclaredTrigger(ctx, tenant, tr.Name); err != nil {
		t.Errorf("the release of a shorter name reached the trigger: %v", err)
	}
	if err := r.ReleaseTriggers(ctx, tenant, declarative.RepositoryUIDs("imp-1")); err != nil {
		t.Fatal(err)
	}
	if got, err := r.GetTrigger(ctx, tenant, tr.ID); err != nil || got.Source != declarative.SourceAPI || got.ResourceUID != "" {
		t.Errorf("released = %+v, %v", got, err)
	}
	// The factory of the import stays, and a trigger that starts no agent stays in it.
	var factory string
	if err := r.pool.QueryRow(ctx, `SELECT COALESCE(factory_id, '') FROM triggers WHERE id = $1`, tr.ID).Scan(&factory); err != nil || factory != "imp-1" {
		t.Errorf("the released trigger names factory %q, %v", factory, err)
	}
	// One trigger that is given back keeps what it had.
	if err := errors.Join(r.TakeOverTrigger(ctx, asRead(ctx, t, r, tr), "repository:imp-2:triggers/x"), r.ReleaseTriggers(ctx, tenant, "repository:imp-2:triggers/x")); err != nil {
		t.Fatal(err)
	}
	if err := r.pool.QueryRow(ctx, `SELECT COALESCE(factory_id, '') FROM triggers WHERE id = $1`, tr.ID).Scan(&factory); err != nil || factory != "imp-1" {
		t.Errorf("a trigger that was given back names factory %q, %v", factory, err)
	}
}

// Two deliveries on a full backlog evict at the same time. The second must not
// wait for the first, which holds what it evicted until its fan-out is stored.
func TestPostgres_TrimPendingDoesNotWaitForAnotherEviction(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, s.ID, "full", 1)
	for range 6 {
		if err := r.EnqueuePending(ctx, newPending(tenant, tr.ID)); err != nil {
			t.Fatalf("EnqueuePending: %v", err)
		}
	}
	evicted := map[string]int{}
	trim := func(ctx context.Context) {
		t.Helper()
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		rows, err := r.TrimPending(ctx, tr.ID, 3)
		if err != nil {
			t.Fatalf("TrimPending: %v", err)
		}
		for _, p := range rows {
			evicted[p.ID]++
		}
	}
	err := r.InTransaction(ctx, func(first context.Context) error {
		trim(first)
		if len(evicted) == 0 {
			t.Fatal("the first evicted nothing")
		}
		trim(ctx)
		return nil
	})
	if err != nil {
		t.Fatalf("InTransaction: %v", err)
	}
	for id, n := range evicted {
		if n != 1 {
			t.Errorf("%s was evicted %d times", id, n)
		}
	}
	if left := pgCount(t, r, countPending, tenant); left+len(evicted) != 6 {
		t.Errorf("%d wait and %d are evicted, want 6 together", left, len(evicted))
	}
}

// A burst of deliveries on triggers whose backlog is full: each evicts fires of
// the same older deliveries. They must not wait for each other in a circle, which
// Postgres breaks after a second by failing one of them.
func TestPostgres_IngestOnFullBacklogsAnswersAtOnce(t *testing.T) {
	r, tenant := testRepo(t)
	s := seedSignedSource(t, r, tenant)
	for range 6 {
		tr := seedHookTrigger(t, r, tenant, s.ID, uuid.NewString(), "")
		if _, err := r.pool.Exec(context.Background(), `UPDATE triggers SET max_queue_depth = 2 WHERE id = $1`, tr.ID); err != nil {
			t.Fatalf("shorten the backlog: %v", err)
		}
	}
	svc := pgService(t, &faultyRepo{postgresRepository: r})
	const n = 120
	start := time.Now()
	next := make(chan int)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			for i := range next {
				body := prBody("opened-"+strconv.Itoa(i), "main")
				headers := sign(pgHookSecret, body)
				headers.Set("X-GitHub-Delivery", "d-"+strconv.Itoa(i))
				if out, err := svc.Ingest(context.Background(), s.ID, headers, body); err != nil || out.Outcome != IngestAccepted {
					t.Errorf("delivery %d: %v, %v", i, out.Outcome, err)
				}
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
	if took := time.Since(start); took > 6*time.Second {
		t.Errorf("%d deliveries took %s", n, took)
	}
	// Every fire has its outcome or still waits, and no delivery that lost all of them reads as in progress.
	if got := pgCount(t, r, `SELECT (SELECT count(*) FROM trigger_pending_deliveries WHERE tenant_id = $1) +
		(SELECT count(*) FROM trigger_delivery_runs WHERE tenant_id = $1 AND status = 'dropped')`, tenant); got != n*6 {
		t.Errorf("%d fires are accounted for, want %d", got, n*6)
	}
	if got := pgCount(t, r, `SELECT count(*) FROM trigger_deliveries d WHERE tenant_id = $1 AND status = 'verified'
		AND NOT EXISTS (SELECT 1 FROM trigger_pending_deliveries p WHERE p.delivery_id = d.id)`, tenant); got != 0 {
		t.Errorf("%d deliveries read as in progress and have no fire left", got)
	}
}
