package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
)

// watermarkBytes is the placement watermark of a mock instance.
const watermarkBytes = int64(testWatermark * testInstanceMemory)

// instanceMemory serves the given working sets, keyed by mock instance index.
func instanceMemory(workingSets map[int]int64) map[string]sessionmanager.Memory {
	out := make(map[string]sessionmanager.Memory, len(workingSets))
	for i, ws := range workingSets {
		out[testTarget(i).URL] = sessionmanager.Memory{WorkingSetBytes: ws, LimitBytes: testInstanceMemory}
	}
	return out
}

// fullInstances serves the given instances at the placement watermark.
func fullInstances(indexes ...int) map[string]sessionmanager.Memory {
	ws := make(map[int]int64, len(indexes))
	for _, i := range indexes {
		ws[i] = watermarkBytes
	}
	return instanceMemory(ws)
}

func TestHasRoom(t *testing.T) {
	limit := sessionmanager.Memory{LimitBytes: testInstanceMemory}
	at := func(ws int64) sessionmanager.Memory { m := limit; m.WorkingSetBytes = ws; return m }
	for _, tc := range []struct {
		name     string
		mem      sessionmanager.Memory
		starting int
		want     bool
	}{
		{"room for the new run below the watermark takes it", at(watermarkBytes - testRunAllowance - 1), 0, true},
		{"the new run reaching the watermark is full", at(watermarkBytes - testRunAllowance), 0, false},
		{"at the watermark is full", at(watermarkBytes), 0, false},
		{"a starting run counts at the allowance", at(watermarkBytes - 2*testRunAllowance), 1, false},
		{"a starting run and the new run below the watermark leave room", at(watermarkBytes - 2*testRunAllowance - 1), 1, true},
		{"no memory limit has room", sessionmanager.Memory{WorkingSetBytes: testInstanceMemory}, 3, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasRoom(tc.mem, tc.starting, testRunAllowance, testWatermark); got != tc.want {
				t.Errorf("hasRoom = %v, want %v", got, tc.want)
			}
		})
	}
}

// placementEnv is an agent with instances instances, maxRuns total and one pending run.
func placementEnv(t *testing.T, insts, maxRuns int) (*testServiceFacade, *mockRepository, *mockRuntime, *mockSMClient, *AgentType, Run) {
	t.Helper()
	f, repo, rt, sm := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t1", Slug: "bot", MaxConcurrentRuns: maxRuns})
	rt.readyInstances = insts
	run := seedRun(t, repo, Run{ID: "run-new", TenantID: "t1", AgentTypeID: at.ID, State: RunStatePending})
	return f, repo, rt, sm, &at, run
}

func TestAssignInstance(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(repo *mockRepository, rt *mockRuntime, sm *mockSMClient)
		want  string
		err   error
	}{
		{name: "the oldest instance with room wins over an emptier instance",
			setup: func(_ *mockRepository, _ *mockRuntime, sm *mockSMClient) {
				sm.memory = instanceMemory(map[int]int64{0: watermarkBytes, 1: 400 << 20, 2: 0})
			},
			want: "inst-1"},
		{name: "starting runs between readings count",
			setup: func(repo *mockRepository, _ *mockRuntime, sm *mockSMClient) {
				sm.memory = instanceMemory(map[int]int64{0: watermarkBytes - 2*testRunAllowance})
				for i := range 2 {
					seedRun(t, repo, Run{ID: fmt.Sprintf("starting-%d", i), TenantID: "t1", AgentTypeID: "at-1", State: RunStateStarting, InstanceID: "inst-0"})
				}
			},
			want: "inst-1"},
		{name: "a run assigned within the window counts as starting",
			setup: func(repo *mockRepository, _ *mockRuntime, sm *mockSMClient) {
				sm.memory = instanceMemory(map[int]int64{0: watermarkBytes - 2*testRunAllowance})
				recent := time.Now().Add(-time.Second)
				seedRun(t, repo, Run{ID: "recent", TenantID: "t1", AgentTypeID: "at-1", State: RunStateActive, InstanceID: "inst-0", StartedAt: &recent})
			},
			want: "inst-1"},
		{name: "a run assigned before the window counts by its memory reading",
			setup: func(repo *mockRepository, _ *mockRuntime, sm *mockSMClient) {
				sm.memory = instanceMemory(map[int]int64{0: watermarkBytes - 2*testRunAllowance})
				old := time.Now().Add(-time.Minute)
				seedRun(t, repo, Run{ID: "old", TenantID: "t1", AgentTypeID: "at-1", State: RunStateActive, InstanceID: "inst-0", StartedAt: &old})
			},
			want: "inst-0"},
		{name: "every instance at the watermark",
			setup: func(_ *mockRepository, _ *mockRuntime, sm *mockSMClient) { sm.memory = fullInstances(0, 1, 2) },
			err:   errNoFreeInstance},
		{name: "no placement on an instance the scaler removed after the list was read",
			setup: func(_ *mockRepository, rt *mockRuntime, sm *mockSMClient) {
				rt.goneInstances = []string{"inst-1", "inst-2"}
				sm.memory = fullInstances(0)
			},
			err: errNoFreeInstance},
		{name: "the total counts live runs on every instance",
			setup: func(repo *mockRepository, _ *mockRuntime, _ *mockSMClient) {
				for i, st := range []RunState{RunStateActive, RunStateIdle, RunStateStarting} {
					seedRun(t, repo, Run{ID: fmt.Sprintf("live-%d", i), TenantID: "t1", AgentTypeID: "at-1", State: st, InstanceID: testInstanceID(i)})
				}
			},
			err: errAgentAtTotal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, repo, rt, sm, at, run := placementEnv(t, 3, 3)
			tc.setup(repo, rt, sm)
			inst, err := f.run.assignInstance(context.Background(), run, time.Now(), at)
			if !errors.Is(err, tc.err) {
				t.Fatalf("assignInstance error = %v, want %v", err, tc.err)
			}
			if tc.err == nil && inst != tc.want {
				t.Errorf("instance = %s, want %s", inst, tc.want)
			}
			if tc.err == nil && !slices.Equal(rt.markedBusy, []string{tc.want}) || tc.err != nil && len(rt.markedBusy) != 0 {
				t.Errorf("instances marked busy = %v, want only the placed instance", rt.markedBusy)
			}
			if got := repo.runs[run.ID]; (tc.err == nil) != (got.State == RunStateStarting) {
				t.Errorf("run state = %s", got.State)
			}
		})
	}
}

// During a roll the current instances take runs before the old ones, so the old instances drain.
func TestAssignInstance_RollPlacesOnCurrentInstances(t *testing.T) {
	f, _, rt, sm, at, run := placementEnv(t, 2, 3)
	rt.config, rt.oldInstances = agentConfigHash(*at), []int{0}
	sm.memory = instanceMemory(map[int]int64{0: 0, 1: 0})
	inst, err := f.run.assignInstance(context.Background(), run, time.Now(), at)
	if err != nil || inst != "inst-1" {
		t.Errorf("assignInstance = %s, %v; want the current inst-1 over the older inst-0 on a stale config", inst, err)
	}
}

// A run for an agent whose instances are all full by the pre-lock reading is released without the agent lock.
func TestAssignInstance_FullInstancesSkipTheLock(t *testing.T) {
	f, repo, _, sm, at, run := placementEnv(t, 2, 3)
	sm.memory = fullInstances(0, 1)
	if _, err := f.run.assignInstance(context.Background(), run, time.Now(), at); !errors.Is(err, errNoFreeInstance) {
		t.Fatalf("assignInstance error = %v, want %v", err, errNoFreeInstance)
	}
	if n := repo.agentLockCalls.Load(); n != 0 {
		t.Errorf("agent lock taken %d times, want 0", n)
	}
}

// Instances whose memory read times out count as full, and the reads run at once.
func TestAssignInstance_MemoryReadTimeout(t *testing.T) {
	f, repo, _, sm, at, run := placementEnv(t, 3, 3)
	fast := testTarget(2)
	var lockedDuringRead atomic.Bool
	sm.memoryFn = func(ctx context.Context, inst sessionmanager.Target) (sessionmanager.Memory, error) {
		if repo.agentLockHeld.Load() {
			lockedDuringRead.Store(true)
		}
		if inst != fast {
			<-ctx.Done()
			return sessionmanager.Memory{}, ctx.Err()
		}
		return sessionmanager.Memory{LimitBytes: testInstanceMemory}, nil
	}

	start := time.Now()
	inst, err := f.run.assignInstance(context.Background(), run, time.Now(), at)
	if err != nil || inst != "inst-2" {
		t.Fatalf("assignInstance = %s, %v; want inst-2", inst, err)
	}
	// Two instances time out. Read one after the other, they would take twice the timeout.
	if elapsed := time.Since(start); elapsed > memoryReadTimeout+time.Second {
		t.Errorf("placement took %s, want about the %s read timeout", elapsed, memoryReadTimeout)
	}
	if lockedDuringRead.Load() {
		t.Error("the agent lock was held during a memory read")
	}
}

// Workers placing runs at once never take the agent past its total, whatever instance each lands on.
func TestAssignInstance_TotalHoldsAcrossInstances(t *testing.T) {
	f, repo, _, sm, at, _ := placementEnv(t, 2, 3)
	// Instance 0 has room for one starting run, so the total spans both instances.
	sm.memory = instanceMemory(map[int]int64{0: watermarkBytes - testRunAllowance - 1})
	runs := make([]Run, 5)
	for i := range runs {
		runs[i] = seedRun(t, repo, Run{ID: fmt.Sprintf("burst-%d", i), TenantID: "t1", AgentTypeID: at.ID, State: RunStatePending})
	}

	var wg sync.WaitGroup
	errs := make([]error, len(runs))
	for i, run := range runs {
		wg.Go(func() {
			_, errs[i] = f.run.assignInstance(context.Background(), run, time.Now(), at)
		})
	}
	wg.Wait()

	placed := 0
	for _, err := range errs {
		switch {
		case err == nil:
			placed++
		case !errors.Is(err, errAgentAtTotal):
			t.Errorf("assignInstance: %v", err)
		}
	}
	if placed != 3 {
		t.Errorf("placed %d runs, want the total of 3", placed)
	}
	if got := repo.instanceCounts(at.ID, func(s RunState) bool { return s == RunStateStarting }); got["inst-0"] != 1 || got["inst-1"] != 2 {
		t.Errorf("starting runs per instance = %v, want map[inst-0:1 inst-1:2]", got)
	}
}
