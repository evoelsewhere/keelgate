package secretfile_test

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials/resolvers/secretfile"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/apply"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

func TestResolve_Sealed(t *testing.T) {
	box, err := secretbox.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	const ref, plain = "acme.github.key", "test-only-private-key"
	sealed, err := box.Seal(secretbox.RegistryFilePlace(apply.ConnectionSecretsDir, ref), []byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	// The mount path is not part of the place.
	root := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(ref, sealed)
	write("other.github.key", sealed)
	write("declared.key", "as-it-is\n")

	logger := logging.NewLoggerWithOutput(io.Discard)
	withKey, err := secretfile.New(t.Context(), root, logger, secretfile.WithBox(box))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := withKey.Resolve(t.Context(), ref); err != nil || string(got) != plain {
		t.Errorf("Resolve sealed = %q, %v", got, err)
	}
	if got, err := withKey.Resolve(t.Context(), "declared.key"); err != nil || string(got) != "as-it-is\n" {
		t.Errorf("Resolve unsealed = %q, %v", got, err)
	}
	if got, err := withKey.Resolve(t.Context(), "other.github.key"); err == nil {
		t.Errorf("a sealed value copied to another file opened: %q", got)
	}

	without, err := secretfile.New(t.Context(), root, logger, secretfile.WithBox(nil))
	if err != nil {
		t.Fatal(err)
	}
	got, err := without.Resolve(t.Context(), ref)
	if err == nil || got != nil || !strings.Contains(err.Error(), secretbox.EnvKey) || strings.Contains(err.Error(), sealed) {
		t.Errorf("Resolve without a key = %q, %v", got, err)
	}
}
