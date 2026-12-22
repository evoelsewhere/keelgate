package sessionmanager

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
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
