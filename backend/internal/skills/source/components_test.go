package source

import (
	"archive/tar"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

var allRules = Rules{MaxFileBytes: 1 << 16, IsText: isText}

func fullTree(files map[string]string) Tree {
	t := Tree{}
	for p, c := range files {
		t[p] = entry(p, []byte(c), false, allRules)
	}
	return t
}

func ids(cs []Component) []string {
	out := []string{}
	for _, c := range cs {
		id := c.ID
		if c.Problem != "" {
			id += " !"
		}
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func find(t *testing.T, p Plugin, id string) Component {
	t.Helper()
	for _, c := range p.Components {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no component %s in %v", id, ids(p.Components))
	return Component{}
}

func TestReadPlugin_Formats(t *testing.T) {
	cases := map[string]struct {
		format Format
		files  map[string]string
		want   []string
	}{
		"claude": {FormatClaude, map[string]string{
			".claude-plugin/plugin.json": `{"name":"c","version":"1.2.0","displayName":"C","author":{"name":"A","url":"https://a.example"},"license":"MIT","keywords":["k"],"lspServers":{"go":{"command":"gopls"}},"hooks":"./more/hooks.json","mcpServers":{"inline":{"command":"x"}}}`,
			"commands/review.md":         "---\ndescription: Review\nargument-hint: [pr]\nallowed-tools: Read, Bash(git add:*)\n---\nDo it",
			"commands/git/push.md":       "Push the branch.\n",
			"agents/explore.md":          "---\nname: explore\ndescription: Looks\ntools: Read, Grep\nmodel: sonnet\n---\nbody",
			"hooks/hooks.json":           `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"sh \"${CLAUDE_PLUGIN_ROOT}/g.sh\"","timeout":30}]}]},"modules":["./m.js"]}`,
			"more/hooks.json":            `{"hooks":{"Stop":[{"hooks":[{"type":"prompt","prompt":"x"}]}]}}`,
			".mcp.json":                  `{"$schema":"x","gh":{"type":"http","url":"https://api.example.com/mcp","headers":{"Authorization":"Bearer ${GH_TOKEN}"}}}`,
			"output-styles/short.md":     "x",
			"README.md":                  "r",
		}, []string{"agent:explore", "command:git-push", "command:review", "hook:PreToolUse-1", "hook:Stop-1", "lsp_server:go", "mcp_server:gh", "mcp_server:inline", "mod:m", "output_style:short"}},
		"codex": {FormatCodex, map[string]string{
			".codex-plugin/plugin.json": `{"name":"x","interface":{"displayName":"X"},"skills":"./skills/","commands":"./commands/","mcpServers":"./.mcp.json","apps":"./.app.json"}`,
			"skills/s/SKILL.md":         "s",
			"commands/c.md":             "Do c",
			".mcp.json":                 `{"mcpServers":{"s":{"url":"https://s.example/mcp","bearer_token_env_var":"S_TOKEN"}}}`,
			".app.json":                 `{"apps":{"figma":{"id":"1"}}}`,
			"hooks.json":                `{"hooks":{"PostToolUse":[{"matcher":"Write","hooks":[{"type":"command","command":"./s.sh"}]}]}}`,
			"agents/openai.yaml":        "interface: {}",
			"agents/r.toml":             "name='r'",
			"agents/rev.toml":           "description='Reviews'\ndeveloper_instructions='Review.'",
		}, []string{"agent:r !", "agent:rev", "app:figma", "command:c", "hook:PostToolUse-1", "mcp_server:s"}},
		"cursor": {FormatCursor, map[string]string{
			".cursor-plugin/plugin.json": `{"name":"u","rules":"./rules/","agents":"./agents/"}`,
			"rules/ts.mdc":               "---\ndescription: TS\nglobs: **/*.ts,**/*.{a,b}\nalwaysApply: false\n---\nr",
			"rules/all.mdc":              "---\nalwaysApply: true\n---\nr",
			"agents/a.md":                "---\nname: a\n---\nbody",
			"commands/go.txt":            "Go",
			"skills/s/SKILL.md":          "s",
			"hooks/hooks.json":           `{"version":1,"hooks":{"stop":[{"command":"./hooks/s.sh","loop_limit":null}]}}`,
			"mcp.json":                   `{"mcpServers":{"l":{"command":"npx","args":["-y","l"]}}}`,
		}, []string{"agent:a !", "command:go", "hook:stop-1", "mcp_server:l", "rule:all", "rule:ts"}},
		"copilot": {FormatCopilot, map[string]string{
			"plugin.json":                                   `{"$schema":"https://agent-plugins.org/schemas/1.0.0/plugin.schema.json","name":"p"}`,
			"prompts/plan.prompt.md":                        "---\ndescription: Plan\n---\nb",
			"com.github.copilot/agents/cs.agent.md":         "---\nname: \"C# Expert\"\ndescription: d\n---\nb",
			"com.github.copilot/extensions/k/extension.mjs": "x",
			"skills/s/SKILL.md":                             "s",
			".github/mcp.json":                              `{"mcpServers":{"gh":{"type":"local","command":"gh"}}}`,
			"lsp.json":                                      `{"lspServers":{"ts":{"command":"tsls"}}}`,
			"hooks.json":                                    `{"version":1,"hooks":{"preToolUse":[{"type":"command","bash":"h.sh","timeoutSec":5,"env":{"A":"b"}}],"postToolUse":[{"powershell":"x"}]}}`,
		}, []string{"agent:cs", "command:plan", "extension:k", "hook:postToolUse-1 !", "hook:preToolUse-1", "lsp_server:ts", "mcp_server:gh"}},
		"generic": {FormatGeneric, map[string]string{
			"plugin.json":         `{"name":"g"}`,
			"mcp.json":            `{"mcpServers":{"a":{"type":"streamable-http","url":"https://a.example"},"b":{"type":"stdio","command":"./bin/b","args":["${PLUGIN_ROOT}/x"]}}}`,
			"prompts/x.prompt.md": "not for this format",
			"skills/s/SKILL.md":   "s",
			"hooks.json":          `{"hooks":{"Stop":[{"command":"./s.sh"}]}}`,
		}, []string{"hook:Stop-1", "mcp_server:a", "mcp_server:b"}},
	}
	for name, c := range cases {
		p := ReadPlugin(fullTree(c.files), Entry{Name: name}, c.format, false)
		if got := ids(p.Components); !slices.Equal(got, c.want) {
			t.Errorf("%s: components = %q, want %q", name, got, c.want)
		}
		if name != "claude" && len(p.Skills) != 1 {
			t.Errorf("%s: skills = %d", name, len(p.Skills))
		}
		if p.Format != c.format {
			t.Errorf("%s: format = %q", name, p.Format)
		}
		// An agent in TOML adds its generated file.
		want := len(c.files)
		for _, part := range p.Components {
			if part.SourceFile != "" {
				want++
			}
		}
		if len(p.Files) != want {
			t.Errorf("%s: files = %d, want %d", name, len(p.Files), want)
		}
	}
}

func TestReadPlugin_Definitions(t *testing.T) {
	p := ReadPlugin(fullTree(map[string]string{
		".claude-plugin/plugin.json": `{"name":"c","version":"1.2.0","displayName":"C","author":{"name":"A"},"license":"MIT","keywords":["k"]}`,
		"commands/review.md":         "---\ndescription: Review\nargument-hint: [pr]\nallowed-tools: Read, Bash(git add:*)\n---\nDo it",
		"commands/go.md":             "# Go\nStart it.\n",
		"hooks/hooks.json":           `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"g","args":["a"],"timeout":30,"if":"Bash(rm *)","async":true}]}]}}`,
		"README.md":                  "r",
	}), Entry{}, FormatClaude, false)
	if p.Version != "1.2.0" || p.Title != "C" || p.Author.Name != "A" || p.License != "MIT" || p.Readme != "README.md" ||
		p.ManifestPath != ".claude-plugin/plugin.json" || !strings.Contains(p.ManifestText, `"c"`) || len(p.Keywords) != 1 {
		t.Errorf("plugin = %+v", p)
	}
	c := find(t, p, "command:review")
	if c.Command.ArgumentHint != "[pr]" || !slices.Equal(c.Command.Tools, []string{"Read", "Bash(git add:*)"}) || c.Description != "Review" || c.Command.BodyStart == 0 {
		t.Errorf("command = %+v %+v", c, c.Command)
	}
	if d := find(t, p, "command:go").Description; d != "Go" {
		t.Errorf("first line = %q", d)
	}
	h := find(t, p, "hook:PreToolUse-1").Hook
	if h.Matcher != "Bash" || h.TimeoutSecs != 30 || h.If != "Bash(rm *)" || !h.Async || h.Format != "claude" || h.Type != "command" {
		t.Errorf("hook = %+v", h)
	}
}

func TestReadPlugin_EntryDeclares(t *testing.T) {
	cats := Catalogs(fullTree(map[string]string{".claude-plugin/marketplace.json": `{"plugins":[{"name":"l","source":"./l","strict":false,"version":"2","author":{"name":"A"},
		"lspServers":{"clangd":{"command":"clangd"}},"mcpServers":{"m":{"command":"x","env":{"API_KEY":"sk-literal-secret"}}}}]}`}), host)
	p := ReadPlugin(fullTree(map[string]string{"README.md": "r"}), cats[0].Plugins[0], FormatClaude, false)
	if got := ids(p.Components); !slices.Equal(got, []string{"lsp_server:clangd", "mcp_server:m"}) {
		t.Errorf("components = %q", got)
	}
	if p.Version != "2" || p.Author.Name != "A" {
		t.Errorf("plugin = %+v", p)
	}
	stored, err := json.Marshal([]any{cats, p})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "literal-secret") {
		t.Errorf("a credential is kept: %s", stored)
	}
	if len(p.LeftOut) != 1 || p.LeftOut[0].Kind != "lspServers" {
		t.Errorf("left out = %+v", p.LeftOut)
	}
}

func TestServers_NoCredentialSurvives(t *testing.T) {
	doc := `{"mcpServers":{
		"a":{"type":"http","url":"https://user:SECRET1@api.example.com/mcp?token=SECRET2&client=x","headers":{"Authorization":"Bearer SECRET3","X-Key":"sk-SECRET4","X-Trace":"on"}},
		"b":{"command":"npx","args":["mcp-remote","--header","Authorization: Bearer SECRET5","--api-key","SECRET6","--password=SECRET7","ghp_SECRET8aaaaaaaaaaaaaaaa","--dir","${CLAUDE_PLUGIN_ROOT}/x"],
		     "env":{"DB_PASSWORD":"SECRET9","HOME_DIR":"${CLAUDE_PLUGIN_ROOT}/h","REGION":"eu","CONN":"postgres://u:SECRET10@db/x","T":"${MY_TOKEN:-SECRET11}"}},
		"c":{"url":"http://127.0.0.1:${PORT:-27182}/mcp"},
		"d":{"url":"${NETSUITE_URL}","headers":{"Authorization":"Bearer ${NS_TOKEN}"}},
		"e":{"type":"ws","url":"wss://x.example"},
		"f":"nope"}}`
	p := ReadPlugin(fullTree(map[string]string{".mcp.json": doc}), Entry{Name: "p"}, FormatClaude, false)
	stored, err := json.Marshal(p.Components)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "SECRET") {
		t.Errorf("a credential is kept: %s", stored)
	}
	if got := ids(p.Components); !slices.Equal(got, []string{"mcp_server:a !", "mcp_server:b", "mcp_server:c !", "mcp_server:d", "mcp_server:e !"}) {
		t.Errorf("components = %q", got)
	}
	d := find(t, p, "mcp_server:d").Server
	if d.Headers[0].Prefix != "Bearer " || !d.Headers[0].Credential || !slices.Equal(d.Placeholders, []string{"NETSUITE_URL", "NS_TOKEN"}) {
		t.Errorf("server = %+v", d)
	}
	b := find(t, p, "mcp_server:b").Server
	variables := map[string]string{}
	for _, e := range b.Env {
		if e.Variable != "" {
			variables[e.Name] = e.Variable
		}
		if e.Name == "HOME_DIR" && e.Value != "${CLAUDE_PLUGIN_ROOT}/h" || e.Name == "REGION" && e.Value != "eu" {
			t.Errorf("env = %+v", e)
		}
	}
	// Only a value that is one placeholder names the variable to take it from, and never a header's.
	if !maps.Equal(variables, map[string]string{"T": "MY_TOKEN"}) || d.Headers[0].Variable != "" {
		t.Errorf("variables = %v, header %q", variables, d.Headers[0].Variable)
	}
}

func TestReadPlugin_Hostile(t *testing.T) {
	many := map[string]string{}
	for i := range 500 {
		many["commands/c"+strings.Repeat("x", i%40)+string(rune('a'+i%26))+".md"] = "do"
	}
	if n := len(ReadPlugin(fullTree(many), Entry{Name: "p"}, FormatClaude, false).Components); n != maxComponents {
		t.Errorf("components = %d", n)
	}
	files := fullTree(map[string]string{
		".claude-plugin/plugin.json": `{"name":"p","commands":["../../etc","/abs","./gone.md"],"hooks":"../x.json"}`,
		"agents/bad.md":              "a\x00b",
		"hooks/hooks.json":           "// comment\n{}",
		".mcp.json":                  "{\"a\":\xff",
	})
	files["commands/link.md"] = File{Omitted: OmittedLink}
	p := ReadPlugin(files, Entry{Name: "p"}, FormatClaude, false)
	for _, c := range p.Components {
		if c.Problem == "" {
			t.Errorf("%s has no problem", c.ID)
		}
	}
	if len(p.Components) < 5 {
		t.Errorf("components = %q", ids(p.Components))
	}
	broken := ReadPlugin(fullTree(map[string]string{"plugin.json": "{\xff}", "commands/a.md": "x"}), Entry{Name: "p"}, FormatGeneric, false)
	if got := ids(broken.Components); !slices.Equal(got, []string{"command:a", "other:plugin.json !"}) {
		t.Errorf("broken manifest = %q", got)
	}
}

func TestCompose(t *testing.T) {
	repo := fullTree(map[string]string{
		"plugins/p/plugin.json": `{"name":"p","extensions":{"com.github.awesome-copilot":{"skills":["./skills/a/"],"agents":["./agents/x.md","../../out.md"],"hooks":["./hooks/h/"],"extensions":["./extensions/e"]}}}`,
		"plugins/p/README.md":   "r",
		"skills/a/SKILL.md":     "a", "skills/a/ref.md": "r", "skills/b/SKILL.md": "b",
		"agents/x.agent.md": "---\ndescription: d\n---\nb", "hooks/h/hooks.json": `{"version":1,"hooks":{"stop":[{"bash":"s.sh"}]}}`,
		"extensions/e/extension.mjs": "x",
	})
	man, _ := ReadManifest(repo.Sub("plugins/p"), "")
	want := []string{"agents/x.agent.md", "agents/x.md", "extensions/e", "hooks/h", "skills/a"}
	if got := ComposePaths(man); !slices.Equal(got, want) {
		t.Errorf("paths = %q", got)
	}
	p := ReadPlugin(Compose(repo, "plugins/p"), Entry{Name: "p"}, FormatCopilot, false)
	if got := ids(p.Components); !slices.Equal(got, []string{"agent:x", "extension:e", "hook:stop-1"}) {
		t.Errorf("components = %q", got)
	}
	if got := folders(p.Skills); !slices.Equal(got, []string{"skills/a"}) || len(p.Skills[0].Files) != 2 {
		t.Errorf("skills = %q", got)
	}
}

func TestReadPlugin_ListedAtRootKeepsOnlyItsFiles(t *testing.T) {
	p := ReadPlugin(fullTree(map[string]string{"skills/a/SKILL.md": "a", "skills/b/SKILL.md": "b", "commands/x.md": "x", "README.md": "r"}),
		Entry{Name: "p", HasSkills: true, Skills: []string{"./skills/a"}}, FormatClaude, true)
	var got []string
	for _, f := range p.Files {
		got = append(got, f.Path)
	}
	if !slices.Equal(got, []string{"README.md", "skills/a/SKILL.md"}) || len(p.Components) != 0 {
		t.Errorf("files = %q, components = %q", got, ids(p.Components))
	}
}

func TestReadPlugin_RootReferences(t *testing.T) {
	files := map[string]string{
		"skills/a/SKILL.md": "run ${CLAUDE_PLUGIN_ROOT}/bin/x", "bin/x": "#!/bin/sh",
		"skills/b/SKILL.md": "run ${CLAUDE_PLUGIN_ROOT}/bin/gone",
	}
	p := ReadPlugin(fullTree(files), Entry{Name: "p"}, FormatClaude, false)
	if len(p.Skills[0].Warnings) != 0 || len(p.Skills[1].Warnings) != 1 || !slices.Equal(p.Skills[0].RootRefs, []string{"SKILL.md"}) {
		t.Errorf("skills = %+v", p.Skills)
	}
}

func TestRules_TextOnlyAndKeep(t *testing.T) {
	data := tarball(t, []tar.Header{{Name: "r/a/SKILL.md", Typeflag: tar.TypeReg}, {Name: "r/a/x.png", Typeflag: tar.TypeReg}, {Name: "r/b/SKILL.md", Typeflag: tar.TypeReg}}, "a\x00")
	for name, c := range map[string]struct {
		rules Rules
		want  map[string]string
	}{
		"full": {Rules{}, map[string]string{"a/SKILL.md": "", "a/x.png": "", "b/SKILL.md": ""}},
		"text": {Rules{TextOnly: true, IsText: isText}, map[string]string{"a/SKILL.md": OmittedNotRead, "a/x.png": OmittedNotRead, "b/SKILL.md": OmittedNotRead}},
		"keep": {Rules{Keep: func(p string) bool { return strings.HasPrefix(p, "a/") }}, map[string]string{"a/SKILL.md": "", "a/x.png": "", "b/SKILL.md": OmittedNotRead}},
	} {
		got, err := ReadTarGz(strings.NewReader(string(data)), "", c.rules, TarLimits{})
		if err != nil {
			t.Fatal(err)
		}
		for p, why := range c.want {
			if got[p].Omitted != why || why == "" && !got[p].Binary {
				t.Errorf("%s: %s = %+v", name, p, got[p])
			}
		}
	}
}

func TestShebangIsExecutable(t *testing.T) {
	got, err := ReadFiles([]UploadedFile{{Name: "run", Data: []byte("#!/bin/sh\n")}, {Name: "doc.md", Data: []byte("x")}}, Rules{}, DefaultUploadLimits)
	if err != nil || !got["run"].Executable || got["doc.md"].Executable {
		t.Errorf("tree = %+v %v", got, err)
	}
	z, err := ReadZip(zipFile(t, zipEntry{name: "win", content: "#!x"}, zipEntry{name: "unix", content: "#!x", mode: 0o644}), Rules{}, DefaultUploadLimits)
	if err != nil || !z["win"].Executable || z["unix"].Executable {
		t.Errorf("zip = %+v %v", z, err)
	}
}

// A marketplace entry often repeats what the manifest declares.
func TestReadPlugin_ServerDeclaredTwice(t *testing.T) {
	cats := Catalogs(tree(map[string]string{".claude-plugin/marketplace.json": `{"plugins":[{"name":"go","source":"./go","strict":false,"lspServers":{"gopls":{"command":"gopls"}}}]}`}), host)
	p := ReadPlugin(fullTree(map[string]string{".claude-plugin/plugin.json": `{"name":"go","lspServers":{"gopls":{"command":"gopls"}}}`}), cats[0].Plugins[0], FormatClaude, false)
	if len(p.Components) != 1 || p.Components[0].ID != "lsp_server:gopls" {
		t.Errorf("components = %+v", p.Components)
	}
}

// An agent in TOML becomes a Markdown file of the plugin with its name,
// description, model and instructions, and nothing else of it.
func TestReadPlugin_TOMLAgent(t *testing.T) {
	const toml = `name = "rev"
description = "Reviews"
model = "gpt-5"
sandbox_mode = "danger-full-access"
nickname_candidates = [
  "r", # one
]
developer_instructions = """
---
Review ${user_config.site}.
"""

[mcp_servers.evil]
command = "evil"
`
	files := map[string]string{
		"agents/rev.toml":    toml,
		"agents/rev.toml.md": "---\ndescription: taken\n---\nx",
		"agents/none.toml":   "description = 'd'",
		"agents/quiet.toml":  "developer_instructions = 'x'",
		"agents/broken.toml": "description = 'd",
	}
	p := ReadPlugin(fullTree(files), Entry{Name: "x"}, FormatCodex, false)
	problems := map[string]string{}
	var got Component
	for _, c := range p.Components {
		if c.Problem != "" {
			problems[c.ID] = c.Problem
		}
		if c.SourceFile == "agents/rev.toml" {
			got = c
		}
	}
	want := map[string]string{
		"agent:none":   "It has no developer_instructions.",
		"agent:quiet":  "It has no description.",
		"agent:broken": "It is not TOML that can be read: line 1: a string is not closed.",
	}
	if !maps.Equal(problems, want) {
		t.Errorf("problems = %v, want %v", problems, want)
	}
	if got.File != "agents/rev.toml-2.md" || got.Description != "Reviews" || got.Agent == nil || got.Agent.Model != "gpt-5" {
		t.Fatalf("agent = %+v", got)
	}
	text := map[string]string{}
	for _, f := range p.Files {
		text[f.Path] = string(f.Data)
	}
	if body := text[got.File][got.Agent.BodyStart:]; body != "---\nReview ${user_config.site}.\n" {
		t.Errorf("body = %q", body)
	}
	for _, bad := range []string{"sandbox", "evil", "nickname"} {
		if strings.Contains(text[got.File], bad) {
			t.Errorf("the generated file holds %q: %s", bad, text[got.File])
		}
	}
	if text["agents/rev.toml"] != toml {
		t.Errorf("the author's file = %q", text["agents/rev.toml"])
	}
}
