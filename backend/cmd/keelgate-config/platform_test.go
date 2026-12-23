package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The projection writes what identity holds, the empty set too, and leaves the file while identity cannot be read.
func TestWritePlatformSettings(t *testing.T) {
	status, body := http.StatusOK, `{"product_name":"Acme","event_retention_days":7}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/identity/internal/platform-settings" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("request = %s %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()
	client := identityclient.NewClient(server.URL, logging.NewLoggerWithOutput(io.Discard))
	token := func(context.Context) (string, error) { return "tok", nil }
	path := filepath.Join(t.TempDir(), "platform.json")
	write := func() (string, error) {
		err := writePlatformSettings(t.Context(), client, token, path)
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		return string(data), err
	}

	if got, err := write(); err != nil || got != `{"product_name":"Acme","event_retention_days":7}` {
		t.Errorf("file = %s, %v", got, err)
	}
	body = `{}`
	if got, err := write(); err != nil || got != `{}` {
		t.Errorf("file without settings = %s, %v", got, err)
	}
	status, body = http.StatusInternalServerError, `{"code":"internal_error","message":"no"}`
	if got, err := write(); err == nil || got != `{}` {
		t.Errorf("file while identity fails = %s, %v, want an error and the file as it was", got, err)
	}
}
