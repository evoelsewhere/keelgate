package egressgw

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The policy service takes a scope that a registration leaves out from every
// grant and role, for good. A list of connections that was never read must not
// ask for that.
func TestScopePublisher_PrunesOnlyAfterTheRegistryWasRead(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		absent     bool
		wantPrune  bool
	}{
		{name: "no file yet", absent: true},
		{name: "a file with nothing in it", body: " \n"},
		{name: "a list with no connection", body: `[]`, wantPrune: true},
		{name: "a list of connections", body: `[{"tenant_id":"acme","name":"github","adapter":"github_app","base_host":"github.com"}]`, wantPrune: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got struct {
				SkipPrune bool `json:"skip_prune"`
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Errorf("decode the registration: %v", err)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer srv.Close()

			path := filepath.Join(t.TempDir(), "connections.json")
			if !tc.absent {
				if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			logger := logging.NewLoggerWithOutput(io.Discard)
			conns, err := credentials.LoadConnectionRegistry(t.Context(), path, logger)
			if err != nil {
				t.Fatalf("load the registry: %v", err)
			}
			client := routescopes.NewClient(srv.URL, func(context.Context) (string, error) { return "tok", nil }, logger)
			if err := NewScopePublisher(conns, NewAdapterRegistry(), client, logger).Publish(t.Context(), ""); err != nil {
				t.Fatalf("Publish: %v", err)
			}
			if got.SkipPrune == tc.wantPrune {
				t.Errorf("skip_prune = %v, want %v", got.SkipPrune, !tc.wantPrune)
			}
		})
	}
}
