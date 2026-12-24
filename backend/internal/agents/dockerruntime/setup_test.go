package dockerruntime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const setupKey = "abc123"

// copies records the throwaway containers that copy home folders, and answers them with exit.
type copies struct {
	mu    sync.Mutex
	specs []ContainerSpec
	exit  int
	out   string
}

func (c *copies) run(spec ContainerSpec) (RunResult, error) {
	if !strings.HasPrefix(spec.Name, "kg-restore-") && !strings.HasPrefix(spec.Name, "kg-save-") {
		return RunResult{}, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.specs = append(c.specs, spec)
	return RunResult{ExitCode: c.exit, Output: c.out}, nil
}

func setupRequest(host string, restore bool) SandboxRequest {
	req := sandboxRequest(host)
	req.Setup = &SetupRequest{Key: setupKey, Restore: restore}
	return req
}

func TestSandboxStartsFromTheKeptHomeFolder(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	c := &copies{}
	eng.runOnce = c.run
	host := boundHost(t, d)
	if err := eng.EnsureVolume(context.Background(), SetupVolume(setupKey), map[string]string{LabelSetupVolume: "true", LabelTenant: "acme"}, 0); err != nil {
		t.Fatal(err)
	}
	res := provision(t, d, setupRequest(host.ID, true))
	if res.SetupKey != setupKey || !res.SetupRestored {
		t.Fatalf("result = %+v", res)
	}
	if len(c.specs) != 1 {
		t.Fatalf("copies = %d", len(c.specs))
	}
	s := c.specs[0]
	if s.Network != "" || s.NetworkOf != "" || !s.ReadOnlyRootfs || !slices.Equal(s.CapDrop, []string{"ALL"}) || s.User != "100:100" {
		t.Errorf("copy spec = %+v", s)
	}
	if len(s.Mounts) != 2 || s.Mounts[0].Volume != SetupVolume(setupKey) || !s.Mounts[0].ReadOnly ||
		s.Mounts[1].Volume != SandboxVolume("run-1") || s.Mounts[1].Subpath != "home" {
		t.Errorf("mounts = %+v", s.Mounts)
	}
}

// A sandbox that waits for memory is asked for again and again, and must not copy gigabytes each time.
func TestSandboxWithoutRoomCopiesNothing(t *testing.T) {
	d, eng, _ := softwareDriver(t, func(c *Config) { c.PoolSize, c.HostMemoryBudget = 0, 2<<30+100<<20 })
	c := &copies{}
	eng.runOnce = c.run
	ctx := context.Background()
	if err := d.EnsureTenant(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	host, err := d.launchPoolInstance(ctx, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Bind(ctx, "acme", "agent-1", "cfg", true); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	otherAgent(t, d)
	if err = eng.EnsureVolume(ctx, SetupVolume(setupKey), map[string]string{LabelSetupVolume: "true", LabelTenant: "acme"}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err = d.ProvisionSandbox(ctx, setupRequest(host.ID, true)); !errors.Is(err, ErrHostBudget) {
		t.Fatalf("err = %v, want the budget", err)
	}
	if len(c.specs) != 0 || len(d.waiters()) != 1 {
		t.Errorf("%d copies, waiters %v", len(c.specs), d.waiters())
	}
	if _, held := eng.volumes[SandboxVolume("run-1")]; held {
		t.Error("the volume of a refused sandbox was left")
	}
}

func TestSandboxStartsEmptyWithoutAKeptHomeFolder(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	c := &copies{}
	eng.runOnce = c.run
	host := boundHost(t, d)
	res := provision(t, d, setupRequest(host.ID, true))
	if res.SetupKey != setupKey || res.SetupRestored || len(c.specs) != 0 {
		t.Fatalf("result = %+v, copies = %d", res, len(c.specs))
	}
	if keys, err := d.SetupKeys(context.Background()); err != nil || len(keys) != 0 {
		t.Errorf("keys = %v, %v: a restore creates no volume", keys, err)
	}
}

func TestSaveSetupKeepsTheHomeFolderWithinItsLimit(t *testing.T) {
	d, eng, _ := softwareDriver(t, func(c *Config) { c.Preflight.Image = "helper@sha256:1" })
	c := &copies{out: "cp: a warning\n2048\n"}
	eng.runOnce = c.run
	host := boundHost(t, d)
	provision(t, d, setupRequest(host.ID, false))
	size, err := d.SaveSetup(context.Background(), "acme", "run-1", setupKey, 1<<20)
	if err != nil || size != 2048 {
		t.Fatalf("size = %d, err = %v", size, err)
	}
	s := c.specs[0]
	if s.Network != "" || !s.Mounts[0].ReadOnly || s.Mounts[0].Subpath != "home" || s.Mounts[1].Volume != SetupVolume(setupKey) ||
		!slices.Equal(s.Entrypoint[len(s.Entrypoint)-1:], []string{"1024"}) {
		t.Errorf("copy spec = %+v", s)
	}
	if keys, _ := d.SetupKeys(context.Background()); !slices.Equal(keys, []string{setupKey}) {
		t.Errorf("keys = %v", keys)
	}

	c.exit, c.out = 4, "2097152\n"
	if _, err = d.SaveSetup(context.Background(), "acme", "run-1", setupKey, 1<<20); !errors.Is(err, ErrSetupTooLarge) {
		t.Fatalf("err = %v", err)
	}
	if keys, _ := d.SetupKeys(context.Background()); len(keys) != 0 {
		t.Errorf("keys = %v: a refused copy leaves nothing", keys)
	}
}

func TestRemovingATenantRemovesItsKeptHomeFolders(t *testing.T) {
	d, eng, _ := softwareDriver(t, func(c *Config) { c.PoolSize = 0 })
	ctx := context.Background()
	for key, tenant := range map[string]string{"one": "acme", "two": "other"} {
		if err := eng.EnsureVolume(ctx, SetupVolume(key), map[string]string{LabelSetupVolume: "true", LabelTenant: tenant}, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.RemoveTenant(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	if keys, _ := d.SetupKeys(ctx); !slices.Equal(keys, []string{"two"}) {
		t.Errorf("keys = %v", keys)
	}
}

// usages collects what the sink is given.
type usages struct {
	mu   sync.Mutex
	list []SandboxUsage
}

func (u *usages) sink(_ context.Context, s SandboxUsage) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.list = append(u.list, s)
}

// measuring answers the throwaway container that reads cgroups, with a peak of 100 MiB and 2 s of CPU each.
func measuring(spec ContainerSpec) (RunResult, error) {
	if !spec.HostCgroups {
		return RunResult{}, nil
	}
	var out strings.Builder
	for i, id := range spec.Command {
		fmt.Fprintf(&out, "%s %d 2000000 %d\n", id, 100<<20, i)
	}
	return RunResult{Output: out.String()}, nil
}

func measuredDriver(t *testing.T) (*Driver, *fakeEngine, *fakeRegistry, *usages, Instance) {
	t.Helper()
	d, eng, reg := softwareDriver(t, func(c *Config) { c.Preflight.Image = "helper@sha256:1" })
	eng.runOnce = measuring
	u := &usages{}
	d.SetUsageSink(u.sink)
	return d, eng, reg, u, boundHost(t, d)
}

func checkUsage(t *testing.T, d *Driver, u *usages) SandboxUsage {
	t.Helper()
	d.Wait()
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.list) != 1 {
		t.Fatalf("usages = %+v, want one", u.list)
	}
	return u.list[0]
}

func TestRemovalRecordsWhatTheSandboxAndItsServicesUsed(t *testing.T) {
	d, eng, _, u, host := measuredDriver(t)
	res := provision(t, d, softwareRequest(host.ID, database()))
	sample(t, d)
	if _, err := d.DeleteSandbox(context.Background(), "acme", "run-1"); err != nil {
		t.Fatal(err)
	}
	got := checkUsage(t, d, u)
	if got.EnvironmentID != "env-1" || got.RunID != "run-1" || got.TenantID != "acme" || got.ContainerID != res.ID {
		t.Errorf("usage = %+v", got)
	}
	want := ContainerUsage{PeakBytes: 100 << 20, LimitBytes: 512 << 20, CPUTime: 2 * time.Second}
	if got.Sandbox != want {
		t.Errorf("sandbox = %+v, want %+v", got.Sandbox, want)
	}
	if len(got.Services) != 1 || got.Services[0].Service != "postgresql" || got.Services[0].LimitBytes != 256<<20 || !got.Services[0].OOM {
		t.Errorf("services = %+v", got.Services)
	}
	if n := readings(t, eng); n != 1 {
		t.Errorf("read %d times, want one container for all and none for the removal", n)
	}
}

// sample lets Repair read what the containers use.
func sample(t *testing.T, d *Driver) {
	t.Helper()
	if err := d.SampleUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	d.Wait()
}

// readings counts the throwaway containers that read cgroups.
func readings(t *testing.T, eng *fakeEngine) int {
	t.Helper()
	eng.mu.Lock()
	defer eng.mu.Unlock()
	n := 0
	for _, c := range eng.calls {
		if strings.Contains(c, "/sys/fs/cgroup") {
			n++
		}
	}
	return n
}

func TestEveryWayOfRemovingASandboxRecordsIt(t *testing.T) {
	ctx := context.Background()
	for name, remove := range map[string]func(t *testing.T, d *Driver, reg *fakeRegistry, id string){
		"removal by id": func(t *testing.T, d *Driver, _ *fakeRegistry, id string) {
			if err := d.Remove(ctx, id, time.Second); err != nil {
				t.Fatal(err)
			}
		},
		"removal by id without a row": func(t *testing.T, d *Driver, reg *fakeRegistry, id string) {
			if err := reg.Delete(ctx, id); err != nil {
				t.Fatal(err)
			}
			if err := d.Remove(ctx, id, time.Second); err != nil {
				t.Fatal(err)
			}
		},
		"delete without a row": func(t *testing.T, d *Driver, reg *fakeRegistry, id string) {
			if err := reg.Delete(ctx, id); err != nil {
				t.Fatal(err)
			}
			if _, err := d.DeleteSandbox(ctx, "acme", "run-1"); err != nil {
				t.Fatal(err)
			}
		},
		"reconcile of an unknown sandbox": func(t *testing.T, d *Driver, reg *fakeRegistry, id string) {
			if err := reg.Delete(ctx, id); err != nil {
				t.Fatal(err)
			}
			if err := d.Reconcile(ctx); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			d, _, reg, u, host := measuredDriver(t)
			res := provision(t, d, sandboxRequest(host.ID))
			sample(t, d)
			remove(t, d, reg, res.ID)
			if got := checkUsage(t, d, u); got.ContainerID != res.ID || got.Sandbox.PeakBytes != 100<<20 {
				t.Errorf("usage = %+v", got)
			}
		})
	}
}

func TestDeadSandboxIsRecordedAsOutOfMemory(t *testing.T) {
	d, eng, _, u, host := measuredDriver(t)
	res := provision(t, d, sandboxRequest(host.ID))
	exit(eng, res.ID, 137, true)
	if _, err := d.DeleteSandbox(context.Background(), "acme", "run-1"); err != nil {
		t.Fatal(err)
	}
	got := checkUsage(t, d, u)
	if !got.Sandbox.OOM || got.Sandbox.PeakBytes != 512<<20 {
		t.Errorf("sandbox = %+v", got.Sandbox)
	}
}

func TestRemovalDoesNotWaitForAReading(t *testing.T) {
	d, eng, _, u, host := measuredDriver(t)
	res := provision(t, d, sandboxRequest(host.ID))
	if _, err := d.DeleteSandbox(context.Background(), "acme", "run-1"); err != nil {
		t.Fatal(err)
	}
	got := checkUsage(t, d, u)
	if got.ContainerID != res.ID || got.Sandbox.PeakBytes != 0 || readings(t, eng) != 0 {
		t.Errorf("usage = %+v, read %d times", got, readings(t, eng))
	}
}

func TestReadingsKeepTheHighestAndComeNoMoreOftenThanEveryHalfMinute(t *testing.T) {
	d, eng, _, u, host := measuredDriver(t)
	at := time.Now()
	d.now = func() time.Time { return at }
	provision(t, d, sandboxRequest(host.ID))
	sample(t, d)
	sample(t, d)
	if n := readings(t, eng); n != 1 {
		t.Fatalf("read %d times within half a minute", n)
	}
	eng.runOnce = func(spec ContainerSpec) (RunResult, error) {
		return RunResult{Output: spec.Command[0] + " 1 1 0\n"}, nil
	}
	at = at.Add(usageSampleEvery)
	sample(t, d)
	if _, err := d.DeleteSandbox(context.Background(), "acme", "run-1"); err != nil {
		t.Fatal(err)
	}
	if got := checkUsage(t, d, u); got.Sandbox.PeakBytes != 100<<20 || got.Sandbox.CPUTime != 2*time.Second {
		t.Errorf("sandbox = %+v", got.Sandbox)
	}
}
