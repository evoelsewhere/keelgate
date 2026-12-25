package inferencegw

import (
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// ─── GET /v1/budgets/principals ──────────────────────────────────────────────

// handleListBudgetPrincipals handles GET /v1/budgets/principals.
//
// Returns the tenant's spend this month and per-principal budget status — budget categories,
// effective limit, current period spend, and utilization — joined from the
// compiled policy bundle, the Redis attribution counters, and the usage log.
// Requires the platform:budgets:read scope, enforced by the route registration
// in inferenceRoutes(). TenantID is always sourced from the verified JWT.
// Answers 503 budget_unknown when the budgets cannot be read, so that nobody
// takes it for a tenant that has set none.
func (c *Controller) handleListBudgetPrincipals(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	ctx, span := tracer.Start(ctx, "inferencegw.Controller.handleListBudgetPrincipals")
	defer span.End()

	p, err := principalFromClaims(ctx)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, inferenceErrorResponse(ErrTokenParseFailed), err)
		return
	}

	resp, err := c.svc.ListBudgetPrincipals(ctx, p.TenantID)
	if errors.Is(err, ErrBudgetUnknown) {
		api.ErrorResponse(ctx, w, c.logger, budgetUnknownResponse(), err)
		return
	}
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, inferenceErrorResponse(err), err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusOK, resp)
}

// ─── GET /v1/budgets/runs/{runID} ────────────────────────────────────────────

// handleGetRunBudget handles GET /v1/budgets/runs/{runID}?tenant_id=.
//
// Returns the spending ceiling that stopped the run. keelgate-agents calls it when
// a run moves to budget_exhausted. The tenant comes from the query, so only keelgate-agents may call
// it. The usage lookup is scoped to that tenant: a run outside it is a 404, as
// is a run with no reached ceiling.
func (c *Controller) handleGetRunBudget(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	ctx, span := tracer.Start(ctx, "inferencegw.Controller.handleGetRunBudget")
	defer span.End()

	if !mw.IsSystemCaller(ctx, agentsCaller) {
		api.ErrorResponse(ctx, w, c.logger, api.ForbiddenError(api.ErrCodeForbidden, "only "+agentsCaller+" may read a run's budget stop", nil), nil)
		return
	}
	runID, tenantID := r.PathValue("runID"), r.URL.Query().Get("tenant_id")
	if parsed, err := uuid.Parse(runID); err != nil || parsed.String() != runID || tenantID == "" {
		api.ErrorResponse(ctx, w, c.logger, api.BadRequestError("invalid_param", "run id must be a UUID and tenant_id is required", nil), nil)
		return
	}

	budget, err := c.svc.ReachedRunBudget(ctx, tenantID, runID)
	switch {
	case errors.Is(err, ErrNoReachedBudget):
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(inference.CodeBudgetNotReached, "no spending ceiling of this run has been reached", nil), nil)
	case errors.Is(err, ErrUsageRecordNotFound):
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError("run_usage_not_found", "the run has no inference usage in this tenant", nil), nil)
	case err != nil:
		observability.RecordFailure(span, err, errSpanRunBudget)
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to read the run's budget", nil), err)
	default:
		api.JSON(ctx, w, c.logger, http.StatusOK, budget)
	}
}

// agentsCaller is the only SYSTEM component that reads a run's budget stop and the whole list of models.
const agentsCaller = "keelgate-agents"

// errSpanRunBudget is the static span status of a failed run budget lookup.
var errSpanRunBudget = errors.New("read run budget")
