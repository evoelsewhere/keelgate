package skills

// A person opens many plugins of one marketplace in a few minutes. The archive
// of the repository is the same for all of them, so the plugins it holds are
// kept in memory for a while instead of being downloaded for each one.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

// heldFor is how long the plugins of a repository are kept after the last use.
const heldFor = 10 * time.Minute

// heldRepository holds the plugin folders of one repository at one commit. A
// repository over the memory limit has no tree, and its plugins are read one
// by one. sourceKeptBytes bounds the tree.
type heldRepository struct {
	// lock is a semaphore, so that who waits for a download can give up.
	lock   *semaphore.Weighted
	key    string
	tree   source.Tree
	expiry *time.Timer
}

// heldFolders are the folders of the repository that the plugins of its
// catalog are built from. repo is its text.
func heldFolders(data draftData, repo source.Tree) []string {
	var out []string
	for _, u := range data.Units {
		if u.Reason == "" && data.sameRepository(u) {
			out = append(out, pluginFolders(repo, u.Entry.Source.Path)...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// heldTree returns the plugins that the repository of a preview holds, ok
// false when they have to be read one by one. Requests wait for one download.
func (s *SourceService) heldTree(ctx context.Context, tenantID, token string, data draftData) (source.Tree, bool, error) {
	if len(data.Folders) == 0 {
		return nil, false, nil
	}
	// The integration is in the key, so a private repository is not given to a
	// preview that was started without access to it.
	// So are the folders, which differ between the catalogs of one repository.
	key := strings.Join(append([]string{tenantID, data.Integration, data.Owner, data.Repo, data.Commit, data.Folder}, data.Folders...), "\x00")
	h := &s.held
	if err := h.lock.Acquire(ctx, 1); err != nil {
		return nil, false, err
	}
	defer h.lock.Release(1)
	if h.key != key {
		tree, err := s.tree(ctx, token, data.Owner, data.Repo, data.Commit, data.Folder, s.folderRules(data.Folders))
		if err != nil && !errors.Is(err, source.ErrTooLarge) {
			return nil, false, err
		}
		h.key, h.tree = key, tree
	}
	if h.expiry != nil {
		h.expiry.Stop()
	}
	h.expiry = time.AfterFunc(heldFor, func() {
		if h.lock.Acquire(context.Background(), 1) != nil {
			return
		}
		defer h.lock.Release(1)
		if h.key == key {
			h.key, h.tree = "", nil
		}
	})
	return h.tree, h.tree != nil, nil
}
