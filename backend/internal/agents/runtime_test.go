package agents

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/mount"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// fakeDriver is a runtimeDriver that records what the provisioner asks and answers from its fields.
type fakeDriver struct {
	reserveErr error
	figures    dockerruntime.Figures
	instances  []dockerruntime.Instance
	bindErr    error
	bindOut    dockerruntime.Instance
	addr       dockerruntime.Record
	addrErr    error
	sandbox    dockerruntime.SandboxResult
	sandboxEr  error

	boundWith    [4]string
	removed      []string
	removedAgent [2]string
	sized        [2]any
	grown        []string
	sandboxReq   dockerruntime.SandboxRequest
	lookupTenant string
	liveArgs     [2]string
}

func (f *fakeDriver) EnsureTenant(context.Context, string) error { return nil }
func (f *fakeDriver) RemoveTenant(context.Context, string) error { return nil }
func (f *fakeDriver) Tenants(context.Context) ([]string, error)  { return nil, nil }
func (f *fakeDriver) Wait()                                      {}
func (f *fakeDriver) RemoveAgent(_ context.Context, tenant, agent string) error {
	f.removedAgent = [2]string{tenant, agent}
	return nil
}
func (f *fakeDriver) Instances(context.Context, string, string) ([]dockerruntime.Instance, error) {
	return f.instances, nil
}
func (f *fakeDriver) Bind(_ context.Context, tenant, agent, hash string, busy bool) (dockerruntime.Instance, error) {
	f.boundWith = [4]string{tenant, agent, hash, fmt.Sprint(busy)}
	return f.bindOut, f.bindErr
}
func (f *fakeDriver) Remove(_ context.Context, id string, _ time.Duration) error {
	f.removed = append(f.removed, id)
	return nil
}
func (f *fakeDriver) SetBusy(context.Context, string, bool) (bool, error) { return true, nil }
func (f *fakeDriver) Shrink(context.Context, string) error                { return nil }
func (f *fakeDriver) Grow(_ context.Context, id string) error {
	f.grown = append(f.grown, id)
	return nil
}
func (f *fakeDriver) SizePool(_ context.Context, tenant string, waits int32) error {
	f.sized = [2]any{tenant, waits}
	return nil
}
func (f *fakeDriver) Repair(context.Context) error { return nil }
func (f *fakeDriver) SaveSetup(context.Context, string, string, string, int64) (int64, error) {
	return 0, nil
}
func (f *fakeDriver) RemoveSetup(context.Context, string) error { return nil }
func (f *fakeDriver) SetupKeys(context.Context) ([]string, error) {
	return nil, nil
}
func (f *fakeDriver) SetUsageSink(func(context.Context, dockerruntime.SandboxUsage)) {}
func (f *fakeDriver) Addr(context.Context, string) (dockerruntime.Record, error) {
	return f.addr, f.addrErr
}
func (f *fakeDriver) LiveInstance(_ context.Context, tenant, agent string, _ time.Duration) (bool, error) {
	f.liveArgs = [2]string{tenant, agent}
	return true, nil
}
func (f *fakeDriver) ProvisionSandbox(_ context.Context, req dockerruntime.SandboxRequest) (dockerruntime.SandboxResult, error) {
	f.sandboxReq = req
	return f.sandbox, f.sandboxEr
}
func (f *fakeDriver) LookupSandbox(_ context.Context, tenant, _, _ string, _ int) (dockerruntime.SandboxResult, bool, error) {
	f.lookupTenant = tenant
	return f.sandbox, f.sandbox.Endpoint != "", f.sandboxEr
}
func (f *fakeDriver) SandboxEnvironment(context.Context, string, string) (string, bool, error) {
	return "env-1", true, nil
}
func (f *fakeDriver) DeleteSandbox(context.Context, string, string) (bool, error) { return true, nil }
func (f *fakeDriver) RunsWithContainer(context.Context) (map[string]bool, error)  { return nil, nil }
func (f *fakeDriver) PrefetchImage(context.Context, string, []string)             {}
func (f *fakeDriver) ImageOnHost(context.Context, string) (bool, error)           { return true, nil }
func (f *fakeDriver) MemoryInUse(context.Context) (int64, int64, error)           { return 0, 0, nil }
func (f *fakeDriver) MemoryShortage(context.Context) ([]int64, error)             { return nil, nil }
func (f *fakeDriver) ReserveSandbox(context.Context, string, string, string, int64, []dockerruntime.Ahead) error {
	return f.reserveErr
}
func (f *fakeDriver) ReleaseSandbox(string)                                      {}
func (f *fakeDriver) NoteQueuedRun(context.Context, string, string) error        { return nil }
func (f *fakeDriver) SandboxMemory(context.Context) (map[string]int64, error)    { return nil, nil }
func (f *fakeDriver) Figures() dockerruntime.Figures                             { return f.figures }
func (f *fakeDriver) Counts(context.Context) (map[dockerruntime.Kind]int, error) { return nil, nil }

func testProvisioner(t *testing.T, f *fakeDriver) *RuntimeProvisioner {
	t.Helper()
	return NewRuntimeProvisioner(f, RuntimeConfig{
		SessionManagerMemory: 1 << 30, SandboxGRPCPort: 50051,
		SandboxUser: "100:100", EgressProxyURL: "http://egress-gateway:8085", TenantCAVolume: "keelgate-tenant-ca", SandboxMount: true,
	}, nil, logging.NewLoggerWithOutput(io.Discard))
}

var rtAgent = AgentType{ID: "at-1", TenantID: "acme", Slug: "coder", Framework: AgentFrameworkClaudeCode}

func TestInstancesMapsDriverInstances(t *testing.T) {
	bound := time.Unix(1_000_000, 0)
	f := &fakeDriver{instances: []dockerruntime.Instance{
		{Record: dockerruntime.Record{ID: "c1", Addr: netip.MustParseAddr("172.30.0.10"), ConfigHash: "h", UpdatedAt: bound}, Ready: true, Warm: true, Busy: true},
		{Record: dockerruntime.Record{ID: "c2", Addr: netip.MustParseAddr("172.30.0.11")}},
		{Record: dockerruntime.Record{ID: "c3"}, Finished: true},
	}}
	got, err := testProvisioner(t, f).Instances(context.Background(), rtAgent)
	if err != nil {
		t.Fatal(err)
	}
	want := []agentInstance{
		{ID: "c1", IP: "172.30.0.10", Ready: true, Warm: true, Config: "h", Busy: true, BoundAt: bound},
		{ID: "c2", Config: ""},
	}
	if !slices.Equal(got.Live, want) {
		t.Errorf("live = %+v, want %+v (a not-ready instance has no address)", got.Live, want)
	}
	if !slices.Equal(got.Finished, []string{"c3"}) || got.MemoryLimitBytes != 1<<30 {
		t.Errorf("finished %v limit %d", got.Finished, got.MemoryLimitBytes)
	}
}

func TestBindInstanceBindsWithTheAgentsConfigHash(t *testing.T) {
	f := &fakeDriver{bindOut: dockerruntime.Instance{Record: dockerruntime.Record{ID: "c9"}}}
	id, err := testProvisioner(t, f).BindInstance(context.Background(), rtAgent, true)
	if err != nil || id != "c9" {
		t.Fatalf("BindInstance = %q, %v", id, err)
	}
	if f.boundWith != [4]string{"acme", "at-1", agentConfigHash(rtAgent), "true"} {
		t.Errorf("bind args = %v", f.boundWith)
	}
}

func TestBindInstanceErrorsKeepTheSchedulersSentinels(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want []error
		not  []error
	}{
		"empty pool":     {dockerruntime.ErrNoPoolInstance, []error{errNoPoolInstance}, []error{errNoPoolTenant, errHostFull}},
		"full host":      {fmt.Errorf("%w: %w", dockerruntime.ErrNoPoolInstance, dockerruntime.ErrHostBudget), []error{errNoPoolInstance, errHostFull}, []error{errNoPoolTenant}},
		"never fits":     {fmt.Errorf("%w: %w: %w", dockerruntime.ErrNoPoolInstance, dockerruntime.ErrHostBudget, dockerruntime.ErrNeverFits), []error{errNoPoolInstance}, []error{errHostFull}},
		"no pool at all": {fmt.Errorf("%w: %w", dockerruntime.ErrTenantNoPool, dockerruntime.ErrNoPoolInstance), []error{errNoPoolInstance, errNoPoolTenant}, nil},
	} {
		_, err := testProvisioner(t, &fakeDriver{bindErr: tc.err}).BindInstance(context.Background(), rtAgent, false)
		for _, w := range tc.want {
			if !errors.Is(err, w) {
				t.Errorf("%s: err = %v, want %v", name, err, w)
			}
		}
		for _, n := range tc.not {
			if errors.Is(err, n) {
				t.Errorf("%s: err = %v matches %v", name, err, n)
			}
		}
	}
	other := errors.New("engine down")
	if _, err := testProvisioner(t, &fakeDriver{bindErr: other}).BindInstance(context.Background(), rtAgent, false); !errors.Is(err, other) || errors.Is(err, errNoPoolInstance) {
		t.Errorf("another error: %v", err)
	}
}

func TestInstanceAddrPoolAndLookupPassThrough(t *testing.T) {
	f := &fakeDriver{addr: dockerruntime.Record{ID: "c1", Addr: netip.MustParseAddr("172.30.0.10")}}
	p := testProvisioner(t, f)
	if addr, err := p.InstanceAddr(context.Background(), "c1"); err != nil || addr != "172.30.0.10" {
		t.Errorf("InstanceAddr = %q, %v", addr, err)
	}
	f.addr = dockerruntime.Record{ID: "c1"}
	if _, err := p.InstanceAddr(context.Background(), "c1"); !errors.Is(err, errNoInstanceAddr) {
		t.Errorf("an instance with no address: err = %v, want errNoInstanceAddr", err)
	}
	f.addrErr = dockerruntime.ErrNoRecord
	if _, err := p.InstanceAddr(context.Background(), "gone"); !errors.Is(err, dockerruntime.ErrNoRecord) {
		t.Errorf("an unknown instance: err = %v", err)
	}
	if err := p.SizePool(context.Background(), "acme", 3); err != nil || f.sized != [2]any{"acme", int32(3)} {
		t.Errorf("SizePool tenant/waits = %v, %v; want acme and 3", f.sized, err)
	}
	f.sandbox = dockerruntime.SandboxResult{Endpoint: "172.30.0.20:50051", ExecToken: "tok"}
	if sb, found, err := p.LookupSandbox(context.Background(), "run-1", "acme"); err != nil || !found || sb.ExecToken != "tok" {
		t.Errorf("LookupSandbox = %+v, %v, %v", sb, found, err)
	}
	if f.lookupTenant != "acme" {
		t.Errorf("LookupSandbox tenant = %q, want acme", f.lookupTenant)
	}
}

func TestDeprovisionRemovesTheAgentsInstances(t *testing.T) {
	f := &fakeDriver{}
	if err := testProvisioner(t, f).DeprovisionAgentType(context.Background(), rtAgent); err != nil {
		t.Fatal(err)
	}
	if f.removedAgent != [2]string{"acme", "at-1"} {
		t.Errorf("removed agent = %v", f.removedAgent)
	}
}

func rtRun() Run {
	return Run{ID: "run-1", TenantID: "acme", AgentTypeID: "at-1", InstanceID: "c1"}
}

func rtSpec() SandboxSpec {
	return SandboxSpec{EnvironmentID: "env-1", Environment: "default", Image: "base@sha256:abc",
		Size: EnvironmentSize{CPU: "500m", Memory: "512Mi", Disk: "1Gi"}}
}

func TestProvisionSandboxBuildsTheDriverRequest(t *testing.T) {
	f := &fakeDriver{sandbox: dockerruntime.SandboxResult{Endpoint: "172.30.0.20:50051", ExecToken: "tok", Created: true}}
	got, err := testProvisioner(t, f).ProvisionSandbox(context.Background(), rtRun(), "coder", rtSpec())
	if err != nil {
		t.Fatal(err)
	}
	if got.Endpoint != "172.30.0.20:50051" || got.ExecToken != "tok" || !got.Created {
		t.Errorf("sandbox = %+v", got)
	}
	req := f.sandboxReq
	if req.TenantID != "acme" || req.AgentTypeID != "at-1" || req.HostInstance != "c1" || req.RunID != "run-1" || req.EnvironmentID != "env-1" {
		t.Errorf("request identity = %+v", req)
	}
	if req.Memory != 512<<20 || req.NanoCPUs != 500_000_000 || req.User != "100:100" || req.Port != 50051 {
		t.Errorf("request sizes = memory %d cpu %d user %q port %d", req.Memory, req.NanoCPUs, req.User, req.Port)
	}
	// The workspace is shared by subpath, scoped to the run, and the CA is read from its own volume.
	var scoped bool
	for _, m := range req.Mounts {
		if m.Source == dockerruntime.SourceWorkspace && m.Subpath == "" {
			t.Errorf("mount %+v shares the whole workspace volume", m)
		}
		scoped = scoped || (m.Source == dockerruntime.SourceWorkspace && m.Subpath == "run-1" && m.Target == "/workspaces/run-1")
	}
	if !scoped {
		t.Errorf("mounts = %+v, want the run's workspace scoped by subpath", req.Mounts)
	}
	if !slices.Contains(req.EnsureDirs[dockerruntime.SourceWorkspace], "run-1/sandbox") {
		t.Errorf("EnsureDirs = %v, want the working folder created", req.EnsureDirs)
	}
	if token, ok := envValue(req.Env, sandboxExecTokenEnv); !ok || len(token) != 64 || !slices.Contains(req.Env, "HTTPS_PROXY=http://egress-gateway:8085") {
		t.Errorf("env = %v, want a 64-character exec token and the proxy", req.Env)
	}
	if req.TokenEnv != sandboxExecTokenEnv || req.TenantCAVolume != "keelgate-tenant-ca" {
		t.Errorf("token env %q CA volume %q", req.TokenEnv, req.TenantCAVolume)
	}
}

// A setup's result moves between runs, so the home folder of such a sandbox is at one path in every run.
func TestSandboxWithASetupScriptHasItsHomeAtOnePath(t *testing.T) {
	f := &fakeDriver{sandbox: dockerruntime.SandboxResult{Endpoint: "172.30.0.20:50051", ExecToken: "tok", ID: "c9", SetupKey: "k", SetupRestored: true}}
	spec := rtSpec()
	spec.SetupScript, spec.Setup = "make", &SandboxSetup{Key: "k", Restore: true}
	got, err := testProvisioner(t, f).ProvisionSandbox(context.Background(), rtRun(), "coder", spec)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "c9" || got.SetupKey != "k" || !got.SetupRestored {
		t.Errorf("sandbox = %+v", got)
	}
	req := f.sandboxReq
	if req.Setup == nil || *req.Setup != (dockerruntime.SetupRequest{Key: "k", Restore: true}) {
		t.Errorf("setup = %+v", req.Setup)
	}
	var atHome []dockerruntime.SandboxMount
	for _, m := range req.Mounts {
		if m.Target == mount.ImageHome {
			atHome = append(atHome, m)
		}
	}
	if len(atHome) != 1 || atHome[0].Source != dockerruntime.SourceLocal || atHome[0].Subpath != "home" {
		t.Errorf("mounts at %s = %+v", mount.ImageHome, atHome)
	}
	if home, _ := envValue(req.Env, runfs.HomeVariable); home != mount.ImageHome {
		t.Errorf("env = %v", req.Env)
	}

	if _, err = testProvisioner(t, f).ProvisionSandbox(context.Background(), rtRun(), "coder", rtSpec()); err != nil {
		t.Fatal(err)
	}
	if _, ok := envValue(f.sandboxReq.Env, runfs.HomeVariable); ok || f.sandboxReq.Setup != nil {
		t.Error("a sandbox without a script changed")
	}
}

func TestProvisionSandboxRefusesASizeThatIsNotAQuantity(t *testing.T) {
	spec := rtSpec()
	spec.Size.Memory = "lots"
	f := &fakeDriver{}
	if _, err := testProvisioner(t, f).ProvisionSandbox(context.Background(), rtRun(), "coder", spec); !errors.Is(err, errSandboxSize) {
		t.Fatalf("err = %v, want errSandboxSize", err)
	}
	if f.sandboxReq.RunID != "" {
		t.Error("the driver was called with an invalid size")
	}
}

func TestProvisionSandboxMapsDriverErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		err   error
		check func(error) bool
	}{
		"out of memory": {&dockerruntime.OutOfMemoryError{Limit: 512 << 20}, func(e error) bool {
			return errors.Is(e, ErrSandboxOutOfMemory) && strings.Contains(e.Error(), "512 MiB") && strings.Contains(e.Error(), "replace_environment")
		}},
		"host budget": {fmt.Errorf("%w: 3000 MiB held of 4000 MiB, 2048 MiB requested", dockerruntime.ErrHostBudget), func(e error) bool {
			var u *unschedulableError
			return errors.Is(e, errSandboxUnschedulable) && errors.As(e, &u) && strings.Contains(u.reason, "2048 MiB requested")
		}},
		"not ready": {&dockerruntime.NotReadyError{Info: dockerruntime.ContainerInfo{Status: "running", Error: "probe 172.30.0.20:50051 refused"}, Err: context.DeadlineExceeded}, func(e error) bool {
			var n *notReadyError
			return errors.Is(e, errSandboxNotReady) && errors.As(e, &n) && !strings.Contains(n.detail, "172.30") && strings.Contains(n.detail, "<ip>")
		}},
		"no tool image": {&dockerruntime.ToolImageError{Name: "node", Version: "24", Err: errors.New("denied by 172.30.0.2")}, func(e error) bool {
			var n *notReadyError
			return errors.As(e, &n) && strings.Contains(n.detail, "node 24") && !strings.Contains(n.detail, "denied")
		}},
		"tool image still downloading": {&dockerruntime.ToolImageError{Name: "node", Version: "24", Err: context.DeadlineExceeded}, func(e error) bool {
			return errors.Is(e, context.DeadlineExceeded) && !errors.Is(e, errSandboxNotReady)
		}},
		"environment": {dockerruntime.ErrEnvironmentMismatch, func(e error) bool { return errors.Is(e, ErrEnvironmentSwitch) }},
		"unusable":    {dockerruntime.ErrSandboxUnusable, func(e error) bool { return errors.Is(e, errSandboxUnusable) }},
	} {
		_, err := testProvisioner(t, &fakeDriver{sandboxEr: tc.err}).ProvisionSandbox(context.Background(), rtRun(), "coder", rtSpec())
		if err == nil || !tc.check(err) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestResizeRefusedFollowsTheDriverSentinel(t *testing.T) {
	if !resizeRefused(fmt.Errorf("update: %w", dockerruntime.ErrResizeRefused)) || resizeRefused(errors.New("timeout")) {
		t.Error("resizeRefused does not follow dockerruntime.ErrResizeRefused")
	}
}
