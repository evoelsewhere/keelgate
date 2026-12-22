package agents

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// staleGrantServer lists grants the agent should not hold, and answers each delete with the status of its id.
func staleGrantServer(t *testing.T, deletes *[]string, status map[string]int) *grantManager {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"grants": []map[string]any{
				{"id": "old-1", "scopes": []string{"mcp:x:delete:use"}},
				{"id": "old-2", "scopes": []string{"mcp:x:write:use"}},
			}})
		case http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "new"})
		case http.MethodDelete:
			id := r.URL.Path[len("/api/v1/policy/grants/"):]
			*deletes = append(*deletes, id)
			w.WriteHeader(status[id])
		}
	}))
	t.Cleanup(srv.Close)
	log := logging.NewLoggerWithOutput(io.Discard)
	token := func(context.Context) (string, error) { return "t", nil }
	return &grantManager{policyClient: policyclient.NewClient(srv.URL, token, log), logger: log}
}

func TestEnsureAgentGrant_ReportsAGrantItCouldNotDelete(t *testing.T) {
	tests := []struct {
		name    string
		status  map[string]int
		wantErr bool
	}{
		{"one delete fails", map[string]int{"old-1": http.StatusServiceUnavailable, "old-2": http.StatusNoContent}, true},
		{"a grant that is gone already", map[string]int{"old-1": http.StatusNotFound, "old-2": http.StatusNoContent}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var deletes []string
			g := staleGrantServer(t, &deletes, tt.status)
			at := AgentType{ID: "at-1", TenantID: "acme", Slug: "a", GrantScopes: []string{"mcp:x:read:use"}}

			err := g.ensureAgentGrant(context.Background(), at)

			if (err != nil) != tt.wantErr {
				t.Errorf("err = %v, want an error: %v", err, tt.wantErr)
			}
			if !slices.Contains(deletes, "old-1") || !slices.Contains(deletes, "old-2") {
				t.Errorf("deleted %v, want both old grants tried", deletes)
			}
		})
	}
}
