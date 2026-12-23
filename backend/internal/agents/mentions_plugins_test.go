package agents

import (
	"slices"
	"strings"
	"testing"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
)

func mentionPlugins() skillsclient.RunSkills {
	p := reviewPlugin()
	p.Parts = append(p.Parts, skillsclient.RunPart{ID: "agent:codexless", Kind: skillsclient.KindAgent, Name: "codexless", Status: skillsclient.PartUnused})
	res := pluginSkills(p)
	res.Skills = []skillsclient.RunSkill{{Marketplace: "official", Path: "plugins/review-kit/skills/read", Name: "read", Commit: "c1",
		Bundles: []string{"platform"}, Plugin: "review-kit", PluginSource: "official",
		Files: manifest(skillsclient.SkillFile{Path: "SKILL.md", SHA: shaBody})}}
	return res
}

func TestMentionables_Plugins(t *testing.T) {
	m := newMentionFixture(t, mentionScopes...)
	m.f.run.SetSkillResolver(fakeSkills{mentionPlugins()})
	groups, err := m.f.run.mentions.List(startCtx(), mentionAgentID, "", "", "review")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, g := range groups {
		for _, i := range g.Items {
			got = append(got, strings.Join([]string{string(i.Kind), i.ID, i.Label, i.Detail, i.Unavailable}, "|"))
		}
	}
	want := []string{
		"skill|official/plugins/review-kit/skills/read|read|platform, from plugin Review Kit|",
		"command|official/review-kit/check|check|Review Kit|",
		"subagent|official/review-kit/critic|critic|Review Kit|",
		"subagent|official/review-kit/codexless|codexless|Review Kit|" + partUnused,
	}
	if !slices.Equal(got, want) {
		t.Errorf("items = %q, want %q", got, want)
	}
}

// The block names the command's file in the new run's folder and the name each harness knows the part by.
func TestStartRun_PluginMentions(t *testing.T) {
	for framework, names := range map[AgentFramework][2]string{
		AgentFrameworkClaudeCode: {"/review-kit:check", "review-kit:critic"},
		AgentFrameworkCodex:      {"$review-kit:check", "review-kit-critic"},
		AgentFrameworkOpenCode:   {"/review-kit/check", "review-kit-critic"},
	} {
		m := newMentionFixture(t, mentionScopes...)
		m.repo.agentTypes[mentionAgentID].Framework = framework
		m.f.run.SetSkillResolver(fakeSkills{mentionPlugins()})
		run, err := m.f.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: mentionAgentID, InitialMessage: "@check @critic @read the diff",
			Mentions: []Mention{mention(MentionCommand, "official/review-kit/check", "check"), mention(MentionSubagent, "official/review-kit/critic", "critic"),
				mention(MentionSkill, "official/plugins/review-kit/skills/read", "read")}})
		if err != nil {
			t.Fatalf("%s: %v", framework, err)
		}
		tagged := m.repo.runs[run.ID].InitialTagged
		for _, want := range []string{
			"the command " + names[0] + " of the plugin Review Kit",
			".runconfig/" + run.ID + "/skills/plugins/review-kit/commands/check.md",
			"subagent named " + names[1] + ".",
			"read: a skill of this run" + map[bool]string{false: ", named review-kit:read"}[framework == AgentFrameworkOpenCode],
		} {
			if !strings.Contains(strings.ReplaceAll(tagged, `\`, "/"), want) {
				t.Errorf("%s: block lacks %q:\n%s", framework, want, tagged)
			}
		}
		if strings.Contains(tagged, "\x01") {
			t.Errorf("%s: the block keeps the placeholder", framework)
		}
	}
}

// A command of a repository, and one of a plugin whose name is no folder name, are read where session-manager
// puts them.
func TestStartRun_CommandMentionPath(t *testing.T) {
	m := newMentionFixture(t, mentionScopes...)
	res := mentionPlugins()
	res.Plugins[0].Name = "Review Kit"
	res.Plugins[0].Components[0].File, res.Plugins[0].Files[0].Path = ".claude/commands/check.md", ".claude/commands/check.md"
	m.f.run.SetSkillResolver(fakeSkills{res})
	run, err := m.f.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: mentionAgentID, InitialMessage: "@check",
		Mentions: []Mention{mention(MentionCommand, "official/Review Kit/check", "check")}})
	if err != nil {
		t.Fatal(err)
	}
	tagged := strings.ReplaceAll(m.repo.runs[run.ID].InitialTagged, `\`, "/")
	for _, want := range []string{"/skills/plugins/Review-Kit/commands/check.md and follow", "the command /Review-Kit:check of"} {
		if !strings.Contains(tagged, want) {
			t.Errorf("block lacks %q:\n%s", want, tagged)
		}
	}
}
