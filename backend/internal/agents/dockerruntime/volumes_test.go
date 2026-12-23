package dockerruntime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// volumeEngine fails the removal of volumes or the listing of containers while told to.
type volumeEngine struct {
	*fakeEngine
	refuseRemoval, refuseList atomic.Bool
}

func (e *volumeEngine) RemoveVolume(ctx context.Context, name string) error {
	if e.refuseRemoval.Load() {
		return errors.New("volume is in use")
	}
	return e.fakeEngine.RemoveVolume(ctx, name)
}

func (e *volumeEngine) ListContainers(ctx context.Context, labels map[string]string) ([]ContainerInfo, error) {
	if e.refuseList.Load() {
		return nil, errEngineDown
	}
	return e.fakeEngine.ListContainers(ctx, labels)
}

func (e *volumeEngine) has(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.volumes[name]
	return ok
}

// sweepDriver is a driver whose clock the test moves.
func sweepDriver(t *testing.T) (*Driver, *volumeEngine, func(time.Duration)) {
	t.Helper()
	d, fake, _ := newTestDriver(t, nil)
	eng := &volumeEngine{fakeEngine: fake}
	d.engine = eng
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	d.now = func() time.Time { return now }
	return d, eng, func(by time.Duration) { now = now.Add(by) }
}

func managedVolume(t *testing.T, eng *volumeEngine, name string) {
	t.Helper()
	if err := eng.EnsureVolume(context.Background(), name, map[string]string{LabelManaged: "true"}, 0); err != nil {
		t.Fatal(err)
	}
}

func TestRepairRemovesAVolumeTheEngineRefusedToRemove(t *testing.T) {
	d, eng, pass := sweepDriver(t)
	host := boundHost(t, d)
	ctx := context.Background()
	if _, err := d.ProvisionSandbox(ctx, sandboxRequest(host.ID)); err != nil {
		t.Fatal(err)
	}
	eng.refuseRemoval.Store(true)
	if deleted, err := d.DeleteSandbox(ctx, "acme", "run-1"); err != nil || !deleted {
		t.Fatalf("delete = %v %v", deleted, err)
	}
	eng.refuseRemoval.Store(false)

	repair(t, d)
	if !eng.has(SandboxVolume("run-1")) {
		t.Fatal("removed as soon as it was seen unused")
	}
	pass(31 * time.Minute)
	repair(t, d)

	if eng.has(SandboxVolume("run-1")) {
		t.Error("the sandbox volume stays")
	}
}

func TestRepairRemovesTheVolumeOfAContainerThatWasGone(t *testing.T) {
	d, eng, pass := sweepDriver(t)
	host := boundHost(t, d)
	ctx := context.Background()
	info, err := eng.InspectContainer(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	volume := workspaceVolume(info.Name)
	if err = eng.RemoveContainer(ctx, host.ID); err != nil { // removed outside keelgate
		t.Fatal(err)
	}
	if err = d.Remove(ctx, host.ID, 0); err != nil {
		t.Fatal(err)
	}
	d.Wait()

	repair(t, d)
	pass(31 * time.Minute)
	repair(t, d)

	if eng.has(volume) {
		t.Errorf("volume %s stays", volume)
	}
}

func TestRepairKeepsAVolumeThatMayBeInUse(t *testing.T) {
	d, eng, pass := sweepDriver(t)
	host := boundHost(t, d)
	ctx := context.Background()
	res, err := d.ProvisionSandbox(ctx, sandboxRequest(host.ID))
	if err != nil {
		t.Fatal(err)
	}
	if err = eng.StopContainer(ctx, res.ID, 0); err != nil {
		t.Fatal(err)
	}
	managedVolume(t, eng, "kg-ws-launching") // its container is not created yet
	if err = eng.EnsureVolume(ctx, "operators-own", nil, 0); err != nil {
		t.Fatal(err)
	}

	repair(t, d)
	pass(29 * time.Minute)
	repair(t, d)
	for _, name := range []string{SandboxVolume("run-1"), "kg-ws-launching", "operators-own"} {
		if !eng.has(name) {
			t.Errorf("%s removed within 30 minutes", name)
		}
	}

	pass(time.Hour)
	repair(t, d)
	for name, want := range map[string]bool{SandboxVolume("run-1"): true, "operators-own": true, "kg-ws-launching": false} {
		if got := eng.has(name); got != want {
			t.Errorf("%s present %v, want %v: a stopped container keeps its volumes, and only our own go", name, got, want)
		}
	}
}

func TestRepairRemovesNoVolumeWhenTheContainersCannotBeListed(t *testing.T) {
	d, eng, pass := sweepDriver(t)
	managedVolume(t, eng, "kg-ws-left")
	repair(t, d)
	pass(31 * time.Minute)
	eng.refuseList.Store(true)

	if err := d.sweepVolumes(context.Background()); err == nil {
		t.Error("the failed listing is not reported")
	}
	if !eng.has("kg-ws-left") {
		t.Error("a volume was removed without knowing the containers")
	}
}

// boundedEngine notes whether the sweep's calls carry a deadline.
type boundedEngine struct {
	*volumeEngine
	unbounded atomic.Bool
}

func (e *boundedEngine) ListContainers(ctx context.Context, labels map[string]string) ([]ContainerInfo, error) {
	if _, ok := ctx.Deadline(); !ok {
		e.unbounded.Store(true)
	}
	return e.volumeEngine.ListContainers(ctx, labels)
}

func (e *boundedEngine) RemoveVolume(ctx context.Context, name string) error {
	if _, ok := ctx.Deadline(); !ok {
		e.unbounded.Store(true)
	}
	return e.volumeEngine.RemoveVolume(ctx, name)
}

// Launches wait for a sweep, so no call of it may wait for the engine without end.
func TestVolumeSweepBoundsItsEngineCalls(t *testing.T) {
	d, eng, pass := sweepDriver(t)
	bounded := &boundedEngine{volumeEngine: eng}
	d.engine = bounded
	managedVolume(t, eng, "kg-ws-left")

	for range 2 {
		if err := d.sweepVolumes(context.Background()); err != nil {
			t.Fatal(err)
		}
		pass(31 * time.Minute)
	}

	if eng.has("kg-ws-left") || bounded.unbounded.Load() {
		t.Errorf("left %v, a call without a deadline %v", eng.has("kg-ws-left"), bounded.unbounded.Load())
	}
}

func TestRepairListsTheVolumesAtMostEveryFiveMinutes(t *testing.T) {
	d, eng, pass := sweepDriver(t)
	repair(t, d)
	managedVolume(t, eng, "kg-ws-left")
	pass(4 * time.Minute)
	repair(t, d) // not due: the volume is not seen yet
	pass(27 * time.Minute)
	repair(t, d) // seen for the first time
	pass(29 * time.Minute)
	repair(t, d)
	if !eng.has("kg-ws-left") {
		t.Error("the volume went before it was seen unused for 30 minutes")
	}
}

func TestRepairKeepsTheVolumeOfARemovalStillRunning(t *testing.T) {
	d, eng, pass := sweepDriver(t)
	host := boundHost(t, d)
	ctx := context.Background()
	info, err := eng.InspectContainer(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	slow := &failingEngine{fakeEngine: eng.fakeEngine, stopGate: make(chan struct{})}
	d.engine = slow
	if err = d.Remove(ctx, host.ID, time.Hour); err != nil {
		t.Fatal(err)
	}

	repair(t, d)
	pass(31 * time.Minute)
	repair(t, d)

	if !eng.has(workspaceVolume(info.Name)) {
		t.Error("the volume of an instance that is draining was removed")
	}
	close(slow.stopGate)
	d.Wait()
}

// launchHook calls during while a launch holds a volume that no container mounts yet.
type launchHook struct {
	*volumeEngine
	moment string
	during func()
}

func (e *launchHook) RunOnce(ctx context.Context, spec ContainerSpec) (RunResult, error) {
	e.at("the directories")
	return e.volumeEngine.RunOnce(ctx, spec)
}

func (e *launchHook) CreateContainer(ctx context.Context, spec ContainerSpec) (string, error) {
	switch {
	case spec.Name == SandboxContainerName("run-1"):
		e.at("the sandbox's container")
	case spec.Labels[LabelKind] == string(KindPool):
		e.at("a pool instance's container")
	}
	return e.volumeEngine.CreateContainer(ctx, spec)
}

func (e *launchHook) at(moment string) {
	if moment == e.moment && e.during != nil {
		once := e.during
		e.during = nil
		once()
	}
}

// A sandbox takes up the volume name of the run again, so a leftover of that name can have been unused for long
// when the launch needs it.
func TestRepairDuringALaunchRemovesNoVolume(t *testing.T) {
	for _, moment := range []string{"the directories", "the sandbox's container", "a pool instance's container"} {
		t.Run(moment, func(t *testing.T) {
			d, eng, pass := sweepDriver(t)
			host := boundHost(t, d)
			ctx := context.Background()
			left := []string{SandboxVolume("run-1"), "kg-ws-left"}
			for _, name := range left {
				managedVolume(t, eng, name)
			}
			repair(t, d) // first seen unused
			pass(31 * time.Minute)
			swept := false
			d.engine = &launchHook{volumeEngine: eng, moment: moment, during: func() {
				if err := d.Repair(ctx); err != nil {
					t.Error(err)
				}
				swept = true
				for _, name := range left {
					if !eng.has(name) {
						t.Errorf("%s removed while a launch ran", name)
					}
				}
			}}

			if moment == "a pool instance's container" {
				if err := d.EnsureTenant(ctx, "globex"); err != nil {
					t.Fatal(err)
				}
				d.Wait()
			} else if _, err := d.ProvisionSandbox(ctx, sandboxRequest(host.ID)); err != nil {
				t.Fatal(err)
			}
			if !swept {
				t.Fatal("the pass did not run during the launch")
			}

			repair(t, d) // the skipped pass is due at once
			if eng.has("kg-ws-left") {
				t.Error("the pass after the launch did not sweep")
			}
		})
	}
}
