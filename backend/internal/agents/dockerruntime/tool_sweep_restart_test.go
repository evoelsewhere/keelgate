package dockerruntime

import (
	"context"
	"errors"
	"testing"
	"time"
)

// weeklyRestarts replaces the driver once a week, and sweeps every day.
func weeklyRestarts(t *testing.T, d *Driver, eng *fakeEngine, reg *fakeRegistry, now *time.Time, weeks int) {
	t.Helper()
	for range weeks {
		next, err := New(softwareEngine{eng}, reg, testConfig(), nopLogger{})
		if err != nil {
			t.Fatal(err)
		}
		next.now, next.probe = func() time.Time { return *now }, d.probe
		for range 7 {
			*now = now.Add(24 * time.Hour)
			if err := next.Repair(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// The 14 days without use count over the restarts of the process, and a volume that a sandbox mounts has none.
func TestToolVolumeSweepSurvivesARestart(t *testing.T) {
	d, eng, reg := softwareDriver(t, nil)
	now := time.Unix(1_700_000_000, 0)
	req := softwareRequest(boundHost(t, d).ID)
	req.Tools = []ToolSpec{javaTool()}
	provision(t, d, req)
	held := func() bool {
		_, ok := eng.volumes[javaVolume]
		return ok
	}
	weeklyRestarts(t, d, eng, reg, &now, 5)
	if !held() {
		t.Fatal("a mounted tool volume was removed")
	}
	if _, err := d.DeleteSandbox(context.Background(), "acme", "run-1"); err != nil {
		t.Fatal(err)
	}
	weeklyRestarts(t, d, eng, reg, &now, 2)
	if !held() {
		t.Fatal("removed before 14 days without use")
	}
	weeklyRestarts(t, d, eng, reg, &now, 1)
	if held() {
		t.Error("a tool volume that nothing used for 3 weeks is still there")
	}
}

// busyVolumes refuses to remove a volume, as the engine does for one that a container it was not asked about mounts.
type busyVolumes struct{ softwareEngine }

func (busyVolumes) RemoveVolume(context.Context, string) error { return errors.New("volume is in use") }

func TestToolVolumeThatCannotGoIsTriedAgain(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	now := time.Unix(1_700_000_000, 0)
	d.now = func() time.Time { return now }
	eng.volumes[javaVolume] = map[string]string{LabelToolVolume: "true"}
	if err := d.Repair(context.Background()); err != nil {
		t.Fatal(err)
	}
	now = now.Add(toolVolumeGrace)
	d.engine = busyVolumes{softwareEngine{eng}}
	if err := d.Repair(context.Background()); err == nil {
		t.Error("a volume that could not be removed is not reported")
	}
	now = now.Add(volumeSweepInterval)
	d.engine = softwareEngine{eng}
	if err := d.Repair(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, held := eng.volumes[javaVolume]; held {
		t.Error("the next sweep left the volume")
	}
}
