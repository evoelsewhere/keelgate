package agents

import (
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// ConnectionCatalogController serves the read-only connection catalog for the
// caller's tenant on keelgate-agents.
//
// The egress-gateway reads the same connections.json to broker connections, but it
// is a proxy the frontend does not call. keelgate-agents already serves the
// frontend its agent types, so the read-only catalog lives here. This controller
// reads the file only to render the picker.
//
// The route requires platform:connections:read, the scope the egress-gateway's
// catalog required. The list is tenant-scoped from the token, so a caller can
// never see another tenant's connections.
type ConnectionCatalogController struct {
	revoked  mw.RevocationChecker
	catalog  *ConnectionCatalog
	verifier *token.Verifier
	eval     policy.Evaluator
	routes   []routescopes.RouteScope
	basePath string
	logger   logging.Logger
}

// NewConnectionCatalogController constructs the read-only catalog controller.
func NewConnectionCatalogController(
	catalog *ConnectionCatalog,
	verifier *token.Verifier,
	revoked mw.RevocationChecker,
	eval policy.Evaluator,
	routes []routescopes.RouteScope,
	basePath string,
	logger logging.Logger,
) *ConnectionCatalogController {
	if revoked == nil {
		panic("agents.NewConnectionCatalogController requires the list of revoked tokens")
	}
	return &ConnectionCatalogController{
		catalog:  catalog,
		verifier: verifier,
		revoked:  revoked,
		eval:     eval,
		routes:   routes,
		basePath: basePath,
		logger:   logger,
	}
}

// GroupedBy returns the route group prefix for this controller.
func (c *ConnectionCatalogController) GroupedBy() string { return "" }

// Middleware verifies the platform JWT, then enforces the route's scope.
func (c *ConnectionCatalogController) Middleware() mw.MiddlewareHandler {
	return mw.MiddlewareChain(
		mw.AuthMiddlewareWithRevocation(c.verifier, c.revoked, c.logger),
		mw.ScopeEnforcementMiddleware(c.eval, c.routes, c.basePath, c.logger),
	)
}

// Boot registers the read-only catalog route.
func (c *ConnectionCatalogController) Boot(mux *api.Mux) {
	mux.Handle("GET /api/v1/connections", c.handleListConnections)
}

// handleListConnections returns the caller's tenant's connection catalog. The
// result is scoped to claims.Keelgate.TenantID read from the verified token; a
// request without a tenant is rejected 401.
func (c *ConnectionCatalogController) handleListConnections(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	claims, ok := token.ClaimsFromContext(ctx)
	if !ok || claims.Keelgate.TenantID == "" {
		api.ErrorResponse(ctx, w, c.logger,
			api.UnauthorizedError(api.ErrCodeUnauthorized, "missing tenant in token", nil), nil)
		return
	}

	conns, err := c.catalog.ListByTenant(ctx, claims.Keelgate.TenantID)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger,
			api.InternalError(api.ErrCodeInternalError, "failed to list connections", nil), err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"connections": conns})
}
