package triggers

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

func hourly(command *string, seconds int) *ScheduleConfig {
	return &ScheduleConfig{CronExpression: "0 * * * *", Timezone: "UTC", Command: command, CommandTimeoutSeconds: seconds}
}

func checkReq(sc *ScheduleConfig) CreateTriggerRequest {
	return CreateTriggerRequest{Kind: KindScheduled, Name: "hourly", AgentTypeID: "at-1", PromptTemplate: "Handle them.", ScheduleConfig: sc}
}

// checkedTrigger is a schedule with a command, and a delivery whose run was started.
func checkedTrigger(t *testing.T, svc *Service, deps *testDeps) (Trigger, string, string) {
	t.Helper()
	deps.agents.atCanEdit = true
	tr, err := deps.triggers.CreateTrigger(context.Background(), testTenant, personClaims(), checkReq(hourly(new("find-tickets"), 90)))
	if err != nil {
		t.Fatal(err)
	}
	id := enqueue(t, svc, deps, *tr, 1)[0]
	drainOnce(NewWorker(svc, deps.repo, silentLogger()), context.Background())
	runs := deps.repo.deliveryRunsFor(id)
	if len(runs) != 1 || runs[0].Status != RunStatusDispatched {
		t.Fatalf("outcomes = %+v, want the run started", runs)
	}
	return *tr, id, deref(runs[0].RunID)
}

func checkEvent(t *testing.T, typ events.Type, run string, tr Trigger, delivery string, entity map[string]any) []byte {
	t.Helper()
	all := map[string]any{"id": run, "agent": "code-reviewer", "trigger_id": tr.ID, "delivery_id": delivery}
	maps.Copy(all, entity)
	return envelope(t, testTenant, string(typ), 0, []string{tr.ID}, all)
}

func TestSchedule_CommandGoesWithTheStart(t *testing.T) {
	svc, deps := newTestService(t)
	checkedTrigger(t, svc, deps)
	call, _ := deps.agents.lastCall()
	if call.check == nil || *call.check != (agentsclient.RunCheck{Command: "find-tickets", TimeoutSeconds: 90}) {
		t.Errorf("check = %+v, want the command and its limit", call.check)
	}
}

// At the ticket limit a schedule with a command starts nothing, and that is no failure of its command.
func TestSchedule_CommandAtTheTicketLimit(t *testing.T) {
	svc, deps := newTestService(t)
	tr, _, _ := checkedTrigger(t, svc, deps)
	deps.agents.status = http.StatusConflict
	deps.agents.runErrBody = `{"message":"the runs of this ticket have reached its limit of $20.00","details":{"reason":"ticket_limit"}}`
	id := "d-limit"
	if err := deps.repo.EnqueuePending(context.Background(), &PendingDelivery{ID: "p-limit", TenantID: testTenant, TriggerID: tr.ID, DeliveryID: id}); err != nil {
		t.Fatal(err)
	}
	drainOnce(NewWorker(svc, deps.repo, silentLogger()), context.Background())
	if got := deps.repo.outcomeStatuses(id); !slices.Equal(got, []string{RunStatusOverLimit}) {
		t.Errorf("outcomes = %v, want over_limit alone", got)
	}
	if n := deps.repo.triggers[tr.ID].ConsecutiveFailures; n != 0 || len(deps.repo.pendingFor(tr.ID)) != 0 {
		t.Errorf("%d failures in a row, %d fires wait; want none", n, len(deps.repo.pendingFor(tr.ID)))
	}
}

func TestSettleCheck(t *testing.T) {
	failed := map[string]any{"error": "check_failed"}
	for name, tc := range map[string]struct {
		typ      events.Type
		entity   map[string]any
		status   string
		failures int
	}{
		"no work":                {events.RunNoWork, nil, RunStatusNoWork, 0},
		"a failed command":       {events.RunFailed, failed, RunStatusFailed, 4},
		"cut off":                {events.RunFailed, map[string]any{"error": "check_failed", "cut_off": true}, RunStatusFailed, 3},
		"work":                   {events.RunStarted, nil, RunStatusDispatched, 0},
		"a run that fails later": {events.RunFailed, map[string]any{"error": "agent_error"}, RunStatusDispatched, 3},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			svc, deps := newTestService(t)
			tr, id, run := checkedTrigger(t, svc, deps)
			deps.repo.triggers[tr.ID].ConsecutiveFailures = 3
			// The event is read twice, as after a restart before the cursor moved.
			for range 2 {
				if err := svc.HandleEvent(ctx, checkEvent(t, tc.typ, run, tr, id, tc.entity)); err != nil {
					t.Fatal(err)
				}
			}
			if got := deps.repo.outcomeStatuses(id); !slices.Equal(got, []string{tc.status}) {
				t.Errorf("outcomes = %v, want %s", got, tc.status)
			}
			if n := deps.repo.triggers[tr.ID].ConsecutiveFailures; n != tc.failures {
				t.Errorf("%d failures in a row, want %d", n, tc.failures)
			}
		})
	}
}

// A start alone says nothing about the command, or a command that always fails would never pause its trigger.
func TestSchedule_StartIsNoSuccessYet(t *testing.T) {
	svc, deps := newTestService(t)
	tr, _, _ := checkedTrigger(t, svc, deps)
	deps.repo.triggers[tr.ID].ConsecutiveFailures = 5
	stored, _ := deps.repo.GetTrigger(context.Background(), testTenant, tr.ID)
	svc.recordStarted(context.Background(), *stored, "d-other", RunStatusDispatched, "r-other")
	if n := deps.repo.triggers[tr.ID].ConsecutiveFailures; n != 5 {
		t.Errorf("%d failures in a row, want 5", n)
	}
}

// A dispatcher died after the run started and before it wrote so. The event settles the delivery, and the fire that is
// taken again adds nothing.
func TestSettleCheck_BeforeTheStartWasRecorded(t *testing.T) {
	ctx := context.Background()
	svc, deps := newTestService(t)
	tr, id, run := checkedTrigger(t, svc, deps)
	deps.repo.dropDeliveryRuns(id)
	if err := svc.HandleEvent(ctx, checkEvent(t, events.RunNoWork, run, tr, id, nil)); err != nil {
		t.Fatal(err)
	}
	svc.recordStarted(ctx, tr, id, RunStatusDispatched, run)
	if got := deps.repo.outcomeStatuses(id); !slices.Equal(got, []string{RunStatusNoWork}) {
		t.Errorf("outcomes = %v, want no_work alone", got)
	}
}

func TestScheduleCommand_Refused(t *testing.T) {
	agent := &token.PlatformClaims{Keelgate: token.KeelgateClaims{TenantID: testTenant, PrincipalType: token.PrincipalTypeAgent}}
	routed := checkReq(hourly(new("c"), 0))
	routed.AgentTypeID, routed.TargetKind = "", TargetKindRouted
	routed.Routing = &RoutingConfig{Candidates: []string{"at-a", "at-b"}, Model: "liquid/d1", Confidence: "balanced"}
	for name, tc := range map[string]struct {
		claims *token.PlatformClaims
		noEdit bool
		req    CreateTriggerRequest
		want   error
	}{
		"an agent":                       {claims: agent, req: checkReq(hourly(new("c"), 0)), want: ErrCheckPerson},
		"without the right to change it": {noEdit: true, req: checkReq(hourly(new("c"), 0)), want: ErrCheckNeedsEdit},
		"a router":                       {req: routed, want: ErrValidation},
		"space":                          {req: checkReq(hourly(new("  "), 0)), want: ErrValidation},
		"a NUL":                          {req: checkReq(hourly(new("a\x00"), 0)), want: ErrValidation},
		"too long":                       {req: checkReq(hourly(new(strings.Repeat("a", maxCheckCommandBytes+1)), 0)), want: ErrValidation},
		"too much time":                  {req: checkReq(hourly(new("c"), 601)), want: ErrValidation},
		"a time limit without a command": {req: checkReq(hourly(nil, 30)), want: ErrValidation},
	} {
		t.Run(name, func(t *testing.T) {
			_, deps := newTestService(t)
			deps.agents.atCanEdit = !tc.noEdit
			claims := tc.claims
			if claims == nil {
				claims = personClaims()
			}
			if _, err := deps.triggers.CreateTrigger(context.Background(), testTenant, claims, tc.req); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if len(deps.repo.triggers) != 0 {
				t.Error("a trigger was stored")
			}
		})
	}
}

func TestUpdateScheduleCommand(t *testing.T) {
	ctx := context.Background()
	agent := &token.PlatformClaims{Keelgate: token.KeelgateClaims{TenantID: testTenant, PrincipalType: token.PrincipalTypeAgent}}
	svc, deps := newTestService(t)
	tr, _, _ := checkedTrigger(t, svc, deps)
	update := func(claims *token.PlatformClaims, req UpdateTriggerRequest) (*Trigger, error) {
		return deps.triggers.UpdateTrigger(ctx, testTenant, tr.ID, claims, req)
	}
	// A client that does not know commands edits the times, and an agent may do that too.
	sc := hourly(nil, 0)
	sc.CronExpression = "30 * * * *"
	got, err := update(agent, UpdateTriggerRequest{ScheduleConfig: sc})
	if err != nil || got.ScheduleConfig.command() != "find-tickets" || got.ScheduleConfig.CommandTimeoutSeconds != 90 || got.ScheduleConfig.CronExpression != "30 * * * *" {
		t.Fatalf("schedule = %+v, %v; want the command kept", got, err)
	}
	if _, err = update(agent, UpdateTriggerRequest{ScheduleConfig: hourly(new("other"), 0)}); !errors.Is(err, ErrCheckPerson) {
		t.Errorf("an agent changes the command: %v, want ErrCheckPerson", err)
	}
	deps.agents.atCanEdit = false
	if _, err = update(personClaims(), UpdateTriggerRequest{ScheduleConfig: hourly(new("other"), 0)}); !errors.Is(err, ErrCheckNeedsEdit) {
		t.Errorf("without the right to change the agent: %v, want ErrCheckNeedsEdit", err)
	}
	// The command would run with the rights of another agent.
	if _, err = update(personClaims(), UpdateTriggerRequest{AgentTypeID: new("at-2")}); !errors.Is(err, ErrCheckNeedsEdit) {
		t.Errorf("another agent: %v, want ErrCheckNeedsEdit", err)
	}
	// Taking it away needs no more than the right to run the agent.
	if got, err = update(personClaims(), UpdateTriggerRequest{ScheduleConfig: hourly(new(""), 0)}); err != nil || got.ScheduleConfig.Command != nil {
		t.Errorf("schedule = %+v, %v; want no command", got, err)
	}
}

func TestDeclaredScheduleCommand(t *testing.T) {
	spec := v1alpha1.TriggerSpec{Kind: KindScheduled, Agent: "code-reviewer", PromptTemplate: "p", Enabled: true,
		Schedule: &v1alpha1.Schedule{CronExpression: "0 * * * *", Timezone: "UTC", Command: "find-tickets", CommandTimeoutSeconds: 30}}
	item := triggerItem(t, "uid-1", spec, agentRefs(""))
	_, deps := newTestService(t)
	res, err := deps.triggers.Apply(context.Background(), item)
	if err != nil || res.Outcome != declarative.OutcomeProjected {
		t.Fatalf("Apply = %+v, %v", res, err)
	}
	if sc := deps.repo.triggers[res.ID].ScheduleConfig; sc.command() != "find-tickets" || sc.CommandTimeoutSeconds != 30 {
		t.Errorf("schedule = %+v", sc)
	}
	item.UID, item.Import = "repo-uid", &declarative.ImportTerms{Ceiling: []string{"*"}}
	_, deps = newTestService(t)
	if res, err = deps.triggers.Apply(context.Background(), item); err != nil || res.Outcome != declarative.OutcomeInvalid || !strings.Contains(res.Message, "spec.schedule.command") {
		t.Errorf("from a repository: %+v, %v; want it refused", res, err)
	}
}
