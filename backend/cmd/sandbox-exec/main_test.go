package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/execauth"
	execpb "github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/proto"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"google.golang.org/grpc"
)

// TestFilterEnv_BlocksHijackVariables locks that env vars capable of hijacking
// subprocess behavior (dynamic linker, allocator, executable lookup, shell
// swap) are stripped from a request's env before being appended to the
// subprocess environment. Part of the fix for
// https://github.com/evoelsewhere/keelgate/issues/231.
func TestFilterEnv_BlocksHijackVariables(t *testing.T) {
	blocked := []string{
		"LD_PRELOAD=/tmp/evil.so",
		"LD_LIBRARY_PATH=/tmp/evil",
		"DYLD_INSERT_LIBRARIES=/tmp/evil.dylib",
		"MALLOC_CHECK_=0",
		"PATH=/tmp/evil:/usr/bin",
		"SHELL=/tmp/evil-shell",
		"IFS= ",
		"ENV=/tmp/evil.sh",
		"BASH_ENV=/tmp/evil.sh",
		"CDPATH=/tmp/evil",
		// case-insensitive match
		"ld_preload=/tmp/evil.so",
	}

	got := filterEnv(blocked)
	if len(got) != 0 {
		t.Errorf("filterEnv(%v) = %v, want empty (all entries should be blocked)", blocked, got)
	}
}

// TestFilterEnv_AllowsSafeVariables locks that ordinary configuration env vars
// (not on the hijack denylist) pass through unmodified.
func TestFilterEnv_AllowsSafeVariables(t *testing.T) {
	safe := []string{
		"WORKSPACE=/workspaces/run-abc",
		"ANTHROPIC_BASE_URL=https://api.example.com",
		"CUSTOM_VAR=hello",
		"HOME=/home/keelgate",
	}

	got := filterEnv(safe)
	if len(got) != len(safe) {
		t.Fatalf("filterEnv(%v) = %v, want all %d entries preserved", safe, got, len(safe))
	}
	for i, want := range safe {
		if got[i] != want {
			t.Errorf("filterEnv(...)[%d] = %q, want %q", i, got[i], want)
		}
	}
}

// TestSetRunHome_PutsHomeOnLocalDisk locks that HOME, TMPDIR and the caches
// sit on the sandbox's local disk, off the shared workspace volume.
func TestSetRunHome_PutsHomeOnLocalDisk(t *testing.T) {
	workspace := filepath.Join(t.TempDir(), "run-1")
	t.Setenv("WORKSPACE", workspace)
	for _, key := range []string{"HOME", "TMPDIR", "NPM_CONFIG_PREFIX", "NPM_CONFIG_CACHE", "PYTHONUSERBASE", "PIP_BREAK_SYSTEM_PACKAGES", "PIP_CACHE_DIR", "GOPATH", "GOMODCACHE", "GOCACHE", "CARGO_HOME", "PATH"} {
		t.Setenv(key, os.Getenv(key))
	}

	if err := setRunHome(); err != nil {
		t.Fatalf("setRunHome: %v", err)
	}

	local := filepath.Join(filepath.Dir(workspace), ".runlocal", "run-1")
	for key, want := range map[string]string{
		"HOME":    local,
		"TMPDIR":  "/tmp",
		"GOCACHE": filepath.Join(local, ".cache", "go-build"),
	} {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if fi, err := os.Stat(local); err != nil || !fi.IsDir() {
		t.Errorf("home dir not created at %q: %v", local, err)
	}
	// Nothing is created in the workspace: a sandbox's HOME is not carried between sandboxes.
	if _, err := os.Stat(filepath.Join(workspace, ".runhome")); !os.IsNotExist(err) {
		t.Errorf("workspace .runhome exists or errored: %v", err)
	}
}

// A sandbox with a setup script has its home folder at one path in every run.
func TestSetRunHome_TakesTheHomeVariable(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("WORKSPACE", filepath.Join(t.TempDir(), "run-1"))
	for _, key := range []string{"HOME", "TMPDIR", "NPM_CONFIG_PREFIX", "NPM_CONFIG_CACHE", "PYTHONUSERBASE", "PIP_BREAK_SYSTEM_PACKAGES", "PIP_CACHE_DIR", "GOPATH", "GOMODCACHE", "GOCACHE", "CARGO_HOME", "PATH"} {
		t.Setenv(key, os.Getenv(key))
	}
	t.Setenv(runfs.HomeVariable, home)

	if err := setRunHome(); err != nil {
		t.Fatalf("setRunHome: %v", err)
	}
	if got := os.Getenv("HOME"); got != home {
		t.Errorf("HOME = %q, want %q", got, home)
	}
	if got := os.Getenv("GOPATH"); got != filepath.Join(home, "go") {
		t.Errorf("GOPATH = %q", got)
	}
}

// TestSetRunHome_NoWorkspaceIsNoop locks that a missing WORKSPACE env var
// (e.g. local/dev invocation outside a sandbox container) leaves HOME untouched
// instead of erroring.
func TestSetRunHome_NoWorkspaceIsNoop(t *testing.T) {
	t.Setenv("WORKSPACE", "")
	originalHome := os.Getenv("HOME")
	t.Cleanup(func() { os.Setenv("HOME", originalHome) }) //nolint:errcheck

	if err := setRunHome(); err != nil {
		t.Fatalf("setRunHome: %v", err)
	}
	if got := os.Getenv("HOME"); got != originalHome {
		t.Errorf("HOME = %q, want unchanged %q", got, originalHome)
	}
}

// fakeExecStream collects a command's stdout from Execute.
type fakeExecStream struct {
	grpc.ServerStream
	stdout bytes.Buffer
}

func (f *fakeExecStream) Context() context.Context { return context.Background() }

func (f *fakeExecStream) Send(r *execpb.ExecuteResponse) error {
	f.stdout.Write(r.GetStdout())
	return nil
}

func TestExecute_CommandEnvOmitsServerSettings(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv(execauth.TokenEnv, "secret-exec-token")
	t.Setenv("SANDBOX_EXEC_PORT", "50051")
	t.Setenv("WORKSPACE_PROBE", "kept")

	stream := &fakeExecStream{}
	if err := (&execServer{}).Execute(&execpb.ExecuteRequest{Command: "env"}, stream); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	env := stream.stdout.String()
	for _, key := range []string{execauth.TokenEnv, "SANDBOX_EXEC_PORT"} {
		if strings.Contains(env, key+"=") {
			t.Errorf("command env contains %s", key)
		}
	}
	if !strings.Contains(env, "WORKSPACE_PROBE=kept") {
		t.Error("command env lost the container environment")
	}
}

// raceExecStream fails a Send that overlaps another, as gRPC does with
// "SendHeader called multiple times".
type raceExecStream struct {
	grpc.ServerStream
	active atomic.Int32
	raced  atomic.Bool
}

func (r *raceExecStream) Context() context.Context { return context.Background() }

func (r *raceExecStream) Send(*execpb.ExecuteResponse) error {
	if r.active.Add(1) > 1 {
		r.raced.Store(true)
	}
	time.Sleep(50 * time.Microsecond)
	r.active.Add(-1)
	return nil
}

func TestExecute_SerializesConcurrentSends(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	stream := &raceExecStream{}
	cmd := "i=0; while [ $i -lt 200 ]; do echo out; echo err >&2; i=$((i+1)); done"
	if err := (&execServer{}).Execute(&execpb.ExecuteRequest{Command: cmd}, stream); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if stream.raced.Load() {
		t.Error("Send was called concurrently on one stream")
	}
}

func TestSoftwarePathComesBeforePath(t *testing.T) {
	for name, tc := range map[string]struct {
		env     []string
		folders string
		want    []string
	}{
		"no tools": {[]string{"PATH=/usr/bin"}, "", []string{"PATH=/usr/bin"}},
		"tools":    {[]string{"A=1", "PATH=/usr/bin"}, "/opt/a/exports:/opt/b/exports", []string{"A=1", "PATH=/opt/a/exports:/opt/b/exports:/usr/bin"}},
		"no PATH":  {[]string{"A=1"}, "/opt/a/exports", []string{"A=1", "PATH=/opt/a/exports"}},
	} {
		if got := softwarePath(tc.env, tc.folders); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// executed runs Execute and fails when it does not return in time.
func executed(t *testing.T, command, dir string, stream *recordingExecStream) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		done <- (&execServer{}).Execute(&execpb.ExecuteRequest{Command: command, WorkingDir: dir}, stream)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Execute did not return")
	}
}

func TestExecute_CancelKillsTheChildren(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream := &recordingExecStream{ctx: ctx, onStdout: cancel}
	executed(t, "sleep 20 & echo $!; wait", "", stream)

	out, _ := stream.result(t)
	pid, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if syscall.Kill(pid, 0) != nil || isZombie(pid) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("process %d outlived the cancelled command", pid)
}

// A server started in the background holds the command's output. The command returns all the same, and the server's
// next lines of output do not end it.
func TestExecute_BackgroundProcessOutlivesItsCommand(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	dir := t.TempDir()
	stream := &recordingExecStream{}
	executed(t, `(i=0; while [ ! -e go ] && [ $i -lt 200 ]; do sleep 0.05; i=$((i+1)); done; echo late; echo late; touch alive) & echo started; exit 3`, dir, stream)
	if out, code := stream.result(t); out != "started\n" || code != 3 {
		t.Errorf("got %q and exit code %d, want the command's own", out, code)
	}

	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		if _, err := os.Stat(filepath.Join(dir, "alive")); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the background process died with its command")
}

// A caller that takes the output slowly still gets all of it.
func TestExecute_SlowCallerGetsTheWholeOutput(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	var once sync.Once
	stream := &recordingExecStream{onStdout: func() {
		once.Do(func() { time.Sleep(outputDrain + 500*time.Millisecond) })
	}}
	executed(t, "head -c 60000 /dev/zero", "", stream)
	if out, _ := stream.result(t); len(out) != 60000 {
		t.Errorf("got %d bytes, want 60000", len(out))
	}
}
