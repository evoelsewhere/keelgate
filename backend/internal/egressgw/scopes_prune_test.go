package egressgw

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The policy service takes a scope that a registration leaves out from every
// grant and role, for good. Only a list that holds the connections of both the
// files and the console may ask for that.
func TestScopePublisher_PrunesOnlyWithACompleteList(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		writers    string
		absent     bool
		wantPrune  bool
		refused    string
		wantKept   []string
	}{
		{name: "no file yet", absent: true},
		{name: "a file with nothing in it", body: " \n", writers: `["console","files"]`},
		{name: "a lost file", absent: true, writers: `["console","files"]`},
		{name: "a list of an earlier version", body: `[]`},
		{name: "a list keelgate apply alone wrote", body: `[]`, writers: `["files"]`},
		{name: "a list config-sync alone wrote", body: `[]`, writers: `["console"]`},
		{name: "a list whose writers cannot be read", body: `[]`, writers: `["console",`},
		{name: "a list with no connection", body: `[]`, writers: `["console","files"]`, wantPrune: true},
		{name: "a list of connections", body: `[{"tenant_id":"acme","name":"github","adapter":"github_app","base_host":"github.com"}]`, writers: `["console","files"]`, wantPrune: true},
		// A policy service that does not know prune_except sees skip_prune and takes nothing away.
		{name: "a refused connection", body: `[]`, writers: `["console","files"]`, refused: `{"console":["slack"],"files":["github"]}`, wantKept: []string{"connection:github:", "connection:slack:"}},
		{name: "a refused connection while a writer is missing", body: `[]`, writers: `["files"]`, refused: `{"files":["github"]}`},
		{name: "refused connections that cannot be read", body: `[]`, writers: `["console","files"]`, refused: `{`},
		{name: "no refused connection", body: `[]`, writers: `["console","files"]`, refused: `{"console":[],"files":[]}`, wantPrune: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got struct {
				SkipPrune   bool     `json:"skip_prune"`
				PruneExcept []string `json:"prune_except"`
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
			if tc.writers != "" {
				if err := os.WriteFile(declarative.RegistryWritersFile(path), []byte(tc.writers), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.refused != "" {
				if err := os.WriteFile(declarative.RegistryRefusedFile(path), []byte(tc.refused), 0o600); err != nil {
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
			if !slices.Equal(got.PruneExcept, tc.wantKept) {
				t.Errorf("prune_except = %v, want %v", got.PruneExcept, tc.wantKept)
			}
		})
	}
}
