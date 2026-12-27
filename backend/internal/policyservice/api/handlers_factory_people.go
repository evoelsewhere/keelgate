package api

import (
	"context"
	"net/http"

	platformapi "github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// setFactoryRoleRequest is the body of PUT /policy/factories/{id}/people/{principal_id}.
type setFactoryRoleRequest struct {
	Role string `json:"role"`
}

// handleFactoryPeople handles GET /policy/factories/{id}/people.
func (c *Controller) handleFactoryPeople(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := c.claimsFromContext(w, r)
	if !ok {
		return
	}
	if !c.managesPeople(ctx, w, claims, r.PathValue("id"), "platform:grants:read") {
		return
	}
	people, err := c.svc.FactoryPeople(ctx, claims.Keelgate.TenantID, r.PathValue("id"))
	if err != nil {
		platformapi.ErrorResponse(ctx, w, c.logger, platformapi.InternalError(platformapi.ErrCodeInternalError, "failed to read the people of the factory", nil), err)
		return
	}
	platformapi.JSON(ctx, w, c.logger, http.StatusOK, people)
}

// handleSetFactoryRole handles PUT /policy/factories/{id}/people/{principal_id}. The caller holds what they give.
func (c *Controller) handleSetFactoryRole(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := c.claimsFromContext(w, r)
	if !ok {
		return
	}
	var req setFactoryRoleRequest
	if !platformapi.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	role, known := policy.FactoryRoleNamed(req.Role)
	if !known {
		platformapi.ErrorResponse(ctx, w, c.logger,
			platformapi.ValidationError(platformapi.ErrCodeInvalidField, "role is not one that a factory has", map[string]any{"field": "role"}), nil)
		return
	}
	id, principalID := r.PathValue("id"), r.PathValue("principal_id")
	if len(principalID) > 255 {
		platformapi.ErrorResponse(ctx, w, c.logger,
			platformapi.ValidationError(platformapi.ErrCodeInvalidField, "principal_id must not exceed 255 characters", nil), nil)
		return
	}
	if !c.managesPeople(ctx, w, claims, id, "platform:grants:write") {
		return
	}
	if !c.enforceScopeCeiling(ctx, w, claims, role.Scopes(id)) {
		return
	}
	if err := c.svc.SetFactoryRole(ctx, claims.Keelgate.TenantID, id, principalID, &role); err != nil {
		platformapi.ErrorResponse(ctx, w, c.logger, grantErrorResponse(err), err)
		return
	}
	platformapi.JSON(ctx, w, c.logger, http.StatusOK, factoryPerson{PrincipalID: principalID, Role: req.Role})
}

// handleRemoveFactoryRole handles DELETE /policy/factories/{id}/people/{principal_id}. What the person holds elsewhere stays.
func (c *Controller) handleRemoveFactoryRole(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := c.claimsFromContext(w, r)
	if !ok || c.refuseDelegated(ctx, w) {
		return
	}
	if !c.managesPeople(ctx, w, claims, r.PathValue("id"), "platform:grants:write") {
		return
	}
	if err := c.svc.SetFactoryRole(ctx, claims.Keelgate.TenantID, r.PathValue("id"), r.PathValue("principal_id"), nil); err != nil {
		platformapi.ErrorResponse(ctx, w, c.logger, grantErrorResponse(err), err)
		return
	}
	platformapi.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
}

// managesPeople writes 403 for a caller who neither manages the factory nor holds wide, the scope over all grants. The routes
// ask for no scope, since the table of routes cannot name the factory.
func (c *Controller) managesPeople(ctx context.Context, w http.ResponseWriter, claims *token.PlatformClaims, factoryID, wide string) bool {
	if claims.Keelgate.PrincipalType == token.PrincipalTypeSystem {
		return true
	}
	held, err := c.callerEffectiveScopes(ctx, claims)
	if err != nil {
		platformapi.ErrorResponse(ctx, w, c.logger, platformapi.InternalError(platformapi.ErrCodeInternalError, "failed to resolve caller scopes", nil), err)
		return false
	}
	manage := policy.FactoryScope(factoryID, policy.FactoryManage)
	if len(uncoveredScopes(held, []string{manage})) > 0 && len(uncoveredScopes(held, []string{wide})) > 0 {
		platformapi.ErrorResponse(ctx, w, c.logger,
			platformapi.ForbiddenError(platformapi.ErrCodeForbidden, "only who manages this factory may do this: it needs "+manage+" or "+wide, nil), nil)
		return false
	}
	return true
}
