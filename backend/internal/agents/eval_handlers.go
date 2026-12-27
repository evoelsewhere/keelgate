package agents

import (
	"context"
	"errors"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// maxEvalRequest bounds a request about evals: a message, two commands or a set of instructions.
const maxEvalRequest = 256 << 10

const errCodeUntriedVersion = "untried_version"

// SetEvals adds the routes of evals.
func (c *Controller) SetEvals(e *EvalService) { c.evals = e }

func (c *Controller) bootEvals(mux *api.Mux) {
	if c.evals == nil {
		return
	}
	mux.Handle("GET /api/v1/agent-types/{id}/evals", c.handleEvals)
	mux.Handle("PUT /api/v1/agent-types/{id}/evals/gate", c.handleEvalGate)
	mux.Handle("POST /api/v1/agent-types/{id}/evals/cases", c.handleCreateCase)
	mux.Handle("POST /api/v1/agent-types/{id}/evals/trials", c.handleCompare)
	mux.Handle("PUT /api/v1/eval-cases/{id}", c.handleChangeCase)
	mux.Handle("DELETE /api/v1/eval-cases/{id}", c.handleRemoveCase)
	mux.Handle("POST /api/v1/eval-cases/{id}/prepare", c.handlePrepareCase)
	mux.Handle("GET /api/v1/eval-trials/{id}", c.handleTrial)
	mux.Handle("POST /api/v1/eval-trials/{id}/stop", c.handleStopTrial)
}

// evalAnswer writes out, or the refusal for err.
func (c *Controller) evalAnswer(ctx context.Context, w http.ResponseWriter, status int, out any, err error) {
	if err == nil {
		if status == http.StatusNoContent {
			api.NoBody(w, status)
			return
		}
		api.JSON(ctx, w, c.logger, status, out)
		return
	}
	if declarative.WriteRefusal(ctx, w, c.logger, err) {
		return
	}
	var apiErr *api.APIError
	var logged error
	switch {
	case errors.Is(err, ErrInvalidEval), invalidAgentTypeField(err):
		apiErr = api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil)
	case errors.Is(err, ErrEvalConflict), errors.Is(err, ErrConflict):
		apiErr = api.ConflictError(api.ErrCodeConflict, err.Error(), nil)
	case atFactoryLimit(err):
		apiErr = api.ConflictError(api.ErrCodeConflict, err.Error(), map[string]any{"reason": "factory_limit"})
	case errors.Is(err, ErrForbidden), errors.Is(err, ErrIdentityModeWriteForbidden), errors.Is(err, ErrScopeCeiling), errors.Is(err, errModelNotYours):
		apiErr = api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil)
	case errors.Is(err, ErrNotFound):
		apiErr = api.NotFoundError(api.ErrCodeResourceNotFound, "not found", nil)
	default:
		apiErr, logged = api.InternalError(api.ErrCodeInternalError, "the evals are not available right now", nil), err
	}
	api.ErrorResponse(ctx, w, c.logger, apiErr, logged)
}

// heldBack answers an edit that the gate of its agent holds back, and reports whether it was one.
func (c *Controller) heldBack(ctx context.Context, w http.ResponseWriter, err error) bool {
	var held *heldVersion
	switch {
	case errors.As(err, &held):
		api.ErrorResponse(ctx, w, c.logger, api.ConflictError(errCodeUntriedVersion, held.Error(), map[string]any{"verdict": held.verdict}), nil)
	case errors.Is(err, ErrInvalidEval):
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil), nil)
	case errors.Is(err, errHeldNeedsPerson):
		api.ErrorResponse(ctx, w, c.logger, api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil), nil)
	default:
		return false
	}
	return true
}

func (c *Controller) evalBody(w http.ResponseWriter, r *http.Request, body any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxEvalRequest)
	return api.DecodeJSON(r.Context(), r, w, c.logger, body)
}

func (c *Controller) handleEvals(w http.ResponseWriter, r *http.Request) {
	out, err := c.evals.Overview(withCallerBearerFrom(r.Context(), r), r.PathValue("id"))
	c.evalAnswer(r.Context(), w, http.StatusOK, out, err)
}

// EvalGateBody is the body of a change of the gate.
type EvalGateBody struct {
	Gate EvalGate `json:"gate"`
}

func (c *Controller) handleEvalGate(w http.ResponseWriter, r *http.Request) {
	var body EvalGateBody
	if c.evalBody(w, r, &body) {
		c.evalAnswer(r.Context(), w, http.StatusNoContent, nil, c.evals.SetGate(withCallerBearerFrom(r.Context(), r), r.PathValue("id"), body.Gate))
	}
}

func (c *Controller) handleCreateCase(w http.ResponseWriter, r *http.Request) {
	var body CaseWrite
	if c.evalBody(w, r, &body) {
		out, err := c.evals.CreateCase(withCallerBearerFrom(r.Context(), r), r.PathValue("id"), body)
		c.evalAnswer(r.Context(), w, http.StatusCreated, out, err)
	}
}

func (c *Controller) handleChangeCase(w http.ResponseWriter, r *http.Request) {
	var body CaseChange
	if c.evalBody(w, r, &body) {
		out, err := c.evals.ChangeCase(withCallerBearerFrom(r.Context(), r), r.PathValue("id"), body)
		c.evalAnswer(r.Context(), w, http.StatusOK, out, err)
	}
}

func (c *Controller) handleRemoveCase(w http.ResponseWriter, r *http.Request) {
	c.evalAnswer(r.Context(), w, http.StatusNoContent, nil, c.evals.RemoveCase(withCallerBearerFrom(r.Context(), r), r.PathValue("id")))
}

func (c *Controller) handlePrepareCase(w http.ResponseWriter, r *http.Request) {
	out, err := c.evals.PrepareCase(withCallerBearerFrom(r.Context(), r), r.PathValue("id"))
	c.evalAnswer(r.Context(), w, http.StatusAccepted, out, err)
}

func (c *Controller) handleCompare(w http.ResponseWriter, r *http.Request) {
	var body TrialWrite
	if c.evalBody(w, r, &body) {
		ctx := withCallerBearerFrom(r.Context(), r)
		out, err := c.evals.Compare(ctx, r.PathValue("id"), body)
		c.evalAnswer(ctx, w, http.StatusCreated, out, err)
	}
}

func (c *Controller) handleTrial(w http.ResponseWriter, r *http.Request) {
	out, err := c.evals.Trial(withCallerBearerFrom(r.Context(), r), r.PathValue("id"))
	c.evalAnswer(r.Context(), w, http.StatusOK, out, err)
}

func (c *Controller) handleStopTrial(w http.ResponseWriter, r *http.Request) {
	out, err := c.evals.Stop(withCallerBearerFrom(r.Context(), r), r.PathValue("id"))
	c.evalAnswer(r.Context(), w, http.StatusOK, out, err)
}
