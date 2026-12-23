package secretfile_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials/resolvers/secretfile"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// TestResolve_SymlinkOutOfRootRefused locks containment against a symlink
// inside the root that points outside it. A lexical path check passes such a
// ref, because nothing in the string names a parent directory.
func TestResolve_SymlinkOutOfRootRefused(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "host-secret")
	if err := os.WriteFile(outside, []byte("SECRET-OUTSIDE-ROOT"), 0o600); err != nil {
		t.Fatalf("write outside secret: %v", err)
	}

	root := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	r, err := secretfile.New(t.Context(), root, logging.NewLoggerWithOutput(io.Discard))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := r.Resolve(t.Context(), "escape"); err == nil {
		t.Fatal("Resolve followed a symlink out of the secret root")
	}
}

// TestResolve_NonLocalRefsRefused locks the lexical rejections.
func TestResolve_NonLocalRefsRefused(t *testing.T) {
	r, err := secretfile.New(t.Context(), t.TempDir(), logging.NewLoggerWithOutput(io.Discard))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, ref := range []string{"/etc/passwd", "../outside", "a/../../outside", ""} {
		if _, err := r.Resolve(t.Context(), ref); !errors.Is(err, secretfile.ErrInvalidRef) {
			t.Errorf("Resolve(%q) error = %v, want ErrInvalidRef", ref, err)
		}
	}
}
