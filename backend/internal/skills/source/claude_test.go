package source

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// fullClaude uses every component and field of the Claude Code plugin format.
var fullClaude = map[string]string{
	".claude-plugin/plugin.json": `{
		"$schema":"x","name":"full","displayName":"Full","version":"2.0.0","description":"All parts",
		"author":{"name":"A","email":"a@a.example","url":"https://a.example"},"homepage":"https://h.example",
		"repository":"https://github.com/acme/full","license":"MIT","keywords":["k"],"metadata":{"x":1},
		"engines":{"claude-code":">=2.1"},"dependencies":["base",{"name":"db","marketplace":"m","version":"^1"}],
		"network":{"hosts":["api.example.com"]},
		"userConfig":{
			"site":{"type":"string","title":"Site","description":"d","required":true,"default":"eu","options":["eu","us"]},
			"token":{"type":"string","sensitive":true,"default":"SECRET-default"},
			"retries":{"type":"number","default":3,"min":1,"max":9},
			"tags":{"type":"string","multiple":true}},
		"channels":[{"server":"chat","userConfig":{"bot":{"type":"string","sensitive":true}}}],
		"skills":"./more-skills",
		"commands":{"inline":{"content":"Do it for ${user_config.site}","description":"Inline","argumentHint":"[x]","model":"haiku","allowedTools":["Read"]},
			"filed":{"source":"./extra/cmd.md","description":"From a file"}},
		"agents":["./extra/agent.md"],
		"hooks":["./extra/hooks.json",{"Stop":[{"hooks":[{"type":"command","command":"x ${user_config.site}"}]}]}],
		"mcpServers":["./extra/mcp.json","./pack.mcpb","https://x.example/s.dxt",
			{"cfg":{"type":"http","url":"https://${user_config.site}.example.com/mcp","headers":{"Authorization":"Bearer ${user_config.token}","X-Site":"${user_config.site}"}}}],
		"lspServers":{"go":{"command":"gopls"}},
		"outputStyles":"./extra/styles/",
		"workflows":["./extra/flows/"],
		"experimental":{"themes":"./extra/themes/","monitors":[{"name":"log","command":"tail","description":"Logs"}],"evals":"./extra/evals/"}
	}`,
	"skills/base/SKILL.md":    "uses ${user_config.site} and ${user_config.token}",
	"more-skills/m/SKILL.md":  "m",
	"commands/ignored.md":     "replaced",
	"agents/ignored.md":       "---\ndescription: replaced\n---\n",
	"output-styles/no.md":     "replaced",
	"workflows/no.js":         "replaced",
	"extra/cmd.md":            "text",
	"extra/agent.md":          "---\nname: helper\ndescription: Helps\n---\nUse ${user_config.site}",
	"extra/hooks.json":        `{"hooks":{"SessionStart":[{"hooks":[{"type":"http","url":"https://u:SECRET@h.example/x"}]}]}}`,
	"hooks/hooks.json":        `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"g","args":["${user_config.site}"]}]}]},"modules":["./mod.js"]}`,
	"hooks/mod.js":            "export default {}",
	".mcp.json":               `{"mcpServers":{"def":{"command":"d"}}}`,
	"extra/mcp.json":          `{"mcpServers":{"more":{"command":"m","env":{"T":"${user_config.token}","S":"${user_config.site}"}}}}`,
	".lsp.json":               `{"py":{"command":"pylsp"}}`,
	"extra/styles/short.md":   "---\ndescription: Short\n---\n",
	"extra/flows/ship.js":     "export const meta = { description: 'Ships' }",
	"extra/themes/dark.json":  "{}",
	"extra/evals/one/case.md": "x",
	"bin/tool":                "#!/bin/sh\n",
}

func TestReadPlugin_EveryClaudeComponent(t *testing.T) {
	p := ReadPlugin(fullTree(fullClaude), Entry{Name: "full"}, FormatClaude, false)
	want := []string{
		"agent:helper", "bin:tool", "channel:chat", "command:filed", "command:inline", "eval:one",
		"hook:PreToolUse-1", "hook:SessionStart-1", "hook:Stop-1", "lsp_server:go", "lsp_server:py", "mcp_server:cfg",
		"mcp_server:def", "mcp_server:more", "mcp_server:pack !", "mcp_server:s !", "mod:mod", "monitor:log", "output_style:short",
		"theme:dark", "workflow:ship",
	}
	if got := ids(p.Components); !slices.Equal(got, want) {
		t.Errorf("components = %q\nwant %q", got, want)
	}
	if p.Title != "Full" || p.Version != "2.0.0" || p.Repository == "" || p.Engines["claude-code"] == "" ||
		len(p.Dependencies) != 2 || p.Dependencies[1].Marketplace != "m" || !slices.Equal(p.Network, []string{"api.example.com"}) {
		t.Errorf("info = %+v", p.Info)
	}
	var keys []string
	for _, o := range p.Options {
		keys = append(keys, o.Key)
		if o.Sensitive && o.Default != "" {
			t.Errorf("a secret default is kept: %+v", o)
		}
	}
	if !slices.Equal(keys, []string{"bot", "retries", "site", "tags", "token"}) || p.Options[1].Min == nil || *p.Options[1].Max != 9 ||
		!p.Options[3].Multiple || !slices.Equal(p.Options[2].Choices, []string{"eu", "us"}) || p.Options[2].Default != "eu" {
		t.Errorf("options = %+v", p.Options)
	}
	inline := find(t, p, "command:inline")
	if inline.File != "commands/inline.md" || inline.NativeName != "full:inline" || inline.Description != "Inline" ||
		!slices.Equal(inline.Command.Tools, []string{"Read"}) || !slices.Equal(inline.Options, []string{"site"}) {
		t.Errorf("inline = %+v", inline)
	}
	if !slices.ContainsFunc(p.Files, func(f SkillFile) bool {
		return f.Path == "commands/inline.md" && strings.HasSuffix(string(f.Data), "${user_config.site}")
	}) {
		t.Error("the inline command is not a file")
	}
	cfg := find(t, p, "mcp_server:cfg")
	wantHeaders := []ServerValue{{Name: "Authorization", Prefix: "Bearer ", Credential: true, Option: "token"}, {Name: "X-Site", Value: "${user_config.site}", Option: "site"}}
	if !slices.Equal(cfg.Server.Headers, wantHeaders) || !slices.Equal(cfg.Server.Placeholders, []string{"user_config.site", "user_config.token"}) ||
		cfg.Server.URL != "https://${user_config.site}.example.com/mcp" || !slices.Equal(cfg.Options, []string{"site", "token"}) {
		t.Errorf("server = %+v", cfg.Server)
	}
	if got := find(t, p, "hook:PreToolUse-1"); !slices.Equal(got.Hook.Args, []string{"${user_config.site}"}) || !slices.Equal(got.Options, []string{"site"}) {
		t.Errorf("hook = %+v", got)
	}
	if !slices.Equal(p.Skills[0].Options, nil) && len(p.Skills) != 2 {
		t.Errorf("skills = %+v", p.Skills)
	}
	if !slices.Equal(p.Skills[1].Options, []string{"site", "token"}) || p.Skills[1].NativeName != "full:base" {
		t.Errorf("skill = %+v", p.Skills[1])
	}
	stored, err := json.Marshal([]any{p.Components, p.Info})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "SECRET") {
		t.Errorf("a credential is kept: %s", stored)
	}
}

func TestReadPlugin_CursorVariables(t *testing.T) {
	p := ReadPlugin(fullTree(map[string]string{
		".cursor-plugin/plugin.json": `{"name":"c","variables":{"type":"object","required":["HOST"],"properties":{"HOST":{"type":"string","title":"Host"},"CLIENT_SECRET":{"type":"string"}}}}`,
		"mcp.json":                   `{"mcpServers":{"g":{"type":"http","url":"https://${HOST}/mcp","headers":{"X-K":"${CLIENT_SECRET}"},"auth":{"CLIENT_SECRET":"${CLIENT_SECRET:-}"}}}}`,
	}), Entry{Name: "c"}, FormatCursor, false)
	g := find(t, p, "mcp_server:g")
	if !slices.Equal(g.Options, []string{"CLIENT_SECRET", "HOST"}) || !g.Server.Headers[0].Credential || g.Server.Headers[0].Option != "CLIENT_SECRET" {
		t.Errorf("server = %+v %+v", g, g.Server)
	}
	if !p.Options[0].Sensitive || p.Options[1].Sensitive || !p.Options[1].Required {
		t.Errorf("options = %+v", p.Options)
	}
}

func TestReadPlugin_StrictEntry(t *testing.T) {
	strict := false
	p := ReadPlugin(fullTree(map[string]string{".claude-plugin/plugin.json": `{"name":"s","hooks":{}}`}),
		Entry{Name: "s", Strict: &strict, HasSkills: true, Skills: []string{"./x"}}, FormatClaude, false)
	if len(p.Warnings) != 1 {
		t.Errorf("warnings = %q", p.Warnings)
	}
}
