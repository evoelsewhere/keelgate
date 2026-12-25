package triggers

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPostgres_SettleCheck(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := admissionDefaults(&Trigger{ID: uuid.NewString(), TenantID: tenant, Kind: KindScheduled, Name: "hourly", AgentTypeID: "at-1", AgentSlug: "coder",
		PromptTemplate: "p", Enabled: true, ScheduleConfig: hourly(new("find"), 30)})
	if err := r.CreateTrigger(ctx, tr); err != nil {
		t.Fatal(err)
	}
	if got, err := r.GetTrigger(ctx, tenant, tr.ID); err != nil || got.ScheduleConfig.command() != "find" || got.ScheduleConfig.CommandTimeoutSeconds != 30 {
		t.Fatalf("stored = %+v, %v", got, err)
	}
	delivery := func(outcome bool) checkedRun {
		t.Helper()
		run := checkedRun{RunID: uuid.NewString(), TenantID: tenant, TriggerID: tr.ID, TriggerName: tr.Name, DeliveryID: uuid.NewString()}
		if _, err := r.InsertDelivery(ctx, &Delivery{ID: run.DeliveryID, TenantID: tenant, TriggerID: &tr.ID, Kind: KindScheduled, Status: StatusVerified, RunID: &run.RunID}); err != nil {
			t.Fatal(err)
		}
		if outcome {
			if err := r.InsertDeliveryRun(ctx, &DeliveryRun{ID: uuid.NewString(), TenantID: tenant, DeliveryID: run.DeliveryID, TriggerID: tr.ID, Status: RunStatusDispatched, RunID: &run.RunID}); err != nil {
				t.Fatal(err)
			}
		}
		return run
	}
	settle := func(run checkedRun, status string) bool {
		t.Helper()
		changed, err := r.SettleCheck(ctx, run, status, "why")
		if err != nil {
			t.Fatal(err)
		}
		return changed
	}

	// Many readers of the event settle it once.
	idle := delivery(true)
	var wg sync.WaitGroup
	won := make(chan bool, 8)
	for range cap(won) {
		wg.Go(func() {
			if ok, err := r.SettleCheck(ctx, idle, RunStatusNoWork, "why"); err != nil {
				t.Errorf("SettleCheck: %v", err)
			} else if ok {
				won <- true
			}
		})
	}
	wg.Wait()
	if len(won) != 1 {
		t.Errorf("settled %d times, want once", len(won))
	}
	if d, err := r.GetDelivery(ctx, tenant, idle.DeliveryID); err != nil || d.Status != StatusSkipped || d.RunID != nil || deref(d.Reason) != "why" {
		t.Errorf("delivery = %+v, %v; want it skipped without a run", d, err)
	}

	failed := delivery(true)
	if !settle(failed, RunStatusFailed) || settle(failed, RunStatusNoWork) {
		t.Error("a failed command was settled not once")
	}
	if d, err := r.GetDelivery(ctx, tenant, failed.DeliveryID); err != nil || d.Status != StatusFailed || deref(d.RunID) != failed.RunID {
		t.Errorf("delivery = %+v, %v; want it failed with its run", d, err)
	}

	// The start was never written.
	lost := delivery(false)
	if !settle(lost, RunStatusNoWork) || settle(lost, RunStatusNoWork) {
		t.Error("an outcome that was missing was written not once")
	}
	// A delivery that is gone gets no row.
	if settle(checkedRun{RunID: "r", TenantID: tenant, TriggerID: tr.ID, DeliveryID: uuid.NewString()}, RunStatusNoWork) {
		t.Error("an outcome of no delivery was written")
	}
	stats, _, err := r.TriggerStats(ctx, tenant, []string{tr.ID}, time.Now(), StatsWindow24h)
	if err != nil {
		t.Fatal(err)
	}
	if st := stats[tr.ID]; st.Started != 0 || st.Failed != 1 || st.StatusCounts[TriggerStatusSkipped] != 2 {
		t.Errorf("stats = %+v, want one failed and two skipped", st)
	}
}
