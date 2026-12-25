package inferencegw

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// A limit on each run holds only when the call names an open run of the agent.
func TestCheckBudget_ALimitOnRunsNeedsARunOfTheAgent(t *testing.T) {
	t.Parallel()
	perRun := []policy.BudgetCategory{{Source: "grant", ID: "g", ResetCadence: "monthly", PerRunLimitUSD: 5}}
	perMonth := []policy.BudgetCategory{{Source: "grant", ID: "g", ResetCadence: "monthly", LimitUSD: 5}}
	agent := principal{TenantID: "t1", PrincipalID: "agent:t1/coder", PrincipalType: "AGENT"}
	person := principal{TenantID: "t1", PrincipalID: "user-1", PrincipalType: "HUMAN"}
	for _, tc := range []struct {
		name    string
		p       principal
		budget  []policy.BudgetCategory
		run     string
		repoErr error
		refused bool
	}{
		{"its own run", agent, perRun, "run-1", nil, false},
		{"no run", agent, perRun, "", nil, true},
		{"a run that does not exist", agent, perRun, "run-9", nil, true},
		{"a run of another agent", agent, perRun, "run-2", nil, true},
		{"runs cannot be read", agent, perRun, "run-1", errors.New("connection lost"), false},
		{"no run and no limit on runs", agent, perMonth, "", nil, false},
		{"a person has no runs", person, perRun, "", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			usage := &mockInferenceUsageRepository{agentRuns: map[string]string{"run-1": "coder", "run-2": "writer"}, agentRunsErr: tc.repoErr}
			svc := NewService(&stubEvaluator{budgetCategories: tc.budget}, buildTestRouter(nil), NewNopPricingCache(), usage, &mockSpendCounter{}, logging.NewLoggerWithOutput(io.Discard))
			path := "/v1/messages"
			if tc.run != "" {
				path = "/run/" + tc.run + path
			}
			claims := agentClaims("t1")
			if tc.p.PrincipalType != "AGENT" {
				claims = testClaims("t1")
			}
			var err error
			h := mw.StripRunPrefix(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { err = svc.checkBudget(r.Context(), tc.p) }))
			req := httptest.NewRequest(http.MethodPost, path, nil)
			h.ServeHTTP(httptest.NewRecorder(), req.WithContext(token.WithClaims(req.Context(), claims)))
			if got := errors.Is(err, ErrBudgetExceeded); got != tc.refused {
				t.Errorf("err = %v, want refused = %v", err, tc.refused)
			}
		})
	}
}
