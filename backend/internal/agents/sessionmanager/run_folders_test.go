package sessionmanager

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	smclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
)

// fillRunFolders gives the run a file in each of its folders, one of them in a folder without write permission.
func fillRunFolders(t *testing.T, workspaces, runID string) {
	t.Helper()
	for _, dir := range runfs.Dirs(filepath.Join(workspaces, runID)) {
		locked := filepath.Join(dir, "mod", "pkg@v1")
		if err := os.MkdirAll(locked, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(locked, "file"), []byte("x"), 0o400); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(locked, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	}
}

func folderSweep(t *testing.T, reg *Registry) (left func() []string, remove func(runID string) int) {
	t.Helper()
	c := &Controller{registry: reg, logger: reg.logger}
	left = func() []string {
		w := httptest.NewRecorder()
		c.handleListRunFolders(w, httptest.NewRequest(http.MethodGet, "/run-folders", nil))
		var list smclient.RunFolders
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != http.StatusOK {
			t.Fatalf("list = %d %s", w.Code, w.Body)
		}
		return list.RunIDs
	}
	remove = func(runID string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodDelete, "/run-folders/"+runID, nil)
		r.SetPathValue("runID", runID)
		c.handleDeleteRunFolders(w, r)
		return w.Code
	}
	return left, remove
}

func runFoldersThere(workspaces, runID string) int {
	n := 0
	for _, dir := range runfs.Dirs(filepath.Join(workspaces, runID)) {
		if _, err := os.Lstat(dir); err == nil {
			n++
		}
	}
	return n
}

// The folders of a run whose session ended can be deleted, those of its neighbor and the skill files stay.
func TestEndedRunsLeaveNoWorkspace(t *testing.T) {
	reg, workspaces := newTestRegistry(t, NoopNotifier{})
	left, remove := folderSweep(t, reg)
	for _, id := range []string{"run-1", "run-2"} {
		if err := reg.Create(context.Background(), SessionConfig{RunID: id, Runner: newStubRunner(nil)}); err != nil {
			t.Fatal(err)
		}
		fillRunFolders(t, workspaces, id)
	}
	store := filepath.Join(workspaces, storeDir, "sha")
	if err := os.MkdirAll(store, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := left(); len(got) != 0 {
		t.Fatalf("left = %v with both sessions open", got)
	}
	if code := remove("run-1"); code != http.StatusConflict || runFoldersThere(workspaces, "run-1") != 4 {
		t.Fatalf("a run with a session: status %d, %d folders left", code, runFoldersThere(workspaces, "run-1"))
	}
	if err := reg.Close(context.Background(), "run-1"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the ended run in the list", func() bool { return slices.Equal(left(), []string{"run-1"}) })
	// A link to the neighbor is deleted, and not what it leads to.
	if err := os.Symlink(filepath.Join(workspaces, "run-2"), filepath.Join(workspaces, "run-1", "neighbor")); err != nil {
		t.Fatal(err)
	}
	if code := remove("run-1"); code != http.StatusAccepted {
		t.Fatalf("status = %d", code)
	}
	eventually(t, "the folders of the ended run to go", func() bool { return runFoldersThere(workspaces, "run-1") == 0 })
	if _, err := os.Stat(filepath.Join(workspaces, "run-2", "mod", "pkg@v1", "file")); err != nil || runFoldersThere(workspaces, "run-2") != 4 {
		t.Errorf("the neighbor lost files: %v", err)
	}
	if _, err := os.Stat(store); err != nil {
		t.Errorf("the skill files are gone: %v", err)
	}
	if err := reg.Close(context.Background(), "run-2"); err != nil {
		t.Fatal(err)
	}
}

// A run whose end keelgate-agents did not take yet can still be asked for, and a restart keeps only what is on the disk.
func TestRunFoldersOfAnUnreportedRunStay(t *testing.T) {
	reg, workspaces := newTestRegistry(t, NoopNotifier{})
	left, remove := folderSweep(t, reg)
	fillRunFolders(t, workspaces, "run-1")
	reg.unreported["run-1"] = &session{runID: "run-1"}
	if got, code := left(), remove("run-1"); len(got) != 0 || code != http.StatusConflict {
		t.Errorf("left = %v, status = %d", got, code)
	}
	// Cut short: one folder is left, and the next instance on the volume lists the run again.
	if err := removeTree(filepath.Join(workspaces, "run-1")); err != nil {
		t.Fatal(err)
	}
	next := NewRegistry(reg.logger, workspaces, NoopNotifier{}, time.Minute, testBrand)
	if got, err := next.LeftRuns(); err != nil || !slices.Equal(got, []string{"run-1"}) {
		t.Errorf("after a restart: left = %v, %v", got, err)
	}
}

func TestNoSessionStartsWhileItsFoldersGo(t *testing.T) {
	reg, workspaces := newTestRegistry(t, NoopNotifier{})
	fillRunFolders(t, workspaces, "run-1")
	reg.deleteMu.Lock()
	if err := reg.DeleteRunFolders(context.Background(), "run-1"); err != nil {
		t.Fatal(err)
	}
	if got, err := reg.LeftRuns(); err != nil || len(got) != 0 {
		t.Errorf("left = %v, %v while they go", got, err)
	}
	if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: newStubRunner(nil)}); !errors.Is(err, ErrStartAborted) {
		t.Errorf("create = %v, want %v", err, ErrStartAborted)
	}
	reg.deleteMu.Unlock()
	eventually(t, "the folders to go", func() bool { return runFoldersThere(workspaces, "run-1") == 0 })
}

func TestDeleteRunFoldersRefusesAPath(t *testing.T) {
	reg, workspaces := newTestRegistry(t, NoopNotifier{})
	_, remove := folderSweep(t, reg)
	fillRunFolders(t, workspaces, "run-1")
	for _, id := range []string{"..", ".", ".tmp", storeDir, "run-1/mod"} {
		if code := remove(id); code != http.StatusBadRequest {
			t.Errorf("%q: status %d", id, code)
		}
	}
	if n := runFoldersThere(workspaces, "run-1"); n != 4 {
		t.Errorf("%d folders left", n)
	}
}
