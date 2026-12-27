package triggers

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	inferenceclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
)

// A queued fire outlives a fault of the platform for a day: it waits, says why
// on its delivery, and starts once the fault is over.
func TestWorker_FireWaitsOutAPlatformFault(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name     string
		overflow string
		status   int
		age      time.Duration
		waits    bool
	}{
		{"keelgate-agents is down", OverflowWait, http.StatusServiceUnavailable, 0, true},
		{"still down after hours", OverflowWait, http.StatusServiceUnavailable, 23 * time.Hour, true},
		{"down for more than a day", OverflowWait, http.StatusServiceUnavailable, 25 * time.Hour, false},
		{"a start that is wrong", OverflowWait, http.StatusBadRequest, 0, false},
		{"a trigger that refuses", OverflowRefuse, http.StatusServiceUnavailable, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, deps := newTestService(t)
			trig := newAdmissionTrigger(t, deps, tc.overflow, 4, 32)
			id := enqueue(t, svc, deps, trig, 1)[0]
			deps.repo.agePending(trig.ID, tc.age)
			deps.agents.status = tc.status
			worker := NewWorker(svc, deps.repo, silentLogger())

			drainOnce(worker, ctx)
			runs, reason := deps.repo.deliveryRunsFor(id), deref(deps.repo.deliveryByID(id).Reason)
			if !tc.waits {
				if len(runs) != 1 || runs[0].Status != RunStatusFailed || len(deps.repo.pendingFor(trig.ID)) != 0 {
					t.Errorf("outcomes = %+v, want one failure and an empty queue", runs)
				}
				return
			}
			if len(runs) != 0 || !strings.HasPrefix(reason, "waiting to be tried again after a platform fault (") || strings.Contains(reason, ": ") || deps.repo.claimedCount() != 0 {
				t.Fatalf("outcomes = %+v, reason %q; want the fire waiting", runs, reason)
			}

			deps.agents.status = 0
			deps.repo.agePending(trig.ID, tc.age+time.Minute)
			deps.repo.expireWindows(trig.ID)
			drainOnce(worker, ctx)
			runs = deps.repo.deliveryRunsFor(id)
			if len(runs) != 1 || runs[0].Status != RunStatusDispatched {
				t.Errorf("outcomes = %+v, want the run started", runs)
			}
			if d := deps.repo.deliveryByID(id); d.Reason != nil {
				t.Errorf("reason = %q after the start, want none", *d.Reason)
			}
		})
	}
}

// A start that keelgate-agents refuses as a loop fails at once, says why, and says
// nothing against the trigger.
func TestDispatch_RefusedLoop(t *testing.T) {
	svc, deps := newTestService(t)
	trig := newAdmissionTrigger(t, deps, OverflowWait, 4, 32)
	id := enqueue(t, svc, deps, trig, 1)[0]
	deps.agents.status = http.StatusConflict
	deps.agents.runErrBody = `{"code":"conflict","message":"agents kept starting each other","details":{"reason":"run_loop"}}`
	drainOnce(NewWorker(svc, deps.repo, silentLogger()), context.Background())

	runs := deps.repo.deliveryRunsFor(id)
	if len(runs) != 1 || runs[0].Status != RunStatusFailed || deref(runs[0].Error) != "start run: the run was not started: agents kept starting each other" {
		t.Fatalf("outcomes = %+v (%q), want one failure that says why", runs, deref(runs[0].Error))
	}
	if n := deps.repo.triggers[trig.ID].ConsecutiveFailures; n != 0 {
		t.Errorf("consecutive failures = %d, want 0", n)
	}
	if got := dispatchFailureReason(agentsclient.ErrRunLoop); got != "run_loop" {
		t.Errorf("event reason = %q, want run_loop", got)
	}
}

// A start that the ticket limit holds back has an outcome of its own. It is no failure of the trigger, however often it
// happens, and it is not tried again by itself.
func TestDispatch_TicketLimit(t *testing.T) {
	svc, deps := newTestService(t)
	trig := newAdmissionTrigger(t, deps, OverflowWait, 4, 32)
	ids := enqueue(t, svc, deps, trig, autoPauseThreshold+2)
	deps.agents.status = http.StatusConflict
	deps.agents.runErrBody = `{"code":"conflict","message":"the runs of this ticket have reached its limit of $20.00","details":{"reason":"ticket_limit"}}`
	for range ids {
		drainOnce(NewWorker(svc, deps.repo, silentLogger()), context.Background())
	}

	for _, id := range ids {
		runs := deps.repo.deliveryRunsFor(id)
		if len(runs) != 1 || runs[0].Status != RunStatusOverLimit ||
			deref(runs[0].Error) != "start run: ticket limit reached: the runs of this ticket have reached its limit of $20.00" {
			t.Fatalf("outcomes = %+v, want one over the limit that says why", runs)
		}
	}
	if n := deps.agents.callCount(); n != len(ids) {
		t.Errorf("%d starts were asked for %d deliveries", n, len(ids))
	}
	if stored := deps.repo.triggers[trig.ID]; stored.ConsecutiveFailures != 0 || stored.AutoPausedAt != nil || !stored.Enabled {
		t.Errorf("the trigger counts %d failures, paused %v", stored.ConsecutiveFailures, stored.AutoPausedAt)
	}
	if got := dispatchFailureReason(agentsclient.ErrTicketLimit); got != "ticket_limit" {
		t.Errorf("event reason = %q, want ticket_limit", got)
	}
}

// The limit of a factory is told from that of a ticket, in the delivery and in its event.
func TestDispatch_FactoryLimit(t *testing.T) {
	svc, deps := newTestService(t)
	trig := newAdmissionTrigger(t, deps, OverflowWait, 4, 32)
	ids := enqueue(t, svc, deps, trig, 1)
	deps.agents.status = http.StatusConflict
	deps.agents.runErrBody = `{"code":"conflict","message":"the runs of this factory have reached its limit of $50.00","details":{"reason":"factory_limit"}}`
	drainOnce(NewWorker(svc, deps.repo, silentLogger()), context.Background())
	runs := deps.repo.deliveryRunsFor(ids[0])
	if len(runs) != 1 || runs[0].Status != RunStatusOverLimit ||
		deref(runs[0].Error) != "start run: factory limit reached: the runs of this factory have reached its limit of $50.00" {
		t.Errorf("outcomes = %+v, want one over the limit that says why", runs)
	}
	held := &heldPick{"start run: factory limit reached: its limit of $50.00"}
	for _, err := range []error{agentsclient.ErrFactoryLimit, held} {
		if got := dispatchFailureReason(err); got != "factory_limit" || failedPickStatus(err) != PickOverLimit || countsTowardAutoPause(err) {
			t.Errorf("%v: event reason = %q, want factory_limit", err, got)
		}
	}
}

// Each agent that the limit held back has its outcome, also when the dispatcher died before it wrote them.
func TestDispatchRouted_TicketLimit(t *testing.T) {
	svc, deps, model, src := routedHarness(t)
	model.resp = noulAnswers(0.9, 0.1, 0.8)
	tr := mustRouted(t, deps, src.ID, severalAgents)
	deps.agents.runErrBody = `{"code":"conflict","message":"at its limit of $20.00","details":{"reason":"ticket_limit"}}`
	deps.agents.statusFor = map[string]int{"at-a": http.StatusConflict, "at-b": http.StatusConflict, "at-c": http.StatusConflict}
	fireRouted(t, svc, deps, tr, "d1", nil)
	check := func(when string) {
		t.Helper()
		runs := deps.repo.deliveryRunsFor("d1")
		if len(runs) != 2 {
			t.Fatalf("%s: outcomes = %+v, want one for each chosen agent", when, runs)
		}
		for _, run := range runs {
			if run.Status != RunStatusOverLimit || !strings.Contains(deref(run.Error), "$20.00") {
				t.Errorf("%s: outcome = %s %q", when, run.Status, deref(run.Error))
			}
		}
		if n := deps.repo.triggers[tr.ID].ConsecutiveFailures; n != 0 {
			t.Errorf("%s: consecutive failures = %d, want 0", when, n)
		}
	}
	check("at once")

	deps.repo.mu.Lock()
	deps.repo.deliveryRuns = nil
	deps.repo.mu.Unlock()
	if _, err := svc.DispatchPending(context.Background(), PendingDelivery{TenantID: testTenant, TriggerID: tr.ID, DeliveryID: "d1"}); err != nil {
		t.Fatal(err)
	}
	check("resumed")
}

// With no fallback agent nothing else would take a delivery that the router could
// not be asked about. With one, the fallback takes it at once.
func TestDispatchRouted_WaitsForTheRouter(t *testing.T) {
	for _, fallback := range []*string{nil, new("at-c")} {
		svc, deps, model, src := routedHarness(t)
		tr := mustRouted(t, deps, src.ID, func(r *CreateTriggerRequest) { r.Routing.FallbackAgentTypeID = fallback })
		id := enqueue(t, svc, deps, *tr, 1)[0]
		model.err = inferenceclient.ErrUpstreamUnavailable
		worker := NewWorker(svc, deps.repo, silentLogger())
		drainOnce(worker, context.Background())
		runs := deps.repo.deliveryRunsFor(id)
		if fallback != nil {
			if len(runs) != 1 || runs[0].Status != RunStatusDispatched {
				t.Errorf("outcomes = %+v, want the fallback agent started", runs)
			}
			continue
		}
		if len(runs) != 0 || deps.repo.decisionFor(id) != nil {
			t.Fatalf("outcomes = %+v, want the fire waiting without a decision", runs)
		}
		model.err, model.resp = nil, decisionAnswers(0.9, "", 0)
		deps.repo.expireWindows(tr.ID)
		drainOnce(worker, context.Background())
		if runs = deps.repo.deliveryRunsFor(id); len(runs) != 1 || runs[0].Status != RunStatusDispatched {
			t.Errorf("outcomes = %+v, want the run started", runs)
		}
	}
}

// One agent of several that meets a fault is started later. The others are not
// started again, and the router is not asked again.
func TestSeveralAgents_StartsTheRestAfterAFault(t *testing.T) {
	svc, deps, model, src := routedHarness(t)
	tr := mustRouted(t, deps, src.ID, severalAgents)
	model.resp = noulAnswers(0.95, 0.9, 0.1)
	id := enqueue(t, svc, deps, *tr, 1)[0]
	deps.agents.statusFor = map[string]int{"at-b": http.StatusServiceUnavailable}
	worker := NewWorker(svc, deps.repo, silentLogger())
	drainOnce(worker, context.Background())
	if runs := deps.repo.deliveryRunsFor(id); len(runs) != 1 || len(deps.repo.pendingFor(tr.ID)) != 1 {
		t.Fatalf("outcomes = %+v, want one start on record and the fire waiting", runs)
	}

	deps.agents.statusFor = nil
	deps.repo.expireWindows(tr.ID)
	drainOnce(worker, context.Background())
	if runs := deps.repo.deliveryRunsFor(id); len(runs) != 2 || runs[1].Status != RunStatusDispatched {
		t.Errorf("outcomes = %+v, want two starts", runs)
	}
	if got := startedAgents(t, deps, id); !slices.Equal(got, []string{"at-a", "at-b"}) || model.callCount() != 1 {
		t.Errorf("started %v after %d questions, want at-a and at-b after one", got, model.callCount())
	}
}

// A message to a run has no key that stops a second copy, so it is sent again
// only when no connection stood.
func TestNeverSent(t *testing.T) {
	dial := &net.OpError{Op: "dial", Err: errors.New("connection refused")}
	if !neverSent(dial) || neverSent(&net.OpError{Op: "read", Err: errors.New("reset")}) || neverSent(agentsclient.ErrUpstreamUnavailable) {
		t.Error("only a failed dial was never sent")
	}
}

func TestPassingFault(t *testing.T) {
	for err, want := range map[error]bool{
		&net.OpError{Op: "dial", Err: errors.New("refused")}: true,
		&pgconn.PgError{Code: "57P01"}:                       true,
		&pgconn.PgError{Code: "22P05"}:                       false,
		&pgconn.PgError{}:                                    false,
		context.DeadlineExceeded:                             true,
		agentsclient.ErrForbidden:                            false,
		agentsclient.ErrAgentTypeNotFound:                    false,
		errMalformedAnswer:                                   false,
	} {
		if got := passingFault(err); got != want {
			t.Errorf("passingFault(%v) = %v, want %v", err, got, want)
		}
	}
}
