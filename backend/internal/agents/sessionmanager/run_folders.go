package sessionmanager

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	smclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The folders of runs that ended. They stay on the workspace volume until keelgate-agents, which knows whether the run
// ended and whether a container still mounts them, has them deleted.

// ErrRunFoldersInUse refuses to delete the folders of a run this instance still answers for.
var ErrRunFoldersInUse = errors.New("the run has a session here")

// LeftRuns returns the runs that have folders here and that this instance does not answer for.
func (reg *Registry) LeftRuns() ([]string, error) {
	left := map[string]bool{}
	for _, dir := range runfs.Dirs(filepath.Join(reg.workspaces, "run")) {
		entries, err := os.ReadDir(filepath.Dir(dir))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("list run folders: %w", err)
		}
		for _, e := range entries {
			if e.IsDir() && validRunID.MatchString(e.Name()) {
				left[e.Name()] = true
			}
		}
	}
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	maps.DeleteFunc(left, func(id string, _ bool) bool { return reg.answersFor(id) || reg.deleting[id] })
	return slices.Sorted(maps.Keys(left)), nil
}

// answersFor reports a run with a session, or whose end is not reported yet. The caller holds mu.
func (reg *Registry) answersFor(runID string) bool {
	return reg.sessions[runID] != nil || reg.unreported[runID] != nil
}

// DeleteRunFolders starts to delete the folders of a run this instance does not answer for. One that is cut short leaves
// the run among LeftRuns. No session starts for the run meanwhile.
func (reg *Registry) DeleteRunFolders(ctx context.Context, runID string) error {
	workspace, ok := reg.runDir(runID)
	if !ok {
		return fmt.Errorf("run id %q is not a single path segment", runID)
	}
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if reg.answersFor(runID) {
		return ErrRunFoldersInUse
	}
	if reg.deleting[runID] {
		return nil
	}
	reg.deleting[runID] = true
	ctx = context.WithoutCancel(ctx)
	go func() {
		// One after the other, so that many of them leave the disk to the runs at work.
		reg.deleteMu.Lock()
		defer reg.deleteMu.Unlock()
		var errs []error
		for _, dir := range runfs.Dirs(workspace) {
			errs = append(errs, removeTree(dir))
		}
		reg.mu.Lock()
		delete(reg.deleting, runID)
		reg.mu.Unlock()
		if err := errors.Join(errs...); err != nil {
			reg.logger.Warn(ctx, "deleting the folders of an ended run failed",
				logging.Field{Key: "run_id", Value: runID}, logging.Field{Key: "error", Value: err.Error()})
			return
		}
		reg.logger.Info(ctx, "deleted the folders of an ended run", logging.Field{Key: "run_id", Value: runID})
	}()
	return nil
}

// removeTree deletes the folder dir with what the run left in it. No link in it leads out. A folder without write
// permission, such as one of Go's module cache, gets it first.
func removeTree(dir string) error {
	parent, err := os.OpenRoot(filepath.Dir(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer parent.Close()
	name := filepath.Base(dir)
	if err = parent.RemoveAll(name); !errors.Is(err, fs.ErrPermission) {
		return err
	}
	if info, statErr := parent.Lstat(name); statErr != nil || !info.IsDir() {
		return err
	}
	if err = parent.Chmod(name, 0o700); err != nil {
		return err
	}
	// A root of its own, so that a change below leads into no other run.
	root, err := parent.OpenRoot(name)
	if err != nil {
		return err
	}
	makeWritable(root, ".")
	_ = root.Close()
	return parent.RemoveAll(name)
}

// makeWritable lets the owner write to every folder below dir. What it cannot change fails the removal that follows.
func makeWritable(root *os.Root, dir string) {
	f, err := root.Open(dir)
	if err != nil {
		return
	}
	entries, _ := f.ReadDir(-1)
	_ = f.Close()
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sub := filepath.Join(dir, e.Name())
		if root.Chmod(sub, 0o700) == nil {
			makeWritable(root, sub)
		}
	}
}

// handleListRunFolders serves GET /run-folders, the runs that left folders here.
func (c *Controller) handleListRunFolders(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	left, err := c.registry.LeftRuns()
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to list the run folders", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, smclient.RunFolders{RunIDs: left})
}

// handleDeleteRunFolders serves DELETE /run-folders/{runID}. It answers before the files are gone.
func (c *Controller) handleDeleteRunFolders(w http.ResponseWriter, r *http.Request) {
	ctx, runID := r.Context(), r.PathValue("runID")
	if !validRunID.MatchString(runID) {
		apiErr := api.ValidationError(api.ErrCodeInvalidField, "run_id must be a single path-safe segment", map[string]any{"field": "run_id"})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}
	err := c.registry.DeleteRunFolders(ctx, runID)
	if errors.Is(err, ErrRunFoldersInUse) {
		api.ErrorResponse(ctx, w, c.logger, api.ConflictError(api.ErrCodeConflict, "the run has a session here", nil), nil)
		return
	}
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to delete the run folders", nil), err)
		return
	}
	api.NoBody(w, http.StatusAccepted)
}
