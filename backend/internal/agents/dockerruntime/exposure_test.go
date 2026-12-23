package dockerruntime

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const tableHead = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"

func socketRow(local, state, uid string) string {
	return "   0: " + local + " 00000000:0000 " + state + " 00000000:00000000 00:00000000 00000000  " + uid + "        0 4711 1\n"
}

// The script reads tables as the kernel writes them, in the byte order of the supported architectures.
func TestProbeScriptFindsTheSocketsOthersCanReach(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil || os.PathSeparator != '/' {
		t.Skip("needs bash on Linux")
	}
	const every6 = "00000000000000000000000000000000"
	for name, tc := range map[string]struct {
		table, row string
		want       string
	}{
		"loopback":                {"tcp", socketRow("0100007F:1538", "0A", "999"), ""},
		"loopback of IPv6":        {"tcp6", socketRow("00000000000000000000000001000000:1538", "0A", "999"), ""},
		"mapped loopback":         {"tcp6", socketRow("0000000000000000FFFF00000100007F:1538", "0A", "999"), ""},
		"every address":           {"tcp", socketRow("00000000:1538", "0A", "999"), "tcp 5432"},
		"another port":            {"tcp", socketRow("0500000A:1F90", "0A", "999"), "tcp 8080"},
		"every address of IPv6":   {"tcp6", socketRow(every6+":1F90", "0A", "999"), "tcp 8080"},
		"UDP":                     {"udp", socketRow("00000000:0045", "07", "999"), "udp 69"},
		"UDP of IPv6":             {"udp6", socketRow(every6+":0045", "07", "999"), "udp 69"},
		"a resolver's UDP":        {"udp", socketRow("00000000:EA60", "07", "999"), ""},
		"a connection":            {"tcp", socketRow("0500000A:EA60", "01", "999"), ""},
		"another user's":          {"tcp", socketRow("00000000:1F90", "0A", "100"), ""},
		"the port of the agent":   {"tcp", socketRow("00000000:C383", "0A", "999"), ""},
		"a user of longer number": {"tcp", socketRow("00000000:1F90", "0A", "9999"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			tables := t.TempDir()
			// A row before it shows that the script reads on.
			body := tableHead + socketRow("0100007F:0016", "0A", "999") + tc.row
			if err := os.WriteFile(filepath.Join(tables, tc.table), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := exec.CommandContext(t.Context(), bash, "-c", probeScript, "probe", "0", tables, "999", "50051").Output()
			code := 0
			if exit, ok := errors.AsType[*exec.ExitError](err); ok {
				code = exit.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			want := probeAnswers
			if tc.want != "" {
				want = probeExposed
			}
			if code != want || strings.TrimSpace(string(out)) != tc.want {
				t.Errorf("exit %d %q, want %d %q", code, out, want, tc.want)
			}
		})
	}
}

// probes answers each look at a service with what the script would say of it.
func probes(eng *fakeEngine, answer func(owner string) RunResult) {
	eng.runOnce = func(spec ContainerSpec) (RunResult, error) {
		if spec.Labels[LabelKind] != string(kindProbe) {
			return RunResult{}, nil
		}
		return answer(spec.Command[2]), nil
	}
}

func TestServiceThatListensElsewhereIsRefused(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	host := boundHost(t, d)
	probes(eng, func(owner string) RunResult {
		if owner != "999" {
			t.Errorf("owner = %q", owner)
		}
		return RunResult{ExitCode: probeExposed, Output: "udp 69\n"}
	})
	res := provision(t, d, softwareRequest(host.ID, database()))
	if len(res.Problems) != 1 || !strings.Contains(res.Problems[0].Reason, "udp port 69") || services(eng) != 0 {
		t.Fatalf("problems = %+v, %d services", res.Problems, services(eng))
	}
}

func TestRunningServiceThatOpensUpIsRefused(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	host := boundHost(t, d)
	provision(t, d, softwareRequest(host.ID, database()))
	probes(eng, func(string) RunResult { return RunResult{ExitCode: probeExposed, Output: "tcp 6000\n"} })
	res := provision(t, d, softwareRequest(host.ID, database()))
	if len(res.Problems) != 1 || !strings.Contains(res.Problems[0].Reason, "tcp port 6000") || services(eng) != 0 {
		t.Fatalf("problems = %+v, %d services", res.Problems, services(eng))
	}
}

// The servers an agent starts are its own business, so a service of the same user is not blamed for them.
func TestAgentsOwnServersAreNotTheServices(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	host := boundHost(t, d)
	db := database()
	db.User = "100:101"
	req := softwareRequest(host.ID, db)
	var owners []string
	probes(eng, func(owner string) RunResult { owners = append(owners, owner); return RunResult{} })
	provision(t, d, req)
	provision(t, d, req)
	if !slices.Equal(owners, []string{"100", noOwner}) {
		t.Errorf("owners = %q", owners)
	}
}

func TestLookThatTheEngineRefusesLeavesARunningService(t *testing.T) {
	d, eng, _ := softwareDriver(t, nil)
	host := boundHost(t, d)
	provision(t, d, softwareRequest(host.ID, database()))
	eng.runOnce = func(ContainerSpec) (RunResult, error) { return RunResult{}, context.DeadlineExceeded }
	if res := provision(t, d, softwareRequest(host.ID, database())); len(res.Problems) != 0 || services(eng) != 1 {
		t.Fatalf("problems = %+v, %d services", res.Problems, services(eng))
	}
}
