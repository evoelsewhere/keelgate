package agents

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

// Skill names of a run. A delivered plugin gives its skills a namespace, so two
// skills collide only inside one plugin, or among the skills of no plugin. The
// rules follow session-manager's plan of the plugin folders.

type skillNames struct {
	harness string
	// plugins are the delivered plugins by name, with their origin.
	plugins map[string]string
	// taken holds plugin and name, the plugin empty for a skill outside one.
	taken map[[2]string]bool
	// flat are the names of OpenCode, which has no namespaces.
	flat map[string]bool
	// own is the plugin folder session-manager puts the skills of no plugin in,
	// or "" when they stay alone.
	own string
}

// catalogPlugin names that folder. It takes a number while a plugin holds it.
const catalogPlugin = "catalog"

func newSkillNames(harness string, plugins []sessionmanager.SessionPlugin, skills []skillsclient.RunSkill) *skillNames {
	n := &skillNames{harness: harness, plugins: map[string]string{}, taken: map[[2]string]bool{}, flat: map[string]bool{}}
	if n.harness == "" {
		n.harness = harnesses.ClaudeCode
	}
	for _, p := range plugins {
		n.plugins[p.Name] = p.Origin
	}
	for _, s := range skills {
		if s.Plugin == "" && s.Error == "" {
			n.flat[s.Name] = true
		}
	}
	return n
}

// wrapLoose follows session-manager for a run without repository content: Claude
// Code then gets the skills of no plugin in a plugin folder of their own, after
// those of the plugins.
func (n *skillNames) wrapLoose(plugins []sessionmanager.SessionPlugin) {
	if n.harness != harnesses.ClaudeCode {
		return
	}
	folders := map[string]bool{}
	free := func(name string) string {
		out := name
		for i := 2; folders[out]; i++ {
			out = name + "-" + strconv.Itoa(i)
		}
		folders[out] = true
		return out
	}
	for _, p := range plugins {
		free(loadPart(p.Name))
	}
	n.own = free(catalogPlugin)
}

// space is the plugin whose namespace holds s, "" when none does.
func (n *skillNames) space(s sessionmanager.SessionSkill) string {
	if _, ok := n.plugins[s.Plugin]; ok {
		return s.Plugin
	}
	return ""
}

// reject is the reason code session-manager would not write s for, or "".
func (n *skillNames) reject(s sessionmanager.SessionSkill) string {
	if reason := checkReason(s.Check()); reason != "" {
		return reason
	}
	if n.taken[[2]string{n.space(s), s.Name}] {
		return skillDuplicateName
	}
	return ""
}

var unsafeLoadName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// loadPart is s as session-manager writes it into a plugin's names.
func loadPart(s string) string {
	return strings.Trim(unsafeLoadName.ReplaceAllString(s, "-"), "-.")
}

// take holds s's name and returns what a use of it carries, "" when that is its name.
func (n *skillNames) take(s sessionmanager.SessionSkill) string {
	plugin := n.space(s)
	n.taken[[2]string{plugin, s.Name}] = true
	if plugin == "" {
		if n.own == "" {
			return ""
		}
		return sessionmanager.PluginPartName(n.harness, "skill", n.own, loadPart(s.Name))
	}
	folder, name := loadPart(plugin), loadPart(s.Name)
	load := sessionmanager.PluginPartName(n.harness, "skill", folder, name)
	if n.harness == harnesses.OpenCode {
		if n.plugins[plugin] == sessionmanager.OriginRepository || n.flat[name] {
			load = folder + "-" + name
		}
		n.flat[load] = true
	}
	if load == s.Name {
		return ""
	}
	return load
}
