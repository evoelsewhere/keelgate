package skills

import (
	"testing"
)

// Opening the plugins of a marketplace costs one more download, not one each,
// also for plugins that are built from other folders of the repository.
func TestHeldRepository(t *testing.T) {
	f := newSourceFixture(t)
	files := map[string]string{
		".github/plugin/marketplace.json": `{"plugins":[{"name":"a","source":"./plugins/a"},{"name":"b","source":"./plugins/b"},{"name":"c","source":"./plugins/c"}]}`,
		"plugins/a/skills/x/SKILL.md":     importedMD("x", "x"),
		"plugins/b/skills/y/SKILL.md":     importedMD("y", "y"),
		"plugins/c/plugin.json":           `{"name":"c","extensions":{"com.github.awesome-copilot":{"skills":["./skills/z"]}}}`,
		"skills/z/SKILL.md":               importedMD("z", "z"),
	}
	f.repos.push("acme/market", "main", files)
	open := func(tenant string, limit int64) int {
		t.Helper()
		f.sources.limits.ArchiveBytes = 1 << 20
		d, err := f.sources.CreateDraft(t.Context(), tenant, alice, CreateDraftRequest{Address: "acme/market"})
		if err != nil {
			t.Fatal(err)
		}
		f.sources.limits.ArchiveBytes = limit
		before := f.repos.archives
		for _, name := range []string{"a", "b", "c"} {
			p, err := f.sources.GetDraftPlugin(t.Context(), tenant, alice, d.ID, name)
			if err != nil || len(p.Skills) != 1 {
				t.Fatalf("%s = %+v, %v", name, p.Skills, err)
			}
		}
		return f.repos.archives - before
	}
	if got := open("t1", 1<<20); got != 1 {
		t.Errorf("%d downloads for three plugins, want 1", got)
	}
	if got := open("t1", 1<<20); got != 0 {
		t.Errorf("%d downloads when it is held, want 0", got)
	}
	if got := open("t2", 1<<20); got != 1 {
		t.Errorf("%d downloads for another tenant, want 1", got)
	}
	// A repository over the memory limit is read plugin by plugin.
	total := 0
	for _, data := range files {
		total += len(data)
	}
	if got := open("t3", int64(total)/2); got < 3 {
		t.Errorf("%d downloads over the limit, want one for each plugin at least", got)
	}
}
