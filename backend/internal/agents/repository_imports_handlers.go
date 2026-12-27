package agents

import (
	"context"
	"errors"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// SetRepositoryImports adds the routes of the imports from repositories.
func (c *Controller) SetRepositoryImports(s *RepositoryImportService) { c.repositoryImports = s }

func (c *Controller) bootRepositoryImports(mux *api.Mux) {
	if c.repositoryImports == nil {
		return
	}
	mux.Handle("GET /api/v1/repository-imports", c.handleListRepositoryImports)
	mux.Handle("POST /api/v1/repository-imports", c.handleCreateRepositoryImport)
	mux.Handle("POST /api/v1/repository-imports/preview", c.handlePreviewRepositoryImport)
	mux.Handle("GET /api/v1/repository-imports/branches", c.handleRepositoryImportBranches)
	mux.Handle("GET /api/v1/repository-imports/{id}", c.handleGetRepositoryImport)
	if c.factories != nil {
		mux.Handle("GET /api/v1/repository-imports/{id}/activity", c.handleFactoryActivity)
	}
	mux.Handle("PATCH /api/v1/repository-imports/{id}", c.handleFollowRepositoryImport)
	mux.Handle("POST /api/v1/repository-imports/{id}/apply", c.handleApplyRepositoryImport)
	mux.Handle("DELETE /api/v1/repository-imports/{id}", c.handleDisconnectRepositoryImport)
}

// importWriter returns the caller's tenant and who approves with this request, or answers 401.
func (c *Controller) importWriter(w http.ResponseWriter, r *http.Request) (context.Context, string, ImportApprover, bool) {
	tenantID, principal, ok := consoleWriter(w, r, c.logger)
	if !ok {
		return nil, "", ImportApprover{}, false
	}
	by := ImportApprover{ID: principal}
	if claims, found := token.ClaimsFromContext(r.Context()); found {
		by.Name = claims.Keelgate.DisplayName
	}
	return withCallerBearerFrom(r.Context(), r), tenantID, by, true
}

func (c *Controller) handleListRepositoryImports(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	imports, err := c.repositoryImports.List(ctx, tenantFromContext(ctx))
	if err != nil {
		c.importRefused(ctx, w, err)
		return
	}
	if imports == nil {
		imports = []RepositoryImport{}
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"imports": imports})
}

func (c *Controller) handleRepositoryImportBranches(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	q := r.URL.Query()
	branches, err := c.repositoryImports.Branches(ctx, tenantFromContext(ctx), q.Get("connection"), q.Get("repository"))
	if err != nil {
		c.importRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, branches)
}

func (c *Controller) handleGetRepositoryImport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	imp, err := c.repositoryImports.Get(ctx, tenantFromContext(ctx), r.PathValue("id"))
	c.importAnswer(ctx, w, http.StatusOK, imp, err)
}

func (c *Controller) handlePreviewRepositoryImport(w http.ResponseWriter, r *http.Request) {
	ctx, tenantID, _, ok := c.importWriter(w, r)
	if !ok {
		return
	}
	var req RepositoryImportRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	preview, err := c.repositoryImports.Preview(ctx, tenantID, req)
	if err != nil {
		c.importRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, preview)
}

func (c *Controller) handleCreateRepositoryImport(w http.ResponseWriter, r *http.Request) {
	ctx, tenantID, by, ok := c.importWriter(w, r)
	if !ok {
		return
	}
	var req RepositoryImportRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	imp, err := c.repositoryImports.Create(ctx, tenantID, by, req)
	c.importAnswer(ctx, w, http.StatusCreated, imp, err)
}

// followImportRequest is the body of PATCH /api/v1/repository-imports/{id}.
type followImportRequest struct {
	Follow *bool `json:"follow"`
}

func (c *Controller) handleFollowRepositoryImport(w http.ResponseWriter, r *http.Request) {
	ctx, tenantID, by, ok := c.importWriter(w, r)
	if !ok {
		return
	}
	var req followImportRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	if req.Follow == nil {
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeMissingField, "follow is required", nil), nil)
		return
	}
	imp, err := c.repositoryImports.SetFollow(ctx, tenantID, r.PathValue("id"), *req.Follow, by)
	c.importAnswer(ctx, w, http.StatusOK, imp, err)
}

// applyImportRequest is the body of POST /api/v1/repository-imports/{id}/apply.
type applyImportRequest struct {
	TakeOver []string `json:"take_over"`
}

func (c *Controller) handleApplyRepositoryImport(w http.ResponseWriter, r *http.Request) {
	ctx, tenantID, by, ok := c.importWriter(w, r)
	if !ok {
		return
	}
	var req applyImportRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	imp, err := c.repositoryImports.Apply(ctx, tenantID, r.PathValue("id"), by, req.TakeOver)
	c.importAnswer(ctx, w, http.StatusOK, imp, err)
}

func (c *Controller) handleDisconnectRepositoryImport(w http.ResponseWriter, r *http.Request) {
	ctx, tenantID, _, ok := c.importWriter(w, r)
	if !ok {
		return
	}
	if err := c.repositoryImports.Disconnect(ctx, tenantID, r.PathValue("id")); err != nil {
		c.importRefused(ctx, w, err)
		return
	}
	api.NoBody(w, http.StatusNoContent)
}

func (c *Controller) importAnswer(ctx context.Context, w http.ResponseWriter, status int, imp *RepositoryImport, err error) {
	if err != nil {
		c.importRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, status, imp)
}

func (c *Controller) importRefused(ctx context.Context, w http.ResponseWriter, err error) {
	if declarative.WriteRefusal(ctx, w, c.logger, err) {
		return
	}
	switch {
	case errors.Is(err, ErrNotFound):
		err = api.NotFoundError(api.ErrCodeResourceNotFound, "import not found", nil)
	case errors.Is(err, ErrConflict):
		err = api.ConflictError(api.ErrCodeConflict, "The import changed meanwhile. Look at it again.", nil)
	case errors.Is(err, errImportScopes):
		err = api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil)
	case errors.Is(err, errRepositoryImported), errors.Is(err, errImportBusy), errors.Is(err, errBranchMoved), errors.Is(err, errTakeOverNeeded):
		err = api.ConflictError(api.ErrCodeConflict, err.Error(), nil)
	case errors.Is(err, errImportConnection):
		err = api.ValidationError(api.ErrCodeMissingField, err.Error(), map[string]any{"field": "connection"})
	case errors.Is(err, repoimport.ErrNoFile):
		err = unprocessable("keelgate_file_not_found", repoimport.ErrNoFile.Error(), map[string]any{"field": "repository"})
	case errors.Is(err, repoimport.ErrInvalid):
		err = unprocessable("keelgate_file_invalid", importProblem(err), map[string]any{"field": "repository"})
	}
	c.suggestionRefused(ctx, w, err)
}
