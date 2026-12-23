package dockerruntime

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// copyScript runs one of the copy scripts with bash on folders of the test, and returns its exit code and output.
func copyScript(t *testing.T, script, in, out, arg string) (int, string) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil || os.PathSeparator != '/' {
		t.Skip("needs bash and GNU tools on Linux")
	}
	script = strings.NewReplacer("/workspaces", out, "/in", in).Replace(script)
	said, err := exec.CommandContext(t.Context(), bash, "-c", script, arg).CombinedOutput()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode(), string(said)
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, string(said)
}

func writeAt(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func TestHomeFolderIsCopiedAsItIs(t *testing.T) {
	home, kept, next := t.TempDir(), t.TempDir(), t.TempDir()
	writeAt(t, filepath.Join(home, ".hidden/run.sh"), "echo hi", 0o500)
	if err := os.Symlink("/etc/passwd", filepath.Join(home, "out")); err != nil {
		t.Fatal(err)
	}
	// An older copy, which a script cut short, is replaced.
	writeAt(t, filepath.Join(kept, "home/old"), "x", 0o600)
	code, out := copyScript(t, saveSetupScript, home, kept, "1024")
	if size, err := strconv.Atoi(strings.TrimSpace(lastLine(out))); code != 0 || err != nil || size == 0 {
		t.Fatalf("save: exit %d, %q", code, out)
	}
	if code, out = copyScript(t, restoreSetupScript, kept, next, "restore"); code != 0 {
		t.Fatalf("restore: exit %d, %q", code, out)
	}
	if info, err := os.Lstat(filepath.Join(next, ".hidden/run.sh")); err != nil || info.Mode().Perm() != 0o500 {
		t.Errorf("run.sh = %v, %v", info, err)
	}
	if to, err := os.Readlink(filepath.Join(next, "out")); err != nil || to != "/etc/passwd" {
		t.Errorf("link = %q, %v", to, err)
	}
	if _, err := os.Lstat(filepath.Join(next, "old")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a file of the older copy is there: %v", err)
	}
}

func TestIncompleteCopyIsNotRestored(t *testing.T) {
	kept := t.TempDir()
	writeAt(t, filepath.Join(kept, "home/half"), "x", 0o600)
	if code, _ := copyScript(t, restoreSetupScript, kept, t.TempDir(), "restore"); code != 3 {
		t.Errorf("exit %d, want 3", code)
	}
}

// A process the script left behind can write faster than its files are copied, so that the copy has no end of its own.
func TestCopyThatDoesNotEndStopsAtTheLimit(t *testing.T) {
	home, kept, bin := t.TempDir(), t.TempDir(), t.TempDir()
	// It ends by itself some time after the script, which in its container takes it down.
	writeAt(t, filepath.Join(bin, "cp"), `#!/bin/bash
for i in {1..60}; do head -c 1048576 /dev/zero >>"$3/endless"; sleep 0.05; done
`, 0o700)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	code, out := copyScript(t, saveSetupScript, home, kept, "4096")
	if code != 4 {
		t.Errorf("exit %d %q, want 4", code, out)
	}
	if _, err := os.Stat(filepath.Join(kept, ".complete")); err == nil {
		t.Error("the copy is marked complete")
	}
	time.Sleep(4 * time.Second)
}

func TestCopyThatCannotReadSaysSoInAFewWords(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	home, kept := t.TempDir(), t.TempDir()
	for i := range 2000 {
		writeAt(t, filepath.Join(home, strings.Repeat("n", 100)+strconv.Itoa(i)), "", 0)
	}
	code, out := copyScript(t, saveSetupScript, home, kept, "1024")
	if code != 1 || len(out) > 2500 || !strings.Contains(out, "cannot open") {
		t.Errorf("exit %d with %d bytes: %.200q", code, len(out), out)
	}
}

func TestOutputOfAThrowawayContainerIsBounded(t *testing.T) {
	var out tail
	for i := range 3000 {
		if n, err := out.Write([]byte(strings.Repeat("x", 99) + "\n")); n != 100 || err != nil {
			t.Fatalf("write %d = %d, %v", i, n, err)
		}
	}
	if _, err := out.Write([]byte("42\n")); err != nil {
		t.Fatal(err)
	}
	if len(out.String()) != maxRunOutput || lastLine(out.String()) != "42" {
		t.Errorf("kept %d bytes, last line %q", len(out.String()), lastLine(out.String()))
	}
	big := tail{}
	if _, err := big.Write(make([]byte, 3*maxRunOutput)); err != nil || len(big.b) != maxRunOutput {
		t.Errorf("kept %d bytes, %v", len(big.b), err)
	}
}
