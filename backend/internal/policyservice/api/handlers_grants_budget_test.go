package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/grants"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/roles"
)

// recordingEval answers every Check with one decision and keeps the scopes asked for.
type recordingEval struct {
	policy.Evaluator
	allow bool
	asked []string
}

func (e *recordingEval) Check(_ context.Context, in policy.CheckInput) (policy.Result, error) {
	e.asked = append(e.asked, in.ResourceType+":"+strings.Join(in.PathSegments, ":")+":"+in.Action)
	return policy.Result{Allow: e.allow}, nil
}

// The route asks for platform:grants:write only, so the handler has to ask for
// the budget scope when the new grant carries a budget.
func TestCreateGrant_BudgetNeedsBudgetsWrite(t *testing.T) {
	const budget = `,"budget":{"limit_usd":50,"reset_cadence":"monthly"}`
	const perRun = `,"budget":{"per_run_limit_usd":5}`
	budgetScope := []string{"platform:budgets:write"}

	cases := []struct {
		name         string
		caller       token.PrincipalType
		budget       string
		budgetsWrite bool
		wantStatus   int
		wantAsked    []string
	}{
		{"budget without the scope", token.PrincipalTypeHuman, budget, false, http.StatusForbidden, budgetScope},
		{"per-run limit without the scope", token.PrincipalTypeHuman, perRun, false, http.StatusForbidden, budgetScope},
		{"budget with the scope", token.PrincipalTypeHuman, budget, true, http.StatusCreated, budgetScope},
		{"no budget", token.PrincipalTypeHuman, "", false, http.StatusCreated, nil},
		{"a SYSTEM caller is not asked", token.PrincipalTypeSystem, budget, false, http.StatusCreated, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &writeRecordingGrants{}
			logger := logging.NewLoggerWithOutput(io.Discard)
			svc := &Service{grantRepo: repo, vocabRepo: anyScopeVocab{}, roleRepo: fixedRoles{}, logger: logger, rebuild: &countingKicker{}}
			eval := &recordingEval{allow: tc.budgetsWrite}
			c := &Controller{svc: svc, eval: eval, logger: logger}

			body := `{"principal_type":"HUMAN","principal_id":"p1","scopes":["inference:invoke"],"tenant_id":"t1"` + tc.budget + `}`
			req := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(body))
			claims := &token.PlatformClaims{
				RegisteredClaims: jwt.RegisteredClaims{Subject: "caller-1"},
				Keelgate:         token.KeelgateClaims{PrincipalType: tc.caller, TenantID: "t1"},
			}
			w := httptest.NewRecorder()
			c.handleCreateGrant(w, req.WithContext(token.WithClaims(req.Context(), claims)))

			if w.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d (body %s)", w.Code, tc.wantStatus, w.Body)
			}
			wantCreated := 0
			if tc.wantStatus == http.StatusCreated {
				wantCreated = 1
			} else if !strings.Contains(w.Body.String(), "platform:budgets:write") {
				t.Errorf("body %s does not name the missing scope", w.Body)
			}
			if repo.created != wantCreated {
				t.Errorf("grants created = %d, want %d", repo.created, wantCreated)
			}
			if !slices.Equal(eval.asked, tc.wantAsked) {
				t.Errorf("scopes asked = %v, want %v", eval.asked, tc.wantAsked)
			}
		})
	}
}

// A delegation_required grant denies its principal every direct call, so a
// person holding one, an administrator included, loses all access.
func TestCreateGrant_DelegationRequiredIsTheSystemsForAnAgent(t *testing.T) {
	cases := []struct {
		name       string
		caller     token.PrincipalType
		principal  string
		wantStatus int
	}{
		{"a person marks a person", token.PrincipalTypeHuman, "HUMAN", http.StatusForbidden},
		{"the system marks a person", token.PrincipalTypeSystem, "HUMAN", http.StatusForbidden},
		{"the system marks a key", token.PrincipalTypeSystem, "PAT", http.StatusForbidden},
		{"the system marks an agent", token.PrincipalTypeSystem, "AGENT", http.StatusCreated},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &writeRecordingGrants{}
			logger := logging.NewLoggerWithOutput(io.Discard)
			svc := &Service{grantRepo: repo, vocabRepo: anyScopeVocab{}, roleRepo: fixedRoles{}, logger: logger, rebuild: &countingKicker{}}
			c := &Controller{svc: svc, eval: &recordingEval{allow: true}, logger: logger}

			body := `{"principal_type":"` + tc.principal + `","principal_id":"p1","scopes":["inference:invoke"],"tenant_id":"t1","delegation_required":true}`
			req := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(body))
			claims := &token.PlatformClaims{
				RegisteredClaims: jwt.RegisteredClaims{Subject: "caller-1"},
				Keelgate:         token.KeelgateClaims{PrincipalType: tc.caller, TenantID: "t1"},
			}
			w := httptest.NewRecorder()
			c.handleCreateGrant(w, req.WithContext(token.WithClaims(req.Context(), claims)))

			if w.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d (body %s)", w.Code, tc.wantStatus, w.Body)
			}
			if created := tc.wantStatus == http.StatusCreated; (repo.created == 1) != created {
				t.Errorf("grants created = %d", repo.created)
			}
		})
	}
}

// budgetedRole is a stored role, with a budget when budget is set.
type budgetedRole struct {
	roles.Repository
	budget  *roles.BudgetAssignment
	deleted int
}

func (r *budgetedRole) GetByRole(_ context.Context, tenantID, role string) (*roles.RoleEntry, error) {
	return &roles.RoleEntry{TenantID: tenantID, Role: role, Source: "api", Budget: r.budget}, nil
}

func (r *budgetedRole) Delete(context.Context, string, string) error {
	r.deleted++
	return nil
}

// Deleting a role removes its budget, and the role can then be created again
// without one, so the delete needs the scope that changes the budget.
func TestDeleteRole_WithABudgetNeedsBudgetsWrite(t *testing.T) {
	budget := &roles.BudgetAssignment{LimitUSD: 50, ResetCadence: "monthly"}
	cases := []struct {
		name       string
		caller     token.PrincipalType
		budget     *roles.BudgetAssignment
		allowed    bool
		wantStatus int
	}{
		{"budget without the scope", token.PrincipalTypeHuman, budget, false, http.StatusForbidden},
		{"budget with the scope", token.PrincipalTypeHuman, budget, true, http.StatusNoContent},
		{"no budget", token.PrincipalTypeHuman, nil, false, http.StatusNoContent},
		{"a SYSTEM caller is not asked", token.PrincipalTypeSystem, budget, false, http.StatusNoContent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &budgetedRole{budget: tc.budget}
			logger := logging.NewLoggerWithOutput(io.Discard)
			svc := &Service{roleRepo: repo, logger: logger, rebuild: &countingKicker{}}
			c := &Controller{svc: svc, eval: &recordingEval{allow: tc.allowed}, logger: logger, registry: fakeRegistry{}}

			req := httptest.NewRequest(http.MethodDelete, "/?tenant_id=t1", nil)
			req.SetPathValue("role", "engineer")
			claims := &token.PlatformClaims{
				RegisteredClaims: jwt.RegisteredClaims{Subject: "caller-1"},
				Keelgate:         token.KeelgateClaims{PrincipalType: tc.caller, TenantID: "t1"},
			}
			w := httptest.NewRecorder()
			c.handleDeleteRole(w, req.WithContext(token.WithClaims(req.Context(), claims)))

			if w.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d (body %s)", w.Code, tc.wantStatus, w.Body)
			}
			if deleted := tc.wantStatus == http.StatusNoContent; (repo.deleted == 1) != deleted {
				t.Errorf("roles deleted = %d", repo.deleted)
			}
		})
	}
}

// storedGrant is one stored grant of a person, with a budget when budget is set.
type storedGrant struct {
	grants.Repository
	budget  *grants.BudgetAssignment
	deleted int
}

func (r *storedGrant) GetByID(_ context.Context, id string) (*grants.Grant, error) {
	return &grants.Grant{ID: id, TenantID: "t1", PrincipalType: grants.PrincipalTypeHuman, PrincipalID: "p1", Budget: r.budget}, nil
}

func (r *storedGrant) Delete(context.Context, string, string) error {
	r.deleted++
	return nil
}

// Deleting a grant removes its budget, as deleting a role does.
func TestDeleteGrant_WithABudgetNeedsBudgetsWrite(t *testing.T) {
	budget := &grants.BudgetAssignment{PerRunLimitUSD: 5}
	cases := []struct {
		name       string
		caller     token.PrincipalType
		budget     *grants.BudgetAssignment
		allowed    bool
		wantStatus int
	}{
		{"budget without the scope", token.PrincipalTypeHuman, budget, false, http.StatusForbidden},
		{"budget with the scope", token.PrincipalTypeHuman, budget, true, http.StatusNoContent},
		{"no budget", token.PrincipalTypeHuman, nil, false, http.StatusNoContent},
		{"a SYSTEM caller is not asked", token.PrincipalTypeSystem, budget, false, http.StatusNoContent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &storedGrant{budget: tc.budget}
			logger := logging.NewLoggerWithOutput(io.Discard)
			svc := &Service{grantRepo: repo, logger: logger, rebuild: &countingKicker{}}
			c := &Controller{svc: svc, eval: &recordingEval{allow: tc.allowed}, logger: logger}

			req := httptest.NewRequest(http.MethodDelete, "/", nil)
			req.SetPathValue("id", "g1")
			claims := &token.PlatformClaims{
				RegisteredClaims: jwt.RegisteredClaims{Subject: "caller-1"},
				Keelgate:         token.KeelgateClaims{PrincipalType: tc.caller, TenantID: "t1"},
			}
			w := httptest.NewRecorder()
			c.handleDeleteGrant(w, req.WithContext(token.WithClaims(req.Context(), claims)))

			if w.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d (body %s)", w.Code, tc.wantStatus, w.Body)
			}
			if deleted := tc.wantStatus == http.StatusNoContent; (repo.deleted == 1) != deleted {
				t.Errorf("grants deleted = %d", repo.deleted)
			}
		})
	}
}
