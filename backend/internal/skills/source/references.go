package source

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// The states of a reference of a skill to a file.
const (
	ReferenceOK      = "ok"
	ReferenceMissing = "missing"
	ReferenceOutside = "outside"
)

// Reference is a file that a Markdown file of a skill names.
type Reference struct {
	// Path is relative to the skill's folder when Status is ok, else as written.
	Path   string `json:"path"`
	From   string `json:"from"`
	Line   int    `json:"line"`
	Status string `json:"status"`
}

// maxReferences bounds the references of one skill.
const maxReferences = 200

// resourceDirs are the folders a skill keeps its files in by convention.
var resourceDirs = []string{"references", "reference", "scripts", "assets", "templates", "examples", "resources"}

var (
	markdownLink = regexp.MustCompile(`\]\(\s*<?([^()<>\s]+)>?(?:\s+"[^"]*")?\s*\)`)
	codeSpan     = regexp.MustCompile("`([^`]+)`")
	// pathWord is a relative path in running text or in a command.
	pathWord   = regexp.MustCompile(`^[("'\[]*((?:\.{1,2}/)*[A-Za-z0-9_.\-]+(?:/[A-Za-z0-9_.\-]+)*\.[A-Za-z0-9]{1,8})(?:[)\]"',;:!?]*\.?|#[^\s]*)$`)
	fileName   = regexp.MustCompile(`\.(md|mdc|txt|py|sh|bash|js|mjs|cjs|ts|tsx|jsx|json|jsonc|yaml|yml|toml|xml|xsd|html|css|csv|tsv|sql|rb|go|rs|java|kt|cs|cpp|c|h|ps1|psm1|bat|j2|tmpl|svg|png|jpg|jpeg|gif|webp|pdf|docx|xlsx|pptx|ipynb|ini|cfg|conf|env|proto|tf|bicep|ttf|otf|woff2?|zip)$`)
	skillDir   = regexp.MustCompile(`\$\{?(?:CLAUDE_SKILL_DIR|SKILL_DIR|SKILL_ROOT|skill_dir)\}?/|<(?:skill[-_ ]?dir(?:ectory)?|skill[-_ ]?root|skill[-_ ]?path)>/`)
	stand      = regexp.MustCompile(`(?i)(^|[/_\-.])(path/to|your|my|example|sample|foo|bar|baz|xxx+|yyyy|nnn+|filename)([/_\-.]|$)`)
	outputTalk = regexp.MustCompile(`(?i)\b(creat\w*|sav\w+|writ\w+|generat\w*|output\w*|produc\w+|export\w*|add(s|ed|ing)? (a|an|the)|e\.g\.|for example|examples?\*{0,2}:|such as|your (project|repo\w*)|the (user|project)'s|in the (project|repository|repo|workspace))`)
	fence      = regexp.MustCompile("^\\s*(```+|~~~+)")
)

// candidate is one path a line names. A link is a clear reference; a path in
// text or code counts only when it cannot well be a file of the user's work.
type candidate struct {
	path string
	link bool
}

func candidates(line string) []candidate {
	var out []candidate
	line = skillDir.ReplaceAllString(line, "")
	// A link written inside code is an example.
	prose := codeSpan.ReplaceAllString(line, " ")
	for _, m := range markdownLink.FindAllStringSubmatch(prose, -1) {
		out = append(out, candidate{m[1], true})
	}
	segments := []string{markdownLink.ReplaceAllString(prose, "] ")}
	for _, m := range codeSpan.FindAllStringSubmatch(line, -1) {
		if !strings.Contains(m[1], "](") {
			segments = append(segments, m[1])
		}
	}
	for _, segment := range segments {
		for _, word := range strings.Fields(segment) {
			if m := pathWord.FindStringSubmatch(word); m != nil {
				out = append(out, candidate{m[1], false})
			}
		}
	}
	return out
}

type skillPaths struct {
	files, dirs map[string]bool
}

func pathsOf(files []SkillFile) skillPaths {
	s := skillPaths{files: map[string]bool{}, dirs: map[string]bool{}}
	for _, f := range files {
		s.files[f.Path] = true
		for d := path.Dir(f.Path); d != "."; d = path.Dir(d) {
			s.dirs[d] = true
		}
	}
	return s
}

// relativePath is the path a candidate writes, "" for an address, a pattern, a
// placeholder or a word that names no file.
func relativePath(written string) string {
	raw, _, _ := strings.Cut(written, "#")
	raw, _, _ = strings.Cut(raw, "?")
	if raw == "" || strings.Contains(raw, ":") || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "~") ||
		strings.ContainsAny(raw, "<>{}*$|\\…[]") || !fileName.MatchString(raw) {
		return ""
	}
	return raw
}

// resolve reads a candidate as a path from the file's folder, else from the
// skill's, and says whether it counts as a reference at all.
func (s skillPaths) resolve(c candidate, from, line string) (Reference, bool) {
	raw := relativePath(c.path)
	if raw == "" {
		return Reference{}, false
	}
	near := path.Join(path.Dir(from), raw)
	for _, p := range []string{near, path.Clean(raw)} {
		if s.files[p] {
			return Reference{Path: p, Status: ReferenceOK}, true
		}
	}
	written := strings.TrimPrefix(raw, "./")
	if stand.MatchString(written) || (!c.link && outputTalk.MatchString(line)) {
		return Reference{}, false
	}
	if near == ".." || strings.HasPrefix(near, "../") {
		return Reference{Path: written, Status: ReferenceOutside}, c.link || strings.HasPrefix(written, "../")
	}
	first, _, nested := strings.Cut(strings.TrimPrefix(written, "../"), "/")
	// In text, a missing path is one of the skill's only below a folder the
	// skill has, or below references/, which no project has by convention.
	ofSkill := nested && slices.Contains(resourceDirs, first) && (first == "references" || s.dirs[first])
	return Reference{Path: written, Status: ReferenceMissing}, c.link || ofSkill
}

// proseLines returns the lines of a Markdown file, those of code blocks empty.
func proseLines(data []byte) []string {
	lines := strings.Split(string(data), "\n")
	open := ""
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, "\r")
		m := fence.FindStringSubmatch(line)
		switch {
		case m != nil && open == "":
			open, lines[i] = m[1], ""
		case m != nil && strings.HasPrefix(m[1], open):
			open, lines[i] = "", ""
		case open != "":
			lines[i] = ""
		}
	}
	return lines
}

// References returns the files that the Markdown files of a skill name, and
// whether the skill holds them. It leaves out what may well be meant for the
// user's own project: code blocks, web addresses, patterns and placeholders.
func References(files []SkillFile) []Reference {
	s := pathsOf(files)
	var out []Reference
	seen := map[string]bool{}
	for _, f := range files {
		if f.Binary || !strings.HasSuffix(strings.ToLower(f.Path), ".md") {
			continue
		}
		for i, line := range proseLines(f.Data) {
			for _, c := range candidates(line) {
				ref, ok := s.resolve(c, f.Path, line)
				key := f.Path + "\x00" + ref.Path
				if !ok || seen[key] || ref.Path == f.Path || len(out) >= maxReferences {
					continue
				}
				seen[key] = true
				ref.From, ref.Line = f.Path, i+1
				out = append(out, ref)
			}
		}
	}
	return out
}
