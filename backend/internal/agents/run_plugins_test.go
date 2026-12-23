package agents

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
)

const shaPlugin = "3333333333333333333333333333333333333333"

func reviewPlugin() skillsclient.RunPlugin {
	return skillsclient.RunPlugin{
		Source: "official", Name: "review-kit", Title: "Review Kit", Version: "1.0.0", Commit: "c1", Bundles: []string{"platform"},
		Files: manifest(skillsclient.SkillFile{Path: "commands/check.md", Size: 4, SHA: shaPlugin}),
		Components: []skillsclient.Component{
			{ID: "command:check", Kind: skillsclient.KindCommand, Name: "check", File: "commands/check.md", Command: &skillsclient.CommandPart{}},
			{ID: "agent:critic", Kind: skillsclient.KindAgent, Name: "critic", File: "agents/critic.md", Agent: &skillsclient.AgentPart{}},
			{ID: "mcp_server:db", Kind: skillsclient.KindMCPServer, Name: "db", Server: &skillsclient.ServerPart{Transport: skillsclient.TransportStdio, Command: "db-server"}},
		},
		Parts: []skillsclient.RunPart{
			{ID: "command:check", Kind: skillsclient.KindCommand, Name: "check", Status: skillsclient.PartDelivered},
			{ID: "agent:critic", Kind: skillsclient.KindAgent, Name: "critic", Status: skillsclient.PartDelivered},
			{ID: "mcp_server:db", Kind: skillsclient.KindMCPServer, Name: "db", Status: skillsclient.PartDelivered},
			{ID: "hook:PreToolUse-1", Kind: skillsclient.KindHook, Name: "PreToolUse-1", Status: skillsclient.PartNotAccepted},
		},
	}
}

func pluginSkills(plugins ...skillsclient.RunPlugin) skillsclient.RunSkills {
	return skillsclient.RunSkills{
		Bundles: []skillsclient.RunBundle{{Slug: "platform", Skills: []skillsclient.SkillRef{}}},
		Skills:  []skillsclient.RunSkill{},
		Plugins: plugins,
	}
}

// The session gets a plugin's files and components, the run's record only its parts, and the plugin's servers do
// not join the agent's MCP servers or its grant.
func TestStartClaimed_DeliversPlugins(t *testing.T) {
	f, repo, _, sm := schedulerService(t)
	repo.agentTypes["at-1"].Bundles = []string{"platform"}
	f.run.SetSkillResolver(&fakeSkillResolver{res: pluginSkills(reviewPlugin())})
	before := *repo.agentTypes["at-1"]
	run, err := f.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-1", InitialMessage: "go"})
	if err != nil {
		t.Fatal(err)
	}
	claimed, claimedAt := claimRun(repo, run.ID)
	f.run.startClaimed(context.Background(), claimed, claimedAt)

	if len(sm.sessions) != 1 || len(sm.sessions[0].Plugins) != 1 {
		t.Fatalf("sessions = %+v, want one with the plugin", sm.sessions)
	}
	got := sm.sessions[0].Plugins[0]
	if got.Name != "review-kit" || got.Commit != "c1" || len(got.Files) != 1 || len(got.Components) != 3 {
		t.Errorf("session plugin = %+v", got)
	}
	if len(sm.sessions[0].MCPServers) != 0 || !slices.Equal(repo.agentTypes["at-1"].MCPTools, before.MCPTools) ||
		!slices.Equal(repo.agentTypes["at-1"].GrantScopes, before.GrantScopes) {
		t.Errorf("a plugin's server changed the agent's access: servers %v", sm.sessions[0].MCPServers)
	}
	record := string(repo.runs[run.ID].Skills)
	var stored skillsclient.RunSkills
	if err := json.Unmarshal(repo.runs[run.ID].Skills, &stored); err != nil || len(stored.Plugins) != 1 {
		t.Fatalf("record = %s, %v", record, err)
	}
	p := stored.Plugins[0]
	if strings.Contains(record, shaPlugin) || strings.Contains(record, "db-server") || p.Files != nil || p.Components != nil ||
		p.Digest != manifestDigest(got.Files) || p.Commit != "c1" || len(p.Parts) != 4 || p.Parts[0].File != "commands/check.md" {
		t.Errorf("record = %s, want parts and a digest without files or components", record)
	}
}

// Two plugins of one name, or a plugin session-manager would not write: the refused one, and its skills, are
// left out and recorded with why.
func TestResolveRunSkills_LeavesOutPlugins(t *testing.T) {
	f, _, _, _ := schedulerService(t)
	second := reviewPlugin()
	second.Source = "other"
	bad := reviewPlugin()
	bad.Name = "../x"
	badPath := reviewPlugin()
	badPath.Name, badPath.Files = "paths", manifest(skillsclient.SkillFile{Path: "../x", SHA: shaPlugin})
	res := pluginSkills(reviewPlugin(), second, bad, badPath)
	res.Skills = []skillsclient.RunSkill{{Marketplace: "other", Path: "s", Name: "s", Commit: "c", Plugin: "review-kit", PluginSource: "other",
		Files: manifest(skillsclient.SkillFile{Path: "SKILL.md", SHA: shaBody})}}
	f.run.SetSkillResolver(&fakeSkillResolver{res: res})
	got := f.run.resolveRunSkills(context.Background(), AgentType{TenantID: "t", Bundles: []string{"platform"}}, "run-1")
	if len(got.plugins) != 1 || got.plugins[0].Source != "official" || len(got.deliver) != 0 || len(got.keys) != 1 {
		t.Errorf("plugins = %+v, skills %+v, keys %v, want the first plugin only", got.plugins, got.deliver, got.keys)
	}
	var record skillsclient.RunSkills
	if err := json.Unmarshal(got.record, &record); err != nil {
		t.Fatal(err)
	}
	var reasons []string
	for _, p := range record.Plugins {
		reasons = append(reasons, p.Error)
	}
	if want := []string{"", "duplicate_name", "invalid_name", "invalid_path"}; !slices.Equal(reasons, want) || record.Skills[0].Error != "duplicate_name" {
		t.Errorf("reasons = %v, skill %q, want %v", reasons, record.Skills[0].Error, want)
	}
	if record.Plugins[1].Parts[0].Status != skillsclient.PartUnused {
		t.Errorf("a refused plugin's part is %q", record.Plugins[1].Parts[0].Status)
	}

	// A plugin over the limit of a run comes with an error, and none of its parts was given.
	large := reviewPlugin()
	large.Error, large.Files, large.Components = "too_large", nil, nil
	spelled := reviewPlugin()
	spelled.Source, spelled.Name = "other", "review kit"
	f.run.SetSkillResolver(&fakeSkillResolver{res: pluginSkills(large, reviewPlugin(), spelled)})
	got = f.run.resolveRunSkills(context.Background(), AgentType{TenantID: "t", Bundles: []string{"platform"}}, "run-1")
	if err := json.Unmarshal(got.record, &record); err != nil {
		t.Fatal(err)
	}
	if p := record.Plugins[0]; p.Error != "too_large" || p.Parts[0].Status != skillsclient.PartUnused {
		t.Errorf("a plugin over the limit = %+v", p)
	}
	// "review kit" would get the folder of "review-kit".
	if len(got.plugins) != 1 || record.Plugins[2].Error != "duplicate_name" {
		t.Errorf("plugins = %+v, record %+v", got.plugins, record.Plugins[2])
	}
}

// The digest key names what the run gets of a plugin: its files, components with their accepted programs, and
// what became of each part. A run without plugins keeps the keys and record it had.
func TestResolveRunSkills_PluginDigest(t *testing.T) {
	f, _, _, _ := schedulerService(t)
	at := AgentType{TenantID: "t", Bundles: []string{"platform"}}
	resolve := func(res skillsclient.RunSkills) runSkills {
		f.run.SetSkillResolver(&fakeSkillResolver{res: res})
		return f.run.resolveRunSkills(context.Background(), at, "run-1")
	}
	without := resolve(resolvedSkills())
	if !slices.Equal(without.keys, []string{"m:skills/pdf@c1"}) || strings.Contains(string(without.record), "plugins") {
		t.Errorf("a run without plugins: keys %v, record %s", without.keys, without.record)
	}
	base := resolve(pluginSkills(reviewPlugin())).keys
	if len(base) != 1 || !slices.Equal(base, resolve(pluginSkills(reviewPlugin())).keys) {
		t.Fatalf("keys = %v, want one stable key", base)
	}
	for name, change := range map[string]func(p *skillsclient.RunPlugin){
		"content": func(p *skillsclient.RunPlugin) { p.Files[0].SHA = shaBody },
		"mode":    func(p *skillsclient.RunPlugin) { p.Files[0].Executable = true },
		"acceptance": func(p *skillsclient.RunPlugin) {
			p.Components = append(p.Components, skillsclient.Component{ID: "hook:PreToolUse-1", Kind: skillsclient.KindHook, Hook: &skillsclient.HookPart{Event: "PreToolUse"}})
		},
		"option":  func(p *skillsclient.RunPlugin) { p.Options = map[string]string{"SITE": "a"} },
		"harness": func(p *skillsclient.RunPlugin) { p.Parts[1].Status = skillsclient.PartUnused },
	} {
		changed := reviewPlugin()
		change(&changed)
		if got := resolve(pluginSkills(changed)).keys; slices.Equal(got, base) {
			t.Errorf("%s: the key did not change", name)
		}
	}
}

// A record written before plugins decodes as it did.
func TestDecodeRunSkills_WithoutPlugins(t *testing.T) {
	got, err := decodeRunSkills(json.RawMessage(`{"bundles":[{"slug":"b","name":"B","skills":[]}],"skills":[{"marketplace":"m","path":"p","bundles":["b"]}]}`))
	if err != nil || len(got.Skills) != 1 || got.Plugins != nil {
		t.Errorf("record = %+v, %v", got, err)
	}
}

// Plugins give their skills namespaces, so skills of one name in two plugins and beside them all reach the run.
// The record names what a use of each plugin skill carries, which the usage index matches.
func TestResolveRunSkills_PluginSkillNames(t *testing.T) {
	skill := func(market, plugin string) skillsclient.RunSkill {
		s := skillsclient.RunSkill{Marketplace: market, Path: "skills/review", Name: "review", Commit: "c",
			Files: manifest(skillsclient.SkillFile{Path: "SKILL.md", SHA: shaBody})}
		if plugin != "" {
			s.Plugin, s.PluginSource = plugin, market
		}
		return s
	}
	first, second := reviewPlugin(), reviewPlugin()
	first.Name, second.Name, second.Source = "one", "two", "other"
	for framework, want := range map[AgentFramework][]string{
		AgentFrameworkClaudeCode: {"", "one:review", "two:review", ""},
		AgentFrameworkCodex:      {"", "one:review", "two:review", ""},
		AgentFrameworkOpenCode:   {"", "one-review", "two-review", ""},
	} {
		res := pluginSkills(first, second)
		res.Skills = []skillsclient.RunSkill{skill("loose", ""), skill("official", "one"), skill("other", "two"), skill("late", "")}
		f, _, _, _ := schedulerService(t)
		f.run.SetSkillResolver(&fakeSkillResolver{res: res})
		got := f.run.resolveRunSkills(context.Background(), AgentType{TenantID: "t", Framework: framework, Bundles: []string{"platform"}}, "run-1")
		var record skillsclient.RunSkills
		if err := json.Unmarshal(got.record, &record); err != nil {
			t.Fatal(err)
		}
		var loads, reasons []string
		for _, s := range record.Skills {
			loads, reasons = append(loads, s.Load), append(reasons, s.Error)
		}
		// Loose skills of one name still collide among themselves.
		if len(got.deliver) != 3 || !slices.Equal(loads, want) || !slices.Equal(reasons, []string{"", "", "", "duplicate_name"}) {
			t.Errorf("%s: delivered %d, loads %q, reasons %q", framework, len(got.deliver), loads, reasons)
		}
	}
}

// With no loose skill of the name, OpenCode gives the first plugin's skill the bare name.
func TestResolveRunSkills_OpenCodeBareName(t *testing.T) {
	first, second := reviewPlugin(), reviewPlugin()
	first.Name, second.Name = "one", "two"
	res := pluginSkills(first, second)
	for _, plugin := range []string{"one", "two"} {
		res.Skills = append(res.Skills, skillsclient.RunSkill{Marketplace: plugin, Path: "s", Name: "review", Commit: "c", Plugin: plugin, PluginSource: "official",
			Files: manifest(skillsclient.SkillFile{Path: "SKILL.md", SHA: shaBody})})
	}
	f, _, _, _ := schedulerService(t)
	f.run.SetSkillResolver(&fakeSkillResolver{res: res})
	got := f.run.resolveRunSkills(context.Background(), AgentType{TenantID: "t", Framework: AgentFrameworkOpenCode, Bundles: []string{"platform"}}, "run-1")
	var record skillsclient.RunSkills
	if err := json.Unmarshal(got.record, &record); err != nil || record.Skills[0].Load != "" || record.Skills[1].Load != "two-review" {
		t.Errorf("record = %s, %v", got.record, err)
	}
}

// A Claude Code run without repository content gets its loose skills in a plugin
// folder of their own, so the record names them by it. Its name is free of the
// delivered plugins'.
func TestResolveRunSkills_CatalogWhenRepositoryOff(t *testing.T) {
	off, on := false, true
	for _, tc := range []struct {
		name      string
		framework AgentFramework
		content   *bool
		plugin    string
		want      []string
	}{
		{name: "off", framework: AgentFrameworkClaudeCode, content: &off, plugin: "one", want: []string{"catalog:review", "one:review"}},
		{name: "a plugin holds the name", framework: AgentFrameworkClaudeCode, content: &off, plugin: "catalog", want: []string{"catalog-2:review", "catalog:review"}},
		{name: "on", framework: AgentFrameworkClaudeCode, content: &on, plugin: "one", want: []string{"", "one:review"}},
		{name: "codex", framework: AgentFrameworkCodex, content: &off, plugin: "one", want: []string{"", "one:review"}},
	} {
		plugin := reviewPlugin()
		plugin.Name = tc.plugin
		res := pluginSkills(plugin)
		for _, p := range []string{"", tc.plugin} {
			res.Skills = append(res.Skills, skillsclient.RunSkill{Marketplace: "m" + p, Path: "s", Name: "review", Commit: "c", Plugin: p, PluginSource: "official",
				Files: manifest(skillsclient.SkillFile{Path: "SKILL.md", SHA: shaBody})})
		}
		f, _, _, _ := schedulerService(t)
		f.run.SetSkillResolver(&fakeSkillResolver{res: res})
		got := f.run.resolveRunSkills(context.Background(), AgentType{TenantID: "t", Framework: tc.framework, Bundles: []string{"platform"}, RepositoryContent: tc.content}, "run-1")
		var record skillsclient.RunSkills
		if err := json.Unmarshal(got.record, &record); err != nil {
			t.Fatal(err)
		}
		var loads []string
		for _, s := range record.Skills {
			loads = append(loads, s.Load)
		}
		if !slices.Equal(loads, tc.want) {
			t.Errorf("%s: loads %q, want %q", tc.name, loads, tc.want)
		}
	}
}
