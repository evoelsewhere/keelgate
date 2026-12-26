package main

// What a checkout says to agents, wherever a tool keeps it.
// Each part is
// announced by one line. Hooks, settings and MCP server files are only said to
// exist. Nothing is read through a link that leaves the repository.

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// repositoryContentEnv switches the announcements off for a run.
const repositoryContentEnv = "KEELGATE_REPOSITORY_CONTENT"

const (
	// maxPackageDepth is how far below a repository's root its packages are looked at.
	maxPackageDepth = 4
	// maxRepositoryDirs bounds the folders of one repository that are walked.
	maxRepositoryDirs = 2000
	// maxFolderFiles bounds the files taken from one folder of a tool.
	maxFolderFiles = 200
)

type partKind int

const (
	kindSkill partKind = iota
	kindCommand
	kindAgent
	kindRule
	kindInstruction
	kindUnused
)

var kindTitles = map[partKind]string{
	kindSkill: "Skills", kindCommand: "Commands", kindAgent: "Agents", kindRule: "Rules", kindInstruction: "Instruction files",
}

// repositoryPart is one thing to announce. path is what the announcement names
// and keys it by.
type repositoryPart struct {
	repo string
	kind partKind
	path string
	// root is the folder of the checkout.
	root string
}

// toolFolders are the folders the tools keep a kind in, and the files of it.
var toolFolders = []struct {
	kind     partKind
	dir      string
	suffixes []string
}{
	{kindCommand, ".claude/commands", []string{".md"}},
	{kindCommand, ".cursor/commands", []string{".md"}},
	{kindCommand, ".opencode/command", []string{".md"}},
	{kindCommand, ".opencode/commands", []string{".md"}},
	{kindCommand, ".github/prompts", []string{".md"}},
	{kindAgent, ".claude/agents", []string{".md"}},
	{kindAgent, ".codex/agents", []string{".md", ".toml"}},
	{kindAgent, ".cursor/agents", []string{".md"}},
	{kindAgent, ".github/agents", []string{".md"}},
	{kindAgent, ".opencode/agent", []string{".md"}},
	{kindAgent, ".opencode/agents", []string{".md"}},
	{kindRule, ".claude/rules", []string{".md"}},
	{kindRule, ".cursor/rules", []string{".md", ".mdc"}},
	{kindRule, ".github/instructions", []string{".md"}},
}

var skillFolders = []string{
	".claude/skills", ".agents/skills", ".codex/skills", ".cursor/skills", ".github/skills", ".opencode/skill", ".opencode/skills",
}

var instructionFiles = []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md", ".github/copilot-instructions.md"}

// unusedPaths name programs and settings of a repository, which are never used.
var unusedPaths = []string{
	".claude/settings.json", ".claude/settings.local.json", ".claude/hooks", ".mcp.json", ".cursor/mcp.json",
	".cursor/hooks.json", ".github/hooks", ".codex/config.toml", "opencode.json", "hooks/hooks.json",
}

// repositories are the checkouts of the run: the folders of the sandbox folder,
// and the checkouts in the sandbox's home, where a setup script may put them.
func (a *skillAnnouncer) repositories() []string {
	var out []string
	for _, base := range []string{a.dir, a.home} {
		if base == "" {
			continue
		}
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			dir := filepath.Join(base, e.Name())
			if !e.IsDir() {
				continue
			}
			// The home also holds caches and installed tools.
			if base == a.home {
				if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil || strings.HasPrefix(e.Name(), ".") {
					continue
				}
			}
			out = append(out, dir)
		}
	}
	return out
}

// repositoryParts lists what the checkouts hold, by repository, kind and path.
func (a *skillAnnouncer) repositoryParts() []repositoryPart {
	var out []repositoryPart
	for _, repo := range a.repositories() {
		out = append(out, repositoryParts(repo)...)
	}
	return out
}

// scan collects the parts of one repository.
type scan struct {
	repo, root, real string
	seen             map[string]bool
	parts            []repositoryPart
	// walked counts the folders looked at, and unused says that one holds a
	// program or settings.
	walked int
	unused bool
}

// inside reports a path whose target is in the repository, and its file info.
func (s *scan) inside(path string) (string, fs.FileInfo, bool) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != s.real && !strings.HasPrefix(real, s.real+string(filepath.Separator)) {
		return "", nil, false
	}
	fi, err := os.Stat(real)
	return real, fi, err == nil
}

// add takes the file at path once, however many folders lead to it.
func (s *scan) add(kind partKind, path string) {
	real, fi, ok := s.inside(path)
	if !ok || !fi.Mode().IsRegular() || s.seen[real] {
		return
	}
	s.seen[real] = true
	s.parts = append(s.parts, repositoryPart{repo: s.repo, kind: kind, path: path, root: s.root})
}

// entries are the names in the folder at dir, when it lies in the repository.
func (s *scan) entries(dir string) []fs.DirEntry {
	if _, fi, ok := s.inside(dir); !ok || !fi.IsDir() {
		return nil
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	entries, _ := f.ReadDir(maxFolderFiles)
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries
}

// files takes the files of a tool's folder and of the folders right below it.
func (s *scan) files(kind partKind, dir string, suffixes []string, below bool) {
	for _, e := range s.entries(dir) {
		path := filepath.Join(dir, e.Name())
		if e.IsDir() {
			if below {
				s.files(kind, path, suffixes, false)
			}
			continue
		}
		if slices.Contains(suffixes, filepath.Ext(e.Name())) {
			s.add(kind, path)
		}
	}
}

// folder takes what one package folder holds. names are its entries: this runs
// after every command, so only what is there is looked into.
func (s *scan) folder(dir string, names map[string]bool) {
	has := func(rel string) bool {
		first, _, _ := strings.Cut(rel, "/")
		return names[first]
	}
	for _, skills := range skillFolders {
		if !has(skills) {
			continue
		}
		base := filepath.Join(dir, filepath.FromSlash(skills))
		for _, e := range s.entries(base) {
			s.add(kindSkill, filepath.Join(base, e.Name(), "SKILL.md"))
		}
	}
	for _, f := range toolFolders {
		if has(f.dir) {
			s.files(f.kind, filepath.Join(dir, filepath.FromSlash(f.dir)), f.suffixes, true)
		}
	}
	for _, name := range instructionFiles {
		if has(name) {
			s.add(kindInstruction, filepath.Join(dir, filepath.FromSlash(name)))
		}
	}
	for _, name := range unusedPaths {
		if !has(name) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(name))); err == nil {
			s.unused = true
		}
	}
}

// walk takes what the folder at dir and its packages hold. It never follows a
// link, and a tool's own folder is read from the package that holds it.
func (s *scan) walk(dir string, depth int) {
	if s.walked++; s.walked > maxRepositoryDirs {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	names := make(map[string]bool, len(entries))
	for _, e := range entries {
		names[e.Name()] = true
	}
	s.folder(dir, names)
	if depth >= maxPackageDepth {
		return
	}
	for _, e := range entries {
		if name := e.Name(); e.IsDir() && !strings.HasPrefix(name, ".") && name != "node_modules" && name != "vendor" {
			s.walk(filepath.Join(dir, name), depth+1)
		}
	}
}

func repositoryParts(repo string) []repositoryPart {
	real, err := filepath.EvalSymlinks(repo)
	if err != nil {
		return nil
	}
	s := &scan{repo: filepath.Base(repo), root: repo, real: real, seen: map[string]bool{}}
	s.walk(repo, 0)
	slices.SortStableFunc(s.parts, func(a, b repositoryPart) int {
		if a.kind != b.kind {
			return int(a.kind - b.kind)
		}
		return strings.Compare(a.path, b.path)
	})
	if s.unused {
		s.parts = append(s.parts, repositoryPart{repo: s.repo, kind: kindUnused, path: repo, root: repo})
	}
	return s.parts
}

// title is the line above the parts of one kind in one repository.
func (p repositoryPart) title() string {
	if p.kind == kindUnused {
		return "\n"
	}
	return fmt.Sprintf("\n%s found in %s:\n", kindTitles[p.kind], p.repo)
}

// key is what a part is announced once by.
func (p repositoryPart) key() string {
	if p.kind == kindUnused {
		return "unused\x00" + p.path
	}
	return p.path
}
