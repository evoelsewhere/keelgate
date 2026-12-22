package dockerruntime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func preflightErr(t *testing.T, d *Driver) *PreflightError {
	t.Helper()
	err := d.Preflight(context.Background())
	var pe *PreflightError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want a PreflightError", err)
	}
	return pe
}

func TestPreflightPassesOnACapableEngine(t *testing.T) {
	d, eng, _ := newTestDriver(t, nil)
	eng.runOnce = func(spec ContainerSpec) (RunResult, error) { return RunResult{ExitCode: 2}, nil } // DNS fails
	if err := d.Preflight(context.Background()); err != nil {
		t.Fatalf("Preflight: %v", err)
	}
	if len(eng.networks) != 0 {
		t.Errorf("the throwaway network stayed: %v", eng.networks)
	}
	if len(eng.containers) != 0 {
		t.Errorf("a throwaway container stayed: %d", len(eng.containers))
	}
}

func TestPreflightNamesTheMissingCapability(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(*fakeEngine)
		runOne func(ContainerSpec) (RunResult, error)
		probe  func() int
		want   Check
	}{
		{"old api", func(e *fakeEngine) { e.info.APIVersion = "1.40" }, nil, nil, CheckAPIVersion},
		{"cgroup v1", func(e *fakeEngine) { e.info.CgroupVersion = "1" }, nil, nil, CheckCgroupV2},
		{"rootless without memory", func(e *fakeEngine) { e.info.Rootless, e.info.CgroupControllers = true, []string{"pids", "cpu"} }, nil, nil, CheckControllers},
		{"no internal network", func(e *fakeEngine) { e.netCreateErr = errors.New("unsupported") }, nil, nil, CheckInternalNetwork},
		{"no memory update", func(e *fakeEngine) { e.updateErr = errors.New("cgroup") }, nil, nil, CheckMemoryUpdate},
		{"external dns", nil, func(ContainerSpec) (RunResult, error) { return RunResult{ExitCode: 0}, nil }, nil, CheckNoExternalDNS},
		{"no landlock", nil, func(ContainerSpec) (RunResult, error) { return RunResult{ExitCode: 2}, nil }, func() int { return 0 }, CheckLandlock},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, eng, _ := newTestDriver(t, nil)
			eng.runOnce = func(ContainerSpec) (RunResult, error) { return RunResult{ExitCode: 2}, nil }
			if tc.setup != nil {
				tc.setup(eng)
			}
			if tc.runOne != nil {
				eng.runOnce = tc.runOne
			}
			if tc.probe != nil {
				d.cfg.Preflight.ProbeLandlock = tc.probe
			}
			pe := preflightErr(t, d)
			if pe.Check != tc.want {
				t.Errorf("check = %s, want %s (%v)", pe.Check, tc.want, pe)
			}
			if !strings.Contains(pe.Error(), string(tc.want)) || pe.Fix == "" {
				t.Errorf("message %q does not name the capability and a fix", pe.Error())
			}
		})
	}
}

func TestPreflightRunsTheLandlockProbeInAContainer(t *testing.T) {
	d, eng, _ := newTestDriver(t, func(c *Config) {
		c.Preflight.LandlockCommand = []string{"/bin/agents", "landlock-probe"}
	})
	var probed bool
	eng.runOnce = func(spec ContainerSpec) (RunResult, error) {
		if len(spec.Command) == 2 && spec.Command[1] == "landlock-probe" {
			probed = true
			return RunResult{ExitCode: 0}, nil
		}
		return RunResult{ExitCode: 2}, nil
	}
	if err := d.Preflight(context.Background()); err != nil || !probed {
		t.Fatalf("err = %v probed = %v", err, probed)
	}
}

func TestCompareVersion(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{{"1.47", "1.45", 1}, {"1.45", "1.45", 0}, {"1.9", "1.45", -1}, {"2.0", "1.99", 1}, {"1.45.1", "1.45", 0}} {
		if got := compareVersion(tc.a, tc.b); got != tc.want {
			t.Errorf("compareVersion(%s, %s) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}
