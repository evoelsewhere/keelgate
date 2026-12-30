package agents

import (
	"context"
	"errors"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
)

// maxMemoryRequest bounds a request about notes: a text, a reason and their sources fit well within it.
const maxMemoryRequest = 32 << 10

// SetMemories adds the routes of memories.
func (c *Controller) SetMemories(m *MemoryService) { c.memories = m }

func (c *Controller) bootMemories(mux *api.Mux) {
	mux.Handle("GET /api/v1/runs/{id}/memories", c.handleRunMemories)
	mux.Handle("POST /internal/runs/{id}/memories/recall", c.handleRecall)
	mux.Handle("POST /internal/runs/{id}/memories/remember", c.handleRemember)
	mux.Handle("POST /internal/runs/{id}/memories/feedback", c.handleMemoryFeedback)
	if c.memories == nil {
		return
	}
	mux.Handle("GET /api/v1/memories", c.handleListMemories)
	mux.Handle("GET /api/v1/memories/repositories", c.handleMemoryRepositories)
	mux.Handle("GET /api/v1/memories/waiting", c.handleWaitingMemories)
	mux.Handle("POST /api/v1/memories", c.handleCreateMemory)
	mux.Handle("PATCH /api/v1/memories/{id}", c.handleChangeMemory)
	mux.Handle("GET /api/v1/memories/dreams", c.handleDreams)
	mux.Handle("PUT /api/v1/memories/dreams", c.handleSetDreams)
}

// memoryFailed answers a failed request about notes and reports whether it did. A run's tools show the messages to the
// agent.
func (c *Controller) memoryFailed(ctx context.Context, w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	var apiErr *api.APIError
	var logged error
	switch {
	case errors.Is(err, ErrInvalidMemory), errors.Is(err, errProposalReason), errors.Is(err, errProposalRepository):
		apiErr = api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil)
	case errors.Is(err, ErrMemoryKnown):
		apiErr = api.ConflictError("memory_known", err.Error(), nil)
	case errors.Is(err, ErrMemoryOutdated):
		apiErr = api.ConflictError("memory_outdated", err.Error(), nil)
	case errors.Is(err, ErrMemoryUndecided):
		apiErr = api.ConflictError("memory_undecided", err.Error(), nil)
	case errors.Is(err, ErrMemoryLimit):
		apiErr = api.ConflictError("memory_limit", err.Error(), nil)
	case errors.Is(err, ErrMemoryChanged), errors.Is(err, errRunProposed), errors.Is(err, ErrMemoryDeclined):
		apiErr = api.ConflictError(api.ErrCodeConflict, err.Error(), nil)
	case errors.Is(err, ErrMemoryNeedsPerson), errors.Is(err, errProposalDelegated), errors.Is(err, errTrialMemories), errors.Is(err, ErrForbidden),
		errors.Is(err, ErrIdentityModeWriteForbidden), errors.Is(err, errModelNotYours):
		apiErr = api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil)
	case errors.Is(err, ErrNotFound):
		apiErr = api.NotFoundError(api.ErrCodeResourceNotFound, "not found", nil)
	default:
		apiErr, logged = api.InternalError(api.ErrCodeInternalError, "the memories are not available right now", nil), err
	}
	api.ErrorResponse(ctx, w, c.logger, apiErr, logged)
	return true
}

func (c *Controller) handleListMemories(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	q := r.URL.Query()
	out, err := c.memories.List(ctx, MemoryOwner{AgentTypeID: q.Get("agent_type_id"), Repository: q.Get("repository")})
	if !c.memoryFailed(ctx, w, err) {
		api.JSON(ctx, w, c.logger, http.StatusOK, out)
	}
}

func (c *Controller) handleMemoryRepositories(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	out, err := c.memories.Repositories(ctx)
	if !c.memoryFailed(ctx, w, err) {
		api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"repositories": append([]MemoryRepository{}, out...)})
	}
}

func (c *Controller) handleWaitingMemories(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	out, err := c.memories.Waiting(ctx)
	if !c.memoryFailed(ctx, w, err) {
		api.JSON(ctx, w, c.logger, http.StatusOK, out)
	}
}

func (c *Controller) handleCreateMemory(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	var body MemoryWrite
	r.Body = http.MaxBytesReader(w, r.Body, maxMemoryRequest)
	if !api.DecodeJSON(ctx, r, w, c.logger, &body) {
		return
	}
	out, err := c.memories.Create(ctx, body)
	if !c.memoryFailed(ctx, w, err) {
		api.JSON(ctx, w, c.logger, http.StatusCreated, out)
	}
}

func (c *Controller) handleChangeMemory(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	var body MemoryChange
	r.Body = http.MaxBytesReader(w, r.Body, maxMemoryRequest)
	if !api.DecodeJSON(ctx, r, w, c.logger, &body) {
		return
	}
	out, err := c.memories.Change(ctx, r.PathValue("id"), body)
	if !c.memoryFailed(ctx, w, err) {
		api.JSON(ctx, w, c.logger, http.StatusOK, out)
	}
}

func (c *Controller) handleDreams(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	out, err := c.memories.Dreams(ctx)
	if !c.memoryFailed(ctx, w, err) {
		api.JSON(ctx, w, c.logger, http.StatusOK, out)
	}
}

func (c *Controller) handleSetDreams(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	var body DreamSettings
	r.Body = http.MaxBytesReader(w, r.Body, maxMemoryRequest)
	if !api.DecodeJSON(ctx, r, w, c.logger, &body) {
		return
	}
	if !c.memoryFailed(ctx, w, c.memories.SetDreams(ctx, body)) {
		api.NoBody(w, http.StatusNoContent)
	}
}

func (c *Controller) handleRunMemories(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	out, err := c.runs.RunMemories(ctx, r.PathValue("id"))
	if !c.memoryFailed(ctx, w, err) {
		api.JSON(ctx, w, c.logger, http.StatusOK, out)
	}
}

// runCallback authorizes the agent of the run and reads the body of its request.
func (c *Controller) runCallback(w http.ResponseWriter, r *http.Request, body any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxMemoryRequest)
	return c.authorizeCallback(r.Context(), w, r.PathValue("id")) && api.DecodeJSON(r.Context(), r, w, c.logger, body)
}

func (c *Controller) handleRecall(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	var body struct {
		Query string `json:"query"`
	}
	if !c.runCallback(w, r, &body) {
		return
	}
	found, err := c.runs.Recall(ctx, r.PathValue("id"), body.Query)
	if !c.memoryFailed(ctx, w, err) {
		api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"memories": found})
	}
}

func (c *Controller) handleRemember(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	var body MemoryProposal
	if !c.runCallback(w, r, &body) {
		return
	}
	status, err := c.runs.Remember(ctx, r.PathValue("id"), body)
	if !c.memoryFailed(ctx, w, err) {
		api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"status": status})
	}
}

func (c *Controller) handleMemoryFeedback(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	var body MemoryFeedbackBody
	if !c.runCallback(w, r, &body) {
		return
	}
	err := c.runs.MemoryFeedback(ctx, r.PathValue("id"), body)
	if !c.memoryFailed(ctx, w, err) {
		api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"status": "recorded"})
	}
}
