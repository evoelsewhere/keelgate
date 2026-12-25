package sessionmanager

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// within fails the test when fn has not returned after a while.
func within(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not return", what)
	}
}

// The token file is in the run's workspace, which the run can write.
func TestRunToken_ReadsOnlyASmallRegularFileOfTheRun(t *testing.T) {
	const run = "run-1"
	plant := map[string]func(t *testing.T, workspaces, path string){
		"a large file": func(t *testing.T, _, path string) {
			if err := os.WriteFile(path, []byte(strings.Repeat("a", maxWorkspaceNote+1)), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"a named pipe": func(t *testing.T, _, path string) {
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Skipf("no named pipes here: %v", err)
			}
		},
		"a link to the token of another run": func(t *testing.T, workspaces, path string) {
			if _, err := mintRunToken(workspaces, "run-2"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(workspaces, "run-2", ".keelgate", "run-token"), path); err != nil {
				t.Skipf("no links here: %v", err)
			}
		},
		"some other text": func(t *testing.T, _, path string) {
			if err := os.WriteFile(path, []byte("chosen"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, put := range plant {
		t.Run(name, func(t *testing.T) {
			workspaces := t.TempDir()
			first, err := mintRunToken(workspaces, run)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(workspaces, run, ".keelgate", "run-token")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			put(t, workspaces, path)

			within(t, "the check", func() {
				for _, presented := range []string{first, "chosen", strings.Repeat("a", maxWorkspaceNote+1)} {
					if verifyRunToken(workspaces, run, presented) {
						t.Errorf("a token of %d bytes was accepted from the planted file", len(presented))
					}
				}
			})
			within(t, "a new token", func() {
				again, err := mintRunToken(workspaces, run)
				if err != nil {
					t.Errorf("mint over the planted file: %v", err)
					return
				}
				if len(again) != runTokenLength || !verifyRunToken(workspaces, run, again) {
					t.Errorf("the new token, %d bytes long, does not verify", len(again))
				}
			})
		})
	}
}
