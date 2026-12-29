package agents

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const mi = int64(1 << 20)

// scaleTestTenant is the tenant of the scaler tests.
const scaleTestTenant = "acme"

// readyInstances returns n Ready instances named testInstanceID(i), oldest first.
func readyInstances(n int) []agentInstance {
	insts := make([]agentInstance, n)
	for i := range insts {
		insts[i] = agentInstance{ID: testInstanceID(i), IP: testInstanceAddr(i), Ready: true, Config: agentConfigHash(scaleTestAgent)}
	}
	return insts
}

// notReady returns instances with every instance at the given indexes not Ready.
func notReady(insts []agentInstance, indexes ...int) []agentInstance {
	for _, i := range indexes {
		insts[i].Ready, insts[i].IP = false, ""
	}
	return insts
}

func TestDesiredInstances(t *testing.T) {
	// 1Gi instances at a 0.70 watermark fill at 716.8Mi; 180Mi per starting run.
	full := sessionmanager.Memory{WorkingSetBytes: 720 * mi, LimitBytes: 1024 * mi}
	empty := sessionmanager.Memory{WorkingSetBytes: 10 * mi, LimitBytes: 1024 * mi}
	base := func(mod func(*scaleInput)) scaleInput {
		in := scaleInput{
			insts: readyInstances(2), floor: 2, total: 30, maxInstances: 10,
			readings:  map[string]sessionmanager.Memory{"inst-0": full, "inst-1": full},
			memoryMax: 1024 * mi, allowance: 180 * mi, watermark: 0.70, now: time.Unix(1_000_000, 0),
		}
		mod(&in)
		return in
	}
	for _, tc := range []struct {
		name string
		in   scaleInput
		want int
	}{
		// ceil(20 × 180 ÷ 716.8) = 6 instances in one step.
		{"several instances in one step", base(func(in *scaleInput) { in.counts.Pending = 20 }), 8},
		{"minus instances coming up", base(func(in *scaleInput) { in.counts.Pending = 20; in.insts = notReady(readyInstances(4), 2, 3) }), 8},
		{"coming up covers the need", base(func(in *scaleInput) { in.counts.Pending = 4; in.insts = notReady(readyInstances(4), 2, 3) }), 4},
		// ceil(4 × 1024 ÷ 716.8) = 6 instances would pass the total of 4.
		{"clamped to the agent total", base(func(in *scaleInput) { in.counts.Pending = 40; in.total = 4; in.allowance = 1024 * mi }), 4},
		{"clamped to maxInstances", base(func(in *scaleInput) { in.counts.Pending = 30; in.maxInstances = 5 }), 5},
		{"at maxInstances adds nothing", base(func(in *scaleInput) {
			in.counts.Pending = 30
			in.insts, in.maxInstances = readyInstances(5), 5
		}), 5},
		{"the total below maxInstances clamps first", base(func(in *scaleInput) {
			in.counts.Pending = 40
			in.total = 3
			in.allowance = 1024 * mi
		}), 3},
		{"a lowered maxInstances removes an empty instance while runs wait", base(func(in *scaleInput) {
			in.counts.Pending = 30
			in.insts, in.maxInstances = readyInstances(6), 4
		}), 5},
		// Only 2 of the pending runs fit under the total: ceil(2 × 180 ÷ 716.8) = 1.
		{"runs over the total need no instance", base(func(in *scaleInput) { in.counts.Pending = 20; in.total = 10; in.counts.Active = 8 }), 3},
		{"at the total adds nothing", base(func(in *scaleInput) { in.counts.Pending = 5; in.total = 4; in.counts.Active = 4 }), 2},
		{"a Ready instance with room adds nothing", base(func(in *scaleInput) { in.counts.Pending = 20; in.readings["inst-1"] = empty }), 2},
		{"starting runs fill an instance", base(func(in *scaleInput) {
			in.counts.Pending = 1
			in.readings["inst-1"] = empty
			in.starting = map[string]int{"inst-1": 4}
		}), 3},
		{"an instance with no reading counts as full", base(func(in *scaleInput) { in.counts.Pending = 1; delete(in.readings, "inst-1") }), 3},
		{"an unreadable instance that just started has room", base(func(in *scaleInput) {
			in.counts.Pending = 1
			delete(in.readings, "inst-1")
			in.insts[1].BoundAt = in.now.Add(-unreadLimit / 2)
		}), 2},
		{"an unreadable instance full of starting runs gets another", base(func(in *scaleInput) {
			in.counts.Pending, in.counts.Starting = 1, 4
			delete(in.readings, "inst-1")
			in.insts[1].BoundAt = in.now
			in.starting, in.occupied = map[string]int{"inst-1": 4}, map[string]int{"inst-1": 4}
		}), 3},
		{"an unreadable instance with a started run counts as full", base(func(in *scaleInput) {
			in.counts.Pending, in.counts.Active = 1, 1
			delete(in.readings, "inst-1")
			in.insts[1].BoundAt = in.now
			in.occupied = map[string]int{"inst-1": 1}
		}), 3},
		{"two instances that never answered get no third", base(func(in *scaleInput) { in.counts.Pending = 1; in.readings = nil }), 2},
		{"instances coming up cover the need", base(func(in *scaleInput) {
			in.counts.Pending = 3
			in.insts, in.readings = notReady(readyInstances(2), 0, 1), nil
		}), 2},
		// A terminating instance is not listed. The instance a crash or a drain took is replaced at once.
		{"a crashed only instance gets a replacement", base(func(in *scaleInput) {
			in.counts.Active, in.floor = 1, 1
			in.insts, in.readings = nil, nil
		}), 1},
		{"a crashed instance is replaced within a total of 1", base(func(in *scaleInput) {
			in.floor, in.total = 1, 1
			in.insts, in.readings = nil, nil
		}), 1},
		{"a terminating instance beside a Ready full instance", base(func(in *scaleInput) {
			in.counts.Pending = 1
			in.insts = readyInstances(2)[1:]
		}), 2},
		{"keep the empty replacement while the old instance drains", base(func(in *scaleInput) {
			in.floor = 1
			in.insts = readyInstances(2)[1:]
		}), 1},
		{"keep the Ready replacement while another instance comes up", base(func(in *scaleInput) {
			in.floor = 1
			in.insts = notReady(readyInstances(2), 0)
		}), 2},
		{"keep an empty newest instance above a crashlooping instance", base(func(in *scaleInput) {
			in.insts = notReady(readyInstances(3), 1)
		}), 3},
		{"losing both instances at a floor of 2 replaces both", base(func(in *scaleInput) {
			in.insts, in.readings = nil, nil
		}), 2},
		{"the floor holds when the total is below it", base(func(in *scaleInput) {
			in.total = 1
			in.insts = readyInstances(2)[1:]
		}), 2},
		{"remove a newest instance that never got Ready", base(func(in *scaleInput) {
			in.floor = 1
			in.insts = notReady(readyInstances(7), 0, 1, 2, 3, 4, 5, 6)
		}), 6},
		{"scale down an empty newest instance", base(func(in *scaleInput) { in.insts = readyInstances(5) }), 4},
		{"a busy newest instance leaves the next empty one to go", base(func(in *scaleInput) {
			in.insts, in.occupied = readyInstances(5), map[string]int{"inst-4": 1}
		}), 4},
		{"keep the instances when every one is busy", base(func(in *scaleInput) {
			in.insts, in.occupied = readyInstances(3), map[string]int{"inst-0": 1, "inst-1": 1, "inst-2": 1}
		}), 3},
		{"never below the floor", base(func(*scaleInput) {}), 2},
		{"no scale down while runs wait for room", base(func(in *scaleInput) {
			in.insts = readyInstances(5)
			in.counts.Pending = 1
			in.readings["inst-1"] = empty
		}), 5},
		{"scale down at the total with runs waiting", base(func(in *scaleInput) {
			in.insts, in.total = readyInstances(5), 3
			in.counts.Pending, in.counts.Active = 2, 3
		}), 4},
		{"scale down above a lowered total with runs waiting", base(func(in *scaleInput) {
			in.insts, in.total = readyInstances(5), 3
			in.counts.Pending, in.counts.Active = 5, 2
		}), 4},
		{"raised floor scales up to it", base(func(in *scaleInput) { in.floor = 4 }), 4},
		{"no scale down during a roll", base(func(in *scaleInput) { in.insts = readyInstances(5); in.rolling = true }), 5},
		{"a roll still scales up", base(func(in *scaleInput) { in.counts.Pending = 20; in.rolling = true }), 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := desiredInstances(tc.in); got != tc.want {
				t.Errorf("desiredInstances = %d, want %d", got, tc.want)
			}
		})
	}
}

// memory.max is a Ready instance's report, else the configured limit.
func TestMemoryMax(t *testing.T) {
	readings := map[string]sessionmanager.Memory{"inst-1": {LimitBytes: 2048 * mi}}
	if got := memoryMax(readyInstances(2), readings, 1024*mi); got != 2048*mi {
		t.Errorf("with a report = %d, want the reported 2048Mi", got/mi)
	}
	if got := memoryMax(readyInstances(1), readings, 1024*mi); got != 1024*mi {
		t.Errorf("with no Ready report = %dMi, want the 1024Mi limit", got/mi)
	}
}

// scalerFake records whether the agent lock is held at each call the scaler makes.
type scalerFake struct {
	// queued are the agents whose run waits for one more instance.
	queued   []string
	t        *testing.T
	mu       sync.Mutex
	locked   bool
	busy     bool // another replica holds the lock
	counts   AgentRunCounts
	occupied map[string]int
	insts    agentInstances
	memory   func(ctx context.Context, inst sessionmanager.Target) (sessionmanager.Memory, error)
	agents   []AgentType
	// inFlight and maxInFlight count the concurrent Instances reads. With gate set, each read
	// signals entered and waits for gate.
	inFlight, maxInFlight int
	gate, entered         chan struct{}
	listCalls             int
	// live is what Instances reads. Nil reads the cached instances.
	live      *agentInstances
	liveReads int

	// bound and deleted record the instances the scaler bound and deleted, and marked and cleared the instances it put the
	// busy label on and took it off. bindErr fails every bind, and clearErr every clear.
	bound, deleted, marked, cleared []string
	// outOfMemory are the instances whose runs the scaler ended for running out of memory, each before its removal.
	outOfMemory []string
	clearErr    error
	countsErr   error
	bindErr     error
	readLocked  []bool
	// lastCompleted is what LastRunCompletedAt reports. shrunk and grown record the resized instances.
	lastCompleted time.Time
	shrunk, grown []string
	// shrinkErr is what Shrink returns.
	shrinkErr error
	// unbound is how many bound checks answer unbound. readyAtDelete records the Ready instances left after each delete.
	unbound, boundChecks int
	readyAtDelete        []int
	// simulate adds a bound instance to the instances as Ready on the current template and config, and removes a deleted
	// instance from them, so passes run one after another see their own changes.
	simulate bool
	// state is what GetAgentType reads under the lock, active when empty. A deleted agent is not found.
	state AgentTypeState
	// sized records the waits each SizePool call set, by tenant ID.
	sized map[string]int32
	// repairs counts Repair calls, and repairErr fails them.
	repairs   int
	repairErr error
}

func (f *scalerFake) Repair(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.repairs++
	return f.repairErr
}

func (f *scalerFake) mustHold(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.locked {
		f.t.Errorf("%s ran without the agent lock", call)
	}
}

func (f *scalerFake) ListActiveAgentTypes(context.Context) ([]AgentType, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	return f.agents, nil
}

func (f *scalerFake) GetAgentType(_ context.Context, id string) (*AgentType, error) {
	f.mustHold("GetAgentType")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state == AgentTypeStateDeleted {
		return nil, ErrNotFound
	}
	if f.state != "" {
		at := AgentType{ID: id, State: f.state}
		return &at, nil
	}
	return &AgentType{ID: id, State: AgentTypeStateActive}, nil
}

func (f *scalerFake) WaitWithAgentLock(ctx context.Context, _ string, _ time.Duration, fn func(ctx context.Context) error) (bool, error) {
	if f.busy {
		return false, nil
	}
	f.mu.Lock()
	f.locked = true
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.locked = false; f.mu.Unlock() }()
	return true, fn(ctx)
}

// AgentRunCounts is read with no lock only to count a cold wait, for an agent with no instance.
func (f *scalerFake) AgentRunCounts(context.Context, string) (AgentRunCounts, error) {
	f.mu.Lock()
	locked := f.locked
	f.mu.Unlock()
	if !locked && len(f.insts.Live) > 0 {
		f.t.Error("AgentRunCounts ran without the agent lock for an agent with instances")
	}
	return f.counts, f.countsErr
}

func (f *scalerFake) StartingRunsPerInstance(context.Context, string, time.Time) (map[string]int, error) {
	f.mustHold("StartingRunsPerInstance")
	return nil, nil
}

func (f *scalerFake) ActiveRunsPerInstance(context.Context, string) (map[string]int, error) {
	f.mustHold("ActiveRunsPerInstance")
	return f.occupied, nil
}

// Instances serves the live read once the agent lock is held.
func (f *scalerFake) Instances(context.Context, AgentType) (agentInstances, error) {
	f.mu.Lock()
	if f.locked {
		defer f.mu.Unlock()
		f.liveReads++
		if f.live == nil {
			return f.insts, nil
		}
		return *f.live, nil
	}
	f.inFlight++
	f.maxInFlight = max(f.maxInFlight, f.inFlight)
	f.mu.Unlock()
	if f.gate != nil {
		f.entered <- struct{}{}
		<-f.gate
	}
	f.mu.Lock()
	f.inFlight--
	f.mu.Unlock()
	return f.insts, nil
}

func (f *scalerFake) BindInstance(_ context.Context, _ AgentType, busy bool) (string, error) {
	f.mustHold("BindInstance")
	if busy {
		f.t.Error("the scaler bound an instance busy, but it places no run")
	}
	if f.bindErr != nil {
		return "", f.bindErr
	}
	name := fmt.Sprintf("bound-%d", len(f.bound))
	f.bound = append(f.bound, name)
	if f.simulate {
		f.insts.Live = append(f.insts.Live, agentInstance{ID: name, IP: "10.0.1.1", Ready: true, BoundAt: time.Now(), Config: agentConfigHash(scaleTestAgent)})
	}
	return name, nil
}

func (f *scalerFake) MarkBusy(_ context.Context, id string) (bool, error) {
	f.mustHold("MarkBusy")
	f.marked = append(f.marked, id)
	return true, nil
}

func (f *scalerFake) ClearBusy(_ context.Context, id string) error {
	f.mustHold("ClearBusy")
	f.cleared = append(f.cleared, id)
	return f.clearErr
}

func (f *scalerFake) RemoveInstance(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	if f.simulate {
		f.insts.Live = slices.DeleteFunc(f.insts.Live, func(inst agentInstance) bool { return inst.ID == id })
	}
	ready := 0
	for _, inst := range f.insts.Live {
		if inst.Ready && !slices.Contains(f.deleted, inst.ID) {
			ready++
		}
	}
	f.readyAtDelete = append(f.readyAtDelete, ready)
	return nil
}

func (f *scalerFake) SizePool(_ context.Context, tenantID string, waits int32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sized == nil {
		f.sized = map[string]int32{}
	}
	f.sized[tenantID] = waits
	return nil
}

func (f *scalerFake) Bound(context.Context, sessionmanager.Target) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.boundChecks++
	return f.boundChecks > f.unbound, nil
}

func (f *scalerFake) LastRunCompletedAt(context.Context, string) (time.Time, error) {
	f.mustHold("LastRunCompletedAt")
	return f.lastCompleted, nil
}

func (f *scalerFake) Shrink(_ context.Context, id string) error {
	f.mustHold("Shrink")
	f.shrunk = append(f.shrunk, id)
	return f.shrinkErr
}

func (f *scalerFake) Grow(_ context.Context, id string) error {
	f.mustHold("Grow")
	f.grown = append(f.grown, id)
	return nil
}

func (f *scalerFake) Memory(ctx context.Context, inst sessionmanager.Target) (sessionmanager.Memory, error) {
	f.mu.Lock()
	f.readLocked = append(f.readLocked, f.locked)
	f.mu.Unlock()
	return f.memory(ctx, inst)
}

func newTestScaler(f *scalerFake) *Scaler {
	q := 180 * mi
	return NewScaler(f, f, f, f, ScalerConfig{
		MinReplicas:           2,
		MaxReplicas:           10,
		PlacementWatermark:    0.70,
		StartingRunAllowances: NewStartingRunAllowances(q, q, q),
	}, logging.NewLoggerWithOutput(io.Discard))
}

// scaleTestInstances is an agent's instances on the current pool template.
func scaleTestInstances(live []agentInstance) agentInstances {
	return agentInstances{Live: live, MemoryLimitBytes: 1024 * mi}
}

func fullInstance(context.Context, sessionmanager.Target) (sessionmanager.Memory, error) {
	return sessionmanager.Memory{WorkingSetBytes: 720 * mi, LimitBytes: 1024 * mi}, nil
}

var scaleTestAgent = AgentType{ID: "a", TenantID: scaleTestTenant, Slug: "coder", MaxConcurrentRuns: 30}

func TestScalerBindsUnderTheAgentLock(t *testing.T) {
	f := &scalerFake{t: t, counts: AgentRunCounts{Pending: 20}, insts: scaleTestInstances(readyInstances(2)), memory: fullInstance}
	if err := newTestScaler(f).scale(context.Background(), scaleTestAgent); err != nil {
		t.Fatal(err)
	}
	if len(f.bound) != 6 || len(f.deleted) != 0 {
		t.Errorf("bound %v and deleted %v, want 6 binds", f.bound, f.deleted)
	}
	for i, locked := range f.readLocked {
		if locked {
			t.Errorf("memory read %d ran under the agent lock", i)
		}
	}
}

// A run that waits because its agent's instances are full counts as waiting for memory, so idle agents give theirs.
func TestScalerNotesARunThatWaitsForAnotherInstance(t *testing.T) {
	hostFull := fmt.Errorf("%w: %w", errNoPoolInstance, errHostFull)
	for name, tc := range map[string]struct {
		pending int
		want    []string
	}{"a pending run": {1, []string{scaleTestAgent.ID}}, "no pending run": {0, nil}} {
		t.Run(name, func(t *testing.T) {
			f := &scalerFake{t: t, bindErr: hostFull, locked: true}
			s := newTestScaler(f)
			err := s.bindInstances(context.Background(), scaleTestAgent, 1, scaleInput{counts: AgentRunCounts{Pending: tc.pending}})
			if !errors.Is(err, errHostFull) || !slices.Equal(f.queued, tc.want) {
				t.Errorf("err = %v, noted %v, want %v", err, f.queued, tc.want)
			}
		})
	}
}

// An instance the scaler deletes leaves no refused shrink behind, and a pass drops the roll stall count of an agent
// that is no longer listed.
func TestScalerForgetsGoneInstances(t *testing.T) {
	f := &scalerFake{t: t, insts: scaleTestInstances(readyInstances(5)), memory: fullInstance}
	s := newTestScaler(f)
	s.refused.Store("inst-4", struct{}{})
	s.stalled.Store("gone", 3)
	if err := s.scale(context.Background(), scaleTestAgent); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.refused.Load("inst-4"); ok || !slices.Equal(f.deleted, []string{"inst-4"}) {
		t.Errorf("deleted %v with the refused entry kept %v, want inst-4 deleted and forgotten", f.deleted, ok)
	}
	s.pass(context.Background())
	if _, ok := s.stalled.Load("gone"); ok {
		t.Error("the stall count of an agent that is gone was kept")
	}
}

// Each pass repairs the runtime first, and a failed repair does not stop the scaling.
func TestScalerPassRepairsTheRuntimeAndStillScales(t *testing.T) {
	f := &scalerFake{t: t, insts: scaleTestInstances(readyInstances(5)), memory: fullInstance, agents: []AgentType{scaleTestAgent},
		repairErr: errors.New("list tenant networks: connection refused")}

	newTestScaler(f).pass(context.Background())

	if f.repairs != 1 {
		t.Errorf("repairs = %d, want 1", f.repairs)
	}
	if !slices.Equal(f.deleted, []string{"inst-4"}) {
		t.Errorf("deleted %v, want the empty instance removed", f.deleted)
	}
}

// An agent that a delete moved out of active after the pass listed it gets no bind and no delete: the scaler
// re-reads the agent under the lock that the delete takes.
func TestScalerLeavesAnAgentDeletedSinceTheList(t *testing.T) {
	for _, state := range []AgentTypeState{AgentTypeStateDeleting, AgentTypeStateDeleted} {
		f := &scalerFake{t: t, state: state, counts: AgentRunCounts{Pending: 20}, insts: scaleTestInstances(readyInstances(2)), memory: fullInstance}
		if err := newTestScaler(f).scale(context.Background(), scaleTestAgent); err != nil {
			t.Fatal(err)
		}
		if len(f.bound) != 0 || len(f.deleted) != 0 || f.liveReads != 0 {
			t.Errorf("%s: bound %v, deleted %v after %d live reads; want nothing", state, f.bound, f.deleted, f.liveReads)
		}
	}
}

// One waiting run never binds an instance per pass when the memory reads fail: an instance that just started counts as
// coming up, one that stays silent gets one replacement, and two silent instances get no third.
func TestScalerUnreadableInstancesAreCapped(t *testing.T) {
	insts := readyInstances(1)
	insts[0].BoundAt = time.Now()
	f := &scalerFake{t: t, simulate: true, counts: AgentRunCounts{Pending: 1}, insts: scaleTestInstances(insts)}
	f.memory = func(context.Context, sessionmanager.Target) (sessionmanager.Memory, error) {
		return sessionmanager.Memory{}, errors.New("no reading")
	}
	s := newTestScaler(f)
	s.cfg.MinReplicas = 1
	passes := func(want int, when string) {
		t.Helper()
		for range 4 {
			if err := s.scale(context.Background(), scaleTestAgent); err != nil {
				t.Fatal(err)
			}
		}
		if len(f.bound) != want {
			t.Fatalf("%s: bound %v, want %d", when, f.bound, want)
		}
	}
	silence := func() {
		for i := range f.insts.Live {
			f.insts.Live[i].BoundAt = time.Now().Add(-2 * unreadLimit)
		}
	}
	passes(0, "just started")
	silence()
	passes(1, "silent past the limit")
	silence()
	passes(1, "two silent instances")
}

// An instance whose memory read blocks past the timeout is read with no lock held and counts as full.
func TestScalerMemoryTimeoutHoldsNoLock(t *testing.T) {
	f := &scalerFake{t: t, counts: AgentRunCounts{Pending: 1}, insts: scaleTestInstances(readyInstances(2))}
	f.memory = func(ctx context.Context, inst sessionmanager.Target) (sessionmanager.Memory, error) {
		if inst == testTarget(0) {
			return fullInstance(ctx, inst)
		}
		<-ctx.Done()
		return sessionmanager.Memory{}, ctx.Err()
	}
	start := time.Now()
	if err := newTestScaler(f).scale(context.Background(), scaleTestAgent); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < memoryReadTimeout {
		t.Errorf("returned after %s, before the %s read timeout", elapsed, memoryReadTimeout)
	}
	if len(f.readLocked) != 2 || f.readLocked[0] || f.readLocked[1] {
		t.Errorf("lock held during reads = %v, want two reads with no lock", f.readLocked)
	}
	if len(f.bound) != 1 {
		t.Errorf("bound %v, want one instance: the timed-out instance counts as full", f.bound)
	}
}

func TestScalerSkipsWhenAnotherReplicaHoldsTheLock(t *testing.T) {
	f := &scalerFake{t: t, busy: true, counts: AgentRunCounts{Pending: 20}, insts: scaleTestInstances(readyInstances(2)), memory: fullInstance}
	if err := newTestScaler(f).scale(context.Background(), scaleTestAgent); err != nil {
		t.Fatal(err)
	}
	if len(f.bound) != 0 {
		t.Errorf("bound %v without the lock", f.bound)
	}
}

// The scaler removes the newest empty instance, one per pass.
func TestScalerRemovesTheNewestEmptyInstance(t *testing.T) {
	f := &scalerFake{t: t, insts: scaleTestInstances(readyInstances(5)), memory: fullInstance}
	if err := newTestScaler(f).scale(context.Background(), scaleTestAgent); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.deleted, []string{"inst-4"}) || f.liveReads != 1 {
		t.Errorf("deleted %v after %d live reads, want inst-4 after one", f.deleted, f.liveReads)
	}
	f = &scalerFake{t: t, occupied: map[string]int{"inst-4": 1}, counts: AgentRunCounts{Active: 1}, insts: scaleTestInstances(readyInstances(5)), memory: fullInstance}
	if err := newTestScaler(f).scale(context.Background(), scaleTestAgent); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.deleted, []string{"inst-3"}) {
		t.Errorf("deleted %v, want inst-3 under the busy inst-4", f.deleted)
	}
}

// Under the agent lock, the scaler takes the busy label off each instance that holds no run, puts it on an instance that
// holds a run without it, and leaves the other instances alone. A failed clear does not stop the pass.
func TestScalerSettlesBusyLabels(t *testing.T) {
	insts := readyInstances(4)
	insts[0].Busy, insts[1].Busy = true, true
	f := &scalerFake{t: t, occupied: map[string]int{"inst-0": 1, "inst-2": 1}, counts: AgentRunCounts{Active: 2},
		insts: scaleTestInstances(insts), memory: fullInstance, clearErr: errors.New("forbidden")}
	if err := newTestScaler(f).scale(context.Background(), scaleTestAgent); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.cleared, []string{"inst-1"}) || !slices.Equal(f.marked, []string{"inst-2"}) {
		t.Errorf("cleared %v and marked %v, want inst-1 cleared and inst-2 marked", f.cleared, f.marked)
	}
	if !slices.Equal(f.deleted, []string{"inst-3"}) {
		t.Errorf("deleted %v, want the empty inst-3 removed after the failed clear", f.deleted)
	}
}

// A pool with no Ready instance is not a failure: the next pass binds again.
func TestScaleAgentLogsOnlyARealBindFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		logged bool
	}{
		"empty pool":   {fmt.Errorf("%w for tenant %s", errNoPoolInstance, scaleTestTenant), false},
		"real failure": {errors.New("api down"), true},
	} {
		t.Run(name, func(t *testing.T) {
			f := &scalerFake{t: t, insts: scaleTestInstances(nil), memory: fullInstance, bindErr: tc.err}
			s := newTestScaler(f)
			var out bytes.Buffer
			s.logger = logging.NewLoggerWithOutput(&out)
			s.scaleAgent(context.Background(), scaleTestAgent)
			if got := strings.Contains(out.String(), "scale agent failed"); got != tc.logged {
				t.Errorf("logged failure = %v, want %v", got, tc.logged)
			}
		})
	}
}

// An instance that exited without a delete, such as one that crashed, is removed and replaced.
func TestScalerDeletesFinishedInstances(t *testing.T) {
	insts := scaleTestInstances(readyInstances(1))
	insts.Finished, insts.OutOfMemory = []string{"crashed", "full"}, []string{"full"}
	f := &scalerFake{t: t, insts: insts, memory: fullInstance}
	if err := newTestScaler(f).scale(context.Background(), scaleTestAgent); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.deleted, []string{"crashed", "full"}) || len(f.bound) != 1 {
		t.Errorf("deleted %v, bound %v, want the exited instances deleted and one bind to the floor", f.deleted, f.bound)
	}
	if !slices.Equal(f.outOfMemory, []string{"full"}) {
		t.Errorf("ended for memory: %v, want the runs of the full instance alone", f.outOfMemory)
	}
}

// A pass checks every agent, up to the concurrency bound at once and never more.
func TestScalerPassIsBounded(t *testing.T) {
	f := &scalerFake{t: t, busy: true, insts: scaleTestInstances(readyInstances(2)), memory: fullInstance,
		gate: make(chan struct{}), entered: make(chan struct{}, 12)}
	for i := range 12 {
		f.agents = append(f.agents, AgentType{ID: fmt.Sprint(i), Slug: fmt.Sprintf("agent-%d", i), MaxConcurrentRuns: 30})
	}
	s := newTestScaler(f)
	s.cfg.Concurrency = 3
	done := make(chan struct{})
	go func() {
		s.pass(context.Background())
		close(done)
	}()
	// Three checks start. Each one released lets exactly one more start.
	for range 3 {
		<-f.entered
	}
	for range 9 {
		f.gate <- struct{}{}
		<-f.entered
	}
	close(f.gate)
	<-done
	if f.maxInFlight != 3 {
		t.Errorf("at most %d agents checked at once, want 3", f.maxInFlight)
	}
	if len(f.readLocked) != 24 {
		t.Errorf("%d memory reads, want 2 for each of the 12 agents", len(f.readLocked))
	}
}

// A cache that has not seen inst-0 start terminating shows two Ready instances. The live read before the
// scale-down shows inst-1 is the only one left at the floor, and the scaler keeps it.
func TestScalerScaleDownReadsInstancesLive(t *testing.T) {
	live := scaleTestInstances(readyInstances(2)[1:])
	f := &scalerFake{t: t, insts: scaleTestInstances(readyInstances(2)), memory: fullInstance, live: &live}
	s := newTestScaler(f)
	s.cfg.MinReplicas = 1
	if err := s.scale(context.Background(), scaleTestAgent); err != nil {
		t.Fatal(err)
	}
	if f.liveReads != 1 || len(f.deleted) != 0 {
		t.Errorf("live reads %d, deleted %v; want one read and no scale-down below the floor", f.liveReads, f.deleted)
	}
	f.live = nil
	if err := s.scale(context.Background(), scaleTestAgent); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.deleted, []string{"inst-1"}) {
		t.Errorf("deleted %v with no instance terminating, want inst-1", f.deleted)
	}
}

// A pool template or agent config change rolls the agent's instances: current instances bind while they are fewer than
// the old ones, and an old instance goes, an empty one first, once as many current instances serve the agent.
func TestScalerRoll(t *testing.T) {
	old := func(insts []agentInstance) []agentInstance {
		for i := range insts {
			insts[i].Config = "old"
		}
		return insts
	}
	fresh := func(n int) []agentInstance {
		insts := readyInstances(n)
		for i := range insts {
			insts[i].ID = fmt.Sprintf("new-%d", i)
		}
		return insts
	}
	for _, tc := range []struct {
		name        string
		insts       agentInstances
		occupied    map[string]int
		unbound     int
		max         int32
		bindErr     error
		wantBound   int
		wantDeleted []string
	}{
		{name: "on a full host removes an empty old instance before its replacement", insts: scaleTestInstances(old(readyInstances(2))),
			occupied: map[string]int{"inst-0": 1}, bindErr: fmt.Errorf("%w: %w", errNoPoolInstance, errHostFull), wantDeleted: []string{"inst-1"}},
		{name: "on a full host keeps the old instances that hold runs", insts: scaleTestInstances(old(readyInstances(1))),
			occupied: map[string]int{"inst-0": 1}, bindErr: fmt.Errorf("%w: %w", errNoPoolInstance, errHostFull)},
		{name: "binds an instance on the current template", insts: scaleTestInstances(old(readyInstances(2))), wantBound: 1},
		{name: "binds until the current instances match the old ones", insts: scaleTestInstances(append(old(readyInstances(2)), fresh(1)...)), wantBound: 1},
		{name: "waits for the current instances to turn Ready", insts: scaleTestInstances(append(old(readyInstances(2)), notReady(fresh(2), 0, 1)...))},
		{name: "waits for the current instances to serve the agent", insts: scaleTestInstances(append(old(readyInstances(1)), fresh(1)...)), unbound: 1 << 30},
		{name: "removes an empty old instance first", insts: scaleTestInstances(append(old(readyInstances(2)), fresh(2)...)),
			occupied: map[string]int{"inst-0": 1}, wantDeleted: []string{"inst-1"}},
		{name: "removes a busy old instance with the drain", insts: scaleTestInstances(append(old(readyInstances(1)), fresh(1)...)),
			occupied: map[string]int{"inst-0": 1}, wantDeleted: []string{"inst-0"}},
		{name: "at maxInstances removes an old instance once one current instance serves", insts: scaleTestInstances(append(old(readyInstances(2)), fresh(1)...)),
			max: 3, wantDeleted: []string{"inst-0"}},
		{name: "at maxInstances with no current instance binds one past the ceiling", insts: scaleTestInstances(old(readyInstances(3))), max: 3, wantBound: 1},
		{name: "a framework or model change rolls an instance bound with another config", insts: scaleTestInstances(func() []agentInstance {
			insts := readyInstances(1)
			insts[0].Config = "other"
			return insts
		}()), wantBound: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &scalerFake{t: t, insts: tc.insts, occupied: tc.occupied, unbound: tc.unbound, bindErr: tc.bindErr, counts: AgentRunCounts{Active: len(tc.occupied)}, memory: fullInstance}
			s := newTestScaler(f)
			if tc.max > 0 {
				s.cfg.MaxReplicas = tc.max
			}
			// scaleAgent logs an empty pool and tries again on the next pass.
			if err := s.scale(context.Background(), scaleTestAgent); err != nil && !errors.Is(err, tc.bindErr) {
				t.Fatal(err)
			}
			if len(f.bound) != tc.wantBound || !slices.Equal(f.deleted, tc.wantDeleted) {
				t.Errorf("bound %v and deleted %v, want %d binds and %v deleted", f.bound, f.deleted, tc.wantBound, tc.wantDeleted)
			}
		})
	}
}

// A roll that changes no instance for rollStallPasses passes in a row logs a warning.
func TestScalerWarnsOnAStalledRoll(t *testing.T) {
	insts := append(readyInstances(1), agentInstance{ID: "new", Config: agentConfigHash(scaleTestAgent)})
	insts[0].Config = "old"
	f := &scalerFake{t: t, insts: scaleTestInstances(insts), memory: fullInstance}
	s := newTestScaler(f)
	var logs bytes.Buffer
	s.logger = logging.NewLoggerWithOutput(&logs)
	for pass := 1; pass <= rollStallPasses; pass++ {
		if err := s.scale(context.Background(), scaleTestAgent); err != nil {
			t.Fatal(err)
		}
		if warned := strings.Contains(logs.String(), "agent roll made no progress"); warned != (pass == rollStallPasses) {
			t.Fatalf("pass %d: warned = %v", pass, warned)
		}
	}
}

// A model change on an agent with two instances binds two replacements before the first old instance goes. Pass after
// pass the agent keeps at least one Ready instance, and the current instances are never fewer than the old instances deleted.
func TestScalerModelChangeKeepsCapacity(t *testing.T) {
	insts := readyInstances(2)
	for i := range insts {
		insts[i].Config = "old-model"
	}
	f := &scalerFake{t: t, insts: scaleTestInstances(insts), memory: fullInstance, simulate: true}
	s := newTestScaler(f)
	for pass := 0; pass < 8 && len(f.deleted) < 2; pass++ {
		if err := s.scale(context.Background(), scaleTestAgent); err != nil {
			t.Fatal(err)
		}
		if ready := len(readyOf(f.insts.Live)); ready < 1 {
			t.Fatalf("pass %d left %d Ready instances", pass, ready)
		}
		if current := len(f.insts.current(agentConfigHash(scaleTestAgent))); current < len(f.deleted) {
			t.Fatalf("pass %d: %d current instances for %d old instances deleted", pass, current, len(f.deleted))
		}
	}
	if !slices.Equal(f.deleted, []string{"inst-0", "inst-1"}) || len(f.bound) != 2 {
		t.Errorf("bound %v and deleted %v, want two binds and both old instances deleted", f.bound, f.deleted)
	}
}

// warmScaler is newTestScaler with a 5 minute WarmAfter.
func warmScaler(f *scalerFake) *Scaler {
	s := newTestScaler(f)
	s.cfg.WarmAfter = 5 * time.Minute
	return s
}

func emptyInstance(context.Context, sessionmanager.Target) (sessionmanager.Memory, error) {
	return sessionmanager.Memory{WorkingSetBytes: 10 * mi, LimitBytes: 1024 * mi}, nil
}

// residencyInstances marks the instances at warm warm and the instances at resizing with a pending resize.
func residencyInstances(insts []agentInstance, warm []int) agentInstances {
	for _, i := range warm {
		insts[i].Warm = true
	}
	return scaleTestInstances(insts)
}

// An idle agent's hot Ready instances, and an instance whose grow is still pending, shrink once its last run completed
// WarmAfter ago, and not before, not while a run waits, not when WarmAfter is zero, and not again once warm.
func TestScalerShrinksIdleAgent(t *testing.T) {
	old, recent := time.Now().Add(-10*time.Minute), time.Now().Add(-time.Minute)
	for _, tc := range []struct {
		name     string
		mutate   func(f *scalerFake, s *Scaler)
		activate time.Time
		want     []string
	}{
		{"idle past the threshold", func(*scalerFake, *Scaler) {}, old, []string{"inst-0", "inst-1"}},
		{"last run inside the threshold", func(f *scalerFake, _ *Scaler) { f.lastCompleted = recent }, old, nil},
		{"never ran and activated inside the threshold", func(f *scalerFake, _ *Scaler) { f.lastCompleted = time.Time{} }, recent, nil},
		{"never ran and activated long ago", func(f *scalerFake, _ *Scaler) { f.lastCompleted = time.Time{} }, old, []string{"inst-0", "inst-1"}},
		{"a run waits", func(f *scalerFake, _ *Scaler) { f.counts.Pending = 1 }, old, nil},
		{"warm tier off", func(_ *scalerFake, s *Scaler) { s.cfg.WarmAfter = 0 }, old, nil},
		{"already warm", func(f *scalerFake, _ *Scaler) { f.insts = residencyInstances(readyInstances(2), []int{0, 1}) }, old, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &scalerFake{t: t, insts: scaleTestInstances(readyInstances(2)), memory: emptyInstance, lastCompleted: old}
			s := warmScaler(f)
			tc.mutate(f, s)
			if err := s.scale(context.Background(), AgentType{ID: "a", Slug: "coder", MaxConcurrentRuns: 20, ActivatedAt: tc.activate}); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(f.shrunk, tc.want) || len(f.grown) != 0 {
				t.Errorf("shrunk %v and grew %v, want shrunk %v", f.shrunk, f.grown, tc.want)
			}
		})
	}
}

// A warm instance that holds a run grows without a wait, and an empty warm instance of a busy agent stays warm.
func TestScalerGrowsOccupiedWarmInstance(t *testing.T) {
	f := &scalerFake{
		t: t, counts: AgentRunCounts{Active: 2}, occupied: map[string]int{"inst-1": 1, "inst-2": 1},
		insts: residencyInstances(readyInstances(3), []int{0, 1}), memory: emptyInstance,
	}
	// A floor of 3 keeps the empty inst-0 from being removed.
	s := warmScaler(f)
	s.cfg.MinReplicas = 3
	if err := s.scale(context.Background(), AgentType{ID: "a", Slug: "coder", MaxConcurrentRuns: 20}); err != nil {
		t.Fatal(err)
	}
	// inst-1 holds a run and is warm, so it grows. inst-0 is warm and empty, and inst-2 is full already.
	if !slices.Equal(f.grown, []string{"inst-1"}) || len(f.shrunk) != 0 {
		t.Errorf("grew %v and shrunk %v, want grew [inst-1]", f.grown, f.shrunk)
	}
}

// With the warm tier off, every warm instance grows back, held or not.
func TestScalerGrowsWarmInstancesWithTheTierOff(t *testing.T) {
	f := &scalerFake{t: t, insts: residencyInstances(readyInstances(2), []int{0, 1}), memory: emptyInstance}
	if err := newTestScaler(f).scale(context.Background(), AgentType{ID: "a", Slug: "coder", MaxConcurrentRuns: 20}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.grown, []string{"inst-0", "inst-1"}) || len(f.shrunk) != 0 {
		t.Errorf("grew %v and shrunk %v, want grew [inst-0 inst-1]", f.grown, f.shrunk)
	}
}

// A shrink the API server refuses for good is logged once, and the instance is not tried again.
func TestScalerSkipsInstanceAfterRefusedShrink(t *testing.T) {
	var logs bytes.Buffer
	f := &scalerFake{t: t, insts: scaleTestInstances(readyInstances(1)), memory: emptyInstance,
		lastCompleted: time.Now().Add(-time.Hour),
		shrinkErr:     fmt.Errorf("%w: the memory controller is not delegated", dockerruntime.ErrResizeRefused)}
	s := warmScaler(f)
	s.cfg.MinReplicas = 1
	s.logger = logging.NewLoggerWithOutput(&logs)
	for range 3 {
		if err := s.scale(context.Background(), AgentType{ID: "a", Slug: "coder", MaxConcurrentRuns: 20}); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.shrunk) != 1 || strings.Count(logs.String(), "cannot be resized") != 1 {
		t.Errorf("shrinks %v and %d warnings, want one of each", f.shrunk, strings.Count(logs.String(), "cannot be resized"))
	}
}

func (f *scalerFake) MemoryShortage(context.Context) ([]int64, error) { return nil, nil }
func (f *scalerFake) NoteQueuedRun(_ context.Context, at AgentType) error {
	f.queued = append(f.queued, at.ID)
	return nil
}

func (f *scalerFake) SandboxMemory(context.Context) (map[string]int64, error) { return nil, nil }

func (f *scalerFake) FinishedRuns(context.Context, time.Time, time.Time, time.Time) ([]Run, error) {
	return nil, nil
}

func (f *scalerFake) AgentsShortOfPlaces(context.Context) (map[string]agentShortage, error) {
	return nil, nil
}

func (f *scalerFake) EndFinishedRun(context.Context, Run) (bool, error) { return true, nil }

func (f *scalerFake) EndRunsOutOfMemory(_ context.Context, id string) error {
	if slices.Contains(f.deleted, id) {
		f.t.Errorf("the runs of %s ended after its container was removed", id)
	}
	f.outOfMemory = append(f.outOfMemory, id)
	return nil
}
