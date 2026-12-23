package skills

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

var alice = Actor{ID: "alice", Name: "Alice"}

func importedMD(name, body string) string {
	return "---\nname: " + name + "\ndescription: does " + name + "\n---\n# " + name + "\n\n" + body + "\n"
}

// market pushes a marketplace with a plugin of its own repository, one pinned
// and one that follows a branch.
func market(f *sourceFixture) {
	pinned := f.repos.push("tools/pinned", "main", map[string]string{"skills/lint/SKILL.md": importedMD("lint", "pinned v1")})
	f.repos.push("tools/branch", "main", map[string]string{"skills/fmt/SKILL.md": importedMD("fmt", "branch v1")})
	pushCatalog(f, pinned, map[string]string{"plugins/docs/skills/pdf/SKILL.md": importedMD("pdf", "local v1"), "plugins/docs/skills/pdf/run.sh": "echo 1", "plugins/docs/hooks/hooks.json": "{}"})
}

func pushCatalog(f *sourceFixture, pinned string, files map[string]string) string {
	files[".claude-plugin/marketplace.json"] = `{"name":"Acme Tools","plugins":[
		{"name":"docs","description":"Documents","source":"./plugins/docs"},
		{"name":"pinned","source":{"source":"github","repo":"tools/pinned","sha":"` + pinned + `"}},
		{"name":"branch","source":{"source":"github","repo":"tools/branch","ref":"main"}},
		{"name":"cmd","source":{"source":"command","command":"false"}}]}`
	return f.repos.push("acme/market", "main", files)
}

// importAll opens and imports the three readable plugins of market.
func importAll(t *testing.T, f *sourceFixture, tenant string) AcceptResponse {
	t.Helper()
	d, err := f.sources.CreateDraft(t.Context(), tenant, alice, CreateDraftRequest{Address: "acme/market"})
	if err != nil {
		t.Fatal(err)
	}
	var req AcceptRequest
	for _, name := range []string{"docs", "pinned", "branch"} {
		if _, err := f.sources.GetDraftPlugin(t.Context(), tenant, alice, d.ID, name); err != nil {
			t.Fatal(err)
		}
		req.Plugins = append(req.Plugins, PluginChoice{Name: name})
	}
	out, err := f.sources.Accept(t.Context(), tenant, alice, d.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// runFiles returns the content of every file a run of the bundles gets, by
// skill path and file.
func runFiles(t *testing.T, f *sourceFixture, tenant string, bundles ...string) map[string]string {
	t.Helper()
	res, err := f.runs.ResolveRun(t.Context(), tenant, "", bundles)
	if err != nil {
		t.Fatal(err)
	}
	req := BlobsRequest{Bundles: bundles}
	for _, s := range res.Skills {
		if s.Error != "" {
			t.Fatalf("skill %s: %s", s.Path, s.Error)
		}
		want := BlobSkill{Marketplace: s.Marketplace, Path: s.Path, Commit: s.Commit}
		for _, file := range s.Files {
			want.SHAs = append(want.SHAs, file.SHA)
		}
		req.Skills = append(req.Skills, want)
	}
	var blobs map[string]string
	if err := f.runs.ServeBlobs(t.Context(), BlobReader{TenantID: tenant}, req, func(r BlobsResponse) {
		blobs = r.Blobs
		for sha, data := range r.Encoded {
			blobs[sha] = string(data)
		}
	}); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, s := range res.Skills {
		for _, file := range s.Files {
			out[s.Path+"/"+file.Path] = blobs[file.SHA]
		}
	}
	return out
}

func TestSources_ImportAndUpdate(t *testing.T) {
	f := newSourceFixture(t)
	market(f)
	d, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/market"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Source.Slug != "acme-tools" || len(d.Plugins) != 4 || d.Plugins[3].Reason == "" {
		t.Fatalf("draft = %+v", d)
	}
	// The catalog alone makes the preview.
	if got := f.repos.tokens; len(got) != 2 {
		t.Errorf("calls = %q, want one listing and one archive", got)
	}
	if _, err := f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{Plugins: []PluginChoice{{Name: "docs"}}}); !errors.Is(err, ErrInvalidSource) {
		t.Errorf("accept of a plugin nobody opened = %v", err)
	}
	if _, err := f.sources.GetDraft(t.Context(), "t1", Actor{ID: "bob"}, d.ID); !errors.Is(err, ErrDraftNotFound) {
		t.Errorf("another person's draft = %v", err)
	}
	if _, err := f.sources.GetDraft(t.Context(), "t2", alice, d.ID); !errors.Is(err, ErrDraftNotFound) {
		t.Errorf("another tenant's draft = %v", err)
	}
	plugin, err := f.sources.GetDraftPlugin(t.Context(), "t1", alice, d.ID, "docs")
	if err != nil {
		t.Fatal(err)
	}
	if len(plugin.Skills) != 1 || plugin.Skills[0].Path != "plugins/docs/skills/pdf" || !slices.Equal(plugin.Skills[0].Scripts, []string{"run.sh"}) ||
		len(plugin.LeftOut) != 0 || plugin.Skills[0].Files[1].Type != "text" {
		t.Errorf("plugin = %+v", plugin)
	}

	out := importAll(t, f, "t1")
	if len(out.Bundles) != 3 || out.Source.Slug != "acme-tools" || len(out.Source.Skills) != 3 || out.Source.UpdateAvailable {
		t.Fatalf("accept = %+v", out)
	}
	accepted := out.Source.Commit

	// The repositories move. Nothing a run gets moves with them.
	f.repos.push("tools/branch", "main", map[string]string{"skills/fmt/SKILL.md": importedMD("fmt", "branch v2"), "skills/new/SKILL.md": importedMD("new", "added")})
	pinned := f.repos.push("tools/pinned", "main", map[string]string{"skills/lint/SKILL.md": importedMD("lint", "pinned v2")})
	f.restart()
	f.repos.down = true
	files := runFiles(t, f, "t1", "docs", "pinned", "branch")
	for path, want := range map[string]string{
		"plugins/docs/skills/pdf/SKILL.md": "local v1", "pinned/skills/lint/SKILL.md": "pinned v1", "branch/skills/fmt/SKILL.md": "branch v1",
	} {
		if !strings.Contains(files[path], want) {
			t.Errorf("%s = %q, want %q", path, files[path], want)
		}
	}
	f.repos.down = false

	checked, err := f.sources.Check(t.Context(), "t1", alice, "acme-tools")
	if err != nil {
		t.Fatal(err)
	}
	// The branch moved; the pin did not, though its repository did.
	if checked.Draft == nil || !checked.Source.UpdateAvailable || !checked.Draft.Update || pinned == "" {
		t.Fatalf("check = %+v", checked)
	}
	branch, err := f.sources.GetDraftPlugin(t.Context(), "t1", alice, checked.Draft.ID, "branch")
	if err != nil {
		t.Fatal(err)
	}
	if len(branch.Skills) != 2 || branch.Skills[0].Status != statusChanged || branch.Skills[1].Status != statusNew {
		t.Fatalf("branch = %+v", branch.Skills)
	}
	change := branch.Skills[0].Changes[0]
	if change.Before == nil || change.After == nil || !strings.Contains(*change.Before, "branch v1") || !strings.Contains(*change.After, "branch v2") {
		t.Errorf("change = %+v", change)
	}
	if _, err := f.sources.Accept(t.Context(), "t1", alice, checked.Draft.ID, AcceptRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.sources.Accept(t.Context(), "t1", alice, checked.Draft.ID, AcceptRequest{}); !errors.Is(err, ErrDraftNotFound) {
		t.Errorf("a second accept = %v", err)
	}
	f.restart()
	files = runFiles(t, f, "t1", "docs", "pinned", "branch")
	if !strings.Contains(files["branch/skills/fmt/SKILL.md"], "branch v2") || !strings.Contains(files["branch/skills/new/SKILL.md"], "added") ||
		!strings.Contains(files["pinned/skills/lint/SKILL.md"], "pinned v1") {
		t.Errorf("after the update = %v", files)
	}

	// A catalog that drops the plugin: its bundle keeps it, marked removed.
	f.repos.push("acme/market", "main", map[string]string{".claude-plugin/marketplace.json": `{"name":"Acme Tools","plugins":[{"name":"docs","source":"./plugins/docs"}]}`,
		"plugins/docs/skills/pdf/SKILL.md": importedMD("pdf", "local v2")})
	checked, err = f.sources.Check(t.Context(), "t1", alice, "acme-tools")
	if err != nil || checked.Draft == nil {
		t.Fatalf("check = %+v %v", checked, err)
	}
	res, err := f.sources.Accept(t.Context(), "t1", alice, checked.Draft.ID, AcceptRequest{})
	if err != nil {
		t.Fatal(err)
	}
	removed := 0
	for _, s := range res.Source.Skills {
		if s.Removed {
			removed++
		}
	}
	if removed != 3 || res.Source.Commit == accepted || len(res.Source.Plugins) != 3 || res.Source.UpdateAvailable {
		t.Errorf("skills = %+v, want the dropped plugins' skills kept as removed", res.Source.Skills)
	}
	if got := runFiles(t, f, "t1", "pinned"); len(got) != 1 {
		t.Errorf("run of a removed plugin = %v", got)
	}

	// No event holds what a skill says.
	for _, e := range f.store.events {
		data, err := json.Marshal(e.Entity)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "branch v") || strings.Contains(string(data), "does ") {
			t.Errorf("event %s holds skill content: %s", e.Type, data)
		}
	}
	if f.store.events[0].Type != events.SkillSourceCreated || !slices.ContainsFunc(f.store.events, func(e events.Event) bool { return e.Type == events.SkillSourceUpdateAvailable }) {
		t.Errorf("events = %v", f.store.events)
	}
}

func TestSources_EditedBundleIsLeftAlone(t *testing.T) {
	f := newSourceFixture(t)
	market(f)
	importAll(t, f, "t1")
	// A bundle that an earlier import made keeps its list of skills.
	b := f.bundles.rows["t1/branch"]
	b.Edited, b.Skills, b.Plugins = true, []SkillRef{{Marketplace: "acme-tools", Path: "branch/skills/fmt"}}, nil
	f.bundles.rows["t1/branch"] = b
	f.repos.push("tools/branch", "main", map[string]string{"skills/fmt/SKILL.md": importedMD("fmt", "v2"), "skills/new/SKILL.md": importedMD("new", "x")})
	checked, err := f.sources.Check(t.Context(), "t1", alice, "acme-tools")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.sources.Accept(t.Context(), "t1", alice, checked.Draft.ID, AcceptRequest{}); err != nil {
		t.Fatal(err)
	}
	if got := f.bundles.rows["t1/branch"].Skills; len(got) != 1 {
		t.Errorf("edited bundle = %v", got)
	}
}

func TestSources_RemovalAndTenants(t *testing.T) {
	f := newSourceFixture(t)
	market(f)
	importAll(t, f, "t1")
	out := importAll(t, f, "t2")
	if out.Source.Slug != "acme-tools" || len(out.Bundles) != 3 {
		t.Fatalf("the second tenant = %+v", out)
	}

	var inUse *SourceInUseError
	if err := f.sources.Delete(t.Context(), "t1", "acme-tools"); !errors.As(err, &inUse) || !slices.Equal(inUse.Bundles, []string{"branch", "docs", "pinned"}) {
		t.Fatalf("delete of a held source = %v", err)
	}
	for _, slug := range []string{"branch", "docs", "pinned"} {
		delete(f.bundles.rows, "t1/"+slug)
	}
	if err := f.sources.Delete(t.Context(), "t1", "acme-tools"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.sources.Get(t.Context(), "t1", "acme-tools"); !errors.Is(err, ErrSourceNotFound) {
		t.Errorf("after delete = %v", err)
	}
	// The other tenant keeps the same files.
	if got := runFiles(t, f, "t2", "docs"); len(got) != 2 {
		t.Errorf("the other tenant's run = %v", got)
	}
}

func TestSources_Refusals(t *testing.T) {
	f := newSourceFixture(t)
	market(f)
	f.tenants["locked"] = true
	if _, err := f.sources.CreateDraft(t.Context(), "locked", alice, CreateDraftRequest{Address: "acme/market"}); !errors.Is(err, declarative.ErrAPIAuthoringDisabled) {
		t.Errorf("locked tenant = %v", err)
	}
	if _, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "https://gitlab.com/a/b"}); !errors.Is(err, source.ErrAddress) {
		t.Errorf("another host = %v", err)
	}
	if _, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/nothing"}); !errors.Is(err, ErrRepositoryNotFound) {
		t.Errorf("unknown repository = %v", err)
	}
	f.declared["t1"] = []*Marketplace{{TenantID: "t1"}}
	f.declared["t1"][0].Slug = "acme-tools"
	d, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/market"})
	if err != nil || d.Source.Slug != "acme-tools-2" {
		t.Errorf("a declared slug wins: %+v %v", d.Source, err)
	}
	if err := f.sources.Delete(t.Context(), "t1", "acme-tools"); !errors.Is(err, ErrDeclaredSource) {
		t.Errorf("delete of a declared source = %v", err)
	}
	follow := true
	if _, err := f.sources.GetDraftPlugin(t.Context(), "t1", alice, d.ID, "docs"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{Plugins: []PluginChoice{{Name: "docs"}}, Follow: &follow}); !errors.Is(err, ErrInvalidSource) {
		t.Errorf("follow of an external source = %v", err)
	}
}

func TestSources_PrivateRepository(t *testing.T) {
	f := newSourceFixture(t)
	f.repos.push("acme/private", "main", map[string]string{"skills/a/SKILL.md": importedMD("a", "x")})
	f.repos.private["acme/private"] = "tok:private"
	f.tokens["t1/github/acme"] = "tok"
	for _, req := range []CreateDraftRequest{{Address: "acme/private"}, {Address: "acme/private", Integration: "other"}} {
		if _, err := f.sources.CreateDraft(t.Context(), "t1", alice, req); err == nil {
			t.Errorf("%+v was read", req)
		}
	}
	if _, err := f.sources.CreateDraft(t.Context(), "t2", alice, CreateDraftRequest{Address: "acme/private", Integration: "github"}); !errors.Is(err, ErrIntegration) {
		t.Errorf("another tenant's integration = %v", err)
	}
	if _, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/private", Integration: "github"}); err != nil {
		t.Fatal(err)
	}
}

func TestSources_FollowAcceptsForAnInternalSource(t *testing.T) {
	f := newSourceFixture(t)
	f.repos.push("acme/ours", "main", map[string]string{"skills/a/SKILL.md": importedMD("a", "v1")})
	d, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/ours"})
	if err != nil {
		t.Fatal(err)
	}
	follow := true
	if _, err := f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{Origin: originInternal, Follow: &follow}); err != nil {
		t.Fatal(err)
	}
	commit := f.repos.push("acme/ours", "main", map[string]string{"skills/a/SKILL.md": importedMD("a", "v2")})
	f.store.due = []Source{{TenantID: "t1", Slug: "ours"}, {TenantID: "t1", Slug: "gone"}}
	f.sources.tick(t.Context())
	got, err := f.sources.Get(t.Context(), "t1", "ours")
	if err != nil || got.Commit != commit || got.UpdatedBy.ID != systemActor.ID {
		t.Errorf("followed source = %+v %v", got.SourceSummary, err)
	}
}

func TestSources_Upload(t *testing.T) {
	f := newSourceFixture(t)
	upload := func(body string) (DraftView, error) {
		return f.sources.CreateUpload(t.Context(), "t1", alice, Upload{Files: []source.UploadedFile{
			{Name: "mine/a/SKILL.md", Data: []byte(importedMD("a", body))},
			{Name: "mine/a/tool.py", Data: []byte("print()")},
			{Name: "mine/broken/SKILL.md", Data: []byte("no frontmatter")},
		}})
	}
	d, err := upload("v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Plugins) != 1 || len(d.Plugins[0].Skills) != 2 || d.Plugins[0].Skills[1].Problem == "" || d.Source.Slug != UploadsSlug {
		t.Fatalf("draft = %+v", d)
	}
	out, err := f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{Bundle: &BundleChoice{Slug: "mine", Name: "Mine"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Bundles) != 1 || len(out.Source.Skills) != 1 || out.Source.Skills[0].UpdatedBy.ID != "alice" {
		t.Fatalf("accept = %+v", out)
	}
	events1 := len(f.store.events)
	d, err = upload("v2")
	if err != nil || d.Plugins[0].Skills[0].Status != statusChanged {
		t.Fatalf("second upload = %+v %v", d, err)
	}
	if _, err := f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{}); err != nil {
		t.Fatal(err)
	}
	if len(f.store.events) != events1+1 {
		t.Error("a replaced skill recorded no event")
	}
	f.restart()
	if got := runFiles(t, f, "t1", "mine"); !strings.Contains(got["a/SKILL.md"], "v2") {
		t.Errorf("run = %v", got)
	}

	data, err := f.skills.Archive(t.Context(), "t1", UploadsSlug, "a")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(zr.File) != 2 || zr.File[0].Name != "a/SKILL.md" {
		t.Fatalf("archive = %v", err)
	}
	r, err := zr.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	if content, err := io.ReadAll(r); err != nil || !strings.Contains(string(content), "v2") {
		t.Errorf("archived SKILL.md = %q %v", content, err)
	}
	if _, err := f.skills.Archive(t.Context(), "t2", UploadsSlug, "a"); !errors.Is(err, ErrMarketplaceNotFound) {
		t.Errorf("another tenant's download = %v", err)
	}

	var inUse *SourceInUseError
	if err := f.sources.DeleteUpload(t.Context(), "t1", alice, "a"); !errors.As(err, &inUse) {
		t.Errorf("delete of a held skill = %v", err)
	}
	delete(f.bundles.rows, "t1/mine")
	if err := f.sources.DeleteUpload(t.Context(), "t1", alice, "a"); err != nil {
		t.Fatal(err)
	}
	if len(f.store.blobs) != 0 || len(f.store.sources) != 0 {
		t.Errorf("left after the last skill: %d blobs, %d sources", len(f.store.blobs), len(f.store.sources))
	}
}

func TestSources_AGonePluginRepositoryDoesNotBlockUpdates(t *testing.T) {
	f := newSourceFixture(t)
	market(f)
	importAll(t, f, "t1")
	delete(f.repos.refs, "tools/branch")
	pinned := f.repos.push("tools/pinned", "main", map[string]string{"skills/lint/SKILL.md": importedMD("lint", "pinned v2")})
	pushCatalog(f, pinned, map[string]string{"plugins/docs/skills/pdf/SKILL.md": importedMD("pdf", "local v2")})
	checked, err := f.sources.Check(t.Context(), "t1", alice, "acme-tools")
	if err != nil || checked.Draft == nil || checked.Source.CheckError == "" {
		t.Fatalf("check = %+v %v", checked, err)
	}
	res, err := f.sources.Accept(t.Context(), "t1", alice, checked.Draft.ID, AcceptRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Source.UpdateAvailable {
		t.Errorf("source = %+v", res.Source.Plugins)
	}
	files := runFiles(t, f, "t1", "docs", "pinned", "branch")
	if !strings.Contains(files["branch/skills/fmt/SKILL.md"], "branch v1") || !strings.Contains(files["pinned/skills/lint/SKILL.md"], "pinned v2") {
		t.Errorf("files = %v", files)
	}
}

// A repository whose name is a page of the console gets another slug, and no
// request can give a source one.
func TestSources_ReservedSlugs(t *testing.T) {
	f := newSourceFixture(t)
	for _, name := range []string{"bundles", "drafts", "sources"} {
		f.repos.push("acme/"+name, "main", map[string]string{"skills/a/SKILL.md": importedMD("a", "x")})
		d, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/" + name})
		if err != nil || d.Source.Slug != name+"-2" {
			t.Fatalf("%s: %+v %v", name, d.Source, err)
		}
		_, err = f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{Slug: name})
		if !errors.Is(err, ErrInvalidSource) || !strings.Contains(err.Error(), "reserved") {
			t.Errorf("accept as %q = %v", name, err)
		}
	}
}
