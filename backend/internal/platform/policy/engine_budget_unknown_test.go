package policy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// A tenant without a bundle has no limit. A bundle that cannot be read says
// nothing about limits, and the caller must be able to tell the two apart.
func TestCheckBudget_TellsNoBundleFromAnUnreadableOne(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    []byte
		wantErr bool
		// listErr is what the two lists for admins want: a bundle without budgets has none.
		listErr bool
	}{
		{name: "the tenant has no bundle", status: http.StatusNotFound},
		{name: "the policy service fails", status: http.StatusInternalServerError, wantErr: true, listErr: true},
		{name: "the bundle has no budget policy", status: http.StatusOK, body: testBundle(t, 1), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write(tt.body)
			}))
			t.Cleanup(srv.Close)
			e := newEngine(srv.URL, time.Hour, logging.NewLoggerWithOutput(io.Discard))

			got, err := e.CheckBudget(context.Background(), "tenant-1", BudgetCheckRequest{PrincipalID: "user-1", PrincipalType: "HUMAN"})
			if (err != nil) != tt.wantErr {
				t.Errorf("err = %v, want an error: %v", err, tt.wantErr)
			}
			if !got.Allow || got.HasLimit {
				t.Errorf("result = %+v, want a call allowed and no limit named", got)
			}
			if principals, roles, err := e.ListBudgets(context.Background(), "tenant-1"); (err != nil) != tt.listErr || len(principals)+len(roles) != 0 {
				t.Errorf("ListBudgets = %v, %v, %v, want none and an error: %v", principals, roles, err, tt.listErr)
			}
			if tenantCap, err := e.GetTenantBudget(context.Background(), "tenant-1"); (err != nil) != tt.listErr || tenantCap != nil {
				t.Errorf("GetTenantBudget = %v, %v, want none and an error: %v", tenantCap, err, tt.listErr)
			}
		})
	}
}
