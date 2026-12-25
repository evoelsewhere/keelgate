package api

import (
	"errors"
	"net/http"

	platformapi "github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/routes"
)

// registerRoutesRequest is the body for POST /policy/routes/register.
// The tenant scope (global vs tenant-specific) is derived from the caller's
// platform token — it is not a caller-supplied field.
type registerRoutesRequest struct {
	Service string                    `json:"service"`
	Routes  []routes.RouteScope       `json:"routes"`
	Scopes  []routes.ScopeDeclaration `json:"scopes,omitempty"`
	// SkipPrune upserts the declared scopes without the destructive orphan
	// prune (DeleteOrphans + PurgeScopeFromAll). Default false preserves the
	// prune-on-publish behavior. Honored only for global (SYSTEM) registrations
	// — tenant registrations never prune.
	SkipPrune bool `json:"skip_prune,omitempty"`
	// PruneExcept asks for the prune although SkipPrune is set, except for the
	// scopes that start with one of these: those of something the service still
	// has and does not declare now. SkipPrune beside it holds back a policy
	// service of an earlier version, which does not read this field.
	PruneExcept []string `json:"prune_except,omitempty"`
}

// handleListRoutes handles GET /policy/routes.
// Returns all registered route→scope mappings.
// Any authenticated principal can read routes — the data is not sensitive
// and platform-admins need visibility for the policy dashboard.
func (c *Controller) handleListRoutes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if _, ok := c.claimsFromContext(w, r); !ok {
		return
	}

	platformapi.JSON(ctx, w, c.logger, http.StatusOK,
		map[string]any{"registrations": c.svc.ListRoutes()})
}

// handleRegisterRoutes handles POST /policy/routes/register.
// The caller's principal type determines registration scope:
//   - SYSTEM → global registration (compiled into every tenant bundle)
//   - SERVICE → tenant-scoped registration (compiled into that tenant's bundle only;
//     it may not declare scopes, and all required_scopes must already exist)
//
// Either way the caller may only register its own service's routes.
// AGENT and HUMAN principals are rejected — route registration is a service-only operation.
func (c *Controller) handleRegisterRoutes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	claims, ok := c.claimsFromContext(w, r)
	if !ok {
		return
	}

	var tenantID string
	switch claims.Keelgate.PrincipalType {
	case token.PrincipalTypeSystem:
		tenantID = ""
	case token.PrincipalTypeService:
		tenantID = claims.Keelgate.TenantID
	default:
		platformapi.ErrorResponse(ctx, w, c.logger,
			platformapi.ForbiddenError(platformapi.ErrCodeForbidden,
				"route registration requires a SYSTEM or SERVICE principal", nil), nil)
		return
	}

	var req registerRoutesRequest
	if !platformapi.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}

	// A registration publishes routes, scopes, or both. Scopes alone suit a
	// service whose routes stay unpublished.
	if req.Service == "" || (len(req.Routes) == 0 && len(req.Scopes) == 0) {
		platformapi.ErrorResponse(ctx, w, c.logger,
			platformapi.ValidationError(platformapi.ErrCodeMissingField,
				"service and routes or scopes are required", nil), nil)
		return
	}

	// A caller registers, and so prunes, only its own service's routes and scopes.
	// A SYSTEM token names its component in display_name; a SERVICE token names itself in sub.
	if req.Service != ownService(claims) {
		platformapi.ErrorResponse(ctx, w, c.logger,
			platformapi.ForbiddenError(platformapi.ErrCodeForbidden,
				"service identity mismatch: cannot register routes for another service", nil), nil)
		return
	}

	prune := !req.SkipPrune || len(req.PruneExcept) > 0
	if err := c.svc.RegisterRoutesWithPrune(ctx, req.Service, tenantID, req.Routes, req.Scopes, prune, req.PruneExcept...); err != nil {
		platformapi.ErrorResponse(ctx, w, c.logger, routesErrorResponse(err), err)
		return
	}

	platformapi.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
}

// ownService is the service name the caller may register routes under.
func ownService(claims *token.PlatformClaims) string {
	if claims.Keelgate.PrincipalType == token.PrincipalTypeSystem {
		return claims.Keelgate.DisplayName
	}
	return claims.Subject
}

func routesErrorResponse(err error) *platformapi.APIError {
	if errors.Is(err, ErrTenantScopeDeclaration) {
		return platformapi.ForbiddenError(platformapi.ErrCodeForbidden, ErrTenantScopeDeclaration.Error(), nil)
	}
	if errors.Is(err, ErrInvalidRegistration) {
		return platformapi.ValidationError(platformapi.ErrCodeInvalidField, err.Error(), nil)
	}
	var scopeErr *ScopeVocabularyError
	if isScopeVocabularyError(err, &scopeErr) {
		return platformapi.ValidationError(platformapi.ErrCodeInvalidField,
			"scope '"+scopeErr.Scope+"' is not in the scope vocabulary",
			map[string]any{"scope": scopeErr.Scope})
	}
	return platformapi.InternalError(platformapi.ErrCodeDatabaseError, "route registration failed", nil)
}
