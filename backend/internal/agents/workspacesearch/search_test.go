package workspacesearch_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/workspacesearch"
)

var limits = workspacesearch.Limits{Results: 20, Entries: 1000, Time: time.Minute}

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSearch_LeavesOutGitAndIgnored(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, ".gitignore", "node_modules/\n*.log\n!keep.log\n/build\n# note\ndocs/**/draft.md\n")
	write(t, dir, ".git/config", "")
	write(t, dir, "node_modules/x/index.js", "")
	write(t, dir, "build/out", "")
	write(t, dir, "src/build/out", "")
	write(t, dir, "a.log", "")
	write(t, dir, "keep.log", "")
	write(t, dir, "docs/a/b/draft.md", "")
	write(t, dir, "docs/Readme.md", "")
	write(t, dir, "src/.gitignore", "secret.txt\n")
	write(t, dir, "src/secret.txt", "")
	write(t, dir, "secret.txt", "")

	got, truncated, err := workspacesearch.Search(t.Context(), dir, "", limits)
	if err != nil || truncated {
		t.Fatalf("err=%v truncated=%v", err, truncated)
	}
	want := []string{".gitignore", "keep.log", "secret.txt", "docs/Readme.md", "src/.gitignore", "src/build/out"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got, _, _ = workspacesearch.Search(t.Context(), dir, "readme", limits); !slices.Equal(got, []string{"docs/Readme.md"}) {
		t.Fatalf("search ignoring case: %q", got)
	}
	for path, want := range map[string]bool{
		"docs/Readme.md": true, "keep.log": true, "a.log": false, "node_modules/x/index.js": false,
		".git/config": false, "src/secret.txt": false, "../x": false, "docs": false, "missing": false, "/etc/passwd": false,
	} {
		if ok, err := workspacesearch.Has(dir, path); err != nil || ok != want {
			t.Errorf("Has(%q) = %v, %v; want %v", path, ok, err, want)
		}
	}
}

func TestSearch_LinksDoNotLeadOutside(t *testing.T) {
	outside := t.TempDir()
	write(t, outside, "passwords.txt", "")
	dir := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "out")); err != nil {
		t.Skipf("cannot make a link here: %v", err)
	}
	if err := os.Symlink(filepath.Join(outside, "passwords.txt"), filepath.Join(dir, "p.txt")); err != nil {
		t.Skipf("cannot make a link here: %v", err)
	}
	got, _, err := workspacesearch.Search(t.Context(), dir, "", limits)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %q, %v; want nothing", got, err)
	}
	for _, path := range []string{"out/passwords.txt", "p.txt"} {
		if ok, _ := workspacesearch.Has(dir, path); ok {
			t.Errorf("Has(%q) = true", path)
		}
	}
}

func TestSearch_StopsAtItsLimits(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a", "b", "c", "d"} {
		write(t, dir, n, "")
	}
	got, truncated, err := workspacesearch.Search(t.Context(), dir, "", workspacesearch.Limits{Results: 2, Entries: 100, Time: time.Minute})
	if err != nil || truncated || len(got) != 2 {
		t.Fatalf("results: %q %v %v", got, truncated, err)
	}
	_, truncated, err = workspacesearch.Search(t.Context(), dir, "", workspacesearch.Limits{Results: 20, Entries: 2, Time: time.Minute})
	if err != nil || !truncated {
		t.Fatalf("entries: %v %v", truncated, err)
	}
	if _, _, err = workspacesearch.Search(t.Context(), filepath.Join(dir, "none"), "", limits); err != workspacesearch.ErrNoWorkspace {
		t.Fatalf("missing workspace: %v", err)
	}
}
