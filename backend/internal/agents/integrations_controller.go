package agents

import (
	"errors"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// IntegrationController serves the integrations of the caller's tenant: the
// list and detail, and with WithAuthoring the routes that connect GitHub in
// the console. A declared integration has no write route.
type IntegrationController struct {
	revoked      mw.RevocationChecker
	integrations *IntegrationService
	authoring    *IntegrationAuthoring
	verifier     *token.Verifier
	eval         policy.Evaluator
	routes       []routescopes.RouteScope
	basePath     string
	logger       logging.Logger
}

// NewIntegrationController constructs the integration read controller.
func NewIntegrationController(
	integrations *IntegrationService,
	verifier *token.Verifier,
	revoked mw.RevocationChecker,
	eval policy.Evaluator,
	routes []routescopes.RouteScope,
	basePath string,
	logger logging.Logger,
) *IntegrationController {
	if revoked == nil {
		panic("agents.NewIntegrationController requires the list of revoked tokens")
	}
	return &IntegrationController{integrations: integrations, verifier: verifier, revoked: revoked, eval: eval, routes: routes, basePath: basePath, logger: logger}
}

// GroupedBy returns the route group prefix for this controller.
func (c *IntegrationController) GroupedBy() string { return "" }

// Middleware verifies the platform JWT, then enforces the route's scope.
func (c *IntegrationController) Middleware() mw.MiddlewareHandler {
	return mw.MiddlewareChain(
		mw.AuthMiddlewareWithRevocation(c.verifier, c.revoked, c.logger),
		mw.ScopeEnforcementMiddleware(c.eval, c.routes, c.basePath, c.logger),
	)
}

// Boot registers the read routes, and the write routes when authoring is wired.
func (c *IntegrationController) Boot(mux *api.Mux) {
	mux.Handle("GET /api/v1/integrations", c.handleList)
	mux.Handle("GET /api/v1/integrations/{name}", c.handleGet)
	if c.authoring != nil {
		c.bootWrites(mux)
	}
}

func (c *IntegrationController) handleList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := token.ClaimsFromContext(ctx)
	if !ok || claims.Keelgate.TenantID == "" {
		api.ErrorResponse(ctx, w, c.logger, api.UnauthorizedError(api.ErrCodeUnauthorized, "missing tenant in token", nil), nil)
		return
	}
	list, err := c.integrations.List(ctx, claims.Keelgate.TenantID)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to list integrations", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{
		"integrations": list, "api_authoring": c.integrations.APIAuthoring(claims.Keelgate.TenantID),
	})
}

func (c *IntegrationController) handleGet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := token.ClaimsFromContext(ctx)
	if !ok || claims.Keelgate.TenantID == "" {
		api.ErrorResponse(ctx, w, c.logger, api.UnauthorizedError(api.ErrCodeUnauthorized, "missing tenant in token", nil), nil)
		return
	}
	item, err := c.integrations.Get(ctx, claims.Keelgate.TenantID, r.PathValue("name"))
	switch {
	case errors.Is(err, ErrIntegrationNotFound):
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "integration not found", nil), nil)
	case err != nil:
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to read integration", nil), err)
	default:
		api.JSON(ctx, w, c.logger, http.StatusOK, item)
	}
}
