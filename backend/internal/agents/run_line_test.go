package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
)

// Every way a start is given up for has the reason a person reads.
func TestWaitOf(t *testing.T) {
	short := &dockerruntime.ShortError{Needed: 6 << 30, Sandbox: 5 << 30, Free: 1 << 30}
	for name, tc := range map[string]struct {
		cause error
		want  *RunWait
	}{
		"a sandbox that does not fit": {fmt.Errorf("%w: %w: %w", errNoReadyInstance, errHostFull, short),
			&RunWait{Reason: WaitMemory, Needed: 6 << 30, Sandbox: 5 << 30, Free: 1 << 30}},
		"a pool the host cannot refill": {fmt.Errorf("%w: %w", errNoReadyInstance, fmt.Errorf("%w for tenant t: %w: %w", errNoPoolInstance, errHostFull, short)),
			&RunWait{Reason: WaitMemory, Needed: 6 << 30, Sandbox: 5 << 30, Free: 1 << 30}},
		"an agent at its limit":     {errAgentAtTotal, &RunWait{Reason: WaitAgentLimit}},
		"full containers":           {errNoFreeInstance, &RunWait{Reason: WaitAgentFull}},
		"a container that comes up": {fmt.Errorf("%w: %w", errNoReadyInstance, errAgentCold), &RunWait{Reason: WaitContainer}},
		"an agent being set up":     {errAgentProvisioning, &RunWait{Reason: WaitAgentSetup}},
		"a scheduler that stops":    {errSchedulerStopping, nil},
	} {
		if got := waitOf(tc.cause); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: wait = %+v, want %+v", name, got, tc.want)
		}
	}
}

// A run that gave up its start stores what it waits for with the release, and nothing else.
func TestScheduler_ReleaseStoresWhatTheRunWaitsFor(t *testing.T) {
	f, repo, rt, _ := schedulerService(t)
	rt.noReady, rt.bindOK = true, true
	rt.bindErr = fmt.Errorf("%w: %w: %w", errNoPoolInstance, errHostFull, &dockerruntime.ShortError{Needed: 2 << 30, Free: 1 << 30})
	run, err := f.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-1", InitialMessage: "fix the build"})
	if err != nil {
		t.Fatal(err)
	}
	claimed, claimedAt := claimRun(repo, run.ID)
	f.run.startClaimed(context.Background(), claimed, claimedAt)
	if want := []*RunWait{{Reason: WaitMemory, Needed: 2 << 30, Free: 1 << 30}}; !reflect.DeepEqual(repo.waits, want) {
		t.Errorf("stored waits = %+v, want %+v", repo.waits, want)
	}
}

// Of two runs that need the memory of a container, the first in line binds it.
func TestScheduler_ARunBindsNothingBeforeTheOneAheadOfIt(t *testing.T) {
	for name, tc := range map[string]struct {
		ahead     runAhead
		wantBinds int
	}{
		"one that needs as much":        {runAhead{ID: "first", TenantID: "t1", Needed: 1 << 30, Free: 1 << 20}, 0},
		"one that also needs a sandbox": {runAhead{ID: "first", TenantID: "t1", Needed: 5 << 30, Sandbox: 4 << 30}, 1},
		"one of another tenant's pool":  {runAhead{ID: "first", TenantID: "t2", Needed: 1 << 30}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			f, repo, rt, _ := schedulerService(t)
			rt.noReady, rt.bindOK, rt.memoryLimit = true, true, 1<<30
			repo.ahead = []runAhead{tc.ahead}
			run, err := f.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-1", InitialMessage: "fix the build"})
			if err != nil {
				t.Fatal(err)
			}
			claimed, claimedAt := claimRun(repo, run.ID)
			f.run.startClaimed(context.Background(), claimed, claimedAt)
			if len(rt.bound) != tc.wantBinds {
				t.Fatalf("binds = %d, want %d", len(rt.bound), tc.wantBinds)
			}
			if tc.wantBinds > 0 {
				return
			}
			if want := []*RunWait{{Reason: WaitMemory, Needed: 1 << 30, Free: 1 << 20}}; !reflect.DeepEqual(repo.waits, want) {
				t.Errorf("stored waits = %+v, want %+v", repo.waits, want)
			}
			if len(rt.noted) != 1 {
				t.Errorf("noted = %v, want the agent to count as waiting for memory", rt.noted)
			}
		})
	}
}

// The last place of an agent is for its first run in line, unless that one waits for more memory than the next.
func TestReserveSandboxLeavesTheLastPlaceToTheRunAhead(t *testing.T) {
	f, _, rt, _ := schedulerService(t)
	run := Run{ID: "r2", TenantID: "t1", AgentTypeID: "at-1", StartedBy: &StartedByTrigger{TriggerID: "trig"}}
	at := AgentType{ID: "at-1", TenantID: "t1", MaxConcurrentRuns: 1}
	size, err := f.run.sandboxBytes(context.Background(), run, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.run.reserveSandbox(context.Background(), run, at, []runAhead{{ID: "r1", AgentTypeID: "at-1", Sandbox: size}}); !errors.Is(err, errAgentAtTotal) {
		t.Errorf("err = %v, want errAgentAtTotal behind a run of the same size", err)
	}
	for name, ahead := range map[string]runAhead{
		"a larger one":     {ID: "r1", AgentTypeID: "at-1", Sandbox: size + 1},
		"of another agent": {ID: "r1", AgentTypeID: "at-2", Sandbox: size},
	} {
		if err := f.run.reserveSandbox(context.Background(), run, at, []runAhead{ahead}); err != nil {
			t.Errorf("behind %s: %v", name, err)
		}
	}
	if rt.reserved["r2"] != size {
		t.Errorf("reserved = %v", rt.reserved)
	}
}

func queued(id, agent string, created time.Time, wait *RunWait) lineRun {
	since := created.Add(time.Second)
	return lineRun{Run: Run{ID: id, TenantID: "t1", AgentTypeID: agent, AgentSlug: agent, AgentName: "Agent " + agent, State: RunStatePending,
		CreatedAt: created, UpdatedAt: created}, Wait: wait, WaitingSince: &since, LineAt: created, NotBefore: created.Add(time.Minute), MaxRuns: 5}
}

func TestLine_SaysWhatEachRunWaitsFor(t *testing.T) {
	now := time.Now().UTC()
	at := func(s int) time.Time { return now.Add(time.Duration(s-60) * time.Second) }
	memory := &RunWait{Reason: WaitMemory, Needed: 6 << 30, Sandbox: 5 << 30, Free: 1 << 30}
	limited := queued("limited", "b", at(5), memory)
	limited.AtWork, limited.MaxRuns = 2, 2
	limitedNext := queued("limited-next", "b", at(6), nil)
	limitedNext.AtWork, limitedNext.MaxRuns = 2, 2
	failing := queued("failing", "a", at(7), &RunWait{Reason: WaitRetry})
	failing.StartFailures = 3
	old := queued("old", "a", at(8), memory)
	old.UpdatedAt = now.Add(-waitStandsFor - time.Second)
	a, b, hidden := RunAgentRef{"a", "a", "Agent a"}, RunAgentRef{"b", "b", "Agent b"}, RunAgentRef{"secret", "secret", "Agent secret"}
	l := line{
		runs: []lineRun{
			queued("first", "a", at(1), memory), queued("unseen", "secret", at(2), memory), queued("third", "a", at(3), memory),
			queued("fresh", "a", at(4), nil), limited, limitedNext, failing, old,
		},
		holders: []RunAgentRef{b, hidden}, othersWaitFrom: at(2),
	}
	got := l.seenBy("t1", RunScope{AgentTypeIDs: []string{"a", "b"}, Vis: RunVisibility{SeeAll: true}}, now)
	held := []RunAgentRef{b}
	want := []QueuedRun{
		{RunID: "first", Agent: a, Reason: WaitMemory, Since: at(2), NeededBytes: 6 << 30, FreeBytes: 1 << 30, HeldBy: held, HeldByOthers: true, Place: 1},
		{RunID: "third", Agent: a, Reason: WaitMemory, Since: at(4), NeededBytes: 6 << 30, FreeBytes: 1 << 30, HeldBy: held, HeldByOthers: true, Place: 3, OthersAhead: true},
		{RunID: "fresh", Agent: a, Reason: WaitTurn, Since: at(4), Place: 1},
		{RunID: "limited", Agent: b, Reason: WaitAgentLimit, Since: at(5), Running: 2, Limit: 2, Place: 1},
		{RunID: "limited-next", Agent: b, Reason: WaitAgentLimit, Since: at(6), Running: 2, Limit: 2, Place: 2},
		{RunID: "failing", Agent: a, Reason: WaitRetry, Since: at(8), Failures: 3, RetryAt: new(at(67))},
		{RunID: "old", Agent: a, Reason: WaitTurn, Since: at(8), Place: 2},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d runs, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("run %d\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}
}

// The queue answers with the runs the caller may read, cut to a page, and can be asked for some of them.
func TestHandleRunQueue(t *testing.T) {
	c, repo, _, _ := newTestController(t)
	seedAgentType(t, repo, AgentType{ID: "a", TenantID: "t1", Slug: "a"})
	for i := range maxRunsLimit + 5 {
		repo.line.runs = append(repo.line.runs, queued(fmt.Sprintf("r%d", i), "a", time.Now().Add(-time.Minute), nil))
	}
	repo.line.runs = append(repo.line.runs, queued("deleted-agent", "gone", time.Now(), nil))
	get := func(query string) (out struct {
		Runs  []QueuedRun `json:"runs"`
		Total int         `json:"total"`
	}) {
		t.Helper()
		w := httptest.NewRecorder()
		c.handleRunQueue(w, httptest.NewRequestWithContext(startCtx(), http.MethodGet, "/api/v1/runs/queue"+query, nil))
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%d %s: %v", w.Code, w.Body, err)
		}
		return out
	}
	if all := get(""); len(all.Runs) != maxRunsLimit || all.Total != maxRunsLimit+5 {
		t.Errorf("answer holds %d runs of %d, want %d of %d", len(all.Runs), all.Total, maxRunsLimit, maxRunsLimit+5)
	}
	some := get("?run_id=r204&run_id=r3&run_id=deleted-agent")
	if len(some.Runs) != 2 || some.Runs[0].Place != 4 || some.Runs[1].Place != 205 {
		t.Errorf("answer = %+v, want r3 and r204 with their places in the whole line", some.Runs)
	}
}

// A pause holds every queued run but the one that a worker starts already.
func TestLine_SaysThatNewRunsArePaused(t *testing.T) {
	now := time.Now().UTC()
	starting := queued("starting", "a", now.Add(-3*time.Second), nil)
	starting.Claimed = true
	limited := queued("limited", "a", now.Add(-time.Second), nil)
	limited.AtWork = limited.MaxRuns
	l := line{runs: []lineRun{starting, queued("memory", "a", now.Add(-2*time.Second), &RunWait{Reason: WaitMemory, Needed: 6}), limited},
		pause: &linePause{Reason: "deployment", EndsAt: now.Add(time.Hour)}}
	got := l.seenBy("t1", RunScope{AgentTypeIDs: []string{"a"}, Vis: RunVisibility{SeeAll: true}}, now)
	if len(got) != 3 || got[0].Reason != WaitTurn || got[0].PauseReason != "" {
		t.Fatalf("runs = %+v, want the first to be starting", got)
	}
	for i, q := range got[1:] {
		if q.Reason != WaitPaused || q.PauseReason != "deployment" || !q.PauseEndsAt.Equal(now.Add(time.Hour)) || q.Place != i+1 || q.NeededBytes != 0 {
			t.Errorf("run %s = %+v, want it to wait for the end of the pause", q.RunID, q)
		}
	}
}
