// Package workspacesearch finds files of a run's workspace by name. The workspace is written by an agent, so every
// access goes through os.Root, which keeps a link from leading outside, and links are never listed.
package workspacesearch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
)

// ErrNoWorkspace is returned when the workspace directory does not exist.
var ErrNoWorkspace = errors.New("workspace not found")

// Limits bounds one search.
type Limits struct {
	// Results is the most files returned.
	Results int
	// Entries is the most directory entries visited.
	Entries int
	// Time is the longest a search runs.
	Time time.Duration
}

const readBatch = 256

// Search returns the files under dir whose path holds query, ignoring case, in breadth-first order, so that files
// near the top come first. It leaves out .git, links, and what .gitignore names. truncated reports that a limit of
// entries or time stopped the search.
func Search(ctx context.Context, dir, query string, limits Limits) (found []string, truncated bool, err error) {
	root, err := openRoot(dir)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = root.Close() }()

	found = []string{}
	query = strings.ToLower(query)
	deadline := time.Now().Add(limits.Time)
	visited := 0
	type pending struct {
		dir     string
		ignores ignoreStack
	}
	queue := []pending{{dir: "."}}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		ignores := next.ignores.with(root, next.dir)
		entries, cut, err := listDir(ctx, root, next.dir, &visited, limits.Entries, deadline)
		if err != nil {
			return nil, false, err
		}
		truncated = cut
		for _, e := range entries {
			name := e.Name()
			if name == ".git" || !printable(name) {
				continue
			}
			rel := path.Join(next.dir, name)
			switch {
			case e.IsDir():
				if !ignores.ignored(rel, true) {
					queue = append(queue, pending{dir: rel, ignores: ignores})
				}
			case e.Type().IsRegular():
				if !ignores.ignored(rel, false) && strings.Contains(strings.ToLower(rel), query) {
					found = append(found, rel)
					if len(found) == limits.Results {
						return found, truncated, nil
					}
				}
			}
		}
		if truncated {
			break
		}
	}
	return found, truncated, nil
}

// listDir reads the entries of dir in name order and adds their number to visited. cut reports that more than most
// entries, the deadline or a failed read ended the listing early. A directory that cannot be opened has no entries.
// The error is that of ctx.
func listDir(ctx context.Context, root *os.Root, dir string, visited *int, most int, deadline time.Time) (entries []fs.DirEntry, cut bool, err error) {
	f, openErr := root.Open(dir)
	if openErr != nil {
		return nil, false, nil
	}
	defer func() { _ = f.Close() }()
	for {
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		batch, readErr := f.ReadDir(readBatch)
		*visited += len(batch)
		entries = append(entries, batch...)
		if *visited > most || time.Now().After(deadline) {
			cut = true
			break
		}
		if readErr != nil {
			cut = !errors.Is(readErr, io.EOF)
			break
		}
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, cut, nil
}

// Has reports whether rel is a file under dir that Search would list: a regular file reached through no link, not
// in .git and not ignored.
func Has(dir, rel string) (bool, error) {
	if !fs.ValidPath(rel) || rel == "." || !printable(rel) {
		return false, nil
	}
	root, err := openRoot(dir)
	if err != nil {
		return false, err
	}
	defer func() { _ = root.Close() }()

	parts := strings.Split(rel, "/")
	var ignores ignoreStack
	at := "."
	for i, part := range parts {
		if part == ".git" {
			return false, nil
		}
		ignores = ignores.with(root, at)
		at = path.Join(at, part)
		info, err := root.Lstat(at)
		// A path that cannot be read is not a file of the workspace.
		if err != nil {
			return false, nil
		}
		last := i == len(parts)-1
		if last && !info.Mode().IsRegular() || !last && !info.IsDir() || ignores.ignored(at, !last) {
			return false, nil
		}
	}
	return true, nil
}

func openRoot(dir string) (*os.Root, error) {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoWorkspace
	}
	if err != nil {
		return nil, fmt.Errorf("open workspace: %w", err)
	}
	return root, nil
}

// printable reports that s holds no character that could break out of a line.
func printable(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
	})
}
