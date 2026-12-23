package source

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

// SkillFolder is one skill found in a tree. Folder is relative to the tree
// searched, "" for its root. Files are the files of the folder with content,
// SKILL.md first, their paths relative to it.
type SkillFolder struct {
	Folder   string
	Files    []SkillFile
	Omitted  []OmittedFile
	Warnings []string
}

// SkillFile is one file of a skill.
type SkillFile struct {
	Path       string
	Executable bool
	Data       []byte
}

// OmittedFile is a file of a skill that is not imported.
type OmittedFile struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Part is a component of a plugin that is not imported, with the files or
// folders that hold it.
type Part struct {
	Kind  string   `json:"kind"`
	Names []string `json:"names,omitempty"`
}

// Plugin is what a plugin folder holds.
type Plugin struct {
	Name        string
	Description string
	Skills      []SkillFolder
	LeftOut     []Part
}

// Manifest is the part of a plugin.json that is read.
type Manifest struct {
	Format      Format
	Name        string
	Description string
	Skills      []string
	HasSkills   bool
	Parts       []string
}

// ReadManifest returns the manifest of the plugin whose root is t. want picks
// among several.
func ReadManifest(t Tree, want Format) (Manifest, bool) {
	var found []Manifest
	for _, m := range manifestPaths {
		f, ok := t[m.path]
		if !ok || f.Data == nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(f.Data, &doc) != nil {
			continue
		}
		man := Manifest{Format: m.format, Name: clip(text(doc["name"]), maxPluginName), Description: clip(text(doc["description"]), maxPluginDescription), Parts: declaredParts(doc)}
		if v, ok := doc["skills"]; ok {
			man.HasSkills, man.Skills = true, textList(v)
		}
		if m.format == want {
			return man, true
		}
		found = append(found, man)
	}
	if len(found) == 0 {
		return Manifest{}, false
	}
	return found[0], true
}

// skillsDir is the folder a plugin keeps its skills in unless it says otherwise.
const skillsDir = "skills"

// partLocations are the files and folders that hold components not imported.
var partLocations = []struct {
	kind  string
	names []string
}{
	{"hooks", []string{"hooks", "hooks.json"}},
	{"commands", []string{"commands"}},
	{"agents", []string{"agents"}},
	{"mcpServers", []string{".mcp.json", "mcp.json"}},
	{"lspServers", []string{".lsp.json", "lsp.json"}},
	{"rules", []string{"rules"}},
	{"outputStyles", []string{"output-styles"}},
	{"apps", []string{".app.json"}},
}

// ReadPlugin finds the skills of the plugin whose root is t by the rules of
// its format. atRoot says the root of the plugin is the root of the
// marketplace: an entry that then lists skills has only those.
func ReadPlugin(t Tree, entry Entry, format Format, atRoot bool) Plugin {
	man, hasManifest := ReadManifest(t, format)
	if hasManifest && format == FormatGeneric {
		format = man.Format
	}
	p := Plugin{Name: cmp.Or(entry.Name, man.Name), Description: cmp.Or(entry.Description, man.Description)}

	all := skillDirs(t)
	dirs := pluginDirs(t, all, searchRoots(entry, man, format, atRoot), entry.HasSkills || man.HasSkills)
	p.Skills = collect(t, dirs, all)
	p.LeftOut = leftOut(t, slices.Concat(entry.Parts, man.Parts))
	return p
}

// searchRoots are the folders a plugin's skills are searched in: the ones its entry and manifest list, and
// skills/ unless the list replaces it.
func searchRoots(entry Entry, man Manifest, format Format, atRoot bool) []string {
	var roots []string
	for _, s := range slices.Concat(entry.Skills, man.Skills) {
		if clean, ok := CleanPath(strings.TrimPrefix(s, "./")); ok {
			roots = append(roots, clean)
		}
	}
	hasKey := entry.HasSkills || man.HasSkills
	replaces := format == FormatCursor || format == FormatCodex
	onlyListed := atRoot && entry.HasSkills
	if !onlyListed && (!hasKey || !replaces) {
		roots = append(roots, skillsDir)
	}
	return roots
}

// pluginDirs are the folders of all, the skill folders of t, that belong to a plugin searched in roots. hasKey
// says the plugin lists its skills.
func pluginDirs(t Tree, all, roots []string, hasKey bool) []string {
	var dirs []string
	for _, dir := range all {
		if dir != "" && slices.ContainsFunc(roots, func(root string) bool { return root == "" || dir == root || strings.HasPrefix(dir, root+"/") }) {
			dirs = append(dirs, dir)
		}
	}
	hasSkillsDir := slices.ContainsFunc(slices.Collect(maps.Keys(t)), func(f string) bool { return strings.HasPrefix(f, skillsDir+"/") })
	rootListed := slices.Contains(roots, "") && hasKey
	if slices.Contains(all, "") && (rootListed || (!hasKey && !hasSkillsDir)) {
		dirs = append(dirs, "")
	}
	return dirs
}

// skillDirs returns every folder of t with a SKILL.md, in order. A SKILL.md
// that is a link does not make one.
func skillDirs(t Tree) []string {
	var out []string
	for p, f := range t {
		if path.Base(p) != SkillFileName || f.Omitted == OmittedLink {
			continue
		}
		dir := path.Dir(p)
		if dir == "." {
			dir = ""
		}
		out = append(out, dir)
	}
	slices.Sort(out)
	return out
}

// collect builds the skills of dirs. Each file belongs to the deepest folder
// of all that holds it, so a nested skill's files never reach its parent.
func collect(t Tree, dirs, all []string) []SkillFolder {
	wanted := map[string]*SkillFolder{}
	for _, d := range dirs {
		wanted[d] = &SkillFolder{Folder: d}
	}
	isSkill := map[string]bool{}
	for _, d := range all {
		isSkill[d] = true
	}
	for _, p := range slices.Sorted(maps.Keys(t)) {
		owner, ok := deepest(p, isSkill)
		s := wanted[owner]
		if !ok || s == nil {
			continue
		}
		rel := strings.TrimPrefix(p, owner+"/")
		if owner == "" {
			rel = p
			// The manifests and other components of a plugin that is one skill
			// are not files of the skill.
			if isManifest(p) || isPart(p) {
				continue
			}
		}
		f := t[p]
		if f.Omitted != "" {
			s.Omitted = append(s.Omitted, OmittedFile{Path: rel, Reason: f.Omitted})
			continue
		}
		sf := SkillFile{Path: rel, Executable: f.Executable, Data: f.Data}
		if rel == SkillFileName {
			s.Files = append([]SkillFile{sf}, s.Files...)
		} else {
			s.Files = append(s.Files, sf)
		}
	}
	out := make([]SkillFolder, 0, len(wanted))
	for _, d := range slices.Sorted(maps.Keys(wanted)) {
		s := wanted[d]
		s.Warnings = warnings(s.Files)
		out = append(out, *s)
	}
	return out
}

func deepest(p string, isSkill map[string]bool) (string, bool) {
	for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
		if isSkill[dir] {
			return dir, true
		}
	}
	return "", isSkill[""]
}

func isPart(p string) bool {
	first, _, _ := strings.Cut(p, "/")
	return slices.ContainsFunc(partLocations, func(l struct {
		kind  string
		names []string
	}) bool {
		return slices.Contains(l.names, first)
	})
}

// maxPartNames bounds the names listed for one component.
const maxPartNames = 20

func leftOut(t Tree, declared []string) []Part {
	var out []Part
	paths := slices.Sorted(maps.Keys(t))
	for _, l := range partLocations {
		var names []string
		for _, p := range paths {
			first, rest, nested := strings.Cut(p, "/")
			if !slices.Contains(l.names, first) {
				continue
			}
			name := first
			if nested && rest != "" {
				second, _, _ := strings.Cut(rest, "/")
				name = first + "/" + second
			}
			if !slices.Contains(names, name) && len(names) < maxPartNames {
				names = append(names, name)
			}
		}
		if len(names) > 0 || slices.Contains(declared, l.kind) {
			out = append(out, Part{Kind: l.kind, Names: names})
		}
	}
	return out
}

// Identity is the folder path without a leading skills root: a top-level
// skills/ or a top-level dot-folder followed by skills/ (.agents/skills/). It
// is empty for a folder not under such a root, which is never a copy of
// another skill.
func Identity(dir string) string {
	parts := strings.Split(dir, "/")
	switch {
	case len(parts) > 1 && parts[0] == skillsDir:
		return strings.Join(parts[1:], "/")
	case len(parts) > 2 && strings.HasPrefix(parts[0], ".") && parts[1] == skillsDir:
		return strings.Join(parts[2:], "/")
	}
	return ""
}

// FindSkills returns every skill of a tree that is not a plugin. A skill kept
// in several folders for several tools is returned once. A SKILL.md at the
// root counts when it is the only one.
func FindSkills(t Tree) []SkillFolder {
	all := skillDirs(t)
	var dirs []string
	seen := map[string]bool{}
	for _, d := range all {
		if d == "" && len(all) > 1 {
			continue
		}
		if id := Identity(d); id != "" {
			if seen[id] {
				continue
			}
			seen[id] = true
		}
		dirs = append(dirs, d)
	}
	return collect(t, dirs, all)
}

var (
	rootVariable = regexp.MustCompile(`(CLAUDE|CURSOR|CODEX|COPILOT)_PLUGIN_ROOT|\$\{?PLUGIN_ROOT\b`)
	relativeUp   = regexp.MustCompile("(?:^|[\\s(\"'`=\\[<])((?:\\./)?(?:\\.\\./)+[A-Za-z0-9_.\\-/]*)")
)

// maxWarnings bounds the warnings of one skill.
const maxWarnings = 10

// warnings names the references of a skill's files to anything outside its folder.
func warnings(files []SkillFile) []string {
	var out []string
	add := func(w string) {
		if len(out) < maxWarnings && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	for _, f := range files {
		if rootVariable.Match(f.Data) {
			add(fmt.Sprintf("%s refers to the plugin's root folder", f.Path))
		}
		for _, m := range relativeUp.FindAllSubmatch(f.Data, maxWarnings) {
			ref := string(m[1])
			if _, inside := CleanPath(path.Join(path.Dir(f.Path), ref)); !inside {
				add(fmt.Sprintf("%s refers to %s, outside the skill's folder", f.Path, clip(ref, 80)))
			}
		}
	}
	return out
}
