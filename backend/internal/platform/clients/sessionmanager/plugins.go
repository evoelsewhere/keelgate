package sessionmanager

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/gitblob"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

// OriginRepository marks a plugin made of what a repository of the run holds.
// It has text parts only and never a program.
const OriginRepository = "repository"

// SessionPlugin is a plugin a run starts with: its files, and the components
// the run's harness gets.
type SessionPlugin struct {
	Source  string `json:"source"`
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Commit  string `json:"commit"`
	// Origin is OriginRepository, or empty for a plugin of the catalog.
	Origin string `json:"origin,omitempty"`
	// Repository is the owner/name an OriginRepository plugin was read from.
	Repository string                   `json:"repository,omitempty"`
	Bundles    []string                 `json:"bundles,omitempty"`
	Files      []SkillFile              `json:"files"`
	Components []skillsclient.Component `json:"components"`
	// Options are the values of the plugin's options, never the secret ones.
	Options map[string]string `json:"options,omitempty"`
}

// Check is why session-manager would not write p, or nil. The rules are those
// of SessionSkill.Check.
func (p SessionPlugin) Check() error {
	if p.Name == "" || p.Name == "." || strings.ContainsAny(p.Name, `/\:`) || !filepath.IsLocal(p.Name) {
		return fmt.Errorf("%w: name %q is not one path element", ErrSkillName, p.Name)
	}
	for _, f := range p.Files {
		if !filepath.IsLocal(f.Path) || !gitblob.ID.MatchString(f.SHA) {
			return fmt.Errorf("%w: file %q is outside the plugin's folder or names no blob", ErrSkillPath, f.Path)
		}
	}
	return checkFolders(p.Files)
}

// checkFolders refuses a file at the path of another one's folder, which cannot
// be written and would fail every start of the run.
func checkFolders(files []SkillFile) error {
	held := make(map[string]bool, len(files))
	for _, f := range files {
		held[path.Clean(f.Path)] = true
	}
	for _, f := range files {
		for dir := path.Dir(path.Clean(f.Path)); dir != "."; dir = path.Dir(dir) {
			if held[dir] {
				return fmt.Errorf("%w: %q is a file and a folder", ErrSkillPath, dir)
			}
		}
	}
	return nil
}

var unsafePluginName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// PluginFolder is s as the name of a plugin's folder or part, which every
// harness, a file system and a TOML key take.
func PluginFolder(s string) string {
	s = strings.Trim(unsafePluginName.ReplaceAllString(s, "-"), "-.")
	if s == "" {
		return "plugin"
	}
	return s
}

// PartKey names a component in its plugin.
func PartKey(c skillsclient.Component) string { return c.Kind + ":" + c.Name }

// partDirs are the kinds that are a file each, with the folder of a moved one.
var partDirs = map[string]string{
	skillsclient.KindCommand: "commands", skillsclient.KindAgent: "agents", skillsclient.KindRule: "rules",
}

// PartFiles is where session-manager writes the commands, agents and rules of
// p, by PartKey, relative to the plugin's folder. A part stays where its author
// put it, except in a folder whose name starts with a dot, which is one tool's
// own, in a file that a harness reads as something else, such as hooks.json or
// SKILL.md, and for a command whose file has another name, as Claude Code names
// a command by its file. A moved part never takes the place of another file of
// the plugin.
func (p SessionPlugin) PartFiles() map[string]string {
	taken := map[string]bool{}
	for _, f := range p.Files {
		taken[path.Clean(f.Path)] = true
	}
	out := map[string]string{}
	for _, c := range p.Components {
		dir, ok := partDirs[c.Kind]
		if !ok || c.Problem != "" || c.File == "" || !filepath.IsLocal(c.File) {
			continue
		}
		file, name, ext := path.Clean(c.File), PluginFolder(c.Name), ".md"
		if c.Kind == skillsclient.KindRule && path.Ext(file) == ".mdc" {
			ext = ".mdc"
		}
		stays := path.Ext(file) == ext && !hiddenPath(file) && !strings.EqualFold(path.Base(file), "SKILL.md")
		if stays && (c.Kind != skillsclient.KindCommand || path.Base(file) == name+ext) {
			out[PartKey(c)] = file
			continue
		}
		to := dir + "/" + name + ext
		for i := 2; taken[to]; i++ {
			to = dir + "-" + strconv.Itoa(i) + "/" + name + ext
		}
		taken[to] = true
		out[PartKey(c)] = to
	}
	return out
}

// hiddenPath reports a path in a folder whose name starts with a dot.
func hiddenPath(file string) bool {
	return strings.HasPrefix(file, ".") || strings.Contains(file, "/.")
}

// PluginPartName is the name a harness knows a plugin's command, agent or
// skill by. Claude Code and Codex put the plugin's name in front themselves.
func PluginPartName(harness, kind, plugin, name string) string {
	switch {
	case kind == skillsclient.KindAgent && harness == harnesses.Evo:
		return evoAgentName(plugin + "-" + name)
	case kind == skillsclient.KindAgent && harness != harnesses.ClaudeCode && harness != "":
		return plugin + "-" + name
	case harness == harnesses.OpenCode && kind == skillsclient.KindCommand:
		return plugin + "/" + name
	case harnesses.FlatSkills(harness) && kind != skillsclient.KindCommand:
		return name
	}
	return plugin + ":" + name
}

// evoAgentName makes name one Evo takes for an agent: at most 64 lowercase
// letters, digits and hyphens. It leaves out an agent with any other name.
func evoAgentName(name string) string {
	out := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, strings.ToLower(name))
	return out[:min(len(out), 64)]
}
