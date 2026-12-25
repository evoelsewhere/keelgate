package triggers

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
)

// lostTrigger is a trigger that asks for a second run, with a delivery whose run r-1 of agent at-1 was started.
func lostTrigger(t *testing.T, svc *Service, deps *testDeps, overflow string) (Trigger, string) {
	t.Helper()
	trig := newAdmissionTrigger(t, deps, overflow, 4, 32)
	deps.repo.triggers[trig.ID].RunAgainOnLoss = true
	id := enqueue(t, svc, deps, trig, 1)[0]
	drainOnce(NewWorker(svc, deps.repo, silentLogger()), context.Background())
	if runs := deps.repo.deliveryRunsFor(id); len(runs) != 1 || runs[0].Status != RunStatusDispatched {
		t.Fatalf("outcomes = %+v, want the first run started", runs)
	}
	return trig, id
}

// runFailedEvent is the event of a failed run of the trigger's delivery.
func runFailedEvent(t *testing.T, run, trigger, delivery string, entity map[string]any) []byte {
	t.Helper()
	all := map[string]any{"id": run, "agent_id": "at-1", "agent": "code-reviewer", "state": "failed", "error": "subprocess_exit",
		"trigger_id": trigger, "delivery_id": delivery, "cut_off": true}
	maps.Copy(all, entity)
	return envelope(t, testTenant, string(events.RunFailed), 0, []string{trigger}, all)
}

func TestLostRun_StartsOnceMore(t *testing.T) {
	for _, overflow := range []string{OverflowWait, OverflowReplace, OverflowRefuse} {
		t.Run(overflow, func(t *testing.T) {
			ctx := context.Background()
			svc, deps := newTestService(t)
			trig, id := lostTrigger(t, svc, deps, overflow)
			ev := runFailedEvent(t, "r-1", trig.ID, id, nil)
			// The event is read twice, as after a restart before the cursor moved.
			for range 2 {
				if err := svc.HandleEvent(ctx, ev); err != nil {
					t.Fatal(err)
				}
			}
			if n := len(deps.repo.pendingFor(trig.ID)); n != 1 {
				t.Fatalf("%d fires wait, want 1", n)
			}
			drainOnce(NewWorker(svc, deps.repo, silentLogger()), ctx)

			if deps.agents.callCount() != 2 {
				t.Fatalf("%d starts, want 2", deps.agents.callCount())
			}
			call, _ := deps.agents.lastCall()
			if call.rerunOf != "r-1" || call.deliveryID != id || call.triggerID != trig.ID || call.agentTypeID != "at-1" || call.initialMessage != "" {
				t.Errorf("start = %+v, want the lost run named and no message of its own", call)
			}
			runs := deps.repo.deliveryRunsFor(id)
			if len(runs) != 2 || runs[1].Status != RunStatusDispatched || deref(runs[1].RunID) == deref(runs[0].RunID) {
				t.Errorf("outcomes = %+v, want two started runs", runs)
			}

			// The second run is lost as well.
			if err := svc.HandleEvent(ctx, runFailedEvent(t, "r-2", trig.ID, id, map[string]any{"rerun_of": "r-1"})); err != nil {
				t.Fatal(err)
			}
			if n := len(deps.repo.pendingFor(trig.ID)); n != 0 {
				t.Errorf("%d fires wait after the second loss, want none", n)
			}
		})
	}
}

func TestLostRun_OnlyFaultsOfThePlatformAndOnlyWhenAsked(t *testing.T) {
	for name, tc := range map[string]struct {
		entity map[string]any
		off    bool
	}{
		"the option is off":          {nil, true},
		"an error of the agent":      {map[string]any{"error": "agent_error", "cut_off": false}, false},
		"its process exited":         {map[string]any{"cut_off": false}, false},
		"out of memory":              {map[string]any{"error": "out_of_memory", "cut_off": false}, false},
		"stalled":                    {map[string]any{"error": "run_stalled", "cut_off": false}, false},
		"a run of no trigger":        {map[string]any{"trigger_id": ""}, false},
		"a person's run again of it": {map[string]any{"trigger_id": "", "delivery_id": "", "rerun_of": "r-1"}, false},
		"an unknown delivery":        {map[string]any{"delivery_id": "gone"}, false},
		"an unknown trigger":         {map[string]any{"trigger_id": "gone"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			svc, deps := newTestService(t)
			trig, id := lostTrigger(t, svc, deps, OverflowWait)
			deps.repo.triggers[trig.ID].RunAgainOnLoss = !tc.off
			if err := svc.HandleEvent(context.Background(), runFailedEvent(t, "r-1", trig.ID, id, tc.entity)); err != nil {
				t.Fatal(err)
			}
			if n := len(deps.repo.pendingFor(trig.ID)); n != 0 {
				t.Errorf("%d fires wait, want none", n)
			}
		})
	}
}

// What changed while the lost run waited for its second start decides, and the delivery says why nothing started.
func TestLostRun_NotStartedSaysWhy(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*testDeps, *Trigger)
		want   string
		status string
	}{
		"turned off":    {func(_ *testDeps, tr *Trigger) { tr.RunAgainOnLoss = false }, reasonLostOptionOff, RunStatusDropped},
		"another agent": {func(_ *testDeps, tr *Trigger) { tr.AgentTypeID = "at-9" }, reasonLostOtherTarget, RunStatusDropped},
		"refused by agents": {func(d *testDeps, _ *Trigger) {
			d.agents.status = http.StatusConflict
			d.agents.runErrBody = `{"message":"this run is not started again: it got another message before it was lost","details":{"reason":"rerun_refused"}}`
		}, "it got another message before it was lost", RunStatusDropped},
		"the ticket is at its limit": {func(d *testDeps, _ *Trigger) {
			d.agents.status = http.StatusConflict
			d.agents.runErrBody = `{"message":"the runs of this ticket have reached its limit of $20.00","details":{"reason":"ticket_limit"}}`
		}, "its limit of $20.00", RunStatusOverLimit},
		"no right any more": {func(d *testDeps, _ *Trigger) { d.agents.status = http.StatusForbidden }, "", RunStatusDenied},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			svc, deps := newTestService(t)
			trig, id := lostTrigger(t, svc, deps, OverflowWait)
			if err := svc.HandleEvent(ctx, runFailedEvent(t, "r-1", trig.ID, id, nil)); err != nil {
				t.Fatal(err)
			}
			tc.change(deps, deps.repo.triggers[trig.ID])
			drainOnce(NewWorker(svc, deps.repo, silentLogger()), ctx)
			runs := deps.repo.deliveryRunsFor(id)
			if len(runs) != 2 || runs[1].Status != tc.status || !strings.Contains(deref(runs[1].Error), tc.want) {
				t.Errorf("outcomes = %+v, want %s with %q", runs, tc.status, tc.want)
			}
			if n := len(deps.repo.pendingFor(trig.ID)); n != 0 {
				t.Errorf("%d fires wait, want none", n)
			}
			if n := deps.repo.triggers[trig.ID].ConsecutiveFailures; (n > 0) != (tc.status == RunStatusDenied) {
				t.Errorf("consecutive failures = %d after %s", n, tc.status)
			}
		})
	}
}

// A trigger that keeps the newest fire only does not put a lost, older one before it.
func TestLostRun_YieldsToANewerFire(t *testing.T) {
	ctx := context.Background()
	svc, deps := newTestService(t)
	trig, id := lostTrigger(t, svc, deps, OverflowReplace)
	if err := deps.repo.EnqueuePending(ctx, &PendingDelivery{ID: "p-new", TenantID: testTenant, TriggerID: trig.ID, DeliveryID: "d-new"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.HandleEvent(ctx, runFailedEvent(t, "r-1", trig.ID, id, nil)); err != nil {
		t.Fatal(err)
	}
	if waiting := deps.repo.pendingFor(trig.ID); len(waiting) != 1 || waiting[0].DeliveryID != "d-new" {
		t.Errorf("waiting = %+v, want the newer fire alone", waiting)
	}
	runs := deps.repo.deliveryRunsFor(id)
	if len(runs) != 2 || runs[1].Status != RunStatusSuperseded || deref(runs[1].SupersededBy) != "d-new" {
		t.Errorf("outcomes = %+v, want the lost run recorded as replaced", runs)
	}
}

// keelgate-agents is often away in the moment a deployment cost the run, so the second start waits for it.
func TestLostRun_WaitsOutAFault(t *testing.T) {
	ctx := context.Background()
	svc, deps := newTestService(t)
	trig, id := lostTrigger(t, svc, deps, OverflowRefuse)
	if err := svc.HandleEvent(ctx, runFailedEvent(t, "r-1", trig.ID, id, nil)); err != nil {
		t.Fatal(err)
	}
	deps.agents.status = http.StatusServiceUnavailable
	worker := NewWorker(svc, deps.repo, silentLogger())
	drainOnce(worker, ctx)
	if len(deps.repo.pendingFor(trig.ID)) != 1 {
		t.Fatal("the fire did not wait")
	}
	deps.agents.status = 0
	deps.repo.expireWindows(trig.ID)
	drainOnce(worker, ctx)
	if got := deps.repo.outcomeStatuses(id); !slices.Equal(got, []string{RunStatusDispatched, RunStatusDispatched}) {
		t.Errorf("outcomes = %v, want both runs", got)
	}
}

// An event that could not be handled is read again, so its error must reach the consumer.
func TestLostRun_DatabaseFaultIsReadAgain(t *testing.T) {
	svc, deps := newTestService(t)
	trig, id := lostTrigger(t, svc, deps, OverflowWait)
	deps.repo.txErr = errors.New("connection refused")
	if err := svc.HandleEvent(context.Background(), runFailedEvent(t, "r-1", trig.ID, id, nil)); err == nil {
		t.Error("HandleEvent = nil, want the fault")
	}
}
