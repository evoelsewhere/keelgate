package identity

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func writeVerifier(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestComponentCredentials_Verify(t *testing.T) {
	path := filepath.Join(t.TempDir(), "creds.json")
	writeVerifier(t, path, `{"components":{"egress-gateway":"`+HashComponentCredential("gw-secret")+`","keelgate-agents":"`+HashComponentCredential("ag-secret")+`"}}`)
	c, err := LoadComponentCredentials(path, logging.NewLoggerWithOutput(io.Discard))
	if err != nil {
		t.Fatalf("LoadComponentCredentials: %v", err)
	}

	tests := []struct {
		component, credential string
		want                  bool
	}{
		{"egress-gateway", "gw-secret", true},
		{"keelgate-agents", "ag-secret", true},
		{"egress-gateway", "ag-secret", false},
		{"egress-gateway", "", false},
		{"unknown", "gw-secret", false},
		{"unknown", "", false},
	}
	for _, tc := range tests {
		if got := c.Verify(tc.component, tc.credential); got != tc.want {
			t.Errorf("Verify(%q, %q) = %v, want %v", tc.component, tc.credential, got, tc.want)
		}
	}
}

func TestLoadComponentCredentials_RejectsBadFiles(t *testing.T) {
	dir := t.TempDir()
	bad := map[string]string{
		"not json":            `nope`,
		"digest not hex":      `{"components":{"a":"zz"}}`,
		"digest wrong length": `{"components":{"a":"abcd"}}`,
		"bad component name":  `{"components":{"Not A Name":"` + HashComponentCredential("x") + `"}}`,
	}
	for name, body := range bad {
		path := filepath.Join(dir, "f.json")
		writeVerifier(t, path, body)
		if _, err := LoadComponentCredentials(path, logging.NewLoggerWithOutput(io.Discard)); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
	if _, err := LoadComponentCredentials("", logging.NewLoggerWithOutput(io.Discard)); err == nil {
		t.Error("an empty path loaded")
	}
	if _, err := LoadComponentCredentials(filepath.Join(dir, "missing.json"), logging.NewLoggerWithOutput(io.Discard)); err == nil {
		t.Error("a missing file loaded")
	}
}

// A rotated file takes effect without a restart, and a broken one keeps the old digests.
func TestComponentCredentials_Reload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "creds.json")
	writeVerifier(t, path, `{"components":{"tool-gateway":"`+HashComponentCredential("old")+`"}}`)
	c, err := LoadComponentCredentials(path, logging.NewLoggerWithOutput(io.Discard))
	if err != nil {
		t.Fatal(err)
	}

	writeVerifier(t, path, `{"components":{"tool-gateway":"`+HashComponentCredential("new")+`"}}`)
	future := time.Now().Add(time.Minute)
	if err = os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
	if err = c.reload(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if c.Verify("tool-gateway", "old") || !c.Verify("tool-gateway", "new") {
		t.Error("the rotated credential is not the one that verifies")
	}

	writeVerifier(t, path, `broken`)
	if err = c.reload(); err == nil {
		t.Fatal("a broken file reloaded")
	}
	if !c.Verify("tool-gateway", "new") {
		t.Error("a failed reload dropped the loaded digests")
	}
}

func TestComponentCredentials_WatchStopsWithItsContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "creds.json")
	writeVerifier(t, path, `{"components":{}}`)
	c, err := LoadComponentCredentials(path, logging.NewLoggerWithOutput(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Watch(ctx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Watch did not stop")
	}
}
