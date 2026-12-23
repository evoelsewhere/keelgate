package agents

import (
	"testing"
)

const testGiB = int64(1) << 30

func server(cpus int, memory, budget int64) ServerFigures {
	return ServerFigures{CPUs: cpus, Memory: memory, AgentMemory: budget, AgentContainer: testGiB, DiskLimit: "enforced"}
}

func size(cpu, memory, disk string) EnvironmentSize {
	return EnvironmentSize{CPU: cpu, Memory: memory, Disk: disk}
}

func TestResolveSizes(t *testing.T) {
	medium := size("2", "4Gi", "10Gi")
	for _, tc := range []struct {
		name   string
		set    EnvironmentSizes
		server ServerFigures
		want   EnvironmentSizes
	}{
		{"automatic on a large server", EnvironmentSizes{Default: medium}, server(12, 64*testGiB, 62*testGiB),
			EnvironmentSizes{Default: medium, Max: size("12", "61Gi", "40Gi")}},
		{"a lower saved maximum stays", EnvironmentSizes{Default: medium, Max: size("4", "8Gi", "20Gi")}, server(12, 64*testGiB, 62*testGiB),
			EnvironmentSizes{Default: medium, Max: size("4", "8Gi", "20Gi")}},
		{"a saved maximum above the server is cut", EnvironmentSizes{Default: medium, Max: size("32", "128Gi", "100Gi")}, server(8, 16*testGiB, 14*testGiB),
			EnvironmentSizes{Default: medium, Max: size("8", "13Gi", "100Gi")}},
		{"a default that does not fit becomes the largest preset that does", EnvironmentSizes{Default: medium}, server(1, 6*testGiB, 4*testGiB),
			EnvironmentSizes{Default: size("1", "2Gi", "5Gi"), Max: size("1", "3Gi", "40Gi")}},
		{"a server too small for any preset cuts the default", EnvironmentSizes{Default: medium}, server(1, 3*testGiB, 3*testGiB/2),
			EnvironmentSizes{Default: size("1", "512Mi", "10Gi"), Max: size("1", "512Mi", "40Gi")}},
		{"a server without room beside the agent has no size zero", EnvironmentSizes{Default: medium}, server(2, 2*testGiB, testGiB),
			EnvironmentSizes{Default: size("1", "2Gi", "5Gi"), Max: size("2", "0Mi", "40Gi")}},
		{"figures not read keep what is set", EnvironmentSizes{Default: medium, Max: size("32", "128Gi", "100Gi")}, ServerFigures{},
			EnvironmentSizes{Default: medium, Max: size("32", "128Gi", "100Gi")}},
		{"figures not read and nothing set", EnvironmentSizes{Default: medium}, ServerFigures{},
			EnvironmentSizes{Default: medium, Max: medium}},
	} {
		if got := ResolveSizes(tc.set, tc.server); got != tc.want {
			t.Errorf("%s: ResolveSizes = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestSizeReport(t *testing.T) {
	set := EnvironmentSizes{Default: size("2", "4Gi", "10Gi"), Max: size("", "", "20Gi")}
	srv := server(4, 12*testGiB, 10*testGiB)
	srv.Used = 4 * testGiB
	got := sizeReport(set, srv)

	if got.Server.FreeMemory != 6*testGiB || !got.Server.Known {
		t.Errorf("server = %+v", got.Server)
	}
	if !got.Automatic.CPU || !got.Automatic.Memory || got.Automatic.Disk {
		t.Errorf("automatic = %+v", got.Automatic)
	}
	for i, want := range []struct {
		name   string
		fits   bool
		atOnce int
		reason string
	}{
		{"small", true, 3, ""},
		{"medium", true, 2, ""},
		{"large", true, 1, ""},
		{"x-large", false, 0, "Needs 8 CPUs, and this server has 4. Needs 16 GB of memory, and the largest size on this server is 9 GB. Needs 40 GB of disk, and the largest size is 20 GB."},
	} {
		p := got.Presets[i]
		if p.Name != want.name || p.Fits != want.fits || p.AtOnce != want.atOnce || p.Reason != want.reason {
			t.Errorf("preset %d = %+v, want %+v", i, p, want)
		}
	}
}

func TestServerWithoutRoomForASandboxRefusesItWithTheReason(t *testing.T) {
	srv := server(2, 2*testGiB, testGiB)
	for _, p := range sizeReport(EnvironmentSizes{Default: size("2", "4Gi", "10Gi")}, srv).Presets {
		if p.Fits || p.AtOnce != 0 {
			t.Errorf("preset = %+v", p)
		}
	}
	fit := serverFit(ResolveSizes(EnvironmentSizes{Default: size("2", "4Gi", "10Gi")}, srv).Default, 0, srv)
	if fit.OK || fit.Reason != "Needs 2 GB of memory, and the largest size on this server is 0 GB." {
		t.Errorf("fit = %+v", fit)
	}
}

func TestServerFit(t *testing.T) {
	sizes := EnvironmentSizes{Max: size("4", "8Gi", "20Gi")}
	for _, tc := range []struct {
		name     string
		size     EnvironmentSize
		software int64
		want     bool
	}{
		{"fits", size("2", "4Gi", "10Gi"), 0, true},
		{"software fills it", size("2", "6Gi", "10Gi"), 2 * testGiB, true},
		{"software is over", size("2", "6Gi", "10Gi"), 2*testGiB + 1, false},
		{"cpu is over", size("8", "4Gi", "10Gi"), 0, false},
	} {
		fit := fitOf(tc.size, tc.software, sizes, ServerFigures{})
		if fit.OK != tc.want || (fit.Reason == "") != tc.want {
			t.Errorf("%s: fit = %+v", tc.name, fit)
		}
	}
}
