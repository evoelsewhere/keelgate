package skills

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/gitblob"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

func TestSupport(t *testing.T) {
	hook := func(edit func(*skillsclient.HookPart)) skillsclient.Component {
		h := skillsclient.HookPart{Event: "PreToolUse", Type: "command", Command: "x", Format: "claude"}
		edit(&h)
		return skillsclient.Component{ID: "hook:PreToolUse-1", Kind: skillsclient.KindHook, Hook: &h}
	}
	server := func(s skillsclient.ServerPart) skillsclient.Component {
		return skillsclient.Component{Kind: skillsclient.KindMCPServer, Server: &s}
	}
	for name, tc := range map[string]struct {
		c skillsclient.Component
		// want is the state in claude-code, codex, opencode and evo.
		want [4]string
		note string
	}{
		"command": {skillsclient.Component{Kind: skillsclient.KindCommand}, [4]string{useYes, useYes, useYes, useYes}, ""},
		"agent with tools": {
			skillsclient.Component{Kind: skillsclient.KindAgent, Agent: &skillsclient.AgentPart{Tools: []string{"Read"}}},
			[4]string{useYes, useYes, useYes, useYes}, "Tool limits do not apply in Codex.",
		},
		"hook":             {hook(func(*skillsclient.HookPart) {}), [4]string{useAccept, useNo, useNo, useNo}, "Codex does not run hooks from plugins here."},
		"http hook":        {hook(func(h *skillsclient.HookPart) { h.Type = "http" }), [4]string{useNo, useNo, useNo, useNo}, "This one calls a web address."},
		"hook with if":     {hook(func(h *skillsclient.HookPart) { h.If = "Bash(rm *)" }), [4]string{useNo, useNo, useNo, useNo}, `"if"`},
		"cursor hook":      {hook(func(h *skillsclient.HookPart) { h.Format = "cursor" }), [4]string{useNo, useNo, useNo, useNo}, "Cursor format"},
		"unknown event":    {hook(func(h *skillsclient.HookPart) { h.Event = "Never" }), [4]string{useNo, useNo, useNo, useNo}, "Never"},
		"local server":     {server(skillsclient.ServerPart{Transport: skillsclient.TransportStdio, Command: "x"}), [4]string{useAccept, useAccept, useAccept, useAccept}, ""},
		"remote server":    {server(skillsclient.ServerPart{Transport: skillsclient.TransportHTTP, URL: "https://a.example"}), [4]string{useGateway, useGateway, useGateway, useGateway}, "tool gateway"},
		"loopback server":  {server(skillsclient.ServerPart{Transport: skillsclient.TransportHTTP, URL: "http://127.0.0.1:3000/mcp"}), [4]string{useNo, useNo, useNo, useNo}, "local machine"},
		"language server":  {skillsclient.Component{Kind: skillsclient.KindLSPServer}, [4]string{useNo, useNo, useNo, useNo}, "outside the sandbox"},
		"workflow":         {skillsclient.Component{Kind: "workflow"}, [4]string{useNo, useNo, useNo, useNo}, "JavaScript"},
		"a broken command": {skillsclient.Component{Kind: skillsclient.KindCommand, Problem: "no description"}, [4]string{useNo, useNo, useNo, useNo}, "no description"},
	} {
		got := Support(tc.c)
		if len(got) != 4 || got[0].Harness != harnesses.ClaudeCode || got[1].Harness != harnesses.Codex {
			t.Fatalf("%s: uses = %+v", name, got)
		}
		var states [4]string
		notes := ""
		for i, u := range got {
			states[i], notes = u.State, notes+u.Note+" "
			if u.State == useNo && u.Note == "" {
				t.Errorf("%s: a no without a reason in %s", name, u.Harness)
			}
		}
		if states != tc.want || !strings.Contains(notes, tc.note) {
			t.Errorf("%s = %q %q", name, states, notes)
		}
	}
	if spaced := pluginSupport("Review Kit", skillsclient.Component{Kind: skillsclient.KindAgent, Name: "pr"}); spaced[1].Note != "Its name here is Review-Kit-pr." {
		t.Errorf("names = %+v", spaced)
	}
	named := pluginSupport("review", skillsclient.Component{Kind: skillsclient.KindCommand, Name: "pr"})
	if named[0].Note != "Call it as /review:pr." || named[1].Note != "Call it as $review:pr." || named[2].Note != "Call it as /review/pr." ||
		named[3].Note != "Call it as /review:pr." {
		t.Errorf("names = %+v", named)
	}
}

const (
	pluginBinary = "\x00\xff\xfe binary"
	pluginScript = "#!/bin/sh\necho guard\n"
)

// storePlugin stores one source of t1 with a plugin that has a skill, a hook,
// a local server, a command and a language server. edit changes it before it is
// stored.
func storePlugin(t *testing.T, f *sourceFixture, script string, edit ...func(*SourcePlugin)) SourceState {
	t.Helper()
	blobs := map[string][]byte{}
	file := func(path, content string, executable bool) manifestFile {
		sha := gitblob.SHA([]byte(content))
		blobs[sha] = []byte(content)
		return manifestFile{
			SkillFileInfo: SkillFileInfo{Path: path, Size: int64(len(content)), Executable: executable},
			SHA:           sha, Binary: isBinary([]byte(content)),
		}
	}
	md := file(skillFileName, importedMD("lint", "body"), false)
	font := file("font.bin", pluginBinary, false)
	guard := file("guard.sh", script, true)
	inPlugin := func(p string, f manifestFile) manifestFile { f.Path = p; return f }
	state := SourceState{
		Source: Source{
			ID: "src-1", TenantID: "t1", Slug: "tools", Kind: kindRepository, Name: "Tools", Origin: originExternal,
			Owner: "acme", Repo: "tools", Version: 1,
		},
		Plugins: []SourcePlugin{{
			Name: "review", IsPlugin: true, Whole: true, Title: "Review", Version: "1.0.0", Complete: true, Commit: "c1", LatestCommit: "c1",
			Files: []manifestFile{inPlugin("skills/lint/SKILL.md", md), inPlugin("skills/lint/font.bin", font), inPlugin("scripts/guard.sh", guard)},
			Components: []skillsclient.Component{
				{ID: "hook:PreToolUse-1", Kind: skillsclient.KindHook, Name: "PreToolUse-1", Hook: &skillsclient.HookPart{Event: "PreToolUse", Type: "command", Command: "sh guard.sh", Format: "claude"}},
				{ID: "mcp_server:local", Kind: skillsclient.KindMCPServer, Name: "local", Server: &skillsclient.ServerPart{Transport: skillsclient.TransportStdio, Command: "npx"}},
				{ID: "command:pr", Kind: skillsclient.KindCommand, Name: "pr", Command: &skillsclient.CommandPart{}},
				{ID: "lsp_server:go", Kind: skillsclient.KindLSPServer, Name: "go"},
			},
		}},
		Skills: []SourceSkill{{Path: "review/skills/lint", Plugins: []string{"review"}, Name: "lint", Title: "lint", Folder: "skills/lint", Files: []manifestFile{md, font}}},
	}
	for _, e := range edit {
		e(&state.Plugins[0])
	}
	if old, err := f.store.GetSource(t.Context(), "t1", "tools"); err == nil {
		state.Version, state.Programs, state.Options, state.Servers = old.Version+1, old.Programs, old.Options, old.Servers
		settleSettings(&state)
	}
	state.ContentVersion = contentVersion(state.Skills, state.Plugins)
	if err := f.store.SaveSource(t.Context(), state, blobs, 0); err != nil {
		t.Fatal(err)
	}
	return state
}

func pluginBundle(t *testing.T, f *sourceFixture) BundleView {
	t.Helper()
	v, err := f.runs.CreateBundle(t.Context(), "t1", CreateBundleRequest{Slug: "review", Name: "Review", Plugins: []PluginRef{{Source: "tools", Name: "review"}}})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func resolve(t *testing.T, f *sourceFixture, harness string) RunSkillsResponse {
	t.Helper()
	out, err := f.runs.ResolveRun(t.Context(), "t1", harness, []string{"review"})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func partStates(p skillsclient.RunPlugin) map[string]string {
	out := map[string]string{}
	for _, part := range p.Parts {
		out[part.ID] = part.Status
	}
	return out
}

func pluginDetail(t *testing.T, f *sourceFixture) PluginDetail {
	t.Helper()
	d, err := f.sources.GetPlugin(t.Context(), "t1", "tools", "review")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func acceptPrograms(t *testing.T, f *sourceFixture, ids ...string) {
	t.Helper()
	var req ProgramsRequest
	for _, c := range pluginDetail(t, f).Components {
		if slices.Contains(ids, c.ID) {
			req.Accept = append(req.Accept, ProgramChoice{ID: c.ID, Digest: c.Acceptance.Digest})
		}
	}
	if _, err := f.sources.SetPrograms(t.Context(), "t1", alice, "tools", "review", req); err != nil {
		t.Fatal(err)
	}
}

// A bundle says which remote servers its plugin needs and, per harness, how
// many programs still wait for someone to accept them.
func TestPlugins_BundleServersAndToAccept(t *testing.T) {
	remote := func(name, url string) skillsclient.Component {
		return skillsclient.Component{ID: "mcp_server:" + name, Kind: skillsclient.KindMCPServer, Name: name,
			Server: &skillsclient.ServerPart{Transport: skillsclient.TransportHTTP, URL: url}}
	}
	f := newSourceFixture(t)
	storePlugin(t, f, pluginScript, func(p *SourcePlugin) {
		p.Components = append(p.Components,
			remote("linear", "https://linear.example.com/mcp"), remote("slack", "https://slack.example.com/mcp"),
			remote("plain", "http://plain.example.com/mcp"), remote("loopback", "http://127.0.0.1:3000/mcp"))
	})
	pluginBundle(t, f)
	var digest string
	for _, c := range pluginDetail(t, f).Components {
		if c.Name == "linear" {
			digest = c.Connection.Digest
		}
	}
	if _, err := f.sources.ConnectServer(t.Context(), "t1", alice, "tools", "review", "linear", ConnectRequest{Server: "linear-mcp", Digest: digest}); err != nil {
		t.Fatal(err)
	}
	view := func() BundlePlugin {
		v, err := f.runs.GetBundle(t.Context(), "t1", "review")
		if err != nil {
			t.Fatal(err)
		}
		return v.Plugins[0]
	}

	got := view()
	// A harness cannot use a server at a loopback address, so it is not listed.
	want := []BundlePluginServer{
		{Name: "linear", State: connected, Server: "linear-mcp"},
		{Name: "slack", State: notConnected},
		{Name: "plain", State: impossible},
	}
	if !slices.Equal(got.Servers, want) {
		t.Errorf("servers = %+v", got.Servers)
	}
	// A hook waits only where it runs, a local server in every harness.
	toAccept := map[string]int{harnesses.ClaudeCode: 2, harnesses.Codex: 1, harnesses.OpenCode: 1, harnesses.Evo: 1}
	if !maps.Equal(got.ToAccept, toAccept) {
		t.Errorf("toAccept = %v", got.ToAccept)
	}

	acceptPrograms(t, f, "mcp_server:local")
	toAccept = map[string]int{harnesses.ClaudeCode: 1, harnesses.Codex: 0, harnesses.OpenCode: 0, harnesses.Evo: 0}
	if got := view(); !maps.Equal(got.ToAccept, toAccept) || got.Programs != (ProgramCounts{Total: 2, Accepted: 1}) {
		t.Errorf("after accepting = %v %+v", got.ToAccept, got.Programs)
	}
}

// A program reaches a run only while the files it was accepted with are
// unchanged, and only in a harness that runs it.
func TestPlugins_AcceptAndRun(t *testing.T) {
	f := newSourceFixture(t)
	storePlugin(t, f, pluginScript)
	v := pluginBundle(t, f)
	if len(v.Plugins) != 1 || v.Plugins[0].Programs != (ProgramCounts{Total: 2}) || v.Plugins[0].Counts["skill"] != 1 ||
		len(v.Plugins[0].Skills) != 1 || !slices.Equal(v.Plugins[0].Uses[harnesses.Codex], []string{"1 hook", "1 language server"}) {
		t.Fatalf("bundle = %+v", v.Plugins)
	}

	got := resolve(t, f, harnesses.ClaudeCode)
	if len(got.Plugins) != 1 || len(got.Skills) != 1 || got.Skills[0].Plugin != "review" || got.Skills[0].PluginSource != "tools" ||
		len(got.Bundles[0].Skills) != 1 {
		t.Fatalf("run = %+v", got)
	}
	p := got.Plugins[0]
	states := partStates(p)
	if len(states) != 4 || states["hook:PreToolUse-1"] != "not_accepted" || states["mcp_server:local"] != "not_accepted" ||
		states["command:pr"] != "delivered" || states["lsp_server:go"] != "unused" {
		t.Errorf("parts = %v", states)
	}
	if len(p.Components) != 1 || p.Components[0].ID != "command:pr" || len(p.Files) != 3 {
		t.Errorf("plugin = %+v", p)
	}

	// A digest that was not seen is refused, and so is a part that is no program.
	for req, sentinel := range map[*ProgramsRequest]error{
		{Accept: []ProgramChoice{{ID: "hook:PreToolUse-1", Digest: "stale"}}}: ErrSourceConflict,
		{Accept: []ProgramChoice{{ID: "command:pr", Digest: "x"}}}:            ErrInvalidSource,
		{Revoke: []string{"hook:none"}}:                                       ErrInvalidSource,
	} {
		if _, err := f.sources.SetPrograms(t.Context(), "t1", alice, "tools", "review", *req); !errors.Is(err, sentinel) {
			t.Errorf("%+v = %v", req, err)
		}
	}

	acceptPrograms(t, f, "hook:PreToolUse-1", "mcp_server:local")
	if e := f.store.events[len(f.store.events)-1]; e.Type != events.SkillPluginUpdated || e.Subject != "skill-plugins/tools/review" ||
		len(e.Entity.(events.SkillPluginPayload).Programs) != 2 {
		t.Errorf("event = %+v", e)
	}
	if p = resolve(t, f, harnesses.ClaudeCode).Plugins[0]; len(p.Components) != 3 {
		t.Errorf("accepted = %+v", p.Parts)
	}
	if p = resolve(t, f, harnesses.Codex).Plugins[0]; partStates(p)["hook:PreToolUse-1"] != "unused" || partStates(p)["mcp_server:local"] != "delivered" {
		t.Errorf("codex = %+v", p.Parts)
	}

	// One changed byte of any file ends both, and changing it back does not
	// bring them back.
	for _, script := range []string{pluginScript + " ", pluginScript} {
		storePlugin(t, f, script)
		p = resolve(t, f, harnesses.ClaudeCode).Plugins[0]
		if partStates(p)["hook:PreToolUse-1"] != "not_accepted" || partStates(p)["mcp_server:local"] != "not_accepted" || len(p.Components) != 1 {
			t.Errorf("after a change = %+v", p.Parts)
		}
		if a := pluginDetail(t, f).Components[0].Acceptance; !a.Outdated || a.Accepted {
			t.Errorf("acceptance = %+v", a)
		}
	}
	f.tenants["t1"] = true
	if _, err := f.sources.SetPrograms(t.Context(), "t1", alice, "tools", "review", ProgramsRequest{}); err == nil {
		t.Error("a tenant locked to files accepted a program")
	}
}

// Plugin files arrive byte for byte, and only for a bundle and tenant that hold
// the plugin.
func TestPlugins_Blobs(t *testing.T) {
	f := newSourceFixture(t)
	state := storePlugin(t, f, pluginScript)
	pluginBundle(t, f)
	p := resolve(t, f, harnesses.ClaudeCode).Plugins[0]
	req := BlobsRequest{Bundles: []string{"review"}, Plugins: []skillsclient.BlobPlugin{{Source: "tools", Name: "review", Commit: p.Commit}}}
	for _, file := range p.Files {
		req.Plugins[0].SHAs = append(req.Plugins[0].SHAs, file.SHA)
	}
	var got BlobsResponse
	if err := f.runs.ServeBlobs(t.Context(), BlobReader{TenantID: "t1"}, req, func(r BlobsResponse) { got = r }); err != nil {
		t.Fatal(err)
	}
	if string(got.Encoded[gitblob.SHA([]byte(pluginBinary))]) != pluginBinary || got.Blobs[gitblob.SHA([]byte(pluginScript))] != pluginScript {
		t.Errorf("blobs = %q %q", got.Blobs, got.Encoded)
	}

	refused := func(name, tenant string, change func(*BlobsRequest)) {
		t.Helper()
		bad := clone(req)
		change(&bad)
		err := f.runs.ServeBlobs(t.Context(), BlobReader{TenantID: tenant}, bad, func(BlobsResponse) { t.Errorf("%s was served", name) })
		if !errors.Is(err, ErrFileNotFound) {
			t.Errorf("%s = %v", name, err)
		}
	}
	refused("another tenant", "t2", func(*BlobsRequest) {})
	refused("no bundle", "t1", func(r *BlobsRequest) { r.Bundles = nil })
	refused("another commit", "t1", func(r *BlobsRequest) { r.Plugins[0].Commit = "0" + state.ContentVersion[1:] })
	refused("an unlisted sha", "t1", func(r *BlobsRequest) { r.Plugins[0].SHAs = []string{gitblob.SHA([]byte("other"))} })
}

func TestPlugins_RunBytesAndRemoval(t *testing.T) {
	f := newSourceFixture(t)
	storePlugin(t, f, pluginScript)
	pluginBundle(t, f)
	// The skill counts first, and only the plugin's other file is over.
	skill := resolve(t, f, "").Skills[0]
	f.runs.runs.SkillBytes = skillManifest{Files: skill.Files}.size() + 1
	got := resolve(t, f, "")
	if got.Skills[0].Error != "" || got.Plugins[0].Error != skillTooLarge || len(got.Plugins[0].Files) != 0 {
		t.Errorf("run = %+v", got.Plugins[0])
	}
	var inUse *SourceInUseError
	if err := f.sources.Delete(t.Context(), "t1", "tools"); !errors.As(err, &inUse) || !slices.Equal(inUse.Bundles, []string{"review"}) {
		t.Errorf("delete = %v", err)
	}
	for _, req := range []CreateBundleRequest{
		{Slug: "a", Name: "A", Plugins: []PluginRef{{Source: "tools", Name: "none"}}},
		{Slug: "b", Name: "B", Plugins: []PluginRef{{Source: "none", Name: "review"}}},
	} {
		if _, err := f.runs.CreateBundle(t.Context(), "t1", req); !errors.Is(err, ErrUnknownPlugin) {
			t.Errorf("%+v = %v", req.Plugins, err)
		}
	}
	if _, err := f.runs.CreateBundle(t.Context(), "t2", CreateBundleRequest{Slug: "c", Name: "C", Plugins: []PluginRef{{Source: "tools", Name: "review"}}}); !errors.Is(err, ErrUnknownPlugin) {
		t.Errorf("another tenant's plugin = %v", err)
	}
}

// Every route of the plugin API checks its scope, and reads only the tenant's
// listed files.
func TestPluginAPI(t *testing.T) {
	f := newSourceFixture(t)
	storePlugin(t, f, pluginScript)
	signer := newTestSigner(t)
	eval := &fakeEvaluator{allow: true}
	c := NewSourceController(discard(), f.sources, f.skills, signer.verifier, eval, noBlocklist{})
	server := api.NewAPI(context.Background(), discard()).Server(context.Background(), 0, "/", nil, c)
	call := func(tenant, method, target string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/v1"+target, strings.NewReader("{}"))
		r.Header.Set("Authorization", "Bearer "+signer.sign(token.KeelgateClaims{TenantID: tenant, PrincipalType: token.PrincipalTypeHuman}))
		rr := httptest.NewRecorder()
		server.Handler.ServeHTTP(rr, r)
		return rr
	}
	for route, action := range map[string]string{
		"GET /plugins":              "read",
		"GET /plugins/tools/review": "read",
		"GET /plugins/tools/review/file?path=skills/lint/font.bin": "read",
		"PUT /plugins/tools/review/programs":                       "write",
		"PUT /plugins/tools/review/options":                        "write",
		"PUT /plugins/tools/review/servers/none":                   "write",
		"DELETE /plugins/tools/review/servers/none":                "write",
		"DELETE /skill-sources/uploads/plugins/none":               "write",
	} {
		method, target, _ := strings.Cut(route, " ")
		before := len(eval.inputs)
		rr := call("t1", method, target)
		if len(eval.inputs) == before || eval.inputs[len(eval.inputs)-1].Action != action {
			t.Errorf("%s checked no %s scope: %d %s", route, action, rr.Code, rr.Body)
		}
	}
	if rr := call("t1", http.MethodGet, "/plugins/tools/review/file?path=../x"); rr.Code != http.StatusNotFound {
		t.Errorf("unlisted file = %d", rr.Code)
	}
	if rr := call("t2", http.MethodGet, "/plugins/tools/review"); rr.Code != http.StatusNotFound {
		t.Errorf("another tenant = %d", rr.Code)
	}
}

const reviewManifest = `{"name":"review","version":"1.0.0","userConfig":{"site":{"type":"string","title":"Site"}}}`

// reviewPlugin is a plugin repository with a skill, a binary file, a command
// and a hook.
func reviewPlugin(script string) map[string]string {
	return map[string]string{
		".claude-plugin/plugin.json": reviewManifest,
		"skills/lint/SKILL.md":       importedMD("lint", "See [data](data.zip)."),
		"skills/lint/data.zip":       pluginBinary,
		"commands/pr.md":             "---\ndescription: Open a PR\n---\nDo it",
		"hooks/hooks.json":           `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"sh ${CLAUDE_PLUGIN_ROOT}/guard.sh"}]}]}}`,
		"guard.sh":                   script,
	}
}

// A whole plugin is previewed, imported with the program the person saw, and
// updated; the binary file arrives as it is.
func TestPlugins_ImportAndUpdate(t *testing.T) {
	f := newSourceFixture(t)
	f.repos.push("acme/review", "main", reviewPlugin(pluginScript))
	d, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/review"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.sources.GetDraftPlugin(t.Context(), "t1", alice, d.ID, "review")
	if err != nil {
		t.Fatal(err)
	}
	if v.Version != "1.0.0" || len(v.Components) != 2 || len(v.Files) != 6 || v.Status != statusNew || len(v.Options) != 1 ||
		len(v.Skills) != 1 || v.Skills[0].Folder != "skills/lint" || len(v.Skills[0].References) != 1 || len(v.Skills[0].Files) != 2 {
		t.Fatalf("preview = %+v", v)
	}
	got, err := f.sources.GetDraftFile(t.Context(), "t1", alice, d.ID, "review", "", "guard.sh")
	if err != nil || got.Content != pluginScript {
		t.Errorf("plugin file = %+v %v", got, err)
	}
	var hook ProgramChoice
	for _, c := range v.Components {
		if c.Acceptance != nil {
			hook = ProgramChoice{ID: c.ID, Digest: c.Acceptance.Digest}
		}
	}
	out, err := f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{Plugins: []PluginChoice{{Name: "review", Programs: []ProgramChoice{hook}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Bundles) != 1 || out.Bundles[0].Skills != 1 || out.Source.Plugins[0].Programs != (ProgramCounts{Total: 1, Accepted: 1}) {
		t.Fatalf("accept = %+v", out)
	}
	run, err := f.runs.ResolveRun(t.Context(), "t1", "", []string{"review"})
	if err != nil || len(run.Plugins) != 1 || len(run.Plugins[0].Components) != 2 || len(run.Plugins[0].Files) != 6 || len(run.Skills) != 1 {
		t.Fatalf("run = %+v %v", run, err)
	}

	f.repos.push("acme/review", "main", reviewPlugin(pluginScript+"echo more\n"))
	checked, err := f.sources.Check(t.Context(), "t1", alice, out.Source.Slug)
	if err != nil || checked.Draft == nil {
		t.Fatalf("check = %+v %v", checked, err)
	}
	v, err = f.sources.GetDraftPlugin(t.Context(), "t1", alice, checked.Draft.ID, "review")
	if err != nil || v.Status != statusChanged || len(v.Changes) != 1 || v.Changes[0].Path != "guard.sh" || v.Changes[0].After == nil {
		t.Fatalf("update = %+v %v", v.Changes, err)
	}
	if _, err = f.sources.Accept(t.Context(), "t1", alice, checked.Draft.ID, AcceptRequest{}); err != nil {
		t.Fatal(err)
	}
	detail, err := f.sources.GetPlugin(t.Context(), "t1", out.Source.Slug, "review")
	if err != nil || detail.Programs != (ProgramCounts{Total: 1}) || !detail.Complete {
		t.Errorf("after the update = %+v %v", detail.Programs, err)
	}
}

// Skills chosen one by one bring no files or parts of their plugin, and a
// plugin without skills is imported for its parts.
func TestPlugins_Choices(t *testing.T) {
	f := newSourceFixture(t)
	f.repos.push("acme/review", "main", reviewPlugin(pluginScript))
	d, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/review"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{Plugins: []PluginChoice{{Name: "review", Skills: []string{"skills/lint"}}}})
	if err != nil {
		t.Fatal(err)
	}
	detail, err := f.sources.GetPlugin(t.Context(), "t1", out.Source.Slug, "review")
	if err != nil || detail.Complete || len(detail.Files) != 0 || len(detail.Components) != 0 || len(out.Bundles) != 0 {
		t.Errorf("skills only = %+v %v", detail, err)
	}

	up, err := f.sources.CreateUpload(t.Context(), "t1", alice, Upload{Files: []source.UploadedFile{
		{Name: "cmds/.claude-plugin/plugin.json", Data: []byte(`{"name":"cmds"}`)},
		{Name: "cmds/commands/pr.md", Data: []byte("---\ndescription: Open a PR\n---\nDo it")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.sources.Accept(t.Context(), "t1", alice, up.ID, AcceptRequest{}); err != nil {
		t.Fatal(err)
	}
	list, err := f.sources.ListPlugins(t.Context(), "t1", "", UploadsSlug)
	if err != nil || len(list.Plugins) != 1 || list.Plugins[0].Counts[skillsclient.KindCommand] != 1 || len(list.Plugins[0].Bundles) != 1 {
		t.Fatalf("uploaded = %+v %v", list, err)
	}
	var inUse *SourceInUseError
	if err = f.sources.DeleteUploadPlugin(t.Context(), "t1", alice, "cmds"); !errors.As(err, &inUse) {
		t.Errorf("remove a held plugin = %v", err)
	}
}

// A plugin over a limit keeps its skills and cannot be taken whole.
func TestPlugins_OverLimit(t *testing.T) {
	f := newSourceFixture(t)
	f.sources.limits.FilesPerPlugin = 2
	f.repos.push("acme/review", "main", reviewPlugin(pluginScript))
	d, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/review"})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Plugins[0].Warnings) == 0 || !strings.Contains(strings.Join(d.Plugins[0].Warnings, " "), "filesPerPlugin") {
		t.Errorf("warnings = %q", d.Plugins[0].Warnings)
	}
	if _, err = f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{}); !errors.Is(err, ErrInvalidSource) {
		t.Errorf("accept = %v", err)
	}
}

// Files that are not text, and files past the old 128 KiB, reach a run and a
// download byte for byte. They were dropped before.
func TestSources_BinaryFilesKept(t *testing.T) {
	f := newSourceFixture(t)
	up, err := f.sources.CreateUpload(t.Context(), "t1", alice, Upload{Files: []source.UploadedFile{
		{Name: "a/SKILL.md", Data: []byte(importedMD("a", "x"))},
		{Name: "a/font.ttf", Data: []byte(pluginBinary)},
		{Name: "a/run", Data: []byte(pluginScript)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.sources.Accept(t.Context(), "t1", alice, up.ID, AcceptRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, err = f.runs.CreateBundle(t.Context(), "t1", CreateBundleRequest{Slug: "a", Name: "A", Skills: []SkillRef{{Marketplace: UploadsSlug, Path: "a"}}}); err != nil {
		t.Fatal(err)
	}
	files := runFiles(t, f, "t1", "a")
	if files["a/font.ttf"] != pluginBinary || files["a/run"] != pluginScript {
		t.Errorf("files = %q", files)
	}
	data, err := f.skills.Archive(t.Context(), "t1", UploadsSlug, "a")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range zr.File {
		r, err := e.Open()
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(r)
		_ = r.Close()
		switch e.Name {
		case "a/font.ttf":
			if string(got) != pluginBinary {
				t.Errorf("font = %q", got)
			}
		case "a/run":
			if e.Mode()&0o111 == 0 {
				t.Errorf("a script lost its executable bit: %v", e.Mode())
			}
		}
	}
}

// A text-only skill keeps its version, and plugin files change it.
func TestContentVersion(t *testing.T) {
	skills := []SourceSkill{{Path: "a", Name: "a", Files: []manifestFile{{SkillFileInfo: SkillFileInfo{Path: skillFileName, Size: 1}, SHA: "s"}}}}
	plain := contentVersion(skills, nil)
	if got := contentVersion(skills, []SourcePlugin{{Name: "p"}}); got != plain {
		t.Errorf("a plugin without files changed the version")
	}
	if got := contentVersion(skills, []SourcePlugin{{Name: "p", Files: skills[0].Files}}); got == plain {
		t.Errorf("plugin files did not change the version")
	}
}

// A declared bundle waits for the source that holds its plugin.
func TestBundleApplier_Plugins(t *testing.T) {
	f := newSourceFixture(t)
	applier := NewBundleApplier(f.bundles, NewCatalog(f.declared, f.store)).WithPlugins(f.store)
	item := declarative.Item{TenantID: "t1", Name: "review", UID: "u", Spec: []byte(`{"name":"Review","plugins":[{"source":"tools","name":"review"}]}`)}
	got, err := applier.Apply(t.Context(), item)
	if err != nil || got.Outcome != declarative.OutcomePending {
		t.Fatalf("before the source = %+v %v", got, err)
	}
	storePlugin(t, f, pluginScript)
	if got, err = applier.Apply(t.Context(), item); err != nil || got.Outcome != declarative.OutcomeProjected {
		t.Fatalf("with the source = %+v %v", got, err)
	}
}

// A plugin whose parts no harness uses is stored and shown, and gets no bundle.
func TestPlugins_NothingUsed(t *testing.T) {
	f := newSourceFixture(t)
	f.repos.push("acme/market", "main", map[string]string{
		".claude-plugin/marketplace.json":  `{"plugins":[{"name":"go","source":"./go"},{"name":"empty","source":"./empty"}]}`,
		"go/.claude-plugin/plugin.json":    `{"name":"go","version":"1.0.0","lspServers":{"gopls":{"command":"gopls"}}}`,
		"empty/.claude-plugin/plugin.json": `{"name":"empty"}`,
	})
	d, err := f.sources.CreateDraft(t.Context(), "t1", alice, CreateDraftRequest{Address: "acme/market"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"go", "empty"} {
		if _, err := f.sources.GetDraftPlugin(t.Context(), "t1", alice, d.ID, name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{Plugins: []PluginChoice{{Name: "empty"}}}); !errors.Is(err, ErrInvalidSource) {
		t.Errorf("an empty plugin = %v", err)
	}
	out, err := f.sources.Accept(t.Context(), "t1", alice, d.ID, AcceptRequest{Plugins: []PluginChoice{{Name: "go"}}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.sources.GetPlugin(t.Context(), "t1", out.Source.Slug, "go")
	if err != nil || len(out.Bundles) != 0 || len(out.Warnings) != 1 || !p.Complete || p.Counts["lsp_server"] != 1 {
		t.Errorf("bundles %+v, warnings %v, plugin %+v, %v", out.Bundles, out.Warnings, p, err)
	}
}
