package sessionmanager

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

// acpSkills identifies the delivered manifests by the two paths the runner
// exposes. A checkout can contain a different skill with the same name.
type acpSkills struct {
	workDir string
	root    string
	names   map[string]bool
	// plugin maps a folder of a plugin's skill to the name its use carries.
	plugin map[string]string
}

func indexACPSkills(workDir string, plugins *runPlugins) acpSkills {
	if len(plugins.loose) == 0 && len(plugins.plugins) == 0 {
		return acpSkills{}
	}
	names := make(map[string]bool, len(plugins.loose))
	for _, skill := range plugins.loose {
		if skill.Check() != nil {
			continue
		}
		_, duplicate := names[skill.Name]
		names[skill.Name] = !duplicate && skill.Commit != "" && slices.ContainsFunc(skill.Files, func(f SkillFile) bool {
			return f.Path == skillFile
		})
	}
	out := acpSkills{workDir: workDir, root: runfs.SkillsDir(workDir), names: names, plugin: map[string]string{}}
	for _, rp := range plugins.plugins {
		for _, s := range rp.skills {
			names[s.load] = true
			dir := filepath.FromSlash(s.at)
			out.plugin[filepath.Join(rp.root, dir)] = s.load
			// Codex reaches the folder through the link in its skills folders.
			if plugins.harness == harnesses.Codex {
				for _, base := range []string{skillsClaudeDir, skillsAgentsDir} {
					out.plugin[filepath.Join(out.root, base, path.Base(codexPluginsLink), rp.folder, dir)] = s.load
				}
			}
		}
	}
	return out
}

// loadName is the name a use of the skill in dir carries, or "" for a folder the run got no skill in.
func (s acpSkills) loadName(dir string) string {
	if name, ok := s.plugin[dir]; ok {
		return name
	}
	if name := filepath.Base(dir); s.loose(name, dir) {
		return name
	}
	return ""
}

func (s acpSkills) loose(name, dir string) bool {
	return s.names[name] && (dir == filepath.Join(s.root, skillsClaudeDir, name) || dir == filepath.Join(s.root, skillsAgentsDir, name))
}

// Claude's native Skill call supplies a name without its source directory.
// A checkout or user skill with that name makes attribution ambiguous.
// Check at call time because the checkout can arrive after the session starts.
func (s acpSkills) uniqueClaudeSkill(name string) bool {
	if !s.names[name] {
		return false
	}
	root, err := os.OpenRoot(s.workDir)
	if err != nil {
		return false
	}
	defer root.Close()
	for _, base := range []string{".", filepath.Base(runfs.HomeDir(s.workDir))} {
		for _, candidate := range []string{filepath.Join(base, skillsClaudeDir, name), filepath.Join(base, ".claude/commands", name+".md")} {
			if _, err := root.Lstat(candidate); !errors.Is(err, os.ErrNotExist) {
				return false
			}
		}
	}
	return true
}

// owns compares exact adapter paths. Cleaning a supplied path could admit a
// different directory through a symlink and "..".
func (s acpSkills) owns(name, dir string) bool {
	if load, ok := s.plugin[dir]; ok {
		return name == load
	}
	return s.loose(name, dir)
}
