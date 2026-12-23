package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

// setupSandboxes is a runtime whose sandboxes are containers with their own ids, and whose kept home folders are a set.
type setupSandboxes struct {
	*mockRuntime
	mu      sync.Mutex
	seq     int
	live    map[string]Sandbox
	volumes map[string]bool
	// restored lists the sandboxes that started from a kept folder.
	restored []string
	saveErr  error
	// lookupErr fails LookupSandbox, and hold holds ProvisionSandbox until it closes.
	lookupErr error
	hold      chan struct{}
}

func (f *setupSandboxes) ProvisionSandbox(_ context.Context, run Run, _ string, spec SandboxSpec) (Sandbox, error) {
	if f.hold != nil {
		<-f.hold
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.live[run.ID]; ok {
		return s, nil
	}
	f.seq++
	s := Sandbox{ID: "c" + strconv.Itoa(f.seq), Endpoint: "10.0.0.1:50051", ExecToken: "token", Created: true}
	if spec.Setup != nil {
		s.SetupKey = spec.Setup.Key
		if spec.Setup.Restore && f.volumes[spec.Setup.Key] {
			s.SetupRestored = true
			f.restored = append(f.restored, s.ID)
		}
	}
	f.live[run.ID] = s
	return s, nil
}

func (f *setupSandboxes) LookupSandbox(_ context.Context, runID, _ string) (Sandbox, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lookupErr != nil {
		return Sandbox{}, false, f.lookupErr
	}
	s, ok := f.live[runID]
	return s, ok, nil
}

func (f *setupSandboxes) DeleteSandbox(_ context.Context, runID, _ string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.live[runID]
	delete(f.live, runID)
	return ok, nil
}

func (f *setupSandboxes) SaveSetup(_ context.Context, _, _, key string, _ int64) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return 0, f.saveErr
	}
	f.volumes[key] = true
	return 42, nil
}

func (f *setupSandboxes) RemoveSetup(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.volumes, key)
	return nil
}

func (f *setupSandboxes) SetupKeys(context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var keys []string
	for k := range f.volumes {
		keys = append(keys, k)
	}
	return keys, nil
}

type memorySetups struct {
	mu      sync.Mutex
	results map[string]SetupResult
	runs    map[string]runSetup
}

func (m *memorySetups) SetupResult(_ context.Context, _, key string) (SetupResult, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.results[key]
	return r, ok, nil
}

func (m *memorySetups) StartSetup(_ context.Context, r SetupResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.results[r.Key] = r
	return nil
}

func (m *memorySetups) FinishSetup(_ context.Context, r SetupResult) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.results[r.Key]; !ok || old.RunID != r.RunID || old.Status != SetupRunning {
		return false, nil
	}
	m.results[r.Key] = r
	return true, nil
}

func (m *memorySetups) TouchSetup(_ context.Context, _, key string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.results[key]
	r.UsedAt = at
	m.results[key] = r
	return nil
}

func (m *memorySetups) DeleteSetup(_ context.Context, _, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.results, key)
	return nil
}

func (m *memorySetups) DeleteAgentSetups(_ context.Context, _, agentTypeID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var keys []string
	for k, r := range m.results {
		if r.AgentTypeID == agentTypeID {
			keys = append(keys, k)
			delete(m.results, k)
		}
	}
	return keys, nil
}

func (m *memorySetups) UnusedSetups(_ context.Context, before time.Time) ([]SetupResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []SetupResult
	for _, r := range m.results {
		if r.UsedAt.Before(before) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memorySetups) AllSetupKeys(context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var keys []string
	for k := range m.results {
		keys = append(keys, k)
	}
	return keys, nil
}

func (m *memorySetups) RunSetup(_ context.Context, runID string) (runSetup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runs[runID], nil
}

func (m *memorySetups) PutRunSetup(_ context.Context, s runSetup) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs[s.RunID] = s
	return nil
}

func (m *memorySetups) PruneSetupRecords(context.Context, time.Time) error { return nil }

// script is an exec that answers the setup script with code and output.
type script struct {
	mu       sync.Mutex
	code     int
	output   string
	commands []string
	// block, when set, holds the script until it closes or the context ends.
	block chan struct{}
}

func (e *script) Run(ctx context.Context, _, _, command string) (int, string, error) {
	e.mu.Lock()
	e.commands = append(e.commands, command)
	block, code, output := e.block, e.code, e.output
	e.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return 0, "partial", ctx.Err()
		}
	}
	return code, output, nil
}

func (e *script) ran() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.commands)
}

type setupFixture struct {
	svc   *RunService
	repo  *mockRepository
	box   *setupSandboxes
	store *memorySetups
	exec  *script
}

// newSetupFixture has the agent of seedEnvironments, whose default environment has a script, and runs run-1 to run-3.
func newSetupFixture(t *testing.T) setupFixture {
	t.Helper()
	svc, repo, rt, _ := newTestService(t)
	seedEnvironments(t, repo, rt)
	repo.envs["env-go"].SetupScript = "make deps"
	for _, id := range []string{"run-2", "run-3"} {
		seedRun(t, repo, Run{ID: id, TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})
	}
	f := setupFixture{
		svc: svc.run, repo: repo, exec: &script{},
		box:   &setupSandboxes{mockRuntime: rt, live: map[string]Sandbox{}, volumes: map[string]bool{}},
		store: &memorySetups{results: map[string]SetupResult{}, runs: map[string]runSetup{}},
	}
	f.svc.runtime = f.box
	f.svc.SetSetups(f.store, f.box, f.exec)
	f.svc.setups.egressPoll, f.svc.setups.egressWait = time.Millisecond, time.Millisecond
	return f
}

func (f setupFixture) provision(t *testing.T, runID string) Sandbox {
	t.Helper()
	sandbox, err := f.svc.ProvisionSandbox(context.Background(), runID, "", false)
	if err != nil {
		t.Fatalf("ProvisionSandbox(%s): %v", runID, err)
	}
	return sandbox
}

func (f setupFixture) setupEvents(runID string) []string {
	var out []string
	for _, e := range f.repo.events[runID] {
		if e.EventType == eventSandboxSetup {
			out = append(out, string(e.Payload))
		}
	}
	return out
}

func TestSetupScriptRunsOnceAndTheNextRunStartsFromItsResult(t *testing.T) {
	f := newSetupFixture(t)
	first := f.provision(t, "run-1")
	if f.exec.ran() != 1 || !strings.Contains(f.exec.commands[0], "make deps") || !strings.HasPrefix(f.exec.commands[0], `cd "$HOME"`) {
		t.Fatalf("commands = %q", f.exec.commands)
	}
	if !strings.Contains(first.Software, "has run and prepared your home folder") {
		t.Errorf("note = %q", first.Software)
	}
	second := f.provision(t, "run-2")
	if f.exec.ran() != 1 || !second.SetupRestored || !strings.Contains(second.Software, "starts as a copy") {
		t.Errorf("ran %d times, sandbox = %+v", f.exec.ran(), second)
	}
	// A reused sandbox is described the same way, and the script does not run again in it.
	again := f.provision(t, "run-1")
	if again.ID != first.ID || again.Software != first.Software || f.exec.ran() != 1 {
		t.Errorf("reuse = %+v", again)
	}
	if evs := f.setupEvents("run-1"); len(evs) != 1 || !strings.Contains(evs[0], `"status":"ready"`) {
		t.Errorf("events = %v", evs)
	}
	if evs := f.setupEvents("run-2"); len(evs) != 1 || !strings.Contains(evs[0], `"status":"restored"`) {
		t.Errorf("events = %v", evs)
	}
}

func TestFailedSetupGivesASandboxWithoutItsResultAndTheOutput(t *testing.T) {
	f := newSetupFixture(t)
	f.exec.code, f.exec.output = 2, "npm ERR! missing script"
	sandbox := f.provision(t, "run-1")
	if sandbox.ID != "c2" {
		t.Errorf("sandbox = %s, want a new one after the failed script", sandbox.ID)
	}
	for _, want := range []string{"exit code 2", "npm ERR! missing script"} {
		if !strings.Contains(sandbox.Software, want) {
			t.Errorf("note = %q, want %q", sandbox.Software, want)
		}
	}
	if len(f.box.volumes) != 0 {
		t.Error("a failed script's home folder was kept")
	}
	if evs := f.setupEvents("run-1"); len(evs) != 1 || !strings.Contains(evs[0], "npm ERR!") {
		t.Errorf("events = %v", evs)
	}
	// The next run tries again.
	f.exec.code = 0
	f.provision(t, "run-2")
	if f.exec.ran() != 2 {
		t.Errorf("ran %d times, want again", f.exec.ran())
	}
}

func TestSetupScriptThatDoesNotEndIsStopped(t *testing.T) {
	f := newSetupFixture(t)
	f.exec.block = make(chan struct{})
	f.svc.setups.timeout = 20 * time.Millisecond
	sandbox := f.provision(t, "run-1")
	if !strings.Contains(sandbox.Software, "did not end within") || sandbox.ID != "c2" {
		t.Errorf("sandbox = %+v", sandbox)
	}
}

func TestOneRunAtATimeRunsTheScript(t *testing.T) {
	for name, code := range map[string]int{"the others start from its result": 0, "the others go without after a failure": 1} {
		t.Run(name, func(t *testing.T) {
			f := newSetupFixture(t)
			f.exec.code, f.exec.block = code, make(chan struct{})
			var wg sync.WaitGroup
			sandboxes := make([]Sandbox, 3)
			for i, id := range []string{"run-1", "run-2", "run-3"} {
				wg.Go(func() { sandboxes[i], _ = f.svc.ProvisionSandbox(context.Background(), id, "", false) })
			}
			for f.exec.ran() == 0 {
				time.Sleep(time.Millisecond)
			}
			// The others reach the lock of the key.
			time.Sleep(30 * time.Millisecond)
			close(f.exec.block)
			wg.Wait()
			if f.exec.ran() != 1 {
				t.Errorf("ran %d times, want once", f.exec.ran())
			}
			want := "starts as a copy"
			if code != 0 {
				want = "Setup script: failed"
			}
			got := 0
			for _, s := range sandboxes {
				if strings.Contains(s.Software, want) {
					got++
				}
			}
			if code == 0 && got != 2 || code != 0 && got != 3 {
				t.Errorf("%d sandboxes say %q: %+v", got, want, sandboxes)
			}
		})
	}
}

// The session must not learn the token of a sandbox the script still works in.
func TestSandboxIsNotHandedOutWhileTheScriptRuns(t *testing.T) {
	f := newSetupFixture(t)
	f.exec.block = make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := f.svc.ProvisionSandbox(ctx, "run-1", "", false)
		done <- err
	}()
	for f.exec.ran() == 0 {
		time.Sleep(time.Millisecond)
	}
	if _, err := f.svc.GetSandbox(context.Background(), "run-1"); !errors.Is(err, ErrNoSandbox) {
		t.Errorf("GetSandbox = %v, want none", err)
	}
	// The request gives up, the script goes on, and the next request gets its sandbox.
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	close(f.exec.block)
	sandbox := f.provision(t, "run-1")
	if sandbox.ID != "c1" || f.exec.ran() != 1 {
		t.Errorf("sandbox = %+v, ran %d times", sandbox, f.exec.ran())
	}
	if _, err := f.svc.GetSandbox(context.Background(), "run-1"); err != nil {
		t.Errorf("GetSandbox after the script: %v", err)
	}
}

// A request that waits less than the script takes is told so, and the next one gets the sandbox.
func TestProvisionOutlastedByTheScriptIsNoFailure(t *testing.T) {
	f := newSetupFixture(t)
	f.exec.block = make(chan struct{})
	for range 2 {
		// The second waits for its turn behind the first.
		if _, err := f.svc.ProvisionSandboxWithin(context.Background(), "run-1", "", false, 20*time.Millisecond); !errors.Is(err, errSandboxPreparing) {
			t.Fatalf("err = %v, want that the script runs", err)
		}
	}
	close(f.exec.block)
	sandbox, err := f.svc.ProvisionSandboxWithin(context.Background(), "run-1", "", false, time.Minute)
	if err != nil || sandbox.ID != "c1" || f.exec.ran() != 1 {
		t.Errorf("sandbox = %+v, %v, ran %d times", sandbox, err, f.exec.ran())
	}
}

// The engine fails to answer for a moment while the agent works in a sandbox its own run prepared.
func TestSandboxInUseOutlivesAnEngineError(t *testing.T) {
	f := newSetupFixture(t)
	f.provision(t, "run-1")
	f.box.lookupErr = errors.New("the engine does not answer")
	if _, err := f.svc.ProvisionSandbox(context.Background(), "run-1", "", false); err == nil {
		t.Error("no error")
	}
	f.box.lookupErr = nil
	if sandbox := f.provision(t, "run-1"); sandbox.ID != "c1" || len(f.box.volumes) != 1 || f.exec.ran() != 1 {
		t.Errorf("sandbox = %s, volumes = %v, ran %d times: the sandbox in use was replaced", sandbox.ID, f.box.volumes, f.exec.ran())
	}
	// A dead one is replaced, from the kept folder.
	f.box.lookupErr = fmt.Errorf("%w: exited", errSandboxUnusable)
	delete(f.box.live, "run-1")
	if sandbox := f.provision(t, "run-1"); !sandbox.SetupRestored {
		t.Errorf("sandbox = %+v", sandbox)
	}
}

// Software takes time too: a first download, or a service that starts slowly.
func TestSlowSoftwareIsNoFailure(t *testing.T) {
	f := newSetupFixture(t)
	f.repo.envs["env-go"].SetupScript = ""
	f.repo.envs["env-go"].Software = []software.Selection{{Name: "redis"}}
	f.box.hold = make(chan struct{})
	if _, err := f.svc.ProvisionSandboxWithin(context.Background(), "run-1", "", false, 20*time.Millisecond); !errors.Is(err, errSandboxPreparing) {
		t.Fatalf("err = %v", err)
	}
	close(f.box.hold)
	if _, err := f.svc.ProvisionSandboxWithin(context.Background(), "run-1", "", false, time.Minute); err != nil {
		t.Error(err)
	}
}

func TestDeletedAgentKeepsNoSetup(t *testing.T) {
	f := newSetupFixture(t)
	f.provision(t, "run-1")
	if len(f.box.volumes) != 1 {
		t.Fatalf("volumes = %v", f.box.volumes)
	}
	if err := f.svc.RemoveAgentSetups(context.Background(), "t-1", "at-1"); err != nil {
		t.Fatal(err)
	}
	if len(f.box.volumes) != 0 || len(f.store.results) != 0 {
		t.Errorf("volumes = %v, results = %v", f.box.volumes, f.store.results)
	}

	// The agent goes while its script runs.
	f.exec.block = make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := f.svc.ProvisionSandbox(context.Background(), "run-2", "", false)
		done <- err
	}()
	for f.exec.ran() < 2 {
		time.Sleep(time.Millisecond)
	}
	if err := f.svc.RemoveAgentSetups(context.Background(), "t-1", "at-1"); err != nil {
		t.Fatal(err)
	}
	close(f.exec.block)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(f.box.volumes) != 0 || len(f.store.results) != 0 {
		t.Errorf("after the script: volumes = %v, results = %v", f.box.volumes, f.store.results)
	}
}

func TestSetupCutShortStartsAgain(t *testing.T) {
	f := newSetupFixture(t)
	// As a restart of keelgate-agents leaves it: a sandbox whose script nobody works on.
	f.box.live["run-1"] = Sandbox{ID: "old", SetupKey: "k"}
	f.store.runs["run-1"] = runSetup{RunID: "run-1", ContainerID: "old", Running: true}
	if sandbox := f.provision(t, "run-1"); sandbox.ID == "old" || f.exec.ran() != 1 {
		t.Errorf("sandbox = %+v, ran %d times", sandbox, f.exec.ran())
	}
}

func TestSetupKeySeparatesWhatMayNotShare(t *testing.T) {
	run := Run{TenantID: "t-1", CreatedBy: "ann"}
	at := AgentType{ID: "at-1"}
	spec := SandboxSpec{EnvironmentID: "env", SetupScript: "make", Image: "img@sha256:1"}
	base := setupKey(run, at, spec)
	other := run
	other.CreatedBy = "bob"
	if setupKey(other, at, spec) != base {
		t.Error("an autonomous agent's result depends on who started the run")
	}
	delegated := at
	delegated.IdentityMode = IdentityModeDelegated
	if setupKey(run, delegated, spec) == setupKey(other, delegated, spec) {
		t.Error("two people share the result of a delegated agent's script")
	}
	for name, change := range map[string]func(*AgentType, *SandboxSpec){
		"agent":  func(a *AgentType, _ *SandboxSpec) { a.ID = "at-2" },
		"script": func(_ *AgentType, s *SandboxSpec) { s.SetupScript = "make all" },
		"image":  func(_ *AgentType, s *SandboxSpec) { s.Image = "img@sha256:2" },
		"access": func(_ *AgentType, s *SandboxSpec) { s.Access.Hosts = []string{"example.com"} },
		"grant":  func(a *AgentType, _ *SandboxSpec) { a.GrantScopes = []string{"connection:github:contents:read"} },
	} {
		a, s := at, spec
		change(&a, &s)
		if setupKey(run, a, s) == base {
			t.Errorf("a change of the %s keeps the key", name)
		}
	}
}

func TestSetupSweep(t *testing.T) {
	f := newSetupFixture(t)
	now := time.Now()
	f.store.results["old"] = SetupResult{Key: "old", UsedAt: now.Add(-15 * 24 * time.Hour)}
	f.store.results["kept"] = SetupResult{Key: "kept", UsedAt: now.Add(-13 * 24 * time.Hour)}
	f.box.volumes = map[string]bool{"old": true, "kept": true, "orphan": true}
	f.svc.sweepSetups(context.Background())
	keys, _ := f.box.SetupKeys(context.Background())
	if !slices.Equal(keys, []string{"kept"}) || len(f.store.results) != 1 {
		t.Errorf("volumes = %v, results = %v", keys, f.store.results)
	}
}

func TestResultOlderThanSevenDaysIsMadeAgain(t *testing.T) {
	f := newSetupFixture(t)
	f.provision(t, "run-1")
	f.svc.setups.now = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	f.provision(t, "run-2")
	if f.exec.ran() != 2 {
		t.Errorf("ran %d times, want the script again", f.exec.ran())
	}
}

func TestSuggestSize(t *testing.T) {
	presets := sizeReport(EnvironmentSizes{Max: size("16", "32Gi", "40Gi")}, server(16, 64*testGiB, 48*testGiB)).Presets
	records := func(runs int, peak int64, oom bool) []UsageRecord {
		var out []UsageRecord
		for i := range runs {
			out = append(out, UsageRecord{
				RunID: strconv.Itoa(i), PeakBytes: peak, OOM: oom && i == 0, CPU: 2 * time.Second,
				Services: []ServiceUsage{{Name: "postgresql", PeakBytes: 100, LimitBytes: 200}},
			})
		}
		return out
	}
	if summarizeUsage(records(4, testGiB, false)) != nil {
		t.Error("4 runs are enough")
	}
	u := summarizeUsage(records(5, testGiB, false))
	if u == nil || u.Runs != 5 || u.PeakMemory != testGiB || u.CPUSeconds != 2 || len(u.Services) != 1 {
		t.Fatalf("usage = %+v", u)
	}
	for _, tc := range []struct {
		name     string
		peak     int64
		oom      bool
		size     string
		suggests string
	}{
		{"smaller", testGiB, false, "8Gi", "small"},
		{"fits", 5 * testGiB, false, "8Gi", ""},
		{"near the limit asks for nothing", 8 * testGiB, false, "8Gi", ""},
		{"out of memory", 4 * testGiB, true, "4Gi", "large"},
	} {
		got := suggestSize(summarizeUsage(records(6, tc.peak, tc.oom)), size("2", tc.size, "10Gi"), presets)
		name := ""
		if got != nil {
			name = got.Size
			if got.Reason == "" {
				t.Errorf("%s: no reason", tc.name)
			}
		}
		if name != tc.suggests {
			t.Errorf("%s: suggestion = %+v, want %q", tc.name, got, tc.suggests)
		}
	}
}

// readableAgents are the agents whose runs the caller may read.
type readableAgents map[string]bool

func (r readableAgents) ReadableRunAgents(context.Context, string) (map[string]bool, error) {
	return r, nil
}

type oneEnvironmentSetups struct {
	results []SetupResult
	cleared bool
}

func (o *oneEnvironmentSetups) EnvironmentSetups(context.Context, string, string) ([]SetupResult, error) {
	return o.results, nil
}

func (o *oneEnvironmentSetups) ClearEnvironmentSetups(context.Context, Environment) ([]string, error) {
	o.cleared = true
	return []string{"k1"}, nil
}

func TestSetupResultsAreShownAndCleared(t *testing.T) {
	svc := newEnvironmentService(&fakeEnvStore{envs: map[string]Environment{"env-1": {ID: "env-1", TenantID: "t-1"}}}, &mockRuntime{})
	ran := time.Now().Add(-time.Hour)
	store := &oneEnvironmentSetups{results: []SetupResult{
		{Key: "k1", AgentTypeID: "at-1", Status: SetupReady, RanAt: ran, Size: 10},
		{Key: "k2", AgentTypeID: "at-2", Status: SetupFailed, ExitCode: 1, Output: "boom", RanAt: ran},
		{Key: "k3", AgentTypeID: "at-3", Status: SetupFailed, Output: "private", Delegated: true, RanAt: ran},
	}}
	box := &setupSandboxes{volumes: map[string]bool{"k1": true}}
	svc.SetSetups(store, box, readableAgents{"at-1": true, "at-2": true, "at-3": true})
	ctx := withTenantCtx(context.Background(), "t-1")
	views, err := svc.SetupResults(ctx, "env-1")
	if err != nil || len(views) != 3 {
		t.Fatalf("views = %+v, err = %v", views, err)
	}
	if views[0].ExpiresAt == nil || !views[0].ExpiresAt.Equal(ran.Add(setupUseFor)) || views[1].Output != "boom" || views[2].Output != "" {
		t.Errorf("views = %+v", views)
	}
	if _, err = svc.SetupResults(withTenantCtx(context.Background(), "other"), "env-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("another tenant: %v", err)
	}
	// Who may see environments may not see every agent's runs, and what a script wrote is part of its run.
	svc.SetSetups(store, box, readableAgents{"at-1": true})
	if views, err = svc.SetupResults(ctx, "env-1"); err != nil || views[1].Output != "" || !views[1].OutputHidden {
		t.Errorf("output of an agent the caller may not read: %+v, %v", views, err)
	}
	if err = svc.ClearSetupResults(ctx, "env-1"); err != nil || !store.cleared || len(box.volumes) != 0 {
		t.Errorf("clear: %v, volumes = %v", err, box.volumes)
	}
}
