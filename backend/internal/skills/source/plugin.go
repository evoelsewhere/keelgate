package source

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
)

// SkillFolder is one skill found in a tree. Folder is relative to the tree
// searched, "" for its root. Files are the files of the folder with content,
// SKILL.md first, their paths relative to it.
type SkillFolder struct {
	Folder   string
	Files    []SkillFile
	Omitted  []OmittedFile
	Warnings []string
	// RootRefs are the files that refer to the plugin's root folder. Imported
	// without its plugin, the skill does not find what they name.
	RootRefs []string
	// NativeName is "plugin:skill" where the author's tool shows it so.
	NativeName string
	// Options are the keys of the plugin's options that its Markdown uses.
	Options []string
}

// SkillFile is one file of a skill or plugin.
type SkillFile struct {
	Path       string
	Executable bool
	Binary     bool
	Data       []byte
}

// OmittedFile is a file that is not imported.
type OmittedFile struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Part is a component that no harness uses, with the files or folders that
// hold it.
type Part struct {
	Kind  string   `json:"kind"`
	Names []string `json:"names,omitempty"`
}

// Plugin is what a plugin folder holds.
type Plugin struct {
	Name        string
	Description string
	Info
	Format Format
	// ManifestPath and ManifestText are empty for a plugin without a manifest.
	ManifestPath string
	ManifestText string
	// Readme is the path of the plugin's read-me among Files.
	Readme     string
	Skills     []SkillFolder
	Components []Component
	// Files are all files of the plugin, those of its skills included.
	Files   []SkillFile
	Omitted []OmittedFile
	LeftOut []Part
	// Warnings say what is wrong with the plugin as a whole.
	Warnings []string
}

// skillsDir is the folder a plugin keeps its skills in unless it says otherwise.
const skillsDir = "skills"

// partRoots are the files and folders of a plugin that is one skill which are
// not files of that skill.
var partRoots = []string{"hooks", "hooks.json", "commands", "agents", ".mcp.json", "mcp.json", ".lsp.json", "lsp.json", "rules", "output-styles", ".app.json"}

// ReadPlugin reads the plugin whose root is t by the rules of its format.
// atRoot says the root of the plugin is the root of the marketplace: an entry
// that then lists skills has only those.
func ReadPlugin(t Tree, entry Entry, format Format, atRoot bool) Plugin {
	man, hasManifest := ReadManifest(t, format)
	format = pluginFormat(format, man, hasManifest)
	p := describe(entry, man)
	p.Format = format
	if hasManifest && conflicting(entry, man) {
		p.Warnings = append(p.Warnings, "The marketplace entry and plugin.json both declare components, which the author's tool refuses.")
	}

	all := skillDirs(t)
	dirs := pluginDirs(t, all, searchRoots(entry, man, format, atRoot), entry.HasSkills || man.HasSkills)
	known := treePaths(t)
	p.Skills = collect(t, dirs, all, func(p string) bool { return known[p] })
	refs := newOptionRefs(format, p.Options)
	for i := range p.Skills {
		p.Skills[i].Options = refs.of(p.Skills[i].Files)
		if name := path.Base(cmp.Or(p.Skills[i].Folder, p.Name)); format == FormatClaude || format == FormatCodex {
			p.Skills[i].NativeName = p.Name + ":" + name
		}
	}

	onlyListed := atRoot && entry.HasSkills
	components, written, cut := readComponents(t, known, &readerConfig{format: format, name: p.Name, man: man, entry: entry, refs: refs, onlyDeclared: onlyListed})
	p.Components = components
	if cut {
		p.Warnings = append(p.Warnings, fmt.Sprintf("The plugin has more than %d parts. The others are left out.", maxComponents))
	}
	var scope []string
	if onlyListed {
		scope = listedScope(dirs, p.Components)
	}
	p.Files, p.Omitted, p.Readme = pluginFiles(withWritten(t, written), scope)
	p.LeftOut = leftOut(p.Components, slices.Concat(entry.Parts, man.Parts))
	return p
}

// conflicting reports whether an entry that defines its plugin itself and the
// manifest declare components that differ. The same declaration twice, as the
// official language server plugins have it, changes nothing.
func conflicting(entry Entry, man Manifest) bool {
	both := (man.HasSkills || len(man.Declared) > 0) && (entry.HasSkills || len(entry.Declared) > 0)
	same := reflect.DeepEqual(man.Declared, entry.Declared) && slices.Equal(man.Skills, entry.Skills)
	return entry.Strict != nil && !*entry.Strict && both && !same
}

// pluginFormat is the tool the plugin was written for: that of its own
// manifest, else that of the catalog.
func pluginFormat(want Format, man Manifest, hasManifest bool) Format {
	switch {
	case hasManifest && man.Format != FormatGeneric:
		return man.Format
	case want == "":
		return FormatGeneric
	}
	return want
}

// describe takes what the plugin says about itself from the manifest and the entry.
func describe(entry Entry, man Manifest) Plugin {
	info := man.Info
	if entry.Info != nil {
		info = info.or(*entry.Info)
	}
	return Plugin{
		Name: cmp.Or(entry.Name, man.Name), Description: cmp.Or(entry.Description, man.Description),
		Info: info, ManifestPath: man.Path, ManifestText: man.Text,
	}
}

// treePaths are the files and folders of t, and "" for its root.
func treePaths(t Tree) map[string]bool {
	out := map[string]bool{"": true}
	for p := range t {
		for ; p != "." && !out[p]; p = path.Dir(p) {
			out[p] = true
		}
	}
	return out
}

// withWritten adds the generated files.
func withWritten(t Tree, written map[string][]byte) Tree {
	if len(written) == 0 {
		return t
	}
	out := maps.Clone(t)
	for p, data := range written {
		out[p] = File{Size: int64(len(data)), Data: data}
	}
	return out
}

// listedScope is what belongs to a plugin that shares its root with the whole
// marketplace: its skills and the files of its parts.
func listedScope(skillFolders []string, components []Component) []string {
	scope := slices.Clone(skillFolders)
	for _, c := range components {
		for _, file := range []string{c.File, c.SourceFile} {
			if file != "" {
				scope = append(scope, file)
			}
		}
	}
	return scope
}

// pluginFiles returns the files of t, only those below scope and the plugin's
// own documents when scope is set.
func pluginFiles(t Tree, scope []string) (files []SkillFile, omitted []OmittedFile, readme string) {
	for _, p := range slices.Sorted(maps.Keys(t)) {
		isDoc := !strings.Contains(p, "/") && (strings.EqualFold(p, "README.md") || strings.HasPrefix(p, "LICENSE"))
		if packaging(p) || (scope != nil && !isDoc && !isManifest(p) && !below(p, scope)) {
			continue
		}
		if strings.EqualFold(p, "README.md") {
			readme = p
		}
		f := t[p]
		if f.Omitted != "" {
			omitted = append(omitted, OmittedFile{Path: p, Reason: f.Omitted})
			continue
		}
		files = append(files, SkillFile{Path: p, Executable: f.Executable, Binary: f.Binary, Data: f.Data})
	}
	return files, omitted, readme
}

func below(p string, roots []string) bool {
	return slices.ContainsFunc(roots, func(root string) bool { return root == "" || p == root || strings.HasPrefix(p, root+"/") })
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
func collect(t Tree, dirs, all []string, inPlugin func(string) bool) []SkillFolder {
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
		sf := SkillFile{Path: rel, Executable: f.Executable, Binary: f.Binary, Data: f.Data}
		if rel == SkillFileName {
			s.Files = append([]SkillFile{sf}, s.Files...)
		} else {
			s.Files = append(s.Files, sf)
		}
	}
	out := make([]SkillFolder, 0, len(wanted))
	for _, d := range slices.Sorted(maps.Keys(wanted)) {
		s := wanted[d]
		s.Warnings, s.RootRefs = warnings(s.Files, inPlugin)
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
	return slices.Contains(partRoots, first)
}

// maxPartNames bounds the names listed for one component.
const maxPartNames = 20

// unusedKinds are the kinds no harness uses, with the keys that LeftOut names
// them by.
var unusedKinds = []struct{ kind, key string }{
	{skillsclient.KindLSPServer, "lspServers"},
	{skillsclient.KindOutputStyle, "outputStyles"},
	{skillsclient.KindApp, "apps"},
	{skillsclient.KindExtension, "extensions"},
	{skillsclient.KindTheme, "themes"},
	{skillsclient.KindMonitor, "monitors"},
	{skillsclient.KindWorkflow, "workflows"},
	{skillsclient.KindBin, "bin"},
	{skillsclient.KindChannel, "channels"},
	{skillsclient.KindEval, "evals"},
	{skillsclient.KindMod, "mods"},
	{skillsclient.KindOther, "other"},
}

func leftOut(components []Component, declared []string) []Part {
	var out []Part
	for _, u := range unusedKinds {
		var names []string
		found := false
		for _, c := range components {
			if c.Kind != u.kind {
				continue
			}
			found = true
			name := c.File
			if parts := strings.Split(name, "/"); len(parts) > 2 {
				name = parts[0] + "/" + parts[1]
			}
			if name != "" && !isManifest(name) && !slices.Contains(names, name) && len(names) < maxPartNames {
				names = append(names, name)
			}
		}
		if found || slices.Contains(declared, u.key) {
			out = append(out, Part{Kind: u.key, Names: names})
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
	return collect(t, dirs, all, nil)
}

var (
	rootVariable = regexp.MustCompile(`(?:(?:CLAUDE|CURSOR|CODEX|COPILOT)_PLUGIN_ROOT|\$\{?PLUGIN_ROOT\b)(?::-[^}\n]*)?\}?["']?(/[A-Za-z0-9_.\-/]*)?`)
	relativeUp   = regexp.MustCompile("(?:^|[\\s(\"'`=\\[<])((?:\\./)?(?:\\.\\./)+[A-Za-z0-9_.\\-/]*)")
)

// maxWarnings bounds the warnings of one skill.
const maxWarnings = 10

// warnings names the references of a skill's files to anything outside its
// folder. inPlugin says what the plugin holds, nil outside a plugin: a
// reference to a file of the plugin's root that it holds is then no warning.
// rootRefs are the files that refer to the root at all.
func warnings(files []SkillFile, inPlugin func(string) bool) (out, rootRefs []string) {
	add := func(w string) {
		if len(out) < maxWarnings && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	for _, f := range files {
		if f.Binary {
			continue
		}
		roots := rootVariable.FindAllSubmatch(f.Data, -1)
		if len(roots) > 0 {
			rootRefs = append(rootRefs, f.Path)
		}
		for _, m := range roots {
			if inPlugin == nil || !inPlugin(strings.Trim(string(m[1]), "/.")) {
				add(fmt.Sprintf("%s refers to the plugin's root folder", f.Path))
			}
		}
		for _, m := range relativeUp.FindAllSubmatch(f.Data, maxWarnings) {
			ref := string(m[1])
			if _, inside := CleanPath(path.Join(path.Dir(f.Path), ref)); !inside {
				add(fmt.Sprintf("%s refers to %s, outside the skill's folder", f.Path, clip(ref, 80)))
			}
		}
	}
	return out, rootRefs
}
