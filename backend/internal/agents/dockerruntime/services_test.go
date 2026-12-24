package dockerruntime

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// softwareEngine is the fake engine that can also name an image, which tool volumes need.
type softwareEngine struct{ *fakeEngine }

func (softwareEngine) ImageID(_ context.Context, ref string) (string, error) {
	return "sha256:0123456789abcdef0123-" + ref, nil
}

const sandboxPort = 50051

// softwareDriver is a driver whose services answer on the sandbox's localhost and nowhere else.
func softwareDriver(t *testing.T, mutate func(*Config)) (*Driver, *fakeEngine, *fakeRegistry) {
	t.Helper()
	d, eng, reg := newTestDriver(t, mutate)
	d.engine = softwareEngine{eng}
	d.probe = func(_ context.Context, _ netip.Addr, port int) bool { return port == sandboxPort || port == 8090 }
	return d, eng, reg
}

// otherAgent binds an instance to a second agent, whose memory a refused sandbox waits for.
func otherAgent(t *testing.T, d *Driver) {
	t.Helper()
	if _, err := d.launchPoolInstance(context.Background(), "acme"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Bind(context.Background(), "acme", "agent-2", "cfg", true); err != nil {
		t.Fatal(err)
	}
	d.Wait()
}

func database() ServiceSpec {
	return ServiceSpec{
		Name: "postgresql", Image: "pg@sha256:1", User: "999:999", Command: []string{"postgres"},
		Env:     func(password string) []string { return []string{"POSTGRES_PASSWORD=" + password} },
		Volumes: []string{"/var/lib/postgresql"}, Tmpfs: []string{"/tmp"}, Ports: []int{5432}, Memory: 256 << 20,
		StartWait: time.Second,
	}
}

func softwareRequest(host string, services ...ServiceSpec) SandboxRequest {
	req := sandboxRequest(host)
	req.Env = append(req.Env, "SOFTWARE_PASSWORD=first")
	req.PasswordEnv, req.Services, req.Software = "SOFTWARE_PASSWORD", services, "chosen"
	return req
}

const serviceName = "kg-svc-run-1-postgresql"

func containerNamed(eng *fakeEngine, name string) *fakeContainer {
	eng.mu.Lock()
	defer eng.mu.Unlock()
	return eng.find(name)
}

func services(eng *fakeEngine) int {
	infos, _ := eng.ListContainers(context.Background(), map[string]string{LabelKind: string(KindService)})
	return len(infos)
}

func exit(eng *fakeEngine, name string, code int, oom bool) {
	eng.mu.Lock()
	defer eng.mu.Unlock()
	c := eng.find(name)
	c.info.Status, c.info.Running, c.info.ExitCode, c.info.OOMKilled = "exited", false, code, oom
}

func provision(t *testing.T, d *Driver, req SandboxRequest) SandboxResult {
	t.Helper()
	res, err := d.ProvisionSandbox(context.Background(), req)
	if err != nil {
		t.Fatalf("ProvisionSandbox: %v", err)
	}
	return res
}

func TestServiceRunsBesideTheSandboxWithItsHardening(t *testing.T) {
	d, eng, reg := softwareDriver(t, nil)
	host := boundHost(t, d)
	res := provision(t, d, softwareRequest(host.ID, database()))
	if len(res.Problems) != 0 || res.Password != "first" || res.Software != "chosen" {
		t.Fatalf("result = %+v", res)
	}
	svc := containerNamed(eng, serviceName)
	if svc == nil || !svc.info.Running {
		t.Fatalf("no running service: %+v", svc)
	}
	s := svc.spec
	if s.NetworkOf != res.ID || s.Network != "" || !s.ReadOnlyRootfs || !slices.Equal(s.CapDrop, []string{"ALL"}) ||
		!slices.Equal(s.SecurityOpt, []string{"no-new-privileges"}) || s.User != "999:999" || s.Memory != 256<<20 || s.PidsLimit == 0 {
		t.Errorf("spec = %+v", s)
	}
	if !slices.Equal(s.Env, []string{"POSTGRES_PASSWORD=first"}) {
		t.Errorf("env = %v: a service gets its own settings and nothing of the platform", s.Env)
	}
	if len(s.Mounts) != 2 || s.Mounts[0].Volume != "" || s.Mounts[0].Tmpfs || !s.Mounts[1].Tmpfs {
		t.Errorf("mounts = %+v", s.Mounts)
	}
	labels := s.Labels
	if labels[LabelSandboxRun] != "run-1" || labels[LabelMemory] != "" || labels[LabelRun] != "" {
		t.Errorf("labels = %v", labels)
	}
	sandbox := containerNamed(eng, res.ID).spec.Labels
	if sandbox[LabelMemory] != "805306368" || sandbox[LabelServices] != "postgresql=268435456" {
		t.Errorf("sandbox labels = %v: the memory is the sandbox's and the service's", sandbox)
	}
	if recs, _ := reg.List(context.Background(), "acme"); slices.ContainsFunc(recs, func(r Record) bool { return r.ID == svc.info.ID }) {
		t.Error("a service has a registry row")
	}
}

// What a service writes, to its log or its volumes, is under the hand of the agent, and the host pays for it.
func TestServiceCannotFillTheHost(t *testing.T) {
	for name, quota := range map[string]error{"5368709120": nil, "": errors.New("no project quota")} {
		d, eng, _ := softwareDriver(t, nil)
		eng.quotaErr = quota
		req := softwareRequest(boundHost(t, d).ID, database())
		req.Disk = 5 << 30
		provision(t, d, req)
		_, host, _ := containerConfigs(containerNamed(eng, serviceName).spec)
		if host.LogConfig.Config["max-size"] == "" {
			t.Errorf("log = %+v", host.LogConfig)
		}
		got := ""
		if driver := host.Mounts[0].VolumeOptions.DriverConfig; driver != nil {
			got = driver.Options["size"]
		}
		if got != name {
			t.Errorf("size of the volume = %q, want %q", got, name)
		}
	}
}

func TestServicesAreCountedInOneBudgetDecision(t *testing.T) {
	// Two agents and the sandbox fit, the sandbox with its database does not until the other agent goes.
	d, eng, _ := softwareDriver(t, func(c *Config) { c.PoolSize, c.HostMemoryBudget = 0, 2<<30+700<<20 })
	if err := d.EnsureTenant(context.Background(), "acme"); err != nil {
		t.Fatal(err)
	}
	host, err := d.launchPoolInstance(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	// The pool instance that hosts the run is bound, so it cannot be taken for memory.
	if _, err = d.Bind(context.Background(), "acme", "agent-1", "cfg", true); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	otherAgent(t, d)
	_, err = d.ProvisionSandbox(context.Background(), softwareRequest(host.ID, database()))
	if !errors.Is(err, ErrHostBudget) {
		t.Fatalf("err = %v, want the budget", err)
	}
	if containerNamed(eng, SandboxContainerName("run-1")) != nil || services(eng) != 0 {
		t.Error("a sandbox or a service was created that the budget refused")
	}
	if w := d.waiters()[sandboxWaiter("run-1")]; w.bytes != 768<<20 {
		t.Errorf("waiter holds %d bytes, want the sandbox and its service", w.bytes)
	}
}

func TestServiceThatAnswersOutsideIsRefused(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	host := boundHost(t, d)
	d.probe = func(context.Context, netip.Addr, int) bool { return true }
	res := provision(t, d, softwareRequest(host.ID, database()))
	if len(res.Problems) != 1 || !strings.Contains(res.Problems[0].Reason, "other containers") {
		t.Fatalf("problems = %+v", res.Problems)
	}
	if services(eng) != 0 {
		t.Error("the refused service still runs")
	}
}

func TestServiceThatDoesNotStartIsNamedAndTriedAgain(t *testing.T) {
	for name, tc := range map[string]struct {
		probe func(*fakeEngine)
		want  string
	}{
		"it exits":         {func(eng *fakeEngine) { exit(eng, serviceName, 7, false) }, "exit code 7"},
		"it runs out":      {func(eng *fakeEngine) { exit(eng, serviceName, 137, true) }, "ran out of memory at its 256 MiB limit"},
		"it never answers": {func(*fakeEngine) { time.Sleep(5 * time.Millisecond) }, "did not answer on localhost:5432"},
	} {
		t.Run(name, func(t *testing.T) {
			d, eng, _ := softwareDriver(t, nil)
			host := boundHost(t, d)
			var broken sync.Map
			broken.Store("on", true)
			eng.runOnce = func(spec ContainerSpec) (RunResult, error) {
				if _, on := broken.Load("on"); !on || spec.Labels[LabelKind] != string(kindProbe) {
					return RunResult{}, nil
				}
				tc.probe(eng)
				return RunResult{ExitCode: 3}, nil
			}
			db := database()
			db.StartWait = 100 * time.Millisecond
			res := provision(t, d, softwareRequest(host.ID, db))
			if len(res.Problems) != 1 || res.Problems[0].Restarted || !strings.Contains(res.Problems[0].Reason, tc.want) {
				t.Fatalf("problems = %+v, want %q", res.Problems, tc.want)
			}
			if services(eng) != 0 {
				t.Error("the failed service was left")
			}
			broken.Delete("on")
			again := provision(t, d, softwareRequest(host.ID, db))
			if len(again.Problems) != 1 || !again.Problems[0].Restarted || services(eng) != 1 {
				t.Errorf("the next provision: %+v, %d services", again.Problems, services(eng))
			}
		})
	}
}

func TestStoppedServiceIsStartedAgainWithItsReason(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	host := boundHost(t, d)
	provision(t, d, softwareRequest(host.ID, database()))
	exit(eng, serviceName, 137, true)

	res := provision(t, d, softwareRequest(host.ID, database()))
	want := ServiceProblem{Name: "postgresql", Reason: "it ran out of memory at its 256 MiB limit", Restarted: true}
	if len(res.Problems) != 1 || res.Problems[0] != want || !containerNamed(eng, serviceName).info.Running {
		t.Fatalf("problems = %+v", res.Problems)
	}
	if quiet := provision(t, d, softwareRequest(host.ID, database())); len(quiet.Problems) != 0 {
		t.Errorf("a running service is reported: %+v", quiet.Problems)
	}

	// A service that is gone is created with the password of the sandbox, not of this request.
	if err := eng.RemoveContainer(context.Background(), serviceName); err != nil {
		t.Fatal(err)
	}
	req := softwareRequest(host.ID, database(), ServiceSpec{Name: "added-since", Image: "x", Ports: []int{1}})
	req.Env = []string{"SANDBOX_TOKEN=other", "SOFTWARE_PASSWORD=second"}
	res = provision(t, d, req)
	if res.Password != "first" || !slices.Equal(containerNamed(eng, serviceName).spec.Env, []string{"POSTGRES_PASSWORD=first"}) {
		t.Errorf("password = %q, env = %v", res.Password, containerNamed(eng, serviceName).spec.Env)
	}
	if services(eng) != 1 {
		t.Errorf("%d services: one added to the environment since holds no memory of this sandbox", services(eng))
	}
}

func TestServicesGoWithTheirSandbox(t *testing.T) {
	ctx := context.Background()
	start := func(t *testing.T) (*Driver, *fakeEngine, *fakeRegistry, SandboxRequest, SandboxResult) {
		d, eng, reg := softwareDriver(t, nil)
		req := softwareRequest(boundHost(t, d).ID, database())
		return d, eng, reg, req, provision(t, d, req)
	}
	t.Run("delete", func(t *testing.T) {
		d, eng, _, _, _ := start(t)
		if _, err := d.DeleteSandbox(ctx, "acme", "run-1"); err != nil {
			t.Fatal(err)
		}
		removedServiceFirst := slices.Index(eng.calls, "container-remove "+serviceName) < slices.Index(eng.calls, "container-remove "+SandboxContainerName("run-1"))
		if services(eng) != 0 || !removedServiceFirst {
			t.Errorf("services left %d, calls %v", services(eng), eng.calls)
		}
	})
	t.Run("a dead sandbox is replaced", func(t *testing.T) {
		d, eng, _, req, res := start(t)
		first := containerNamed(eng, serviceName).info.ID
		exit(eng, res.ID, 1, false)
		next := provision(t, d, req)
		svc := containerNamed(eng, serviceName)
		if services(eng) != 1 || svc.info.ID == first || svc.spec.NetworkOf != next.ID {
			t.Errorf("services = %d, %+v", services(eng), svc.info)
		}
	})
	t.Run("the sandbox container was removed by hand", func(t *testing.T) {
		d, eng, reg, _, res := start(t)
		_ = eng.RemoveContainer(ctx, res.ID)
		_ = reg.Delete(ctx, res.ID)
		if _, err := d.DeleteSandbox(ctx, "acme", "run-1"); err != nil {
			t.Fatal(err)
		}
		if services(eng) != 0 {
			t.Error("the service was left")
		}
	})
	t.Run("repair sweeps a service without a sandbox", func(t *testing.T) {
		d, eng, _, _, res := start(t)
		if err := d.Repair(ctx); err != nil {
			t.Fatal(err)
		}
		if services(eng) != 1 {
			t.Fatal("repair removed the service of a live sandbox")
		}
		_ = eng.RemoveContainer(ctx, res.ID)
		if err := d.Repair(ctx); err != nil {
			t.Fatal(err)
		}
		if services(eng) != 0 {
			t.Error("the service was left")
		}
	})
	t.Run("repair sweeps a helper the engine did not remove", func(t *testing.T) {
		d, eng, _, _, _ := start(t)
		if _, err := eng.CreateContainer(ctx, ContainerSpec{Name: "kg-probe-run-1-x", Labels: map[string]string{
			LabelManaged: "true", LabelTenant: "acme", LabelKind: string(kindProbe),
		}}); err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		for _, held := range []bool{true, false} {
			d.now = func() time.Time { return now }
			if err := d.Repair(ctx); err != nil {
				t.Fatal(err)
			}
			if got := containerNamed(eng, "kg-probe-run-1-x") != nil; got != held {
				t.Errorf("held = %v, want %v", got, held)
			}
			now = now.Add(2 * time.Hour)
		}
		if services(eng) != 1 {
			t.Error("the service went with it")
		}
	})
	t.Run("reconcile keeps a live sandbox's and removes the others", func(t *testing.T) {
		d, eng, reg, _, res := start(t)
		if _, err := eng.CreateContainer(ctx, ContainerSpec{Name: "kg-svc-gone-redis", Labels: map[string]string{
			LabelManaged: "true", LabelTenant: "acme", LabelKind: string(KindService), LabelSandboxRun: "gone",
		}}); err != nil {
			t.Fatal(err)
		}
		if err := d.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		d.Wait()
		if services(eng) != 1 || containerNamed(eng, serviceName) == nil {
			t.Fatalf("services = %d", services(eng))
		}
		// A sandbox the registry does not know goes, and its service with it.
		_ = reg.Delete(ctx, res.ID)
		if err := d.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		d.Wait()
		if services(eng) != 0 {
			t.Error("the service of a removed sandbox was left")
		}
	})
	t.Run("tenant removal", func(t *testing.T) {
		d, eng, reg, _, res := start(t)
		_ = eng.RemoveContainer(ctx, res.ID)
		recs, _ := reg.List(ctx, "acme")
		for _, r := range recs {
			if r.Kind != KindPool {
				_ = reg.Delete(ctx, r.ID)
			}
		}
		if err := d.RemoveTenant(ctx, "acme"); err != nil {
			t.Fatal(err)
		}
		if services(eng) != 0 {
			t.Error("the service was left")
		}
	})
}

func TestConcurrentProvisionsShareTheServices(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	req := softwareRequest(boundHost(t, d).ID, database())
	provision(t, d, req)
	exit(eng, serviceName, 1, false)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if res, err := d.ProvisionSandbox(context.Background(), req); err != nil {
				t.Errorf("provision: %v %+v", err, res)
			}
		})
	}
	wg.Wait()
	if services(eng) != 1 || !containerNamed(eng, serviceName).info.Running {
		t.Errorf("services = %d", services(eng))
	}
}

func TestDeleteDuringAProvisionLeavesNoService(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	req := softwareRequest(boundHost(t, d).ID, database())
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = d.ProvisionSandbox(context.Background(), req) })
	wg.Go(func() {
		for range 50 {
			_, _ = d.DeleteSandbox(context.Background(), "acme", "run-1")
		}
	})
	wg.Wait()
	if _, err := d.DeleteSandbox(context.Background(), "acme", "run-1"); err != nil {
		t.Fatal(err)
	}
	if services(eng) != 0 {
		t.Errorf("%d services without a sandbox", services(eng))
	}
}

func javaTool() ToolSpec {
	return ToolSpec{Name: "java", Version: "21", Image: "software-java-21:1", Target: "/opt/software/java"}
}

const javaVolume = "kg-software-java-21-0123456789ab"

func fills(eng *fakeEngine) int {
	return eng.called("run-once /bin/sh -c set -e\n[ -f /out/.complete ]")
}

func TestToolVolumeIsFilledOnceAndMountedReadOnly(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	host := boundHost(t, d)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			d.volumeUse.RLock()
			defer d.volumeUse.RUnlock()
			if v, err := d.ensureTool(context.Background(), javaTool()); err != nil || v != javaVolume {
				t.Errorf("volume %q, %v", v, err)
			}
		})
	}
	wg.Wait()
	req := softwareRequest(host.ID)
	req.Tools = []ToolSpec{javaTool()}
	res := provision(t, d, req)
	if fills(eng) != 1 {
		t.Errorf("filled %d times, want once", fills(eng))
	}
	mounts := containerNamed(eng, res.ID).spec.Mounts
	if !slices.Contains(mounts, Mount{Volume: javaVolume, Target: "/opt/software/java", ReadOnly: true}) {
		t.Errorf("mounts = %+v", mounts)
	}
	if labels := eng.volumes[javaVolume]; labels[LabelManaged] != "" || labels[LabelToolVolume] != "true" {
		t.Errorf("volume labels = %v", labels)
	}
	// A volume somebody removed is filled again.
	delete(eng.volumes, javaVolume)
	d.volumeUse.RLock()
	defer d.volumeUse.RUnlock()
	if _, err := d.ensureTool(context.Background(), javaTool()); err != nil || fills(eng) != 2 {
		t.Errorf("fills = %d, %v", fills(eng), err)
	}
}

func TestToolFillFailureStopsTheSandboxAndIsTriedAgain(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	req := softwareRequest(boundHost(t, d).ID)
	req.Tools = []ToolSpec{javaTool()}
	eng.runOnce = func(spec ContainerSpec) (RunResult, error) {
		if spec.Labels[LabelKind] == "fill" {
			return RunResult{ExitCode: 1, Output: "no space"}, nil
		}
		return RunResult{}, nil
	}
	if _, err := d.ProvisionSandbox(context.Background(), req); err == nil || !strings.Contains(err.Error(), "no space") {
		t.Fatalf("err = %v", err)
	}
	if containerNamed(eng, SandboxContainerName("run-1")) != nil {
		t.Error("a sandbox was created without its tool")
	}
	eng.runOnce = nil
	provision(t, d, req)
	if fills(eng) != 2 {
		t.Errorf("fills = %d", fills(eng))
	}
}

func TestToolWithoutAnImageIsNamed(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	eng.imageErr = errors.New("denied by 172.30.0.2")
	_, err := d.toolMounts(context.Background(), []ToolSpec{javaTool()})
	missing, ok := errors.AsType[*ToolImageError](err)
	if !ok || missing.Name != javaTool().Name || missing.Version != javaTool().Version || !errors.Is(err, eng.imageErr) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(missing.Detail(), missing.Name) || strings.Contains(missing.Detail(), "denied") {
		t.Errorf("detail = %q", missing.Detail())
	}
}

func TestToolVolumeSweep(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	req := softwareRequest(boundHost(t, d).ID)
	req.Tools = []ToolSpec{javaTool()}
	now := time.Unix(1_700_000_000, 0)
	d.now = func() time.Time { return now }
	provision(t, d, req)
	sweepAfter := func(passed time.Duration) bool {
		t.Helper()
		now = now.Add(passed)
		if err := d.Repair(context.Background()); err != nil {
			t.Fatal(err)
		}
		_, held := eng.volumes[javaVolume]
		return held
	}
	if !sweepAfter(0) || !sweepAfter(30*24*time.Hour) {
		t.Fatal("a mounted tool volume was removed")
	}
	if _, err := d.DeleteSandbox(context.Background(), "acme", "run-1"); err != nil {
		t.Fatal(err)
	}
	if !sweepAfter(time.Hour) || !sweepAfter(13*24*time.Hour) {
		t.Fatal("removed before 14 days without use")
	}
	// A use restarts the clock, also one no sweep saw.
	provision(t, d, req)
	if _, err := d.DeleteSandbox(context.Background(), "acme", "run-1"); err != nil {
		t.Fatal(err)
	}
	if !sweepAfter(2*24*time.Hour) || !sweepAfter(13*24*time.Hour) {
		t.Fatal("removed before 14 days after the last use")
	}
	if sweepAfter(2 * 24 * time.Hour) {
		t.Error("an unused tool volume was left")
	}
}

// The credentials of a service's registry go to the pull and into no container or label.
func TestServiceCredentialsGoOnlyToThePull(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	service := database()
	service.Auths = []string{"sealed-auth"}
	res := provision(t, d, softwareRequest(boundHost(t, d).ID, service))
	d.Wait()
	eng.mu.Lock()
	defer eng.mu.Unlock()
	if !slices.Equal(eng.imageAuths, service.Auths) {
		t.Errorf("auths = %v (result %+v)", eng.imageAuths, res)
	}
	for _, c := range eng.containers {
		if said := fmt.Sprintf("%v %v %v %v", c.spec.Env, c.spec.Labels, c.spec.Command, c.spec.Entrypoint); strings.Contains(said, "sealed-auth") {
			t.Errorf("container %s holds the credential: %s", c.spec.Name, said)
		}
	}
}

// The budget counted the sandbox with the limits its services had then, so a restart does not take more.
func TestServiceKeepsTheMemoryItsSandboxWasCountedWith(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	host := boundHost(t, d)
	res := provision(t, d, softwareRequest(host.ID, database()))
	if err := eng.RemoveContainer(context.Background(), serviceName); err != nil {
		t.Fatal(err)
	}
	raised := database()
	raised.Memory = 1 << 30
	again := provision(t, d, softwareRequest(host.ID, raised))
	if again.ID != res.ID {
		t.Fatalf("sandbox = %s, want the one of %s", again.ID, res.ID)
	}
	if svc := containerNamed(eng, serviceName); svc == nil || svc.spec.Memory != 256<<20 {
		t.Errorf("service = %+v, want 256 MiB", svc)
	}
}
