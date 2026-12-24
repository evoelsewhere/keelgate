package triggers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// suspendedTenants is a registry in which no tenant is active.
type suspendedTenants struct{}

func (suspendedTenants) Active(string) bool { return false }

func TestIngest_InactiveTenantAnswersAsAnUnknownSource(t *testing.T) {
	svc, deps := newTestService(t)
	src := mustSource(t, deps.sources)
	mustTrigger(t, deps.triggers, src.ID, nil, "review")
	svc.SetTenants(suspendedTenants{})
	body := prBody("opened", "main")

	_, err := svc.Ingest(context.Background(), src.ID, sign(src.Secret, body), body)

	if !errors.Is(err, ErrSourceNotFound) {
		t.Errorf("got %v, want ErrSourceNotFound", err)
	}
	if n := len(deps.repo.allDeliveries()); n != 0 {
		t.Errorf("stored %d deliveries", n)
	}
}

func TestFires_InactiveTenantStartsNothing(t *testing.T) {
	svc, deps := newTestService(t)
	manual := mustManualTrigger(t, deps.triggers)
	onEvent := mustEventTrigger(t, deps, eventReq("on-failure"))
	svc.SetTenants(suspendedTenants{})
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Minute)
	scheduled := Trigger{ID: "sched", TenantID: testTenant, Kind: KindScheduled, Overflow: OverflowReplace, MaxParallel: 1}

	_, err := svc.FireTrigger(ctx, testTenant, manual.ID, "user:1", FireTriggerRequest{Variables: map[string]string{"env": "prod"}})
	if !errors.Is(err, ErrTenantInactive) {
		t.Errorf("fire = %v, want ErrTenantInactive", err)
	}
	if _, err := svc.Redeliver(ctx, testTenant, "any", RedeliverRequest{}, "user:1", true); !errors.Is(err, ErrTenantInactive) {
		t.Errorf("redeliver = %v, want ErrTenantInactive", err)
	}
	svc.TickScheduled(ctx, ScheduledTick{Trigger: scheduled, ScheduledAt: now})
	svc.RecordMissedTick(ctx, scheduled, now.Add(-time.Minute), missedNoCatchUp)
	env := envelope(t, testTenant, "agents.run.failed.v1", 1, nil, map[string]any{"state": "failed"})
	if !json.Valid(env) {
		t.Fatal("the event is not JSON")
	}
	if err := svc.HandleEvent(ctx, env); err != nil {
		t.Fatalf("HandleEvent: %v", err)
	}
	// Only the two due minutes of the schedule are recorded.
	if n := len(deps.repo.allDeliveries()); n != 2 {
		t.Errorf("stored %d deliveries, want 2: none for %s", n, onEvent.ID)
	}

	svc.DispatchPending(ctx, PendingDelivery{TenantID: testTenant, DeliveryID: "d-1", TriggerID: manual.ID})
	if runs := deps.repo.deliveryRunsFor("d-1"); len(runs) != 1 || runs[0].Status != RunStatusDropped {
		t.Errorf("outcomes of a queued fire = %+v, want one dropped", runs)
	}
	if deps.agents.callCount() != 0 {
		t.Error("a run was started")
	}
}

// A schedule of a suspended organization leaves a record for each due minute, so none of them fires once the
// organization is active again.
func TestSchedules_InactiveTenantIsSkippedForGood(t *testing.T) {
	svc, deps := newTestService(t)
	svc.SetTenants(suspendedTenants{})
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Minute)
	trig := Trigger{ID: "sched", TenantID: testTenant, Kind: KindScheduled, Overflow: OverflowReplace, MaxParallel: 1}

	svc.TickScheduled(ctx, ScheduledTick{Trigger: trig, ScheduledAt: now})
	svc.RecordMissedTick(ctx, trig, now.Add(-time.Minute), missedNoCatchUp)

	all := deps.repo.allDeliveries()
	if len(all) != 2 {
		t.Fatalf("recorded %d deliveries, want one per due minute", len(all))
	}
	for _, d := range all {
		if d.Status != StatusSkipped || d.Reason == nil || !strings.Contains(*d.Reason, "suspended") {
			t.Errorf("status = %q, reason = %v, want skipped for the suspension", d.Status, d.Reason)
		}
	}
	// The organization is active again, and a late pass reaches the same minute.
	svc.SetTenants(nil)
	svc.TickScheduled(ctx, ScheduledTick{Trigger: trig, ScheduledAt: now})
	if n := len(deps.repo.pending); len(deps.repo.allDeliveries()) != 2 || n != 0 {
		t.Errorf("deliveries = %d, queued = %d, want 2 and 0", len(deps.repo.allDeliveries()), n)
	}
}
