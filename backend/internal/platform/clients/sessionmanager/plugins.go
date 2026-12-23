package sessionmanager

import (
	"fmt"
	"path/filepath"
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
	return nil
}

// PluginPartName is the name a harness knows a plugin's command, agent or
// skill by. Claude Code and Codex put the plugin's name in front themselves.
func PluginPartName(harness, kind, plugin, name string) string {
	switch {
	case kind == skillsclient.KindAgent && harness != harnesses.ClaudeCode && harness != "":
		return plugin + "-" + name
	case harness == harnesses.OpenCode && kind == skillsclient.KindCommand:
		return plugin + "/" + name
	case harness == harnesses.OpenCode:
		return name
	}
	return plugin + ":" + name
}
