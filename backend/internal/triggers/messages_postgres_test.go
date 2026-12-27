package triggers

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func seedMessageTrigger(t *testing.T, r *postgresRepository, tenant string) *Trigger {
	t.Helper()
	tr := admissionDefaults(&Trigger{ID: uuid.NewString(), TenantID: tenant, Kind: KindEvent, Name: "tell-" + uuid.NewString()[:8],
		TargetKind: TargetKindMessage, EventType: "agents.run.failed.v1", Enabled: true,
		Message: &MessageTarget{Channel: MessageWebhook, URLHost: "hooks.example.com", SigningKey: "never-stored", sealed: "sealed-1"}})
	if err := r.CreateTrigger(context.Background(), tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	return tr
}

func TestPostgres_MessageTrigger(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedMessageTrigger(t, r, tenant)
	got, err := r.GetTrigger(ctx, tenant, tr.ID)
	if err != nil {
		t.Fatal(err)
	}
	if m := got.Message; got.TargetKind != TargetKindMessage || got.AgentTypeID != "" || m == nil || m.URLHost != "hooks.example.com" || m.sealed != "sealed-1" || m.SigningKey != "" {
		t.Fatalf("stored = %+v, message %+v", got, got.Message)
	}
	got.Message = &MessageTarget{Channel: MessageSlack, Integration: "team-slack", SlackChannel: "C0123ABCD"}
	got.FactoryID = "f-1"
	if err := r.UpdateTrigger(ctx, got, false, false); err != nil {
		t.Fatal(err)
	}
	if moved, err := r.GetTrigger(ctx, tenant, tr.ID); err != nil || moved.FactoryID != "f-1" {
		t.Errorf("moved = %+v, %v", moved, err)
	}
	if got, err = r.GetTrigger(ctx, tenant, tr.ID); err != nil || got.Message.SlackChannel != "C0123ABCD" || got.Message.sealed != "" {
		t.Errorf("updated = %+v, %v; want Slack and no address left", got.Message, err)
	}

	// Both new outcomes pass the table's check, and a sent message settles its delivery.
	for status, want := range map[string]string{RunStatusSent: StatusDispatched, RunStatusRepeated: StatusSkipped} {
		d := &Delivery{ID: uuid.NewString(), TenantID: tenant, Kind: KindEvent, EventID: uuid.NewString(), Status: StatusVerified}
		if ok, err := r.InsertEventDelivery(ctx, d); err != nil || !ok {
			t.Fatalf("InsertEventDelivery = %v, %v", ok, err)
		}
		if err := r.InsertDeliveryRun(ctx, &DeliveryRun{ID: uuid.NewString(), TenantID: tenant, DeliveryID: d.ID, TriggerID: tr.ID, Status: status}); err != nil {
			t.Fatalf("%s: %v", status, err)
		}
		if err := r.DeriveDeliveryStatus(ctx, d.ID); err != nil {
			t.Fatal(err)
		}
		if stored, err := r.GetDelivery(ctx, tenant, d.ID); err != nil || stored.Status != want {
			t.Errorf("%s: delivery is %+v, %v; want %s", status, stored, err, want)
		}
	}
	stats, _, err := r.TriggerStats(ctx, tenant, []string{tr.ID}, time.Now(), StatsWindow24h)
	if err != nil {
		t.Fatal(err)
	}
	if st := stats[tr.ID]; st.Started != 1 || st.Deliveries != 2 || st.StatusCounts[TriggerStatusSkipped] != 1 || st.LastFiredAt == nil {
		t.Errorf("stats = %+v, want one started and one skipped", st)
	}
}

func TestPostgres_ClaimMessage(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedMessageTrigger(t, r, tenant)
	claim := func(key, delivery string) bool {
		t.Helper()
		ok, err := r.ClaimMessage(ctx, tenant, tr.ID, key, delivery, messageWindow)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	// Two workers have the same thing to say at once.
	var wg sync.WaitGroup
	won := make(chan string, 8)
	for range cap(won) {
		wg.Go(func() {
			d := uuid.NewString()
			ok, err := r.ClaimMessage(ctx, tenant, tr.ID, "k", d, messageWindow)
			if err != nil {
				t.Errorf("ClaimMessage: %v", err)
			}
			if ok {
				won <- d
			}
		})
	}
	wg.Wait()
	close(won)
	if len(won) != 1 {
		t.Fatalf("%d claimed it, want 1", len(won))
	}
	first := <-won
	if !claim("k", first) {
		t.Error("the delivery that holds it did not get it again after a restart")
	}
	if claim("k", "other") || !claim("k2", "other") {
		t.Error("another delivery got the same thing, or not another thing")
	}
	// Only the holder gives it back.
	if err := r.ReleaseMessage(ctx, tr.ID, "k", "other"); err != nil || claim("k", "other") {
		t.Errorf("another delivery released it: %v", err)
	}
	if err := r.ReleaseMessage(ctx, tr.ID, "k", first); err != nil || !claim("k", "other") {
		t.Errorf("after the release: %v, want it free", err)
	}
	// An hour later it may be said again.
	if _, err := r.pool.Exec(ctx, `UPDATE trigger_messages SET said_at = now() - interval '61 minutes' WHERE trigger_id = $1 AND key = 'k'`, tr.ID); err != nil {
		t.Fatal(err)
	}
	if !claim("k", "later") {
		t.Error("still refused after an hour")
	}
	if _, err := r.pool.Exec(ctx, `UPDATE trigger_messages SET said_at = now() - interval '2 days' WHERE trigger_id = $1 AND key = 'k2'`, tr.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := r.PruneMessages(ctx, 24*messageWindow); err != nil || n < 1 {
		t.Errorf("PruneMessages = %d, %v; want the old row gone", n, err)
	}
	// They go with their trigger.
	if err := r.DeleteTrigger(ctx, tenant, tr.ID); err != nil {
		t.Errorf("DeleteTrigger: %v", err)
	}
}
