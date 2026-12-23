package sessionmanager

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

// A descriptor file the run replaced with a symlink out of its workspace is refused,
// so the session-manager never writes into another run's files.
func TestSandboxDescriptor_RefusesSymlinkOutOfWorkspace(t *testing.T) {
	workspaces := t.TempDir()
	reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), workspaces, nil, time.Minute, testBrand)
	victim := filepath.Join(workspaces, "run-2", "notes.txt")
	if err := os.MkdirAll(filepath.Dir(victim), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(victim, []byte("run 2 data"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir, _ := reg.runDir("run-1")
	if err := os.MkdirAll(filepath.Join(dir, runfs.ExecDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(dir, runfs.ExecDir, runfs.EndpointFile)); err != nil {
		t.Fatal(err)
	}

	if err := writeSandboxDescriptor(dir, Sandbox{Endpoint: "10.0.0.1:50051", ExecToken: "tok"}); err == nil {
		t.Error("writeSandboxDescriptor wrote through a symlink out of the workspace")
	}
	if got, _ := os.ReadFile(victim); string(got) != "run 2 data" {
		t.Errorf("victim file = %q, want it untouched", got)
	}
}

// The run owns its workspace, so what stands at the names the platform reads back can be anything.
func TestWorkspaceNotesAreReadWithinBounds(t *testing.T) {
	mkfifo, err := exec.LookPath("mkfifo")
	if err != nil || os.PathSeparator != '/' {
		t.Skip("needs mkfifo")
	}
	dir := t.TempDir()
	reg := NewRegistry(logging.NewLoggerWithOutput(io.Discard), dir, nil, time.Minute, testBrand)
	guide := filepath.Join(dir, "run-1", software.GuideFile)
	if err := os.MkdirAll(filepath.Dir(guide), 0o700); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		t.Helper()
		text := make(chan string, 1)
		go func() { text <- reg.softwareGuide("run-1") }()
		select {
		case s := <-text:
			return s
		case <-time.After(5 * time.Second):
			t.Fatal("the read does not end")
			return ""
		}
	}
	if err := exec.CommandContext(t.Context(), mkfifo, guide).Run(); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "" {
		t.Errorf("a pipe reads as %q", got)
	}
	if err := errors.Join(os.Remove(guide), os.WriteFile(guide, nil, 0o600), os.Truncate(guide, 1<<40)); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "" {
		t.Errorf("an endless file reads as %d bytes", len(got))
	}
}

func TestSoftwareGuideFileFollowsTheSandbox(t *testing.T) {
	runDir := t.TempDir()
	read := func() string {
		text, err := os.ReadFile(filepath.Join(runDir, software.GuideFile))
		if errors.Is(err, os.ErrNotExist) {
			return ""
		}
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	for _, guide := range []string{"first", "second", ""} {
		if err := writeSoftwareGuide(runDir, guide); err != nil {
			t.Fatal(err)
		}
		if got := read(); got != guide {
			t.Errorf("file = %q, want %q", got, guide)
		}
	}
}
