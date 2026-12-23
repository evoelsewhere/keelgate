package agents

import (
	"context"
	"errors"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// The write routes of the Graders of an agent.

// maxGraderBody bounds a request body: 32 questions with their answers fit well within it.
const maxGraderBody = 256 << 10

// SetConsoleGraders adds the routes that create, replace and delete Graders.
func (c *Controller) SetConsoleGraders(graders *ConsoleGraders) { c.graders = graders }

func (c *Controller) bootGraderWrites(mux *api.Mux) {
	if c.graders == nil {
		return
	}
	mux.Handle("GET /api/v1/agent-types/{id}/grader-models", c.handleGraderModels)
	mux.Handle("POST /api/v1/agent-types/{id}/graders", c.handleCreateGrader)
	mux.Handle("PUT /api/v1/agent-types/{id}/graders/{name}", c.handleReplaceGrader)
	mux.Handle("DELETE /api/v1/agent-types/{id}/graders/{name}", c.handleDeleteGrader)
}

// graderRefused answers a failed write of a Grader.
func (c *Controller) graderRefused(ctx context.Context, w http.ResponseWriter, err error) {
	if declarative.WriteRefusal(ctx, w, c.logger, err) {
		return
	}
	var apiErr *api.APIError
	var logged error
	switch {
	case errors.As(err, &apiErr):
	case errors.Is(err, ErrIdentityModeWriteForbidden), errors.Is(err, ErrScopeCeiling):
		apiErr = api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil)
	case errors.Is(err, errGraderVersion), errors.Is(err, ErrConflict):
		apiErr = api.ConflictError(api.ErrCodeConflict, err.Error(), nil)
	case errors.Is(err, ErrNotFound):
		apiErr = api.NotFoundError(api.ErrCodeResourceNotFound, "grader not found", nil)
	default:
		apiErr, logged = api.InternalError(api.ErrCodeInternalError, "failed to write the grader", nil), err
	}
	api.ErrorResponse(ctx, w, c.logger, apiErr, logged)
}

func (c *Controller) graderBody(w http.ResponseWriter, r *http.Request) (GraderBody, string, bool) {
	var body GraderBody
	_, principalID, ok := consoleWriter(w, r, c.logger)
	if !ok {
		return body, "", false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxGraderBody)
	return body, principalID, api.DecodeJSON(r.Context(), r, w, c.logger, &body)
}

func (c *Controller) handleGraderModels(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	models, err := c.graders.Models(ctx, r.PathValue("id"))
	if err != nil {
		c.graderRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"models": models})
}

func (c *Controller) handleCreateGrader(w http.ResponseWriter, r *http.Request) {
	body, principalID, ok := c.graderBody(w, r)
	if !ok {
		return
	}
	ctx := withCallerBearerFrom(r.Context(), r)
	out, err := c.graders.Create(ctx, principalID, r.PathValue("id"), body)
	if err != nil {
		c.graderRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusCreated, out)
}

func (c *Controller) handleReplaceGrader(w http.ResponseWriter, r *http.Request) {
	body, principalID, ok := c.graderBody(w, r)
	if !ok {
		return
	}
	ctx := withCallerBearerFrom(r.Context(), r)
	out, err := c.graders.Replace(ctx, principalID, r.PathValue("id"), r.PathValue("name"), body)
	if err != nil {
		c.graderRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}

func (c *Controller) handleDeleteGrader(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := consoleWriter(w, r, c.logger); !ok {
		return
	}
	ctx := withCallerBearerFrom(r.Context(), r)
	if err := c.graders.Delete(ctx, r.PathValue("id"), r.PathValue("name")); err != nil {
		c.graderRefused(ctx, w, err)
		return
	}
	api.NoBody(w, http.StatusNoContent)
}
