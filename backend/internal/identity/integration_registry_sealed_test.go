package identity

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/apply"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

func TestIntegrationRegistry_SealedSecret(t *testing.T) {
	box, err := secretbox.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	in := RegisteredIntegration{Namespace: "ns", Name: "github-acme"}
	const file = "ns.github-acme.client-secret"
	sealed, err := box.Seal(secretbox.RegistryFilePlace(apply.IntegrationSecretsDir, file), []byte("test-only-client-secret"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(sealed), 0o600); err != nil {
		t.Fatal(err)
	}
	registry := func() *IntegrationRegistry {
		return NewIntegrationRegistry("", dir, logging.NewLoggerWithOutput(io.Discard))
	}

	if got, err := registry().WithBox(box).ClientSecret(in); err != nil || got != "test-only-client-secret" {
		t.Errorf("ClientSecret = %q, %v", got, err)
	}
	got, err := registry().ClientSecret(in)
	if got != "" || !errors.Is(err, ErrIntegrationSecretMissing) || !strings.Contains(err.Error(), secretbox.EnvKey) {
		t.Errorf("ClientSecret without a key = %q, %v", got, err)
	}
	other, err := secretbox.New(bytes.Repeat([]byte{8}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := registry().WithBox(other).ClientSecret(in); got != "" || !errors.Is(err, secretbox.ErrOpen) {
		t.Errorf("ClientSecret under another key = %q, %v", got, err)
	}
}
