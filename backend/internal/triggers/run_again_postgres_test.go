package triggers

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func seedLostRun(t *testing.T, r *postgresRepository, tenant string) (*Trigger, lostRun) {
	t.Helper()
	ctx := context.Background()
	tr := seedEventTrigger(t, r, tenant, "agents.run.failed.v1", true)
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM trigger_pending_deliveries WHERE trigger_id = $1`, tr.ID)
	})
	d := &Delivery{ID: uuid.NewString(), TenantID: tenant, TriggerID: &tr.ID, Kind: KindManual, Status: StatusVerified}
	if ok, err := r.InsertDelivery(ctx, d); err != nil || !ok {
		t.Fatalf("InsertDelivery = %v, %v", ok, err)
	}
	return tr, lostRun{RunID: uuid.NewString(), TenantID: tenant, TriggerID: tr.ID, DeliveryID: d.ID}
}

func lostFire(lost lostRun) *PendingDelivery {
	return &PendingDelivery{ID: uuid.NewString(), TenantID: lost.TenantID, TriggerID: lost.TriggerID, DeliveryID: lost.DeliveryID,
		Fields: map[string]string{lostRunField: lost.RunID, lostAgentField: "at-1"}}
}

func TestPostgres_QueueLostRunOnce(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr, lost := seedLostRun(t, r, tenant)

	// Several processes read the same event at once.
	var wg sync.WaitGroup
	won := make(chan bool, 8)
	for range cap(won) {
		wg.Go(func() {
			marked, _, err := r.QueueLostRun(ctx, lost, lostFire(lost), false)
			if err != nil {
				t.Errorf("QueueLostRun: %v", err)
			}
			if marked {
				won <- true
			}
		})
	}
	wg.Wait()
	if len(won) != 1 {
		t.Errorf("%d queued the run, want 1", len(won))
	}
	claimed, err := r.DrainPending(ctx, tr.ID)
	if err != nil || len(claimed) != 1 || claimed[0].Fields[lostRunField] != lost.RunID {
		t.Fatalf("queue = %+v, %v; want one fire that names the run", claimed, err)
	}
	// The fire has left the queue, and the event is read once more.
	if marked, _, err := r.QueueLostRun(ctx, lost, lostFire(lost), false); err != nil || marked {
		t.Errorf("later = %v, %v; want nothing", marked, err)
	}
	// A delivery of another tenant, or one that is gone, queues nothing and is no error.
	other := lost
	other.RunID, other.TenantID = uuid.NewString(), "other-"+tenant
	if marked, _, err := r.QueueLostRun(ctx, other, lostFire(other), false); err != nil || marked {
		t.Errorf("another tenant = %v, %v; want nothing", marked, err)
	}
}

func TestPostgres_QueueLostRunYields(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr, lost := seedLostRun(t, r, tenant)
	newer := uuid.NewString()
	if err := r.EnqueuePending(ctx, &PendingDelivery{ID: uuid.NewString(), TenantID: tenant, TriggerID: tr.ID, DeliveryID: newer}); err != nil {
		t.Fatal(err)
	}
	marked, by, err := r.QueueLostRun(ctx, lost, lostFire(lost), true)
	if err != nil || !marked || by != newer {
		t.Fatalf("QueueLostRun = %v, %q, %v; want it to yield to %s", marked, by, err, newer)
	}
	if waiting, err := r.DrainPending(ctx, tr.ID); err != nil || len(waiting) != 1 || waiting[0].DeliveryID != newer {
		t.Errorf("queue = %+v, %v; want the newer fire alone", waiting, err)
	}
}

// The option survives each of the three writes of a trigger, and is off for a row that never set it.
func TestPostgres_RunAgainOnLossIsStored(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedEventTrigger(t, r, tenant, "agents.run.failed.v1", true)
	read := func() *Trigger {
		t.Helper()
		got, err := r.GetTrigger(ctx, tenant, tr.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := read()
	if got.RunAgainOnLoss {
		t.Error("on by default")
	}
	got.RunAgainOnLoss = true
	if err := r.UpdateTrigger(ctx, got, false, false); err != nil {
		t.Fatal(err)
	}
	if got = read(); !got.RunAgainOnLoss {
		t.Error("an update did not store it")
	}
	got.RunAgainOnLoss = false
	if err := r.UpdateDeclaredTrigger(ctx, got); err != nil {
		t.Fatal(err)
	}
	if read().RunAgainOnLoss {
		t.Error("a declared update did not store it")
	}
	on := *got
	on.ID, on.Name, on.RunAgainOnLoss = uuid.NewString(), "on-"+uuid.NewString()[:8], true
	if err := r.CreateTrigger(ctx, &on); err != nil {
		t.Fatal(err)
	}
	if stored, err := r.GetTrigger(ctx, tenant, on.ID); err != nil || !stored.RunAgainOnLoss {
		t.Errorf("created = %+v, %v; want it on", stored, err)
	}
}

func TestPostgres_MoveRoutedRun(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	_, lost := seedLostRun(t, r, tenant)
	key := "acme/web#1"
	if _, err := r.InsertRoutingDecision(ctx, &RoutingDecision{DeliveryID: lost.DeliveryID, TriggerID: lost.TriggerID, TenantID: tenant,
		QuestionVersion: "v", Router: RouterDecision, Outcome: RouteOutcomeNewRun, JoinKey: &key, RunID: &lost.RunID}); err != nil {
		t.Fatal(err)
	}
	second := uuid.NewString()
	if err := r.MoveRoutedRun(ctx, lost, second); err != nil {
		t.Fatal(err)
	}
	if got, _, found, err := r.LatestJoinKeyRun(ctx, tenant, lost.TriggerID, key); err != nil || !found || got != second {
		t.Errorf("join key names %q, %v, %v; want the second run", got, found, err)
	}
}
