package pluginfile

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A word reads nothing but the variables it may, whatever the value holds.
func TestWord(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	only := func(name string) bool { return name == "ROOT" }
	for _, tc := range []struct {
		in, want string
		allow    func(string) bool
	}{
		{in: "plain", want: "plain"},
		{in: "", want: ""},
		{in: `a'b "c" $(echo no) ` + "`echo no`" + ` $SET ; exit 9`, want: `a'b "c" $(echo no) ` + "`echo no`" + ` $SET ; exit 9`},
		{in: "${SET}/x", want: "v a'l/x"},
		{in: "${UNSET}", want: ""},
		{in: "${UNSET:-d' $(echo no)}", want: "d' $(echo no)"},
		{in: "${SET:-d}", want: "v a'l"},
		{in: "${ROOT}/run ${SET}", want: "/p/run ${SET}", allow: only},
		{in: "${not a name} ${", want: "${not a name} ${"},
	} {
		cmd := exec.Command(sh, "-c", "printf %s "+Word(tc.in, tc.allow))
		cmd.Env = []string{"SET=v a'l", "ROOT=/p"}
		got, err := cmd.Output()
		if err != nil || string(got) != tc.want {
			t.Errorf("Word(%q) = %q, %v, want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestLoad(t *testing.T) {
	ws := filepath.Join(t.TempDir(), "run-1")
	if got, err := Load(ws); err != nil || len(got.Hooks) != 0 {
		t.Fatalf("a run without the file = %+v, %v", got, err)
	}
	if err := os.MkdirAll(filepath.Dir(Path(ws)), 0o700); err != nil {
		t.Fatal(err)
	}
	for data, ok := range map[string]bool{`{"hooks":[{"event":"Stop","command":"x"}]}`: true, `{"hooks":`: false} {
		if err := os.WriteFile(Path(ws), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := Load(ws)
		if (err == nil) != ok || (len(got.Hooks) == 1) != ok {
			t.Errorf("Load(%s) = %+v, %v", data, got, err)
		}
	}
}
