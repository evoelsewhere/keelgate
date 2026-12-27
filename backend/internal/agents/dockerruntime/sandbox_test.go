package dockerruntime

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

func sandboxRequest(host string) SandboxRequest {
	return SandboxRequest{
		TenantID: "acme", AgentTypeSlug: "coder", RunID: "run-1", HostInstance: host,
		EnvironmentID: "env-1", Environment: "default", Image: "sandbox@sha256:abc",
		Env: []string{"SANDBOX_TOKEN=secret", "A=b"}, TokenEnv: "SANDBOX_TOKEN", Port: 50051, Memory: 512 << 20, User: "100:100",
		Mounts: []SandboxMount{
			{Source: SourceWorkspace, Subpath: "run-1", Target: "/workspaces/run-1"},
			{Source: SourceWorkspace, Subpath: ".runconfig/run-1/skills", Target: "/workspaces/.runconfig/run-1/skills", ReadOnly: true},
			{Source: SourceLocal, Subpath: "home", Target: "/workspaces/.runlocal/run-1"},
			{Source: SourceTmpfs, Target: "/var/tmp", TmpfsSize: 256 << 20},
			{Source: SourceTenantCA, Subpath: "ca.crt", Target: "/etc/ssl/certs/ca-certificates.crt", ReadOnly: true},
		},
		EnsureDirs: map[MountSource][]string{
			SourceWorkspace: {"run-1/sandbox", ".runconfig/run-1/skills"},
			SourceLocal:     {"home", ".tmp"},
		},
		TenantCAVolume: "kg-tenant-ca",
	}
}

func boundHost(t *testing.T, d *Driver) Instance {
	t.Helper()
	ctx := context.Background()
	if err := d.EnsureTenant(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	inst, err := d.Bind(ctx, "acme", "agent-1", "cfg", true)
	if err != nil {
		t.Fatal(err)
	}
	d.Wait()
	return inst
}

func TestProvisionSandboxMountsTheRunScopedVolumesAndHardens(t *testing.T) {
	d, eng, reg := newTestDriver(t, nil)
	host := boundHost(t, d)
	ctx := context.Background()

	res, err := d.ProvisionSandbox(ctx, sandboxRequest(host.ID))
	if err != nil {
		t.Fatalf("ProvisionSandbox: %v", err)
	}
	if !res.Created || res.ExecToken != "secret" {
		t.Errorf("result = %+v", res)
	}
	spec := eng.containers[res.ID].spec
	hostName := eng.containers[host.ID].info.Name
	byTarget := map[string]Mount{}
	for _, m := range spec.Mounts {
		byTarget[m.Target] = m
	}
	if m := byTarget["/workspaces/run-1"]; m.Volume != workspaceVolume(hostName) || m.Subpath != "run-1" {
		t.Errorf("workspace mount = %+v, want the host's volume scoped to the run", m)
	}
	if m := byTarget["/workspaces/.runconfig/run-1/skills"]; !m.ReadOnly {
		t.Error("the skills mount is writable")
	}
	if m := byTarget["/workspaces/.runlocal/run-1"]; m.Volume != "kg-sbx-run-1" {
		t.Errorf("local mount = %+v", m)
	}
	if m := byTarget["/var/tmp"]; !m.Tmpfs {
		t.Error("/var/tmp is not a tmpfs")
	}
	if m := byTarget["/etc/ssl/certs/ca-certificates.crt"]; m.Volume != "kg-tenant-ca" || !m.ReadOnly {
		t.Errorf("CA mount = %+v", m)
	}
	if !spec.ReadOnlyRootfs || len(spec.CapDrop) != 1 || spec.CapDrop[0] != "ALL" || len(spec.CapAdd) != 0 {
		t.Errorf("hardening: %+v", spec)
	}
	rec, _ := reg.Get(ctx, res.ID)
	if rec.Kind != KindSandbox || rec.RunID != "run-1" || rec.State != StateReady {
		t.Errorf("record = %+v", rec)
	}
	if eng.called("run-once") != 2 {
		t.Errorf("directory helpers ran %d times, want one per volume", eng.called("run-once"))
	}
}

func TestProvisionSandboxReusesALiveSandboxAndChecksItsEnvironment(t *testing.T) {
	d, eng, _ := newTestDriver(t, nil)
	host := boundHost(t, d)
	ctx := context.Background()
	first, _ := d.ProvisionSandbox(ctx, sandboxRequest(host.ID))

	again, err := d.ProvisionSandbox(ctx, sandboxRequest(host.ID))
	if err != nil || again.Created || again.ID != first.ID {
		t.Fatalf("reuse = %+v, %v", again, err)
	}
	if eng.called("container-create sandbox-") != 1 {
		t.Error("a live sandbox was created twice")
	}
	other := sandboxRequest(host.ID)
	other.EnvironmentID = "env-2"
	if _, err = d.ProvisionSandbox(ctx, other); !errors.Is(err, ErrEnvironmentMismatch) {
		t.Fatalf("err = %v, want ErrEnvironmentMismatch", err)
	}
}

func TestASandboxThatServesLateIsMarkedReady(t *testing.T) {
	d, eng, reg := newTestDriver(t, func(c *Config) { c.SandboxReadyWait = 20 * time.Millisecond })
	host := boundHost(t, d)
	ctx := context.Background()
	d.probe = func(context.Context, netip.Addr, int) bool { return false }
	if _, err := d.ProvisionSandbox(ctx, sandboxRequest(host.ID)); err == nil {
		t.Fatal("a sandbox that does not serve was handed out")
	}
	d.probe = func(context.Context, netip.Addr, int) bool { return true }

	res, err := d.ProvisionSandbox(ctx, sandboxRequest(host.ID))
	if err != nil || res.Created {
		t.Fatalf("reuse = %+v, %v", res, err)
	}
	if rec, _ := reg.Get(ctx, res.ID); rec.State != StateReady {
		t.Errorf("state = %q, want ready", rec.State)
	}
	if err = d.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	d.Wait()
	if _, err = eng.InspectContainer(ctx, res.ID); err != nil {
		t.Errorf("a restart removed the sandbox in use: %v", err)
	}
}

func TestProvisionSandboxReplacesADeadSandboxAndReportsOutOfMemory(t *testing.T) {
	d, eng, _ := newTestDriver(t, nil)
	host := boundHost(t, d)
	ctx := context.Background()
	first, _ := d.ProvisionSandbox(ctx, sandboxRequest(host.ID))
	c := eng.containers[first.ID]
	c.info.Status, c.info.Running, c.info.OOMKilled = "exited", false, true

	res, err := d.ProvisionSandbox(ctx, sandboxRequest(host.ID))
	var oom *OutOfMemoryError
	if !errors.As(err, &oom) || oom.Limit != 512<<20 {
		t.Fatalf("err = %v, want an out-of-memory report at 512 MiB", err)
	}
	if !res.Created || res.ID == first.ID {
		t.Errorf("the dead sandbox was not replaced: %+v", res)
	}
	if _, found, _ := d.LookupSandbox(ctx, "acme", "run-1", "SANDBOX_TOKEN", 50051); !found {
		t.Error("the replacement is not found")
	}
}

func TestProvisionSandboxRefusesAHostOfAnotherTenant(t *testing.T) {
	d, _, _ := newTestDriver(t, nil)
	host := boundHost(t, d)
	req := sandboxRequest(host.ID)
	req.TenantID = "other"
	if _, err := d.ProvisionSandbox(context.Background(), req); !errors.Is(err, ErrHostMismatch) {
		t.Fatalf("err = %v, want ErrHostMismatch", err)
	}
}

func TestLookupAndDeleteSandbox(t *testing.T) {
	d, eng, reg := newTestDriver(t, nil)
	host := boundHost(t, d)
	ctx := context.Background()
	if _, found, err := d.LookupSandbox(ctx, "acme", "run-1", "SANDBOX_TOKEN", 50051); found || err != nil {
		t.Fatalf("no sandbox: found=%v err=%v", found, err)
	}
	res, _ := d.ProvisionSandbox(ctx, sandboxRequest(host.ID))
	got, found, err := d.LookupSandbox(ctx, "acme", "run-1", "SANDBOX_TOKEN", 50051)
	if err != nil || !found || got.Endpoint != res.Endpoint || got.ExecToken != "secret" {
		t.Fatalf("lookup = %+v %v %v", got, found, err)
	}
	if env, live, _ := d.SandboxEnvironment(ctx, "acme", "run-1"); !live || env != "env-1" {
		t.Errorf("environment = %q live=%v", env, live)
	}
	eng.containers[res.ID].info.Running = false
	if _, _, err = d.LookupSandbox(ctx, "acme", "run-1", "SANDBOX_TOKEN", 50051); !errors.Is(err, ErrSandboxUnusable) {
		t.Errorf("a stopped sandbox: err = %v, want ErrSandboxUnusable", err)
	}
	deleted, err := d.DeleteSandbox(ctx, "acme", "run-1")
	if err != nil || !deleted {
		t.Fatalf("delete = %v %v", deleted, err)
	}
	if _, err = reg.Get(ctx, res.ID); !errors.Is(err, ErrNoRecord) {
		t.Error("the sandbox row stayed")
	}
	if _, ok := eng.volumes["kg-sbx-run-1"]; ok {
		t.Error("the sandbox volume stayed")
	}
	if again, _ := d.DeleteSandbox(ctx, "acme", "run-1"); again {
		t.Error("a second delete reported a sandbox")
	}
}

func TestDeleteSandboxRemovesARowWhoseContainerIsGone(t *testing.T) {
	d, eng, reg := newTestDriver(t, nil)
	host := boundHost(t, d)
	ctx := context.Background()
	res, err := d.ProvisionSandbox(ctx, sandboxRequest(host.ID))
	if err != nil {
		t.Fatal(err)
	}
	if err = eng.RemoveContainer(ctx, res.ID); err != nil {
		t.Fatal(err)
	}

	deleted, err := d.DeleteSandbox(ctx, "acme", "run-1")

	if err != nil || !deleted {
		t.Fatalf("delete = %v %v, want true", deleted, err)
	}
	if _, err = reg.Get(ctx, res.ID); !errors.Is(err, ErrNoRecord) {
		t.Errorf("row err = %v, want removed", err)
	}
	if _, ok := eng.volumes["kg-sbx-run-1"]; ok {
		t.Error("the sandbox volume stayed")
	}
}

func TestDeleteSandboxReportsAFailedRemovalAndRepairFinishesIt(t *testing.T) {
	d, eng, reg := newTestDriver(t, nil)
	host := boundHost(t, d)
	ctx := context.Background()
	res, err := d.ProvisionSandbox(ctx, sandboxRequest(host.ID))
	if err != nil {
		t.Fatal(err)
	}
	failing := &failingEngine{fakeEngine: eng}
	failing.removeFails.Store(true)
	d.engine = failing

	if deleted, err := d.DeleteSandbox(ctx, "acme", "run-1"); err == nil || deleted {
		t.Fatalf("delete = %v %v, want the failed removal", deleted, err)
	}
	failing.removeFails.Store(false)
	repair(t, d)
	d.Wait()

	assertRemoved(t, failing, reg, res.ID)
}

func TestSandboxThatNeverServesReportsItsState(t *testing.T) {
	d, _, _ := newTestDriver(t, func(c *Config) { c.SandboxReadyWait = 50 * time.Millisecond })
	host := boundHost(t, d)
	d.probe = func(context.Context, netip.Addr, int) bool { return false }
	_, err := d.ProvisionSandbox(context.Background(), sandboxRequest(host.ID))
	var nr *NotReadyError
	if !errors.As(err, &nr) || nr.Detail() == "" {
		t.Fatalf("err = %v, want a NotReadyError", err)
	}
}

// A sandbox, its services and a stopped container all keep the run's folders in use.
func TestRunsWithContainer(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	provision(t, d, softwareRequest(boundHost(t, d).ID, database()))
	runs := func() map[string]bool {
		t.Helper()
		got, err := d.RunsWithContainer(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := runs(); len(got) != 1 || !got["run-1"] {
		t.Fatalf("runs = %v", got)
	}
	// The sandbox was removed by hand and left a service, which has stopped.
	if err := eng.RemoveContainer(t.Context(), SandboxContainerName("run-1")); err != nil {
		t.Fatal(err)
	}
	exit(eng, serviceName, 1, false)
	if got := runs(); !got["run-1"] {
		t.Fatalf("runs = %v with a service left", got)
	}
	if _, err := d.DeleteSandbox(t.Context(), "acme", "run-1"); err != nil {
		t.Fatal(err)
	}
	if got := runs(); len(got) != 0 {
		t.Errorf("runs = %v after the sandbox is gone", got)
	}
}
