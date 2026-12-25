package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// newColdScaler is newTestScaler with a floor of one instance and a cold threshold of an hour.
func newColdScaler(f *scalerFake) *Scaler {
	s := newTestScaler(f)
	s.cfg.MinReplicas = 1
	s.cfg.ColdAfter = time.Hour
	return s
}

func TestScalerCold(t *testing.T) {
	long, recent := time.Now().Add(-2*time.Hour), time.Now().Add(-time.Minute)
	tests := []struct {
		name      string
		coldAfter time.Duration
		counts    AgentRunCounts
		last      time.Time
		deleted   int
	}{
		{name: "idle past the threshold deletes the last instance", coldAfter: time.Hour, last: long, deleted: 1},
		{name: "idle within the threshold keeps the floor", coldAfter: time.Hour, last: recent},
		{name: "a zero threshold keeps the floor", last: long},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &scalerFake{t: t, counts: tt.counts, lastCompleted: tt.last, insts: scaleTestInstances(readyInstances(1)), memory: fullInstance}
			s := newColdScaler(f)
			s.cfg.ColdAfter = tt.coldAfter
			if err := s.scale(context.Background(), scaleTestAgent); err != nil {
				t.Fatal(err)
			}
			if len(f.deleted) != tt.deleted {
				t.Errorf("deleted %v, want %d deletes", f.deleted, tt.deleted)
			}
		})
	}
}

// A cold agent with no instance and no run gets no instance.
func TestScalerColdAgentWithNoInstance(t *testing.T) {
	f := &scalerFake{t: t, lastCompleted: time.Now().Add(-2 * time.Hour), insts: scaleTestInstances(nil), memory: fullInstance}
	if err := newColdScaler(f).scale(context.Background(), scaleTestAgent); err != nil {
		t.Fatal(err)
	}
	if len(f.bound) != 0 {
		t.Errorf("bound %v for a cold agent with no run", f.bound)
	}
}

// A pass sizes the pool of every tenant it checks from the agents with a pending run and no instance.
func TestScalerPassSizesThePool(t *testing.T) {
	cold := AgentType{ID: "b", TenantID: scaleTestTenant, Slug: "cold", MaxConcurrentRuns: 1}
	f := &scalerFake{t: t, counts: AgentRunCounts{Pending: 1}, insts: scaleTestInstances(nil), memory: fullInstance,
		agents: []AgentType{cold}, bindErr: errNoPoolInstance}
	s := newColdScaler(f)
	s.pass(context.Background())
	if f.sized[scaleTestTenant] != 1 {
		t.Errorf("sized %v, want one cold wait for %s", f.sized, scaleTestTenant)
	}
	f.counts = AgentRunCounts{}
	s.pass(context.Background())
	if waits, ok := f.sized[scaleTestTenant]; !ok || waits != 0 {
		t.Errorf("sized %v, want the pool sized back with no waits", f.sized)
	}
}

// A run of an agent with no instance binds a pool instance, sends the waking event and starts on the instance once its bound
// check is done. It records the bind to bound check time, and the wake to first model event time
// once the instance pushes a model event.
func TestStartClaimed_ColdWake(t *testing.T) {
	for _, tc := range []struct {
		name         string
		setup        func(rt *mockRuntime, repo *mockRepository, runID string)
		wantState    RunState
		wantBinds    int
		wantReleased int
		wantProvMiss int
		wantWoken    bool
	}{
		{name: "binds a pool instance and starts the run", wantState: RunStateActive, wantBinds: 1, wantWoken: true},
		{name: "an instance another start bound keeps the run waiting", setup: func(rt *mockRuntime, _ *mockRepository, _ string) { rt.coldLive = readyInstances(1) },
			wantState: RunStatePending, wantReleased: 1},
		{name: "an empty pool keeps the run waiting", setup: func(rt *mockRuntime, _ *mockRepository, _ string) { rt.bindErr = errNoPoolInstance },
			wantState: RunStatePending, wantReleased: 1},
		{name: "a full host keeps the run waiting past its start budget", setup: func(rt *mockRuntime, repo *mockRepository, runID string) {
			rt.bindErr = fmt.Errorf("%w: %w", errNoPoolInstance, errHostFull)
			repo.runs[runID].CreatedAt = time.Now().Add(-time.Hour)
		}, wantState: RunStatePending, wantReleased: 1},
		{name: "a failed bind releases the run", setup: func(rt *mockRuntime, _ *mockRepository, _ string) { rt.bindErr = errors.New("connection reset") },
			wantState: RunStatePending, wantReleased: 1},
		{name: "an agent at its total binds nothing", setup: func(_ *mockRuntime, repo *mockRepository, _ string) {
			repo.mu.Lock()
			defer repo.mu.Unlock()
			for i := range 5 {
				id := fmt.Sprintf("busy-%d", i)
				repo.runs[id] = &Run{ID: id, AgentTypeID: "at-1", TenantID: "t1", State: RunStateActive}
			}
		}, wantState: RunStatePending, wantReleased: 1},
		{name: "a run that left the queue during the bind is not started", setup: func(rt *mockRuntime, repo *mockRepository, runID string) {
			rt.onBind = func() {
				repo.mu.Lock()
				defer repo.mu.Unlock()
				repo.runs[runID].State = RunStateFailed
			}
		}, wantState: RunStateFailed, wantBinds: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, repo, rt, sm := schedulerService(t)
			rt.noReady, rt.bindOK = true, true
			grower := &fakeGrower{}
			f.run.SetInstanceGrower(grower)
			reader := sdkmetric.NewManualReader()
			provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
			t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
			m, err := NewMetrics(provider.Meter("test"))
			if err != nil {
				t.Fatal(err)
			}
			f.run.SetMetrics(m)
			run, err := f.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-1", InitialMessage: "fix the build"})
			if err != nil {
				t.Fatal(err)
			}
			if tc.setup != nil {
				tc.setup(rt, repo, run.ID)
			}
			claimed, claimedAt := claimRun(repo, run.ID)
			f.run.startClaimed(context.Background(), claimed, claimedAt)

			if state := repo.runs[run.ID].State; state != tc.wantState {
				t.Errorf("state = %s, want %s", state, tc.wantState)
			}
			got := []int{len(rt.bound), repo.released, len(rt.provisionedMissing)}
			if want := []int{tc.wantBinds, tc.wantReleased, tc.wantProvMiss}; !slices.Equal(got, want) {
				t.Errorf("binds,released,provisions = %v, want %v", got, want)
			}
			if slices.Contains(rt.boundBusy, false) {
				t.Errorf("binds marked busy = %v, want every wake bind marked", rt.boundBusy)
			}
			var waking int
			repo.mu.Lock()
			for _, e := range repo.events[run.ID] {
				if e.EventType == eventAgentWaking {
					waking++
				}
			}
			repo.mu.Unlock()
			if (waking == 1) != tc.wantWoken || waking > 1 {
				t.Errorf("waking events = %d, want one only for a wake", waking)
			}
			if !tc.wantWoken {
				return
			}
			if len(grower.grown) != 1 || len(sm.sessions) != 1 {
				t.Errorf("grows %v and sessions %d, want one grow before one session", grower.grown, len(sm.sessions))
			}
			for _, ev := range []string{"text_delta", "text_delta"} {
				if err := f.run.PublishEvent(context.Background(), run.ID, PushedEvent{Type: ev}); err != nil {
					t.Fatal(err)
				}
			}
			metrics := collectRunMetrics(t, reader)
			for _, name := range []string{"keelgate.agents.wake.bound.duration", "keelgate.agents.wake.first_model_event.duration"} {
				h, ok := metrics[name].Data.(metricdata.Histogram[float64])
				if !ok || len(h.DataPoints) != 1 || h.DataPoints[0].Count != 1 {
					t.Errorf("%s = %#v, want one point of one wake", name, metrics[name].Data)
				}
			}
		})
	}
}

// Only a model event ends the wait for the first model event, and a wake older than the window records nothing.
func TestNoteFirstModelEvent(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	m, err := NewMetrics(provider.Meter("test"))
	if err != nil {
		t.Fatal(err)
	}
	s := &RunService{metrics: m}
	now := time.Now()
	s.noteWake("r1", now.Add(-time.Second))
	s.noteWake("old", now.Add(-time.Hour))
	s.noteFirstModelEvent(context.Background(), "r1", PushedEvent{Type: eventAgentWaking, At: now})
	if _, ok := s.wakes.Load("r1"); !ok {
		t.Fatal("a waking event ended the wait")
	}
	s.noteWake("r2", now)
	if _, ok := s.wakes.Load("old"); ok {
		t.Error("a wake older than the window was kept")
	}
	s.noteFirstModelEvent(context.Background(), "r1", PushedEvent{Type: "thinking_delta", At: now})
	h, ok := collectRunMetrics(t, reader)["keelgate.agents.wake.first_model_event.duration"].Data.(metricdata.Histogram[float64])
	if !ok || len(h.DataPoints) != 1 || h.DataPoints[0].Count != 1 || h.DataPoints[0].Sum < 0.9 || h.DataPoints[0].Sum > 1.1 {
		t.Errorf("first model event = %#v, want one point near 1s", h)
	}
}

// The floor is the warm floor while any run occupies or waits for an instance, and 0 once the agent is cold.
func TestScalerFloor(t *testing.T) {
	long := time.Now().Add(-2 * time.Hour)
	for _, tc := range []struct {
		name   string
		counts AgentRunCounts
		want   int
	}{
		{name: "cold", want: 0},
		{name: "a pending run", counts: AgentRunCounts{Pending: 1}, want: 1},
		{name: "a starting run", counts: AgentRunCounts{Starting: 1}, want: 1},
		{name: "an active, idle or completing run", counts: AgentRunCounts{Active: 1}, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &scalerFake{t: t, lastCompleted: long, locked: true}
			got, err := newColdScaler(f).floor(context.Background(), scaleTestAgent, tc.counts)
			if err != nil || got != tc.want {
				t.Errorf("floor = %d, %v; want %d", got, err, tc.want)
			}
		})
	}
}

// The scaler binds no instance for a cold agent's pending run: the run's start wakes the agent.
func TestScalerLeavesColdWakesToRunStarts(t *testing.T) {
	f := &scalerFake{t: t, counts: AgentRunCounts{Pending: 1}, lastCompleted: time.Now().Add(-2 * time.Hour), insts: scaleTestInstances(nil), memory: fullInstance}
	s := newColdScaler(f)
	if err := s.scale(context.Background(), scaleTestAgent); err != nil {
		t.Fatal(err)
	}
	if len(f.bound) != 0 {
		t.Errorf("bound %v, want the run's start to wake the agent", f.bound)
	}
}

// deletedAfterRead reports the agent deleting from its second read on, as when the agent is deleted while
// its run's start waits for the agent lock.
type deletedAfterRead struct {
	AgentTypeRepository
	reads int
}

func (r *deletedAfterRead) GetAgentType(ctx context.Context, id string) (*AgentType, error) {
	at, err := r.AgentTypeRepository.GetAgentType(ctx, id)
	if r.reads++; err == nil && r.reads > 1 {
		deleting := *at
		deleting.State = AgentTypeStateDeleting
		return &deleting, nil
	}
	return at, err
}

func TestStartClaimed_ColdWakeOfADeletedAgent(t *testing.T) {
	f, repo, rt, _ := schedulerService(t)
	rt.noReady, rt.bindOK = true, true
	run, err := f.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-1"})
	if err != nil {
		t.Fatal(err)
	}
	f.run.atRepo = &deletedAfterRead{AgentTypeRepository: f.run.atRepo}
	claimed, claimedAt := claimRun(repo, run.ID)
	f.run.startClaimed(context.Background(), claimed, claimedAt)
	if state := repo.runs[run.ID].State; state != RunStateFailed || len(rt.bound) != 0 {
		t.Errorf("state %s with binds %v, want a failed run and no bind", state, rt.bound)
	}
}

// An agent whose framework is not supported starts no run. It does not keep its tenant's pool from being sized, and its
// own idle instances go like any other's.
func TestScalerUnsupportedFramework(t *testing.T) {
	left := scaleTestAgent
	left.Framework = "bogus"
	insts := readyInstances(1)
	insts[0].Config = agentConfigHash(left)
	f := &scalerFake{t: t, insts: scaleTestInstances(insts), memory: fullInstance, agents: []AgentType{left},
		lastCompleted: time.Now().Add(-2 * time.Hour)}
	newColdScaler(f).pass(context.Background())
	if waits, ok := f.sized[scaleTestTenant]; !ok || waits != 0 {
		t.Errorf("sized %v, want the tenant's pool sized", f.sized)
	}
	if len(f.deleted) != 1 {
		t.Errorf("deleted %v, want the idle instance", f.deleted)
	}
}

// A tenant with an agent whose check failed keeps its pool size for the pass.
func TestScalerKeepsThePoolSizeAfterAFailedCheck(t *testing.T) {
	f := &scalerFake{t: t, insts: scaleTestInstances(nil), memory: fullInstance, agents: []AgentType{scaleTestAgent},
		counts: AgentRunCounts{Pending: 1}, countsErr: errors.New("registry down")}
	newColdScaler(f).pass(context.Background())
	if _, sized := f.sized[scaleTestTenant]; sized {
		t.Errorf("sized %v after a failed check, want the pool left alone", f.sized)
	}
}
