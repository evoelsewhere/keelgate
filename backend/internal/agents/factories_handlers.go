package agents

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
)

// SetFactories installs the factories.
func (c *Controller) SetFactories(s *FactoryService) { c.factories = s }

func (c *Controller) bootFactories(mux *api.Mux) {
	if c.factories == nil {
		return
	}
	mux.Handle("GET /api/v1/factories", c.handleListFactories)
	mux.Handle("POST /api/v1/factories", c.handleCreateFactory)
	mux.Handle("GET /api/v1/factories/{id}", c.handleGetFactory)
	mux.Handle("PATCH /api/v1/factories/{id}", c.handleUpdateFactory)
	mux.Handle("DELETE /api/v1/factories/{id}", c.handleDeleteFactory)
	mux.Handle("GET /api/v1/factories/{id}/activity", c.handleFactoryActivity)
	mux.Handle("GET /api/v1/factories/{id}/limit", c.handleGetFactoryLimit)
	mux.Handle("PUT /api/v1/factories/{id}/limit", c.handleSetFactoryLimit)
	mux.Handle("GET /internal/factories/{id}/limit", c.handleFactoryLimitOf)
}

func (c *Controller) handleListFactories(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	factories, err := c.factories.List(ctx, tenantFromContext(ctx))
	if err != nil {
		c.factoryRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"factories": factories})
}

func (c *Controller) handleGetFactory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f, err := c.factories.Get(ctx, tenantFromContext(ctx), r.PathValue("id"))
	c.factoryAnswer(ctx, w, http.StatusOK, f, err)
}

func (c *Controller) handleCreateFactory(w http.ResponseWriter, r *http.Request) {
	tenantID, by, ok := consoleWriter(w, r, c.logger)
	if !ok {
		return
	}
	ctx := r.Context()
	var body FactoryWrite
	if !api.DecodeJSON(ctx, r, w, c.logger, &body) {
		return
	}
	f, err := c.factories.Create(ctx, tenantID, by, body)
	c.factoryAnswer(ctx, w, http.StatusCreated, f, err)
}

func (c *Controller) handleUpdateFactory(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := consoleWriter(w, r, c.logger)
	if !ok {
		return
	}
	ctx := r.Context()
	var body FactoryChange
	if !api.DecodeJSON(ctx, r, w, c.logger, &body) {
		return
	}
	f, err := c.factories.Update(ctx, tenantID, r.PathValue("id"), body)
	c.factoryAnswer(ctx, w, http.StatusOK, f, err)
}

func (c *Controller) handleGetFactoryLimit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	state, err := c.factories.Limit(ctx, tenantFromContext(ctx), r.PathValue("id"))
	if err != nil {
		c.factoryRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, state)
}

// factoryLimitCaller is the SYSTEM principal that holds triggers to the limits of factories.
const factoryLimitCaller = "keelgate-triggers"

// handleFactoryLimitOf handles GET /internal/factories/{id}/limit?tenant=, whoever may see the factory.
func (c *Controller) handleFactoryLimitOf(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !mw.IsSystemCaller(ctx, factoryLimitCaller) {
		api.ErrorResponse(ctx, w, c.logger, api.ForbiddenError(api.ErrCodeForbidden, "caller is not authorized to read the limits of factories", nil), nil)
		return
	}
	limits, err := c.factories.store.FactoryLimitsOf(ctx, r.URL.Query().Get("tenant"))
	if err != nil {
		c.factoryRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"limit": limits[r.PathValue("id")]})
}

// handleSetFactoryLimit handles PUT /api/v1/factories/{id}/limit. A limit that stops agents is a 409 that lists them, until the
// body agrees.
func (c *Controller) handleSetFactoryLimit(w http.ResponseWriter, r *http.Request) {
	tenantID, by, ok := consoleWriter(w, r, c.logger)
	if !ok {
		return
	}
	ctx := r.Context()
	var body FactoryLimitWrite
	if !api.DecodeJSON(ctx, r, w, c.logger, &body) {
		return
	}
	state, err := c.factories.SetLimit(ctx, tenantID, r.PathValue("id"), by, body)
	if stops, stopped := errors.AsType[*limitStopsError](err); stopped {
		api.ErrorResponse(ctx, w, c.logger, api.ConflictError(api.ErrCodeConflict, stops.Error(), map[string]any{"reason": "stops_agents", "agents": stops.agents}), nil)
		return
	}
	if err != nil {
		c.factoryRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, state)
}

// handleDeleteFactory handles DELETE /api/v1/factories/{id}. With agents=general its agents go to General.
func (c *Controller) handleDeleteFactory(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := consoleWriter(w, r, c.logger)
	if !ok {
		return
	}
	ctx := r.Context()
	if err := c.factories.Delete(ctx, tenantID, r.PathValue("id"), r.URL.Query().Get("agents") == GeneralFactory); err != nil {
		c.factoryRefused(ctx, w, err)
		return
	}
	api.NoBody(w, http.StatusNoContent)
}

// handleFactoryActivity handles GET /api/v1/factories/{id}/activity and the same of an import, which has its factory's id.
func (c *Controller) handleFactoryActivity(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f, err := c.factories.Get(ctx, tenantFromContext(ctx), r.PathValue("id"))
	if err != nil {
		c.factoryRefused(ctx, w, err)
		return
	}
	out, err := c.runs.FactoryActivity(ctx, f, time.Now())
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to read what the agents of the factory did", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}

func (c *Controller) factoryAnswer(ctx context.Context, w http.ResponseWriter, status int, f *Factory, err error) {
	if err != nil {
		c.factoryRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, status, f)
}

func (c *Controller) factoryRefused(ctx context.Context, w http.ResponseWriter, err error) {
	if declarative.WriteRefusal(ctx, w, c.logger, err) {
		return
	}
	var refusal *api.APIError
	switch {
	case errors.Is(err, ErrNotFound):
		refusal = api.NotFoundError(api.ErrCodeResourceNotFound, "factory not found", nil)
	case errors.Is(err, ErrIdentityModeWriteForbidden):
		refusal = api.ForbiddenError(api.ErrCodeForbidden, "you may not do this with the factory: only who manages it may, or who may write every agent", nil)
	case errors.Is(err, errFactoryName), errors.Is(err, errFactoryDescription), errors.Is(err, errFactoriesFull), errors.Is(err, errInvalidLimit):
		refusal = api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil)
	case errors.Is(err, errFactoryNameTaken), errors.Is(err, errFactoryGeneral), errors.Is(err, errFactoryImported), errors.Is(err, errFactoryHoldsAgents), errors.Is(err, errLimitGeneral):
		refusal = api.ConflictError(api.ErrCodeConflict, err.Error(), nil)
	case errors.Is(err, errFactoryManager):
		refusal = api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, errFactoryManager.Error(), nil)
	default:
		refusal = api.InternalError(api.ErrCodeInternalError, "factories are not available", nil)
	}
	api.ErrorResponse(ctx, w, c.logger, refusal, err)
}
