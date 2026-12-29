package agents

import (
	"context"
	"slices"
	"testing"
	"time"
)

// idleState is one agent of a reclaimFake.
type idleState struct {
	instances []string
	// idle is how long ago the agent's last run ended.
	idle     time.Duration
	counts   AgentRunCounts
	occupied map[string]int
}

// reclaimFake is a scalerFake with several agents and a host memory shortage.
type reclaimFake struct {
	*scalerFake
	states  map[string]*idleState
	missing []int64
	ended   time.Time
	// onCounts runs at each run count, so a test can start a run between the choice and the removal.
	onCounts func(id string)
	// finished are the runs that may end early, and sandboxes what each holds. endedRuns records those that did.
	finished  []Run
	sandboxes map[string]int64
	endedRuns []string
	// short are the agents whose runs wait for a place.
	short map[string]agentShortage
}

func newReclaimFake(t *testing.T, missing []int64, states map[string]*idleState) *reclaimFake {
	f := &reclaimFake{scalerFake: &scalerFake{t: t, memory: emptyInstance}, states: states, missing: missing, ended: time.Now()}
	for id := range states {
		f.agents = append(f.agents, AgentType{ID: id, TenantID: "tenant-" + id, Slug: id, MaxConcurrentRuns: 30})
	}
	slices.SortFunc(f.agents, func(a, b AgentType) int { return len(a.ID) - len(b.ID) })
	return f
}

func (f *reclaimFake) MemoryShortage(context.Context) ([]int64, error) { return f.missing, nil }

func (f *reclaimFake) SandboxMemory(context.Context) (map[string]int64, error) {
	return f.sandboxes, nil
}

func (f *reclaimFake) AgentsShortOfPlaces(context.Context) (map[string]agentShortage, error) {
	return f.short, nil
}

func (f *reclaimFake) FinishedRuns(_ context.Context, idleBefore, stoppedBefore, _ time.Time) ([]Run, error) {
	if age := time.Since(stoppedBefore); age < stoppedRunGrace || age > stoppedRunGrace+time.Minute {
		f.t.Errorf("asked for runs stopped for %s, want %s", age, stoppedRunGrace)
	}
	if age := time.Since(idleBefore); age < finishedRunGrace || age > finishedRunGrace+time.Minute {
		f.t.Errorf("asked for runs idle for %s, want %s", age, finishedRunGrace)
	}
	return f.finished, nil
}

func (f *reclaimFake) EndFinishedRun(_ context.Context, run Run) (bool, error) {
	f.endedRuns = append(f.endedRuns, run.ID)
	return true, nil
}

func (f *reclaimFake) AgentRunCounts(_ context.Context, id string) (AgentRunCounts, error) {
	if f.onCounts != nil {
		f.onCounts(id)
	}
	return f.states[id].counts, nil
}

func (f *reclaimFake) ActiveRunsPerInstance(_ context.Context, id string) (map[string]int, error) {
	f.mustHold("ActiveRunsPerInstance")
	return f.states[id].occupied, nil
}

func (f *reclaimFake) LastRunCompletedAt(_ context.Context, id string) (time.Time, error) {
	f.mustHold("LastRunCompletedAt")
	return f.ended.Add(-f.states[id].idle), nil
}

func (f *reclaimFake) Instances(_ context.Context, at AgentType) (agentInstances, error) {
	var live []agentInstance
	for _, id := range f.states[at.ID].instances {
		if !slices.Contains(f.deleted, id) {
			live = append(live, agentInstance{ID: id, IP: "10.0.0.1", Ready: true, Config: agentConfigHash(at)})
		}
	}
	return scaleTestInstances(live), nil
}

func (f *reclaimFake) scaler() *Scaler {
	s := newTestScaler(f.scalerFake)
	s.store, s.runtime, s.runs = f, f, f
	s.cfg.MinReplicas, s.cfg.ColdAfter = 1, 30*time.Minute
	return s
}

// shortOf is the shortage of one waiting request that misses n bytes, or of none.
func shortOf(n int64) []int64 {
	if n == 0 {
		return nil
	}
	return []int64{n}
}

// With several requests waiting, the memory goes to as many of them in turn as it is enough for.
func TestScalerFreesMemoryForTheRequestsItCanServe(t *testing.T) {
	const gib = 1024 * mi
	run := func(id, agent string) Run { return Run{ID: id, AgentTypeID: agent, TenantID: "tenant-" + agent} }
	idle := func() map[string]*idleState {
		return map[string]*idleState{"a": {instances: []string{"a-0"}, idle: time.Hour}}
	}
	busy := func() map[string]*idleState {
		return map[string]*idleState{"b": {instances: []string{"b-0"}, counts: AgentRunCounts{Active: 1}, occupied: map[string]int{"b-0": 1}}}
	}
	for name, tc := range map[string]struct {
		missing   []int64
		states    map[string]*idleState
		finished  []Run
		sandboxes map[string]int64
		wantEnded []string
		wantGone  []string
	}{
		"the first of two containers":        {missing: []int64{gib, 2 * gib}, states: idle(), wantGone: []string{"a-0"}},
		"nothing when the first is too much": {missing: []int64{2 * gib, 3 * gib}, states: idle()},
		"a finished run for the first of two sandboxes": {missing: []int64{4 * gib, 8 * gib}, states: busy(),
			finished: []Run{run("r1", "b")}, sandboxes: map[string]int64{"r1": 4 * gib}, wantEnded: []string{"r1"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newReclaimFake(t, tc.missing, tc.states)
			f.finished, f.sandboxes = tc.finished, tc.sandboxes
			f.scaler().reclaimMemory(context.Background(), f.agents)
			if !slices.Equal(f.endedRuns, tc.wantEnded) || !slices.Equal(f.deleted, tc.wantGone) {
				t.Errorf("ended %v and removed %v, want %v and %v", f.endedRuns, f.deleted, tc.wantEnded, tc.wantGone)
			}
		})
	}
}

func TestScalerLetsIdleAgentsGoColdUnderMemoryPressure(t *testing.T) {
	const gib = 1024 * mi
	idle := func(d time.Duration, ids ...string) *idleState { return &idleState{instances: ids, idle: d} }
	three := func() map[string]*idleState {
		return map[string]*idleState{
			"a": idle(5*time.Minute, "a-0"), "b": idle(20*time.Minute, "b-0"), "c": idle(10*time.Minute, "c-0"),
		}
	}
	busy := func(mutate func(*idleState)) map[string]*idleState {
		states := three()
		mutate(states["b"])
		return states
	}
	for name, tc := range map[string]struct {
		missing int64
		states  map[string]*idleState
		cfg     func(*ScalerConfig)
		want    []string
	}{
		"longest idle first":      {missing: 1, states: three(), want: []string{"b-0"}},
		"only as many as needed":  {missing: gib + 1, states: three(), want: []string{"b-0", "c-0"}},
		"no shortage":             {missing: 0, states: three()},
		"all would not be enough": {missing: 3*gib + 1, states: three()},
		"never a pending run": {missing: 1, want: []string{"c-0"},
			states: busy(func(a *idleState) { a.counts.Pending = 1 })},
		"never a starting run": {missing: 1, want: []string{"c-0"},
			states: busy(func(a *idleState) { a.counts.Starting = 1 })},
		// Active, idle and completing runs count as active.
		"never an idle or completing run": {missing: 1, want: []string{"c-0"},
			states: busy(func(a *idleState) { a.counts.Active = 1 })},
		"never an occupied instance": {missing: 1, want: []string{"c-0"},
			states: busy(func(a *idleState) { a.occupied = map[string]int{"b-0": 1} })},
		"grace after a run": {missing: 1, states: map[string]*idleState{"a": idle(30*time.Second, "a-0")}},
		"past the grace": {missing: 1, want: []string{"a-0"},
			states: map[string]*idleState{"a": idle(earlyColdGrace+time.Second, "a-0")}},
		"newest instance of an agent first": {missing: 1, want: []string{"a-1"},
			states: map[string]*idleState{"a": idle(5*time.Minute, "a-0", "a-1")}},
		"no cold tier":  {missing: 1, states: three(), cfg: func(c *ScalerConfig) { c.ColdAfter = 0 }},
		"floor above 1": {missing: 1, states: three(), cfg: func(c *ScalerConfig) { c.MinReplicas = 2 }},
	} {
		t.Run(name, func(t *testing.T) {
			f := newReclaimFake(t, shortOf(tc.missing), tc.states)
			s := f.scaler()
			if tc.cfg != nil {
				tc.cfg(&s.cfg)
			}
			s.reclaimMemory(context.Background(), f.agents)
			if !slices.Equal(f.deleted, tc.want) {
				t.Errorf("removed %v, want %v", f.deleted, tc.want)
			}
		})
	}
}

// A trigger run that finished its work gives its sandbox, and its agent, to a request that waits.
func TestScalerEndsFinishedRunsUnderMemoryPressure(t *testing.T) {
	const gib = 1024 * mi
	run := func(id, agent string) Run { return Run{ID: id, AgentTypeID: agent, TenantID: "tenant-" + agent} }
	// Each agent has one instance of 1 GiB, and active runs that hold it.
	agents := func(active map[string]int) map[string]*idleState {
		out := map[string]*idleState{}
		for id, n := range active {
			out[id] = &idleState{instances: []string{id + "-0"}, counts: AgentRunCounts{Active: n}, occupied: map[string]int{id + "-0": n}}
		}
		return out
	}
	for name, tc := range map[string]struct {
		missing   int64
		states    map[string]*idleState
		finished  []Run
		sandboxes map[string]int64
		cfg       func(*ScalerConfig)
		wantEnded []string
		wantGone  []string
	}{
		"the longest idle sandbox that covers it": {missing: 4 * gib, states: agents(map[string]int{"a": 1, "b": 1}),
			finished: []Run{run("r1", "a"), run("r2", "b")}, sandboxes: map[string]int64{"r1": 4 * gib, "r2": 4 * gib}, wantEnded: []string{"r1"}},
		"two when one is not enough": {missing: 6 * gib, states: agents(map[string]int{"a": 1, "b": 1}),
			finished: []Run{run("r1", "a"), run("r2", "b")}, sandboxes: map[string]int64{"r1": 4 * gib, "r2": 4 * gib}, wantEnded: []string{"r1", "r2"}},
		"a run with no sandbox frees its agent": {missing: gib, states: agents(map[string]int{"a": 1}),
			finished: []Run{run("r1", "a")}, wantEnded: []string{"r1"}},
		"both runs of an agent free it": {missing: gib, states: agents(map[string]int{"a": 2}),
			finished: []Run{run("r1", "a"), run("r2", "a")}, wantEnded: []string{"r1", "r2"}},
		"an agent with another live run keeps its instance": {missing: gib, states: agents(map[string]int{"a": 2}),
			finished: []Run{run("r1", "a")}},
		"a run that holds nothing stays": {missing: 4 * gib, states: agents(map[string]int{"a": 2, "b": 1}),
			finished: []Run{run("r0", "a"), run("r2", "b")}, sandboxes: map[string]int64{"r2": 4 * gib}, wantEnded: []string{"r2"}},
		"none when all are not enough": {missing: 6 * gib, states: agents(map[string]int{"a": 1}),
			finished: []Run{run("r1", "a")}, sandboxes: map[string]int64{"r1": 4 * gib}},
		"no shortage": {states: agents(map[string]int{"a": 1}), finished: []Run{run("r1", "a")}, sandboxes: map[string]int64{"r1": 4 * gib}},
		"an idle agent goes before a finished run": {missing: gib, finished: []Run{run("r1", "a")}, sandboxes: map[string]int64{"r1": 4 * gib}, wantGone: []string{"b-0"},
			states: map[string]*idleState{"a": agents(map[string]int{"a": 1})["a"], "b": {instances: []string{"b-0"}, idle: time.Hour}}},
		"an agent in its grace is waited for": {missing: gib, finished: []Run{run("r1", "a")}, sandboxes: map[string]int64{"r1": 4 * gib},
			states: map[string]*idleState{"a": agents(map[string]int{"a": 1})["a"], "b": {instances: []string{"b-0"}, idle: time.Second}}},
		"no cold tier still frees a sandbox": {missing: 4 * gib, states: agents(map[string]int{"a": 1}), cfg: func(c *ScalerConfig) { c.ColdAfter = 0 },
			finished: []Run{run("r1", "a")}, sandboxes: map[string]int64{"r1": 4 * gib}, wantEnded: []string{"r1"}},
		"no cold tier keeps the agent": {missing: gib, states: agents(map[string]int{"a": 1}), cfg: func(c *ScalerConfig) { c.ColdAfter = 0 },
			finished: []Run{run("r1", "a")}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newReclaimFake(t, shortOf(tc.missing), tc.states)
			f.finished, f.sandboxes = tc.finished, tc.sandboxes
			s := f.scaler()
			if tc.cfg != nil {
				tc.cfg(&s.cfg)
			}
			s.reclaimMemory(context.Background(), f.agents)
			if !slices.Equal(f.endedRuns, tc.wantEnded) || !slices.Equal(f.deleted, tc.wantGone) {
				t.Errorf("ended %v and removed %v, want %v and %v", f.endedRuns, f.deleted, tc.wantEnded, tc.wantGone)
			}
		})
	}
}

// A finished run gives its place to a run of its agent that waits for one, whether or not the host has memory.
func TestScalerEndsFinishedRunsForThoseThatWaitForAPlace(t *testing.T) {
	run := func(id, agent string) Run { return Run{ID: id, AgentTypeID: agent, TenantID: "tenant-" + agent} }
	for name, tc := range map[string]struct {
		short     map[string]agentShortage
		finished  []Run
		wantEnded []string
	}{
		"one waits":                         {short: map[string]agentShortage{"a": {Waiting: 1}}, finished: []Run{run("r1", "a"), run("r2", "a")}, wantEnded: []string{"r1"}},
		"more wait than have finished":      {short: map[string]agentShortage{"a": {Waiting: 3}}, finished: []Run{run("r1", "a")}, wantEnded: []string{"r1"}},
		"only its own agent's runs":         {short: map[string]agentShortage{"a": {Waiting: 1}}, finished: []Run{run("r1", "b")}},
		"nobody waits":                      {finished: []Run{run("r1", "a")}},
		"over its total, one frees none":    {short: map[string]agentShortage{"a": {Waiting: 1, Over: 1}}, finished: []Run{run("r1", "a")}},
		"over its total, two let one start": {short: map[string]agentShortage{"a": {Waiting: 1, Over: 1}}, finished: []Run{run("r1", "a"), run("r2", "a")}, wantEnded: []string{"r1", "r2"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newReclaimFake(t, nil, map[string]*idleState{"a": {}, "b": {}})
			f.short, f.finished = tc.short, tc.finished
			f.scaler().pass(context.Background())
			if !slices.Equal(f.endedRuns, tc.wantEnded) {
				t.Errorf("ended %v, want %v", f.endedRuns, tc.wantEnded)
			}
		})
	}
}

// A run that reaches an agent after it was chosen keeps the agent's instance.
func TestScalerChecksAnIdleAgentAgainBeforeItRemovesIt(t *testing.T) {
	f := newReclaimFake(t, shortOf(1), map[string]*idleState{"a": {instances: []string{"a-0"}, idle: time.Hour}})
	reads := 0
	f.onCounts = func(id string) {
		if reads++; reads == 2 {
			f.states[id].counts.Starting = 1
		}
	}
	f.scaler().reclaimMemory(context.Background(), f.agents)
	if reads != 2 || len(f.deleted) != 0 {
		t.Errorf("%d reads, removed %v, want the second read to keep the instance", reads, f.deleted)
	}
}

// An agent that went cold early is not bound again while its idle time stands, and is warm after its next run.
func TestAnAgentThatWentColdEarlyStaysCold(t *testing.T) {
	state := &idleState{instances: []string{"a-0"}, idle: 5 * time.Minute}
	f := newReclaimFake(t, shortOf(1), map[string]*idleState{"a": state})
	s := f.scaler()
	ctx := context.Background()
	s.pass(ctx)
	f.missing = nil
	s.pass(ctx)
	if !slices.Equal(f.deleted, []string{"a-0"}) || len(f.bound) != 0 {
		t.Fatalf("removed %v and bound %v, want one removal and no bind", f.deleted, f.bound)
	}
	// A run ran and ended since, and its instance is gone, such as after a restart of the host.
	state.idle = 2 * time.Minute
	s.pass(ctx)
	if len(f.bound) != 1 {
		t.Errorf("bound %v, want the warm agent bound to its floor", f.bound)
	}
}
