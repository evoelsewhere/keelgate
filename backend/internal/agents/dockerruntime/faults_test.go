package dockerruntime

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

var errFault = errors.New("injected fault")

// faults fails calls to the engine and the registry: the one numbered at, and all after it when the process is gone.
type faults struct {
	mu    sync.Mutex
	calls int
	at    int
	crash bool
}

func (f *faults) hit() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.at > 0 && (f.calls == f.at || f.crash && f.calls > f.at)
}

// faultyEngine is the fake engine of a process that can fail or end at any call.
type faultyEngine struct {
	softwareEngine
	f *faults
}

func (e faultyEngine) EnsureVolume(ctx context.Context, name string, labels map[string]string, size int64) error {
	if e.f.hit() {
		return errFault
	}
	return e.softwareEngine.EnsureVolume(ctx, name, labels, size)
}

func (e faultyEngine) RemoveVolume(ctx context.Context, name string) error {
	if e.f.hit() {
		return errFault
	}
	return e.softwareEngine.RemoveVolume(ctx, name)
}

func (e faultyEngine) ListVolumes(ctx context.Context, labels map[string]string) ([]string, error) {
	if e.f.hit() {
		return nil, errFault
	}
	return e.softwareEngine.ListVolumes(ctx, labels)
}

func (e faultyEngine) EnsureImage(ctx context.Context, ref string, auths ...string) error {
	if e.f.hit() {
		return errFault
	}
	return e.softwareEngine.EnsureImage(ctx, ref, auths...)
}

func (e faultyEngine) ImageID(ctx context.Context, ref string) (string, error) {
	if e.f.hit() {
		return "", errFault
	}
	return e.softwareEngine.ImageID(ctx, ref)
}

func (e faultyEngine) CreateContainer(ctx context.Context, spec ContainerSpec) (string, error) {
	if e.f.hit() {
		return "", errFault
	}
	return e.softwareEngine.CreateContainer(ctx, spec)
}

func (e faultyEngine) StartContainer(ctx context.Context, id string) error {
	if e.f.hit() {
		return errFault
	}
	return e.softwareEngine.StartContainer(ctx, id)
}

func (e faultyEngine) StopContainer(ctx context.Context, id string, grace time.Duration) error {
	if e.f.hit() {
		return errFault
	}
	return e.softwareEngine.StopContainer(ctx, id, grace)
}

func (e faultyEngine) RemoveContainer(ctx context.Context, id string) error {
	if e.f.hit() {
		return errFault
	}
	return e.softwareEngine.RemoveContainer(ctx, id)
}

func (e faultyEngine) InspectContainer(ctx context.Context, id string) (ContainerInfo, error) {
	if e.f.hit() {
		return ContainerInfo{}, errFault
	}
	return e.softwareEngine.InspectContainer(ctx, id)
}

func (e faultyEngine) ListContainers(ctx context.Context, labels map[string]string) ([]ContainerInfo, error) {
	if e.f.hit() {
		return nil, errFault
	}
	return e.softwareEngine.ListContainers(ctx, labels)
}

// RunOnce leaves its container behind when the process ends while it runs, as the engine does.
func (e faultyEngine) RunOnce(ctx context.Context, spec ContainerSpec) (RunResult, error) {
	if e.f.hit() {
		if e.f.crash {
			if id, err := e.softwareEngine.CreateContainer(ctx, spec); err == nil {
				_ = e.softwareEngine.StartContainer(ctx, id)
			}
		}
		return RunResult{}, errFault
	}
	return e.softwareEngine.RunOnce(ctx, spec)
}

type faultyRegistry struct {
	*fakeRegistry
	f *faults
}

func (r faultyRegistry) Insert(ctx context.Context, rec Record) error {
	if r.f.hit() {
		return errFault
	}
	return r.fakeRegistry.Insert(ctx, rec)
}

func (r faultyRegistry) SetState(ctx context.Context, id string, state State) error {
	if r.f.hit() {
		return errFault
	}
	return r.fakeRegistry.SetState(ctx, id, state)
}

func (r faultyRegistry) Drain(ctx context.Context, id string, until time.Time) error {
	if r.f.hit() {
		return errFault
	}
	return r.fakeRegistry.Drain(ctx, id, until)
}

func (r faultyRegistry) Delete(ctx context.Context, id string) error {
	if r.f.hit() {
		return errFault
	}
	return r.fakeRegistry.Delete(ctx, id)
}

// faultRig is a host with a bound agent container and a kept home folder, before a sandbox with a service and a tool.
type faultRig struct {
	eng  *fakeEngine
	reg  *fakeRegistry
	req  SandboxRequest
	held int64
}

func newFaultRig(t *testing.T) faultRig {
	t.Helper()
	d, eng, reg := softwareDriver(t, func(c *Config) { c.PoolSize = 1 })
	eng.runOnce = func(ContainerSpec) (RunResult, error) { return RunResult{}, nil }
	r := faultRig{eng: eng, reg: reg}
	r.req = setupRequest(boundHost(t, d).ID, true)
	r.req.Env = append(r.req.Env, "SOFTWARE_PASSWORD=first")
	r.req.PasswordEnv, r.req.Services, r.req.Tools = "SOFTWARE_PASSWORD", []ServiceSpec{database()}, []ToolSpec{javaTool()}
	if err := eng.EnsureVolume(t.Context(), SetupVolume(setupKey), map[string]string{LabelSetupVolume: "true", LabelTenant: "acme"}, 0); err != nil {
		t.Fatal(err)
	}
	var err error
	if r.held, err = d.memoryInUse(t.Context()); err != nil {
		t.Fatal(err)
	}
	return r
}

// process is a keelgate-agents that works on the rig.
func (r faultRig) process(t *testing.T, f *faults) *Driver {
	t.Helper()
	cfg := testConfig()
	cfg.PoolSize, cfg.SandboxReadyWait = 1, 20*time.Millisecond
	d, err := New(faultyEngine{softwareEngine{r.eng}, f}, faultyRegistry{r.reg, f}, cfg, nopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	healthy, _, _ := softwareDriver(t, nil)
	d.probe = healthy.probe
	return d
}

// leftovers are the containers and volumes of the run's sandbox, and the helpers of any.
func (r faultRig) leftovers() []string {
	r.eng.mu.Lock()
	defer r.eng.mu.Unlock()
	var out []string
	for _, c := range r.eng.containers {
		if !slices.Contains([]string{string(KindPool), string(KindAgent)}, c.info.Labels[LabelKind]) {
			out = append(out, c.info.Name)
		}
	}
	for v := range r.eng.volumes {
		if strings.HasPrefix(v, sandboxVolume) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}

// check provisions the run's sandbox on a healthy process, and removes it. Nothing may be left of it, whatever was
// there before.
func (r faultRig) check(t *testing.T, at int, d *Driver) {
	t.Helper()
	ctx := t.Context()
	res, err := d.ProvisionSandbox(ctx, r.req)
	if err != nil {
		t.Fatalf("fault at call %d: the next provision: %v", at, err)
	}
	for _, p := range res.Problems {
		if !p.Restarted {
			t.Errorf("fault at call %d: %+v", at, p)
		}
	}
	if n := services(r.eng); n != 1 {
		t.Errorf("fault at call %d: %d services", at, n)
	}
	if used, _ := d.memoryInUse(ctx); used != r.held+r.req.Memory+database().Memory {
		t.Errorf("fault at call %d: %d MiB held with the sandbox", at, used>>20)
	}
	if _, err = d.DeleteSandbox(ctx, "acme", "run-1"); err != nil {
		t.Fatalf("fault at call %d: delete: %v", at, err)
	}
	d.Wait()
	if left := r.leftovers(); len(left) != 0 {
		t.Errorf("fault at call %d left %v", at, left)
	}
	if used, _ := d.memoryInUse(ctx); used != r.held {
		t.Errorf("fault at call %d: %d MiB held, want %d", at, used>>20, r.held>>20)
	}
}

// work is everything a sandbox goes through: it is created, used again and removed.
func (r faultRig) work(ctx context.Context, d *Driver) {
	for range 2 {
		_, _ = d.ProvisionSandbox(ctx, r.req)
	}
	_, _ = d.DeleteSandbox(ctx, "acme", "run-1")
	d.Wait()
}

func callsOfAll(t *testing.T) int {
	t.Helper()
	r, f := newFaultRig(t), &faults{}
	r.work(t.Context(), r.process(t, f))
	if f.calls < 40 {
		t.Fatalf("only %d calls: the rig does not do its work", f.calls)
	}
	return f.calls
}

// keelgate-agents ends at each of its calls. The next one clears up and serves the run.
func TestCrashAtEveryCallLeavesNothing(t *testing.T) {
	for at := range callsOfAll(t) {
		r := newFaultRig(t)
		r.work(t.Context(), r.process(t, &faults{at: at + 1, crash: true}))
		next := r.process(t, &faults{})
		if err := next.Reconcile(t.Context()); err != nil {
			t.Fatalf("crash at call %d: reconcile: %v", at+1, err)
		}
		next.Wait()
		for _, name := range r.leftovers() {
			if strings.HasPrefix(name, "kg-") && !strings.HasPrefix(name, servicePrefix) && !strings.HasPrefix(name, sandboxVolume) {
				t.Errorf("crash at call %d: the helper %s was left", at+1, name)
			}
		}
		r.check(t, at+1, next)
	}
}

// The engine or the registry fails once, at each call. The same process goes on.
func TestErrorAtEveryCallLeavesNothing(t *testing.T) {
	for at := range callsOfAll(t) {
		r := newFaultRig(t)
		d := r.process(t, &faults{at: at + 1})
		r.work(t.Context(), d)
		if err := d.Repair(t.Context()); err != nil {
			t.Fatalf("error at call %d: repair: %v", at+1, err)
		}
		d.Wait()
		r.check(t, at+1, d)
	}
}
