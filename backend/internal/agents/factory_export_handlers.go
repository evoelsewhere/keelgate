package agents

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func (c *Controller) bootFactoryExports(mux *api.Mux) {
	if c.repositoryImports == nil || c.factories == nil {
		return
	}
	mux.Handle("GET /api/v1/factories/{id}/export", c.handleFactoryFiles)
	mux.Handle("GET /api/v1/factories/{id}/export/archive", c.handleFactoryArchive)
	mux.Handle("POST /api/v1/factories/{id}/export", c.handleOpenFactoryExport)
	mux.Handle("DELETE /api/v1/factories/{id}/export", c.handleCancelFactoryExport)
	mux.Handle("POST /api/v1/factories/{id}/proposals", c.handleProposeFactoryChange)
}

// handleFactoryFiles handles GET /api/v1/factories/{id}/export. With for=repository the files are those of the pull request.
func (c *Controller) handleFactoryFiles(w http.ResponseWriter, r *http.Request) {
	ctx, query := r.Context(), r.URL.Query()
	files, err := c.repositoryImports.Files(ctx, tenantFromContext(ctx), r.PathValue("id"), query.Get("folder"), query.Get("for") == "repository")
	if err != nil {
		c.exportRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, files)
}

// handleFactoryArchive handles GET /api/v1/factories/{id}/export/archive: the same files as a ZIP.
func (c *Controller) handleFactoryArchive(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	files, err := c.repositoryImports.Files(ctx, tenantFromContext(ctx), r.PathValue("id"), r.URL.Query().Get("folder"), false)
	if err != nil {
		c.exportRefused(ctx, w, err)
		return
	}
	archive, err := zipOf(files.Files)
	if err != nil {
		c.exportRefused(ctx, w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="factory.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	if _, err = w.Write(archive); err != nil {
		c.logger.Warn(ctx, "send the files of a factory failed", logging.Field{Key: "error", Value: err.Error()})
	}
}

func zipOf(files []ExportFile) ([]byte, error) {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, file := range files {
		w, err := z.Create(file.Path)
		if err != nil {
			return nil, err
		}
		if _, err = w.Write([]byte(file.Content)); err != nil {
			return nil, err
		}
	}
	err := z.Close()
	return out.Bytes(), err
}

func (c *Controller) handleOpenFactoryExport(w http.ResponseWriter, r *http.Request) {
	ctx, tenantID, by, ok := c.importWriter(w, r)
	if !ok {
		return
	}
	var req FactoryExportRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	out, err := c.repositoryImports.OpenExport(ctx, tenantID, r.PathValue("id"), by, req)
	if err != nil {
		c.exportRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusCreated, out)
}

func (c *Controller) handleCancelFactoryExport(w http.ResponseWriter, r *http.Request) {
	ctx, tenantID, _, ok := c.importWriter(w, r)
	if !ok {
		return
	}
	if err := c.repositoryImports.CancelExport(ctx, tenantID, r.PathValue("id")); err != nil {
		c.exportRefused(ctx, w, err)
		return
	}
	api.NoBody(w, http.StatusNoContent)
}

// handleProposeFactoryChange handles POST /api/v1/factories/{id}/proposals. A file that moved on in the branch is a 409 with the
// reason file_moved, until the body agrees.
func (c *Controller) handleProposeFactoryChange(w http.ResponseWriter, r *http.Request) {
	ctx, tenantID, by, ok := c.importWriter(w, r)
	if !ok {
		return
	}
	var req FactoryProposalRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	out, err := c.repositoryImports.Propose(ctx, tenantID, r.PathValue("id"), by, req)
	if err != nil {
		c.exportRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusCreated, out)
}

func (c *Controller) exportRefused(ctx context.Context, w http.ResponseWriter, err error) {
	var occupied errExportOccupied
	var invalid errProposalInvalid
	var moved *errFileMoved
	var refused errExportRefused
	switch {
	case errors.As(err, &refused):
		err = unprocessable("github_refused", refused.Error(), map[string]any{"field": "repository"})
	case errors.Is(err, repoimport.ErrNotWritten):
		err = unprocessable("file_not_changed", repoimport.ErrNotWritten.Error(), nil)
	case errors.As(err, &moved):
		err = api.ConflictError(api.ErrCodeConflict, moved.Error(), map[string]any{"reason": "file_moved", "url": moved.url})
	case errors.As(err, &invalid):
		err = api.ValidationError(api.ErrCodeInvalidField, invalid.Error(), nil)
	case errors.Is(err, errProposalKind), errors.Is(err, errProposalTitle):
		err = api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil)
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrIdentityModeWriteForbidden), errors.Is(err, errFactoryGeneral), errors.Is(err, errFactoryImported):
		c.factoryRefused(ctx, w, err)
		return
	case errors.Is(err, errExportOpen), errors.Is(err, errExportOpening), errors.Is(err, errExportEmpty), errors.Is(err, errExportOff), errors.Is(err, ErrUnknownFactory),
		errors.Is(err, errProposalsFull), errors.Is(err, errProposalGone), errors.Is(err, repoimport.ErrSame):
		err = api.ConflictError(api.ErrCodeConflict, err.Error(), nil)
	case errors.As(err, &occupied):
		err = api.ConflictError(api.ErrCodeConflict, occupied.Error(), map[string]any{"field": "repository"})
	case errors.Is(err, errExportBranch):
		err = api.ValidationError(api.ErrCodeMissingField, err.Error(), map[string]any{"field": "branch"})
	case errors.Is(err, errExportWrite):
		err = api.ForbiddenError(api.ErrCodeForbidden, errExportWrite.Error(), map[string]any{"field": "repository"})
	case errors.Is(err, errExportPermission):
		err = unprocessable("github_permission_missing", errExportPermission.Error(), map[string]any{"field": "connection"})
	}
	c.importRefused(ctx, w, err)
}
