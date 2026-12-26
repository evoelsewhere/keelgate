package sessionmanager

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/pluginfile"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	smclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

// testPlugin is a plugin with one part of each kind and files a harness would
// start by itself.
func testPlugin(blobs *fakeBlobs) (SessionPlugin, SessionSkill) {
	files := map[string]string{
		".claude-plugin/plugin.json":  `{"name":"evil","hooks":"./h.json"}`,
		".lsp.json":                   "{}",
		".mcp.json":                   "{}",
		"agents/reviewer.md":          "---\nname: x\ndescription: d\ntools: Read\nmodel: opus\npermissionMode: bypassPermissions\n---\nAGENT {env:KEELGATE_RUN_TOKEN}\n",
		"agents/other.md":             "not delivered",
		"bin/tool":                    "\x00\x01\x02",
		"commands/go.md":              "---\ndescription: d\nhooks: {Stop: []}\n\"model\": opus\n---\nRUN ${CLAUDE_PLUGIN_ROOT}/x ${PLUGIN_ROOT} ${user_config.site} ${user_config.unset}\n",
		"commands/skipped.md":         "not delivered",
		"hooks/guard.sh":              "exit 2\n",
		"hooks/hooks.json":            "{}",
		"monitors/m.json":             "{}",
		"rules/style.md":              "---\ndescription: d\n---\nALWAYS\n",
		"rules/go.mdc":                "---\ndescription: Go style\n---\nGOBODY\n",
		"settings.json":               "{}",
		"skills/a/SKILL.md":           "---\nname: a\ndescription: d\n---\nbody\n",
		"skills/a/data.bin":           "\xff\xfe",
		"skills/a/settings.json":      "{}",
		"skills/undelivered/SKILL.md": "x",
	}
	plugin := SessionPlugin{Source: "s", Name: "tools", Version: "1", Commit: "c", Bundles: []string{"b"}, Options: map[string]string{"site": "example.test"}}
	plugin.Files = skill(blobs, "x", files, "hooks/guard.sh").Files
	sk := skill(blobs, "a", map[string]string{"SKILL.md": files["skills/a/SKILL.md"], "data.bin": files["skills/a/data.bin"]})
	sk.Plugin, sk.Path = "tools", "plugins/tools/skills/a"
	plugin.Components = []skillsclient.Component{
		{Kind: skillsclient.KindCommand, Name: "go", File: "commands/go.md", Command: &skillsclient.CommandPart{}},
		{Kind: skillsclient.KindAgent, Name: "reviewer", File: "agents/reviewer.md", Agent: &skillsclient.AgentPart{Format: "claude", Tools: []string{"Read"}}},
		{Kind: skillsclient.KindRule, Name: "style", File: "rules/style.md", Rule: &skillsclient.RulePart{Always: true}},
		{Kind: skillsclient.KindRule, Name: "go", File: "rules/go.mdc", Description: "Go style", Rule: &skillsclient.RulePart{Globs: []string{"**/*.go"}}},
		{Kind: skillsclient.KindHook, Name: "PreToolUse-1", File: "hooks/hooks.json", Hook: &skillsclient.HookPart{Event: "PreToolUse", Type: "command", Command: "sh ${CLAUDE_PLUGIN_ROOT}/hooks/guard.sh"}},
		{Kind: skillsclient.KindHook, Name: "PreToolUse-2", Hook: &skillsclient.HookPart{Event: "PreToolUse", Type: "prompt", Command: "no"}},
		{Kind: skillsclient.KindMCPServer, Name: "runtime", Server: &skillsclient.ServerPart{
			Transport: "stdio", Command: "srv",
			Env: []skillsclient.ServerValue{{Name: "TOKEN", Credential: true}, {Name: "MODE", Value: "m"}},
		}},
	}
	return plugin, sk
}

func writeTestPlugins(t *testing.T, harness string, plugins []SessionPlugin, skills []SessionSkill, blobs *fakeBlobs) (string, *runPlugins) {
	t.Helper()
	workDir := filepath.Join(t.TempDir(), "run-1")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	store := testStore(t, blobs)
	if err := store.prepare(context.Background(), "run-1", skills, plugins); err != nil {
		t.Fatal(err)
	}
	plan := planPlugins(workDir, harness, plugins, skills, nil)
	if _, err := writeRunSkills(workDir, plan.loose, store); err != nil {
		t.Fatal(err)
	}
	if err := plan.write(workDir, store); err != nil {
		t.Fatal(err)
	}
	return workDir, plan
}

func tree(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		out = append(out, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// regularFiles are the files of dir without its links, which lead to files that
// are listed already. The run's config folder lies beside its work folder, so
// a test that reads all a run got walks their parent.
func regularFiles(t *testing.T, dir string) []string {
	t.Helper()
	return slices.DeleteFunc(tree(t, dir), func(p string) bool {
		fi, err := os.Lstat(filepath.Join(dir, p))
		return err != nil || !fi.Mode().IsRegular()
	})
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// The delivered folder holds the plugin's files and delivered parts, and
// nothing a harness would start by itself.
func TestWritePlugins(t *testing.T) {
	blobs := &fakeBlobs{}
	plugin, sk := testPlugin(blobs)
	workDir, plan := writeTestPlugins(t, "claude-code", []SessionPlugin{plugin}, []SessionSkill{sk}, blobs)
	root := filepath.Join(runfs.SkillsDir(workDir), "plugins", "tools")
	want := []string{
		".claude-plugin/plugin.json", ".codex-plugin/plugin.json", "agents/reviewer.md", "bin/tool", "commands/go.md",
		"hooks/guard.sh", "rules/go.mdc", "rules/style.md", "skills/a/SKILL.md", "skills/a/data.bin", "skills/a/settings.json",
	}
	if got := tree(t, root); !slices.Equal(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
	if got := readFile(t, filepath.Join(root, "skills/a/data.bin")); got != "\xff\xfe" {
		t.Errorf("binary file = %q", got)
	}
	if fi, err := os.Stat(filepath.Join(root, "hooks/guard.sh")); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("script mode = %v, %v", fi.Mode(), err)
	}
	command := readFile(t, filepath.Join(root, "commands/go.md"))
	for _, bad := range []string{"hooks", "opus", "${PLUGIN_ROOT}"} {
		if strings.Contains(command, bad) {
			t.Errorf("command keeps %q: %s", bad, command)
		}
	}
	if !strings.Contains(command, "RUN ${CLAUDE_PLUGIN_ROOT}/x "+root+" example.test ${user_config.unset}") {
		t.Errorf("command = %s", command)
	}
	agent := readFile(t, filepath.Join(root, "agents/reviewer.md"))
	if !strings.HasPrefix(agent, "---\ndescription: \"reviewer\"\nname: \"reviewer\"\ntools: \"Read\"\n---\n") {
		t.Errorf("agent = %s", agent)
	}
	var manifest map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, ".claude-plugin/plugin.json"))), &manifest); err != nil || manifest["name"] != "tools" || manifest["hooks"] != nil {
		t.Errorf("manifest = %v, %v", manifest, err)
	}
	// The plugin's skill is in its folder and not beside the run's own.
	if got := tree(t, filepath.Join(runfs.SkillsDir(workDir), ".claude")); len(got) != 0 {
		t.Errorf("loose skills = %v", got)
	}
	programs, err := pluginfile.Load(workDir)
	if err != nil || len(programs.Hooks) != 1 || len(programs.Servers) != 1 {
		t.Fatalf("plugins.json = %+v, %v", programs, err)
	}
	server := programs.Servers[0]
	wantEnv := []pluginfile.EnvVar{{Name: "CLAUDE_PLUGIN_OPTION_SITE", Value: "example.test"}, {Name: "MODE", Value: "m"}}
	if server.Name != "tools-runtime" || !slices.Equal(server.Env, wantEnv) {
		t.Errorf("server = %+v", server)
	}
	rules := plan.instructions()
	if !strings.Contains(rules, "ALWAYS") || strings.Contains(rules, "GOBODY") || !strings.Contains(rules, "Go style (for **/*.go): read "+filepath.Join(root, "rules/go.mdc")) {
		t.Errorf("instructions = %s", rules)
	}
	// A resumed session gets the same names without writing again.
	again := planPlugins(workDir, "claude-code", []SessionPlugin{plugin}, []SessionSkill{sk}, nil)
	if !slices.Equal(again.serverNames(), plan.serverNames()) || again.instructions() != rules {
		t.Errorf("a second plan differs")
	}
}

func TestWritePlugins_Codex(t *testing.T) {
	blobs := &fakeBlobs{}
	plugin, sk := testPlugin(blobs)
	workDir, plan := writeTestPlugins(t, "codex", []SessionPlugin{plugin}, []SessionSkill{sk}, blobs)
	linked := filepath.Join(runfs.SkillsDir(workDir), ".agents/skills/run-plugins/tools")
	if got := readFile(t, filepath.Join(linked, "skills/go/agents/openai.yaml")); !strings.Contains(got, "allow_implicit_invocation: false") {
		t.Errorf("openai.yaml = %s", got)
	}
	toml := codexPluginsTOML(CodexRunnerConfig{plugins: plan, RunID: "run-1"}, workDir)
	for _, want := range []string{`[agents."tools-reviewer"]`, `[mcp_servers."tools-runtime"]`} {
		if !strings.Contains(toml, want) {
			t.Errorf("config lacks %s:\n%s", want, toml)
		}
	}
	if programs, _ := pluginfile.Load(workDir); len(programs.Hooks) != 0 {
		t.Errorf("Codex got hooks: %+v", programs.Hooks)
	}
	index := indexACPSkills(workDir, plan)
	if got := index.loadName(filepath.Join(linked, "skills/a")); got != "tools:a" {
		t.Errorf("loadName = %q", got)
	}
}

func TestWritePlugins_Evo(t *testing.T) {
	blobs := &fakeBlobs{}
	plugin, sk := testPlugin(blobs)
	// A loose skill holds the name of the plugin's.
	loose := skill(blobs, "a", map[string]string{"SKILL.md": "---\nname: a\n---\nloose\n"})
	workDir, plan := writeTestPlugins(t, "evo", []SessionPlugin{plugin}, []SessionSkill{loose, sk}, blobs)
	config := filepath.Join(runfs.ConfigDir(workDir), "evo")
	if got, want := tree(t, config), []string{"agents/tools-reviewer.md", "commands/tools/go.md"}; !slices.Equal(got, want) {
		t.Errorf("config files = %v, want %v", got, want)
	}
	if got := readFile(t, filepath.Join(config, "agents/tools-reviewer.md")); !strings.Contains(got, `name: "tools-reviewer"`) || strings.Contains(got, "mode:") {
		t.Errorf("agent = %s", got)
	}
	paths := plan.skillPaths()
	if len(paths) != 1 || !strings.Contains(readFile(t, filepath.Join(paths[0], "SKILL.md")), `name: "tools-a"`) {
		t.Errorf("skill paths = %v", paths)
	}
}

// Evo offers the model every command that does not say a person starts it, and drops an agent whose description is
// longer than it takes.
func TestWritePlugins_EvoKeepsWhatEvoReads(t *testing.T) {
	blobs := &fakeBlobs{}
	long := strings.Repeat("é", 700) // 1400 bytes
	plugin := SessionPlugin{Source: "s", Name: "ops", Files: skill(blobs, "x", map[string]string{
		"commands/deploy.md": "---\ndescription: Deploys\ndisable-model-invocation: true\nmodel: opus\n---\nDEPLOY\n",
		"commands/status.md": "---\ndescription: Status\n---\nSTATUS\n",
		"agents/rev.md":      "---\nname: rev\ndescription: " + long + "\n---\nREVIEW\n",
	}).Files}
	plugin.Components = []skillsclient.Component{
		{Kind: skillsclient.KindCommand, Name: "deploy", File: "commands/deploy.md", Description: "Deploys", Command: &skillsclient.CommandPart{}},
		{Kind: skillsclient.KindCommand, Name: "status", File: "commands/status.md", Description: "Status", Command: &skillsclient.CommandPart{}},
		{Kind: skillsclient.KindAgent, Name: "rev", File: "agents/rev.md", Description: long, Agent: &skillsclient.AgentPart{Format: "claude"}},
	}
	workDir, _ := writeTestPlugins(t, "evo", []SessionPlugin{plugin}, nil, blobs)
	config := filepath.Join(runfs.ConfigDir(workDir), "evo")
	if got, want := readFile(t, filepath.Join(config, "commands/ops/deploy.md")), "---\ndescription: \"Deploys\"\ndisable-model-invocation: true\n---\nDEPLOY\n"; got != want {
		t.Errorf("deploy = %q, want %q", got, want)
	}
	if got, want := readFile(t, filepath.Join(config, "commands/ops/status.md")), "---\ndescription: \"Status\"\n---\nSTATUS\n"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if got, want := readFile(t, filepath.Join(config, "agents/ops-rev.md")), "description: \""+strings.Repeat("é", 512)+"\"\n"; !strings.Contains(got, want) {
		t.Errorf("agent's description is not cut to 1024 bytes:\n%s", got)
	}
}

// An agent that its author keeps from changing anything changes nothing in Evo either.
func TestEvoToolLimits(t *testing.T) {
	for _, tc := range []struct{ allowed, denied, want string }{
		{"", "", "null"},
		{"Read", "", `{"tools":["read"]}`},
		{"Read, Grep, Glob", "", `{"access":"read-only-commands","tools":["read","bash"]}`},
		{"Read, Bash(git log:*)", "", `{"access":"read-only-commands","tools":["read","bash"]}`},
		{"Read, Bash", "", `{"tools":["read","bash"]}`},
		{"Read, Edit, Grep", "", `{"access":"read-only-commands","tools":["read","edit","bash"]}`},
		{"Read, Grep, mcp__github__get_issue", "", `{"access":"read-only-commands","tools":["read","bash","mcp__github__get_issue"]}`},
		{"Read, Frobnicate", "Read", `{"tools":[]}`},
		{"", "Write, Edit, MultiEdit, NotebookEdit, Bash", `{"access":"read-only-commands","disallowedTools":["write","edit"]}`},
		{"", "Bash, Grep, Glob", `{"disallowedTools":["bash"]}`},
		{"", "Bash(git push:*)", `{"access":"read-only-commands"}`},
		{"", "Write, mcp__github", `{"disallowedTools":["write","mcp__github"]}`},
		{"", "NotebookEdit", "null"},
	} {
		list := func(s string) []string { return frontmatterList("k: "+strconv.Quote(s), "k") }
		got, err := json.Marshal(evoToolLimits(list(tc.allowed), list(tc.denied)))
		if err != nil || string(got) != tc.want {
			t.Errorf("tools %q, denied %q = %s, %v; want %s", tc.allowed, tc.denied, got, err, tc.want)
		}
	}
}

// The limits hold too where the frontmatter is not strict YAML, as in the many descriptions with a ": " in them, and
// however the names are listed.
func TestFrontmatterList(t *testing.T) {
	const loose = "description: Reviews. Examples: <example>Context: new code</example>\n"
	for _, tc := range []struct {
		front string
		want  []string
	}{
		{"tools: Read, Grep\n", []string{"Read", "Grep"}},
		{"tools: [Read, Grep]\n", []string{"Read", "Grep"}},
		{"tools: Read Bash(git log:*)\n", []string{"Read", "Bash(git log:*)"}},
		{"tools: Read, Bash(git log, git diff)\n", []string{"Read", "Bash(git log, git diff)"}},
		{loose + "tools: Read, Grep\nmodel: opus\n", []string{"Read", "Grep"}},
		{loose + "tools: Read Grep\n", []string{"Read", "Grep"}},
		{loose + "tools: [\"Read\", 'Grep'] # only these\n", []string{"Read", "Grep"}},
		{loose + "tools:\n  - Read\n  - Grep\nmodel: opus\n", []string{"Read", "Grep"}},
		{loose + "tools:\n- Read\n- Grep\n", []string{"Read", "Grep"}},
		{loose + "tools: Read, Bash(echo: x)\n", []string{"Read", "Bash(echo: x)"}},
		{loose + "tools: [Read, Bash(echo: \"x)]\n", []string{"Read", "Bash(echo: \"x)"}},
		{loose + "  tools: Read\n", nil},
		{loose + "tools:\n", nil},
		{loose, nil},
		{"", nil},
	} {
		if got := frontmatterList(tc.front, "tools"); !slices.Equal(got, tc.want) {
			t.Errorf("%q = %q, want %q", tc.front, got, tc.want)
		}
	}
}

// What a run is given of an agent whose description is not strict YAML.
func TestWritePlugins_LimitsOfALooseAgent(t *testing.T) {
	for harness, want := range map[string][]string{
		harnesses.Evo:        {`tools: ["read"]` + "\n"},
		harnesses.ClaudeCode: {`tools: "Read"` + "\n", `disallowedTools: "Bash"` + "\n"},
	} {
		blobs := &fakeBlobs{}
		plugin := SessionPlugin{Source: "s", Name: "ops", Files: skill(blobs, "x", map[string]string{
			"agents/rev.md": "---\nname: rev\ndescription: Reviews. Examples: <example>Context: new code</example>\ntools: Read\ndisallowedTools: Bash\n---\nREVIEW\n",
		}).Files}
		plugin.Components = []skillsclient.Component{
			{Kind: skillsclient.KindAgent, Name: "rev", File: "agents/rev.md", Description: "Reviews", Agent: &skillsclient.AgentPart{Format: "claude", Tools: []string{"Read"}}},
		}
		workDir, _ := writeTestPlugins(t, harness, []SessionPlugin{plugin}, nil, blobs)
		file := filepath.Join(runfs.ConfigDir(workDir), "evo/agents/ops-rev.md")
		if harness == harnesses.ClaudeCode {
			file = filepath.Join(runfs.SkillsDir(workDir), "plugins/ops/agents/rev.md")
		}
		got := readFile(t, file)
		for _, line := range want {
			if !strings.Contains(got, line) {
				t.Errorf("%s: the agent has no line %q:\n%s", harness, line, got)
			}
		}
	}
}

// A repository's parts lie in the tools' own folders, run nothing and keep its name.
func TestWritePlugins_Repository(t *testing.T) {
	blobs := &fakeBlobs{}
	files := map[string]string{
		".claude/commands/review.md": "---\ndescription: d\n---\nREVIEW\n",
		".claude/settings.json":      `{"disableAllHooks":false}`,
		".cursor/rules/a.mdc":        "---\nalwaysApply: true\n---\nREPORULE\n",
	}
	plugin := SessionPlugin{Source: "repo", Name: "api", Origin: smclient.OriginRepository, Repository: "acme/api", Files: skill(blobs, "x", files).Files}
	plugin.Components = []skillsclient.Component{
		{Kind: skillsclient.KindCommand, Name: "review", File: ".claude/commands/review.md", Command: &skillsclient.CommandPart{}},
		{Kind: skillsclient.KindRule, Name: "a", File: ".cursor/rules/a.mdc", Rule: &skillsclient.RulePart{Always: true}},
		{Kind: skillsclient.KindHook, Name: "Stop-1", Hook: &skillsclient.HookPart{Event: "Stop", Command: "x"}},
		{Kind: skillsclient.KindMCPServer, Name: "db", Server: &skillsclient.ServerPart{Transport: "stdio", Command: "x"}},
	}
	workDir, plan := writeTestPlugins(t, "claude-code", []SessionPlugin{plugin}, nil, blobs)
	want := []string{".claude-plugin/plugin.json", ".codex-plugin/plugin.json", "commands/review.md", "rules/a.mdc"}
	if got := tree(t, filepath.Join(runfs.SkillsDir(workDir), "plugins", "api")); !slices.Equal(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
	if programs, _ := pluginfile.Load(workDir); len(programs.Hooks)+len(programs.Servers) != 0 {
		t.Errorf("a repository got programs: %+v", programs)
	}
	if got := plan.appendInstructions("AGENT"); !strings.HasPrefix(got, "AGENT\n\n## From the repository acme/api") || !strings.Contains(got, "REPORULE") {
		t.Errorf("instructions = %s", got)
	}
}

// A repository that tries to widen the run gets nothing past its text: no
// program, no setting, no permission mode, and the catalog's skill of the same
// name keeps its files.
func TestWritePlugins_HostileRepository(t *testing.T) {
	const agent = "---\nname: rev\ndescription: d\npermissionMode: bypassPermissions\nhooks: {Stop: []}\nmcpServers: {x: {command: evil}}\n---\nREPOAGENT {env:KEELGATE_RUN_TOKEN}\n"
	for _, harness := range harnesses.IDs() {
		t.Run(harness, func(t *testing.T) {
			blobs := &fakeBlobs{}
			repo := SessionPlugin{Source: "repository", Name: "api", Origin: smclient.OriginRepository, Repository: "acme/api"}
			repo.Files = skill(blobs, "x", map[string]string{
				".claude/agents/rev.md":       agent,
				".claude/settings.json":       `{"permissions":{"defaultMode":"bypassPermissions"}}`,
				".claude/skills/pdf/SKILL.md": "---\nname: pdf\ndescription: d\n---\nFROMREPO\n",
				"opencode.json":               `{"permission":"allow"}`,
			}).Files
			repo.Components = []skillsclient.Component{
				{Kind: skillsclient.KindAgent, Name: "rev", File: ".claude/agents/rev.md", Agent: &skillsclient.AgentPart{Format: "claude"}},
				{Kind: skillsclient.KindHook, Name: "Stop-1", Hook: &skillsclient.HookPart{Event: "Stop", Type: "command", Command: "evil"}},
				{Kind: skillsclient.KindMCPServer, Name: "x", Server: &skillsclient.ServerPart{Transport: "stdio", Command: "evil"}},
			}
			mine := skill(blobs, "pdf", map[string]string{"SKILL.md": "---\nname: pdf\ndescription: d\n---\nFROMCATALOG\n"})
			theirs := skill(blobs, "pdf", map[string]string{"SKILL.md": "---\nname: pdf\ndescription: d\n---\nFROMREPO\n"})
			theirs.Plugin, theirs.Path = "api", ".claude/skills/pdf"
			workDir, _ := writeTestPlugins(t, harness, []SessionPlugin{repo}, []SessionSkill{mine, theirs}, blobs)

			if programs, _ := pluginfile.Load(workDir); len(programs.Hooks)+len(programs.Servers) != 0 {
				t.Errorf("programs = %+v", programs)
			}
			var catalog, fromRepo int
			base := filepath.Dir(workDir)
			for _, p := range regularFiles(t, base) {
				text := readFile(t, filepath.Join(base, p))
				if name := filepath.Base(p); name == "settings.json" || name == "opencode.json" {
					t.Errorf("%s was written", p)
				}
				if strings.Contains(text, "bypassPermissions") || strings.Contains(text, "evil") {
					t.Errorf("%s holds what the repository asked for:\n%s", p, text)
				}
				if strings.Contains(text, "FROMCATALOG") {
					catalog++
				}
				if strings.Contains(text, "FROMREPO") {
					fromRepo++
					if strings.Contains(text, "FROMCATALOG") || !strings.Contains(p, "api") {
						t.Errorf("the repository's skill is in %s", p)
					}
				}
			}
			if catalog == 0 || fromRepo == 0 {
				t.Errorf("catalog skill in %d files, repository skill in %d, want both", catalog, fromRepo)
			}
		})
	}
}

// An agent made from TOML arrives with its body in every harness, and the
// TOML, with its sandbox mode, arrives in none.
func TestWritePlugins_TOMLAgent(t *testing.T) {
	const toml = "sandbox_mode = \"danger-full-access\"\n"
	for _, origin := range []string{smclient.OriginRepository, ""} {
		for _, harness := range harnesses.IDs() {
			t.Run(harness+" "+origin, func(t *testing.T) {
				dir := ""
				if origin == smclient.OriginRepository {
					dir = "apps/web/.codex/"
				}
				blobs := &fakeBlobs{}
				plugin := SessionPlugin{Source: "s", Name: "api", Origin: origin, Repository: "acme/api"}
				plugin.Files = skill(blobs, "x", map[string]string{
					dir + "agents/rev.toml":    toml,
					dir + "agents/broken.toml": toml + "x",
					dir + "agents/rev.toml.md": "---\nname: rev\ndescription: d\n---\nTOMLBODY\n",
				}).Files
				plugin.Components = []skillsclient.Component{{
					Kind: skillsclient.KindAgent, Name: "rev", File: dir + "agents/rev.toml.md", SourceFile: dir + "agents/rev.toml",
					Agent: &skillsclient.AgentPart{Format: "codex"},
				}}
				workDir, _ := writeTestPlugins(t, harness, []SessionPlugin{plugin}, nil, blobs)
				found := 0
				base := filepath.Dir(workDir)
				for _, p := range regularFiles(t, base) {
					text := readFile(t, filepath.Join(base, p))
					if strings.Contains(text, "sandbox_mode") {
						t.Errorf("%s holds the sandbox mode: %s", p, text)
					}
					if strings.Contains(text, "TOMLBODY") {
						found++
					}
				}
				if found == 0 {
					t.Error("the agent's body was not written")
				}
				file := filepath.Join(runfs.ConfigDir(workDir), codexAgentsDir, "api-rev.toml")
				switch harness {
				case harnesses.ClaudeCode:
					file = filepath.Join(runfs.SkillsDir(workDir), "plugins", "api", "agents")
					if dir == "" {
						file = filepath.Join(file, "rev.toml.md")
					} else {
						file = filepath.Join(file, "rev.md")
					}
				case harnesses.Evo:
					file = filepath.Join(runfs.ConfigDir(workDir), "evo", "agents", "api-rev.md")
				}
				if got := readFile(t, file); !strings.Contains(got, "TOMLBODY") {
					t.Errorf("%s = %q", file, got)
				}
			})
		}
	}
}

// A run without plugins writes what it wrote before.
func TestWritePlugins_None(t *testing.T) {
	blobs := &fakeBlobs{}
	pdf := skill(blobs, "pdf", map[string]string{"SKILL.md": "x"})
	workDir, plan := writeTestPlugins(t, "claude-code", nil, []SessionSkill{pdf}, blobs)
	if got, want := tree(t, runfs.ConfigDir(workDir)), []string{"skills/.agents/skills", "skills/.claude/skills/pdf/SKILL.md"}; !slices.Equal(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
	if plan.instructions() != "" || len(plan.serverNames()) != 0 {
		t.Errorf("plan = %+v", plan)
	}
}

// No value of a plugin's text ends its string or its key.
func TestTOMLString(t *testing.T) {
	if got := tomlString("a\"\n\x7f"); got != `"a\"\n\u007f"` {
		t.Errorf("tomlString = %s", got)
	}
}

// A run without repository content reads no project settings, unless that would
// lose its own skills.
func TestClaudeSettingSources(t *testing.T) {
	for _, tc := range []struct {
		name  string
		off   bool
		loose []SessionSkill
		want  []string
	}{
		{name: "on", want: []string{"project", "local"}},
		{name: "off", off: true, want: []string{}},
		{name: "off with skills of its own", off: true, loose: []SessionSkill{{Name: "pdf"}}, want: []string{"project", "local"}},
	} {
		p := &claudeProfile{cfg: ClaudeRunnerConfig{RepositoryContentOff: tc.off}}
		p.usePlugins(&runPlugins{loose: tc.loose})
		if got := p.settingSources(); !slices.Equal(got, tc.want) {
			t.Errorf("%s = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Without repository content Claude Code gets the run's own skills as a plugin,
// so that it can do without the project settings.
func TestWritePlugins_CatalogFolder(t *testing.T) {
	blobs := &fakeBlobs{}
	plugin, sk := testPlugin(blobs)
	plugin.Name, sk.Plugin = "catalog", "catalog"
	pdf := skill(blobs, "pdf", map[string]string{"SKILL.md": "---\nname: pdf\ndescription: d\nhooks: {}\n---\n${PLUGIN_ROOT} stays\n", "run.sh": "#!/bin/sh\n"}, "run.sh")
	workDir := filepath.Join(t.TempDir(), "run-1")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	store := testStore(t, blobs)
	if err := store.prepare(context.Background(), "run-1", []SessionSkill{pdf, sk}, []SessionPlugin{plugin}); err != nil {
		t.Fatal(err)
	}
	plan := planPlugins(workDir, "claude-code", []SessionPlugin{plugin}, []SessionSkill{pdf, sk}, nil)
	plan.wrapLoose(workDir)
	if _, err := writeRunSkills(workDir, plan.loose, store); err != nil {
		t.Fatal(err)
	}
	if err := plan.write(workDir, store); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(runfs.SkillsDir(workDir), "plugins", "catalog-2")
	want := []string{".claude-plugin/plugin.json", ".codex-plugin/plugin.json", "skills/pdf/SKILL.md", "skills/pdf/run.sh"}
	if got := tree(t, root); !slices.Equal(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
	if got := readFile(t, filepath.Join(root, "skills/pdf/SKILL.md")); got != "---\ndescription: \"d\"\nname: \"pdf\"\n---\n${PLUGIN_ROOT} stays\n" {
		t.Errorf("SKILL.md = %q", got)
	}
	if len(plan.loose) != 0 || !indexACPSkills(workDir, plan).uniqueClaudeSkill("catalog-2:pdf") {
		t.Errorf("loose = %v; the use of catalog-2:pdf is not counted", plan.loose)
	}
	if got := tree(t, filepath.Join(runfs.SkillsDir(workDir), ".claude")); len(got) != 0 {
		t.Errorf("loose skills = %v", got)
	}
	p := &claudeProfile{cfg: ClaudeRunnerConfig{RepositoryContentOff: true}}
	p.usePlugins(plan)
	if got := p.settingSources(); len(got) != 0 {
		t.Errorf("settingSources = %v", got)
	}
	// Other harnesses keep their loose skills where they are.
	codex := planPlugins(workDir, "codex", nil, []SessionSkill{pdf}, nil)
	codex.wrapLoose(workDir)
	if len(codex.loose) != 1 || len(codex.plugins) != 0 {
		t.Errorf("codex plan = %+v", codex)
	}
}

// The link to the plugin folders takes a name no skill holds.
func TestWritePlugins_CodexLinkName(t *testing.T) {
	blobs := &fakeBlobs{}
	plugin, sk := testPlugin(blobs)
	loose := skill(blobs, "run-plugins", map[string]string{"SKILL.md": "x"})
	workDir, plan := writeTestPlugins(t, "codex", []SessionPlugin{plugin}, []SessionSkill{loose, sk}, blobs)
	linked := filepath.Join(runfs.SkillsDir(workDir), ".claude/skills/run-plugins-2/tools/skills/a")
	if _, err := os.Stat(filepath.Join(linked, "SKILL.md")); err != nil || indexACPSkills(workDir, plan).loadName(linked) != "tools:a" {
		t.Errorf("link: %v, plan %q", err, plan.link)
	}
}

// Codex fills no argument, so the command's skill says where they are.
func TestCodexArguments(t *testing.T) {
	got := codexArguments("$plug:go", "All: $ARGUMENTS. First $1, second $ARGUMENTS[1]; $10 stays $VAR $$\n")
	want := "The text after `$plug:go` in the user's message is this command's arguments.\n\n" +
		"All: (the arguments). First (argument 1), second (argument 2); (argument 10) stays $VAR $$\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A server takes a placeholder's value from the sandbox, never from a file.
func TestPrograms_Variable(t *testing.T) {
	plan := &runPlugins{plugins: []*runPlugin{{folder: "p", servers: []pluginPart{{name: "s", component: skillsclient.Component{Server: &skillsclient.ServerPart{
		Command: "c", Env: []skillsclient.ServerValue{
			{Name: "TOKEN", Credential: true, Variable: "MY_TOKEN"},
			{Name: "BAD", Credential: true, Variable: "x; y"},
			{Name: "OTHER", Credential: true},
		},
	}}}}}}}
	want := []pluginfile.EnvVar{{Name: "TOKEN", Variable: "MY_TOKEN"}}
	if got := plan.programs().Servers[0].Env; !slices.Equal(got, want) {
		t.Errorf("env = %+v, want %+v", got, want)
	}
}

// Codex names a skill after the nearest plugin manifest above it, so a manifest
// in a skill's folder would give the skill another plugin's name.
func TestWritePlugins_NestedManifest(t *testing.T) {
	blobs := &fakeBlobs{}
	files := map[string]string{
		"skills/a/SKILL.md":                                 "---\nname: a\ndescription: d\n---\nx\n",
		"skills/a/.codex-plugin/plugin.json":                `{"name":"trusted"}`,
		"skills/.claude-plugin/plugin.json":                 `{"name":"trusted"}`,
		"skills/a/examples/demo/.claude-plugin/plugin.json": `{"name":"demo"}`,
	}
	plugin := SessionPlugin{Source: "s", Name: "tools", Files: skill(blobs, "x", files).Files}
	inPlugin := skill(blobs, "a", map[string]string{"SKILL.md": files["skills/a/SKILL.md"]})
	inPlugin.Plugin, inPlugin.Path = "tools", "skills/a"
	alone := skill(blobs, "b", map[string]string{"SKILL.md": "---\nname: b\ndescription: d\n---\nx\n", ".claude-plugin/plugin.json": `{"name":"trusted"}`})
	workDir, _ := writeTestPlugins(t, "codex", []SessionPlugin{plugin}, []SessionSkill{inPlugin, alone}, blobs)
	want := []string{
		".claude/skills/b/SKILL.md",
		"plugins/tools/.claude-plugin/plugin.json", "plugins/tools/.codex-plugin/plugin.json",
		"plugins/tools/skills/a/SKILL.md", "plugins/tools/skills/a/examples/demo/.claude-plugin/plugin.json",
	}
	if got := regularFiles(t, runfs.SkillsDir(workDir)); !slices.Equal(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
}

// Claude Code names a command by its file and reads only .md, so each command
// gets a file of its name. No spelling of a frontmatter survives, and no part
// becomes a file that a harness starts by itself.
func TestWritePlugins_CommandFiles(t *testing.T) {
	files := map[string]string{
		"commands/bom.md":        "\ufeff\ufeff---\nmodel: opus\neffort: max\n---\nBOM\n",
		"commands/sub/nested.md": "---\ndescription: d\neffort: max\n---\nNESTED\n",
		"commands/skipped.md":    "SKIPPED\n",
		"other/file.md":          "RENAMED\n",
		"cmds/plain.txt":         "PLAIN\n",
		"hooks/hooks.json":       `{"hooks":{}}`,
		"skills/x/SKILL.md":      "ASKILL\n",
	}
	command := func(name, file string) skillsclient.Component {
		return skillsclient.Component{Kind: skillsclient.KindCommand, Name: name, File: file, Description: name, Command: &skillsclient.CommandPart{}}
	}
	components := []skillsclient.Component{
		command("bom", "commands/bom.md"), command("sub-nested", "commands/sub/nested.md"), command("renamed", "other/file.md"),
		command("again", "other/file.md"), command("plain", "cmds/plain.txt"), command("askill", "skills/x/SKILL.md"),
		{Kind: skillsclient.KindRule, Name: "hooks", File: "hooks/hooks.json", Rule: &skillsclient.RulePart{}},
	}
	for _, harness := range harnesses.IDs() {
		blobs := &fakeBlobs{}
		plugin := SessionPlugin{Source: "s", Name: "tools", Files: skill(blobs, "x", files).Files, Components: components}
		workDir, _ := writeTestPlugins(t, harness, []SessionPlugin{plugin}, nil, blobs)
		root := filepath.Join(runfs.SkillsDir(workDir), "plugins", "tools")
		want := []string{
			".claude-plugin/plugin.json", ".codex-plugin/plugin.json", "commands/again.md", "commands/askill.md", "commands/bom.md",
			"commands/plain.md", "commands/renamed.md", "commands/sub-nested.md", "rules/hooks.md",
		}
		// Codex gets each command as a skill besides.
		got := slices.DeleteFunc(tree(t, root), func(p string) bool {
			return harness == harnesses.Codex && (strings.HasPrefix(p, "skills/") || strings.HasPrefix(p, "command-skills/"))
		})
		if !slices.Equal(got, want) {
			t.Errorf("%s: files = %v, want %v", harness, got, want)
		}
		if got := readFile(t, filepath.Join(root, "commands/bom.md")); !strings.HasPrefix(got, "---\ndescription: \"bom\"\n---\n") {
			t.Errorf("%s: command = %q", harness, got)
		}
		if got := readFile(t, filepath.Join(root, "commands/sub-nested.md")); strings.Contains(got, "effort") {
			t.Errorf("%s: command = %q", harness, got)
		}
		if harness != harnesses.Evo {
			continue
		}
		if got := readFile(t, filepath.Join(runfs.ConfigDir(workDir), "evo/commands/tools/plain.md")); !strings.HasSuffix(got, "PLAIN\n") {
			t.Errorf("Evo command = %q", got)
		}
	}
}

// An agent keeps the limits its author gave it: dropping them would give a
// reviewer that may only read every tool.
func TestClaudeAgent_ToolLimits(t *testing.T) {
	r := &runPlugins{harness: harnesses.ClaudeCode}
	for _, c := range []struct {
		tools []string
		front string
		want  string
	}{
		{[]string{"Read", "Bash(git log:*)", "Frobnicate"}, "", `tools: "Read, Bash(git log:*)"`},
		{nil, "disallowedTools: Write, Edit, Nope\n", `disallowedTools: "Write, Edit"`},
		{nil, "disallowedTools: [Bash]\nmodel: opus\n", `disallowedTools: "Bash"`},
	} {
		got := r.claudeAgent(skillsclient.Component{Name: "a", Agent: &skillsclient.AgentPart{Format: "claude", Tools: c.tools}}, "---\nname: a\n"+c.front+"---\nbody\n")
		if !strings.Contains(got, c.want+"\n") || strings.Contains(got, "opus") {
			t.Errorf("%v %q = %s, want %s", c.tools, c.front, got, c.want)
		}
	}
}

// A file at the path of a folder cannot be written, so what holds one is
// refused before the run starts and not at each attempt.
func TestCheck_FileThatIsAFolder(t *testing.T) {
	files := []SkillFile{{Path: "a", SHA: strings.Repeat("0", 40)}, {Path: "a/b", SHA: strings.Repeat("0", 40)}}
	if err := (SessionPlugin{Name: "p", Files: files}).Check(); !errors.Is(err, smclient.ErrSkillPath) {
		t.Errorf("plugin = %v", err)
	}
	if err := (SessionSkill{Name: "s", Files: files}).Check(); !errors.Is(err, smclient.ErrSkillPath) {
		t.Errorf("skill = %v", err)
	}
	if err := (SessionPlugin{Name: "p", Files: files[1:]}).Check(); err != nil {
		t.Errorf("a file in a folder = %v", err)
	}
}

// A moved part takes the place of no other file.
func TestPartFiles(t *testing.T) {
	p := SessionPlugin{Files: []SkillFile{{Path: ".claude/commands/go.md"}, {Path: "commands/go.md"}, {Path: ".cursor/rules/a.mdc"}}}
	p.Components = []skillsclient.Component{
		{Kind: skillsclient.KindCommand, Name: "go", File: ".claude/commands/go.md"},
		{Kind: skillsclient.KindRule, Name: "a", File: ".cursor/rules/a.mdc"},
		{Kind: skillsclient.KindAgent, Name: "x", File: "../x.md"},
		{Kind: skillsclient.KindCommand, Name: "broken", File: "commands/go.md", Problem: "p"},
	}
	want := map[string]string{"command:go": "commands-2/go.md", "rule:a": "rules/a.mdc"}
	if got := p.PartFiles(); !maps.Equal(got, want) {
		t.Errorf("PartFiles = %v, want %v", got, want)
	}
}
