package skills

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/gitblob"
)

type memSnapshots struct {
	mu     sync.Mutex
	data   map[string][]byte
	grants map[string]bool
}

func newMemSnapshots() *memSnapshots {
	return &memSnapshots{data: map[string][]byte{}, grants: map[string]bool{}}
}

func (m *memSnapshots) GrantSnapshots(_ context.Context, r BlobReader, commits []string, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range commits {
		m.grants[r.grantKey()+c] = true
	}
	return nil
}

func (m *memSnapshots) SnapshotGranted(_ context.Context, r BlobReader, commit string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.grants[r.grantKey()+commit], nil
}

func (m *memSnapshots) GetSnapshot(_ context.Context, tenantID, commit string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[tenantID+"/"+commit]
	return v, ok, nil
}

func (m *memSnapshots) SetSnapshot(_ context.Context, tenantID, commit string, data []byte, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[tenantID+"/"+commit] = data
	return nil
}

func TestRepositories(t *testing.T) {
	f := newSourceFixture(t)
	f.repos.push("acme/Web.App", "main", map[string]string{
		".claude/skills/pdf/SKILL.md":           importedMD("pdf", "root"),
		".claude/skills/pdf/fill.sh":            "#!/bin/sh",
		".claude/commands/pr.md":                "---\ndescription: Open a PR\n---\nDo it",
		".claude/agents/explore.md":             "---\nname: explore\ndescription: Looks\n---\nbody",
		".cursor/rules/ts.mdc":                  "---\ndescription: TS\nalwaysApply: true\n---\nUse TS.",
		".github/prompts/plan.prompt.md":        "---\ndescription: Plan\n---\nb",
		".opencode/command/ship.md":             "---\ndescription: Ship\n---\nb",
		"apps/web/.claude/commands/test.md":     "---\ndescription: Test\n---\nb",
		".claude/settings.json":                 `{"hooks":{}}`,
		".mcp.json":                             `{}`,
		"CLAUDE.md":                             "read me",
		".claude-plugin/marketplace.json":       `{"plugins":[]}`,
		"src/main.go":                           "package main",
		"node_modules/x/.claude/commands/no.md": "no",
	})
	repositories := NewRepositories(f.sources, newMemSnapshots(), discard())
	f.runs.WithRepositories(repositories.store)
	reader := BlobReader{TenantID: "t1", Agent: "agent:t1/reviewer", RunID: "run-1"}
	got, err := repositories.Resolve(t.Context(), RunRepositoriesRequest{TenantID: "t1", Agent: reader.Agent, RunID: reader.RunID, Harness: "claude-code", Repositories: []skillsclient.RepositoryRef{
		{Owner: "acme", Repo: "Web.App"}, {Owner: "acme", Repo: "gone"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Plugins) != 2 || got.Plugins[1].Error != repositoryUnavailable {
		t.Fatalf("plugins = %+v", got.Plugins)
	}
	p := got.Plugins[0]
	var ids []string
	for _, c := range p.Components {
		ids = append(ids, c.ID)
	}
	slices.Sort(ids)
	want := []string{"agent:explore", "command:apps-web-test", "command:plan", "command:pr", "command:ship", "rule:ts"}
	if p.Name != "web-app" || p.Source != "repository" || p.Repository != "acme/Web.App" || !slices.Equal(ids, want) {
		t.Errorf("plugin %q = %q, want %q; parts %+v", p.Name, ids, want, p.Parts)
	}
	unused := map[string]bool{}
	for _, part := range p.Parts {
		if part.Status == skillsclient.PartUnused && part.Note != "" {
			unused[part.File] = true
		}
	}
	for _, file := range []string{".claude/settings.json", ".mcp.json", "CLAUDE.md", ".claude-plugin/marketplace.json"} {
		if !unused[file] {
			t.Errorf("%s is not listed", file)
		}
		if slices.ContainsFunc(p.Files, func(s skillsclient.SkillFile) bool { return s.Path == file }) {
			t.Errorf("%s is delivered", file)
		}
	}
	if len(got.Skills) != 1 || got.Skills[0].Path != ".claude/skills/pdf" || got.Skills[0].Plugin != "web-app" || len(got.Skills[0].Files) != 2 {
		t.Fatalf("skills = %+v", got.Skills)
	}

	// Its files are served to the run they were read for, without a bundle, and to no other.
	sha := gitblob.SHA([]byte("#!/bin/sh"))
	req := BlobsRequest{
		Skills:  []BlobSkill{{Marketplace: "repository", Commit: p.Commit, Path: got.Skills[0].Path, SHAs: []string{sha}}},
		Plugins: []skillsclient.BlobPlugin{{Source: "repository", Name: p.Name, Commit: p.Commit, SHAs: []string{sha}}},
	}
	if err := f.runs.ServeBlobs(t.Context(), reader, req, func(r BlobsResponse) {
		if r.Blobs[sha] != "#!/bin/sh" {
			t.Errorf("blobs = %v", r.Blobs)
		}
	}); err != nil {
		t.Fatal(err)
	}
	for name, other := range map[string]BlobReader{
		"another tenant": {TenantID: "t2", Agent: reader.Agent, RunID: reader.RunID},
		"another agent":  {TenantID: "t1", Agent: "agent:t1/writer", RunID: reader.RunID},
		"another run":    {TenantID: "t1", Agent: reader.Agent, RunID: "run-2"},
		"no run":         {TenantID: "t1", Agent: reader.Agent},
	} {
		if err := f.runs.ServeBlobs(t.Context(), other, req, func(BlobsResponse) { t.Errorf("%s was served", name) }); !errors.Is(err, ErrFileNotFound) {
			t.Errorf("%s = %v", name, err)
		}
	}
	req.Plugins[0].SHAs = []string{gitblob.SHA([]byte("package main"))}
	if err := f.runs.ServeBlobs(t.Context(), reader, req, func(BlobsResponse) { t.Error("an unlisted file was served") }); !errors.Is(err, ErrFileNotFound) {
		t.Errorf("unlisted = %v", err)
	}
}

// A private repository is read with the integration only, and a cached commit
// is not given to who cannot read it.
func TestRepositories_Private(t *testing.T) {
	f := newSourceFixture(t)
	f.repos.push("acme/secret", "main", map[string]string{".claude/commands/a.md": "---\ndescription: A\n---\nb"})
	f.repos.private["acme/secret"] = "tok:secret"
	f.tokens["t1/github/acme"] = "tok"
	repositories := NewRepositories(f.sources, newMemSnapshots(), discard())
	read := func(integration string) skillsclient.RunPlugin {
		got, err := repositories.Resolve(t.Context(), RunRepositoriesRequest{TenantID: "t1", Agent: "agent:t1/a", RunID: "r", Repositories: []skillsclient.RepositoryRef{
			{Owner: "acme", Repo: "secret", Integration: integration},
		}})
		if err != nil {
			t.Fatal(err)
		}
		return got.Plugins[0]
	}
	if p := read("github"); p.Error != "" || len(p.Components) != 1 {
		t.Fatalf("with the integration = %+v", p)
	}
	if p := read(""); p.Error != repositoryUnavailable || len(p.Files) != 0 {
		t.Errorf("without = %+v", p)
	}
}
