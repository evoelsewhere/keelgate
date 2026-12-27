package api

import (
	"net/http"
	"slices"

	platformapi "github.com/evoelsewhere/keelgate/backend/internal/platform/api"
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
	i := slices.IndexFunc(factoryRoles, func(role factoryRole) bool { return role.name == req.Role })
	if i < 0 {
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
	if !c.enforceScopeCeiling(ctx, w, claims, factoryRoles[i].scopes(id)) {
		return
	}
	if err := c.svc.SetFactoryRole(ctx, claims.Keelgate.TenantID, id, principalID, &factoryRoles[i]); err != nil {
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
	if err := c.svc.SetFactoryRole(ctx, claims.Keelgate.TenantID, r.PathValue("id"), r.PathValue("principal_id"), nil); err != nil {
		platformapi.ErrorResponse(ctx, w, c.logger, grantErrorResponse(err), err)
		return
	}
	platformapi.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
}
