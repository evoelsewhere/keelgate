package sessionmanager

import (
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/workspacesearch"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	smclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
)

// File search of a run's workspace (docs/adr/2026-12-23-chat-composer.md, Decision 3).

var fileSearchLimits = workspacesearch.Limits{Results: 8, Entries: 20000, Time: time.Second}

// handleSearchFiles answers GET /session/{runID}/files: ?q= searches the run's workspace by path, and ?path= asks
// whether one file is there.
func (c *Controller) handleSearchFiles(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	runID := r.PathValue("runID")
	// Only a session this instance holds names a workspace, so the path value never chooses a directory.
	if _, err := c.registry.lookupReady(ctx, runID); err != nil {
		if c.writeSessionError(ctx, w, runID, err) {
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to search files", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	dir := filepath.Join(c.registry.workspaces, runID)
	out := smclient.Files{Files: []string{}}
	var err error
	if path := r.URL.Query().Get("path"); path != "" {
		var ok bool
		if ok, err = workspacesearch.Has(dir, path); ok {
			out.Files = append(out.Files, path)
		}
	} else {
		out.Files, out.Truncated, err = workspacesearch.Search(ctx, dir, r.URL.Query().Get("q"), fileSearchLimits)
	}
	if err != nil && !errors.Is(err, workspacesearch.ErrNoWorkspace) {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to search files", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}
