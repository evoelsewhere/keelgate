package agents

import (
	"context"
	"errors"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// The routes of the connections, MCP servers and OAuth clients. No request body
// here is logged: several carry a credential.

// maxItemBody bounds a request body; a certificate authority is the largest field.
const maxItemBody = 64 << 10

const (
	errCodeCredentialRequired = "credential_required"
	errCodeClientIDTaken      = "client_id_taken"
	errCodeInUse              = "in_use"
)

// ConsoleItemController serves the connections, MCP servers and OAuth clients
// of the caller's tenant.
type ConsoleItemController struct {
	revoked  mw.RevocationChecker
	items    *ConsoleItems
	verifier *token.Verifier
	eval     policy.Evaluator
	routes   []routescopes.RouteScope
	basePath string
	logger   logging.Logger
}

// NewConsoleItemController constructs the controller.
func NewConsoleItemController(
	items *ConsoleItems,
	verifier *token.Verifier,
	revoked mw.RevocationChecker,
	eval policy.Evaluator,
	routes []routescopes.RouteScope,
	basePath string,
	logger logging.Logger,
) *ConsoleItemController {
	if revoked == nil {
		panic("agents.NewConsoleItemController requires the list of revoked tokens")
	}
	return &ConsoleItemController{items: items, verifier: verifier, revoked: revoked, eval: eval, routes: routes, basePath: basePath, logger: logger}
}

// GroupedBy returns the route group prefix for this controller.
func (c *ConsoleItemController) GroupedBy() string { return "" }

// Middleware verifies the platform JWT, then enforces the route's scope.
func (c *ConsoleItemController) Middleware() mw.MiddlewareHandler {
	return mw.MiddlewareChain(
		mw.AuthMiddlewareWithRevocation(c.verifier, c.revoked, c.logger),
		mw.ScopeEnforcementMiddleware(c.eval, c.routes, c.basePath, c.logger),
	)
}

// Boot registers the routes.
func (c *ConsoleItemController) Boot(mux *api.Mux) {
	mux.Handle("GET /api/v1/connections", listRoute(c, "connections", c.items.Connections))
	mux.Handle("POST /api/v1/connections", createRoute(c, c.items.CreateConnection))
	mux.Handle("PATCH /api/v1/connections/{name}", changeRoute(c, c.items.UpdateConnection))
	mux.Handle("DELETE /api/v1/connections/{name}", c.deleteRoute(v1.KindConnection))

	mux.Handle("GET /api/v1/mcp-servers", listRoute(c, "mcp_servers", c.items.MCPServers))
	mux.Handle("POST /api/v1/mcp-servers", createRoute(c, c.items.CreateMCPServer))
	mux.Handle("PATCH /api/v1/mcp-servers/{name}", changeRoute(c, c.items.UpdateMCPServer))
	mux.Handle("DELETE /api/v1/mcp-servers/{name}", c.deleteRoute(v1.KindMCPServer))

	mux.Handle("GET /api/v1/oauth-clients", listRoute(c, "oauth_clients", c.items.OAuthClients))
	mux.Handle("POST /api/v1/oauth-clients", createRoute(c, c.items.CreateOAuthClient))
	mux.Handle("PATCH /api/v1/oauth-clients/{name}", changeRoute(c, c.items.UpdateOAuthClient))
	mux.Handle("DELETE /api/v1/oauth-clients/{name}", c.deleteRoute(v1.KindOAuthClient))
}

// caller returns the tenant and principal of the request, or answers 401.
func (c *ConsoleItemController) caller(w http.ResponseWriter, r *http.Request) (tenantID, principalID string, ok bool) {
	ctx := r.Context()
	claims, ok := token.ClaimsFromContext(ctx)
	if !ok || claims.Keelgate.TenantID == "" || claims.Subject == "" {
		api.ErrorResponse(ctx, w, c.logger, api.UnauthorizedError(api.ErrCodeUnauthorized, "missing tenant in token", nil), nil)
		return "", "", false
	}
	return claims.Keelgate.TenantID, claims.Subject, true
}

func listRoute[T any](c *ConsoleItemController, key string, list func(context.Context, string) ([]T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, _, ok := c.caller(w, r)
		if !ok {
			return
		}
		items, err := list(r.Context(), tenantID)
		if err != nil {
			c.refused(w, r, err)
			return
		}
		api.JSON(r.Context(), w, c.logger, http.StatusOK, map[string]any{key: items, "api_authoring": c.items.APIAuthoring(tenantID)})
	}
}

func createRoute[Q, T any](c *ConsoleItemController, create func(context.Context, string, string, Q) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, principalID, ok := c.caller(w, r)
		if !ok {
			return
		}
		var req Q
		r.Body = http.MaxBytesReader(w, r.Body, maxItemBody)
		if !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
			return
		}
		item, err := create(r.Context(), tenantID, principalID, req)
		if err != nil {
			c.refused(w, r, err)
			return
		}
		api.JSON(r.Context(), w, c.logger, http.StatusCreated, item)
	}
}

func changeRoute[Q, T any](c *ConsoleItemController, change func(context.Context, string, string, string, Q) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, principalID, ok := c.caller(w, r)
		if !ok {
			return
		}
		var req Q
		r.Body = http.MaxBytesReader(w, r.Body, maxItemBody)
		if !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
			return
		}
		item, err := change(r.Context(), tenantID, principalID, r.PathValue("name"), req)
		if err != nil {
			c.refused(w, r, err)
			return
		}
		api.JSON(r.Context(), w, c.logger, http.StatusOK, item)
	}
}

func (c *ConsoleItemController) deleteRoute(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, _, ok := c.caller(w, r)
		if !ok {
			return
		}
		if err := c.items.Delete(r.Context(), tenantID, kind, r.PathValue("name")); err != nil {
			c.refused(w, r, err)
			return
		}
		api.NoBody(w, http.StatusNoContent)
	}
}

// refused answers a failed request.
func (c *ConsoleItemController) refused(w http.ResponseWriter, r *http.Request, err error) {
	ctx := r.Context()
	if declarative.WriteRefusal(ctx, w, c.logger, err) {
		return
	}
	var refusal *IntegrationRefusal
	var used *ItemInUse
	var apiErr *api.APIError
	var logged error
	switch {
	case errors.As(err, &refusal) && refusal.Conflict:
		apiErr = api.ConflictError(api.ErrCodeConflict, refusal.Message, nil)
	case errors.As(err, &refusal):
		apiErr = api.ValidationError(api.ErrCodeValidationFailed, refusal.Message, nil)
	case errors.As(err, &used):
		apiErr = api.ConflictError(errCodeInUse, used.Error(), map[string]any{"agents": used.Agents, "others": used.Others})
	case errors.Is(err, errCredentialRequired):
		apiErr = &api.APIError{Code: errCodeCredentialRequired, Message: errCredentialRequired.Error(), StatusCode: http.StatusUnprocessableEntity}
	case errors.Is(err, errClientIDTaken):
		apiErr = api.ConflictError(errCodeClientIDTaken, errClientIDTaken.Error(), nil)
	case errors.Is(err, errResourceNameTaken):
		apiErr = api.ConflictError(api.ErrCodeConflict, "this name is already used", nil)
	case errors.Is(err, ErrResourceVersion):
		apiErr = api.ConflictError(api.ErrCodeConflict, ErrResourceVersion.Error(), nil)
	case errors.Is(err, ErrResourceNotFound):
		apiErr = api.NotFoundError(api.ErrCodeResourceNotFound, ErrResourceNotFound.Error(), nil)
	default:
		apiErr, logged = api.InternalError(api.ErrCodeInternalError, "the request failed", nil), err
	}
	api.ErrorResponse(ctx, w, c.logger, apiErr, logged)
}
