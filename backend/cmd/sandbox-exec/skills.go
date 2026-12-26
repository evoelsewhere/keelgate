package main

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"sigs.k8s.io/yaml"
)

const (
	// maxSkillsPerCommand bounds the SKILL.md files one command reads. The rest are read after the next command.
	maxSkillsPerCommand = 50
	// maxSkillFileBytes bounds the read of one SKILL.md. The frontmatter is at the top.
	maxSkillFileBytes = 64 << 10
	// maxOutputForAnnouncement is the output size past which the announcement waits for the next command.
	// Claude Code moves larger output to a file and shows only its start.
	maxOutputForAnnouncement = 16 << 10
	// maxAnnouncementBytes bounds one announcement, so a held one stays well inside the next command's start.
	maxAnnouncementBytes = 8 << 10
	// trailerReserve is the room kept for the "and N more skills" line.
	trailerReserve = 64
)

// skillAnnouncer tells the agent about repository skills, each SKILL.md path once per process. A file that another
// checkout holds in the same place with the same content, as a worktree does, is not listed again.
type skillAnnouncer struct {
	dir string
	// home is the sandbox's home, which may hold checkouts too.
	home      string
	mu        sync.Mutex
	announced map[string]bool
	// listed is where a file was listed, by its place in the repository and its content.
	listed map[partContent]repositoryPart
	// held is an announcement that waits for the start of the next command's output.
	held string
}

// sendHeld sends the held announcement, if any, before a command's output.
// It keeps the announcement held when the send fails.
func (a *skillAnnouncer) sendHeld(send func(string) error) error {
	if a == nil {
		return nil
	}
	// The send runs outside the lock, so a stalled stream does not block other commands.
	a.mu.Lock()
	held := a.held
	a.held = ""
	a.mu.Unlock()
	if held == "" {
		return nil
	}
	if err := send(strings.TrimPrefix(held, "\n") + "\n"); err != nil {
		a.mu.Lock()
		a.held = held + a.held
		a.mu.Unlock()
		return err
	}
	return nil
}

// newSkillAnnouncer returns nil without a workspace, or for a run that must not
// use what its repositories bring, which announces nothing.
func newSkillAnnouncer(workspace string) *skillAnnouncer {
	if workspace == "" || os.Getenv(repositoryContentEnv) == "off" {
		return nil
	}
	return &skillAnnouncer{dir: filepath.Join(workspace, runfs.SandboxDir), home: cmp.Or(os.Getenv(runfs.HomeVariable), runfs.LocalDir(workspace)), announced: map[string]bool{}}
}

// announce returns the skills not announced yet, as text to append to a command's output of
// the given size. After a larger output it holds them for the next command and returns "".
func (a *skillAnnouncer) announce(output int) string {
	if a == nil {
		return ""
	}
	parts := a.repositoryParts()

	a.mu.Lock()
	defer a.mu.Unlock()
	hold := output > maxOutputForAnnouncement
	// Held text shares the budget, so held text stays within maxAnnouncementBytes.
	budget := maxAnnouncementBytes - trailerReserve
	if hold {
		budget -= len(a.held)
	}
	// Only a line longer than the whole budget is written past it, so nothing waits forever.
	forceFirst := !hold || a.held == ""
	var b strings.Builder
	header, read, more := "", 0, []repositoryPart(nil)
	var same sameParts
	for i, part := range parts {
		if a.announced[part.key()] {
			continue
		}
		if read == maxSkillsPerCommand {
			break
		}
		read++
		content := contentOf(part)
		if first := a.listedBefore(part, content); first != nil {
			a.announced[part.key()] = true
			same.count(part, *first)
			continue
		}
		entry, ok := partLine(part)
		if !ok {
			a.announced[part.key()] = true
			continue
		}
		title := part.title()
		if title != header {
			entry = title + entry
		}
		// Past the budget this part and the rest wait for a later command.
		if b.Len()+len(entry) > budget && (b.Len() > 0 || !forceFirst) {
			more = parts[i:]
			break
		}
		header = title
		a.list(part, content)
		b.WriteString(entry)
	}
	if b.Len() > 0 {
		b.WriteString(a.moreLine(more))
	}
	b.WriteString(same.text(budget - b.Len()))
	if hold {
		a.held += b.String()
		return ""
	}
	return b.String()
}

// partContent names a file by its place in its repository and by what it says.
type partContent struct {
	kind partKind
	path string
	sum  [sha256.Size]byte
}

// contentOf returns nil for a part that is no readable file, or too long to compare.
func contentOf(p repositoryPart) *partContent {
	rel, err := filepath.Rel(p.root, p.path)
	if err != nil || p.kind == kindUnused {
		return nil
	}
	data, ok := readRegular(p.path)
	if !ok || len(data) == maxSkillFileBytes {
		return nil
	}
	return &partContent{kind: p.kind, path: rel, sum: sha256.Sum256(data)}
}

// listedBefore returns the part of another checkout that is the same file, while it is still there to be read. The caller
// holds a.mu.
func (a *skillAnnouncer) listedBefore(p repositoryPart, content *partContent) *repositoryPart {
	if content == nil {
		return nil
	}
	first, ok := a.listed[*content]
	if !ok || first.root == p.root {
		return nil
	}
	if now := contentOf(first); now == nil || *now != *content {
		return nil
	}
	return &first
}

// list notes that a part is listed. The caller holds a.mu.
func (a *skillAnnouncer) list(p repositoryPart, content *partContent) {
	a.announced[p.key()] = true
	if content == nil {
		return
	}
	if a.listed == nil {
		a.listed = map[partContent]repositoryPart{}
	}
	a.listed[*content] = p
}

// sameParts counts what a checkout has in common with one that was listed before.
type sameParts []struct {
	repo, first string
	n           int
}

func (s *sameParts) count(p, first repositoryPart) {
	for i := range *s {
		if (*s)[i].repo == p.repo && (*s)[i].first == first.repo {
			(*s)[i].n++
			return
		}
	}
	*s = append(*s, struct {
		repo, first string
		n           int
	}{p.repo, first.repo, 1})
}

// text says in room bytes at most what is not listed again. It is good to know and no more, so a line that does not fit is
// left out.
func (s sameParts) text(room int) string {
	var b strings.Builder
	for _, x := range s {
		line := fmt.Sprintf("\n%s has %d of the files listed for %s, unchanged. They are not listed again.\n", x.repo, x.n, x.first)
		if !strings.ContainsFunc(x.repo+x.first, unicode.IsControl) && b.Len()+len(line) <= room {
			b.WriteString(line)
		}
	}
	return b.String()
}

// partLine is a part's announcement line. It reports false for one that is never announced.
func partLine(p repositoryPart) (string, bool) {
	// A control character in a name, such as a newline, could forge announcement lines.
	if strings.ContainsFunc(p.path+p.repo, unicode.IsControl) {
		return "", false
	}
	switch p.kind {
	case kindSkill:
		return skillLine(p.path)
	case kindUnused:
		return p.repo + " also has hooks, settings or MCP server files. They are not used.\n", true
	}
	name := filepath.Base(p.path)
	description := ""
	if p.kind != kindInstruction {
		name = strings.TrimSuffix(strings.TrimSuffix(name, filepath.Ext(name)), ".prompt")
		_, description, _ = readSkillFrontmatter(p.path)
	}
	if description != "" {
		return fmt.Sprintf("- %s: %s (file: %s)\n", name, description, p.path), true
	}
	return fmt.Sprintf("- %s (file: %s)\n", name, p.path), true
}

// skillLine is a skill's announcement line. It reports false for a skill that is never announced.
func skillLine(path string) (string, bool) {
	// A control character in the path, such as a newline in a folder name, could forge announcement lines.
	if strings.ContainsFunc(path, unicode.IsControl) {
		return "", false
	}
	name, description, ok := readSkillFrontmatter(path)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("- %s: %s (file: %s)\n", name, description, path), true
}

// moreLine says how many parts wait for the next command, "" for none. The caller holds a.mu.
func (a *skillAnnouncer) moreLine(parts []repositoryPart) string {
	n, word := a.unannounced(parts)
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("- and %d more %s, listed after the next command\n", n, word)
}

// unannounced counts the parts not announced yet, and says what they are. The caller holds a.mu.
func (a *skillAnnouncer) unannounced(parts []repositoryPart) (int, string) {
	n, word := 0, "skills"
	for _, p := range parts {
		if !a.announced[p.key()] {
			n++
			if p.kind != kindSkill {
				word = "items"
			}
		}
	}
	return n, word
}

// readSkillFrontmatter reads name and description from a SKILL.md's YAML frontmatter.
// It reports false for a file without both.
func readSkillFrontmatter(path string) (name, description string, ok bool) {
	head, ok := readRegular(path)
	if !ok {
		return "", "", false
	}
	block, ok := frontmatterBlock(string(head))
	if !ok {
		return "", "", false
	}
	var fm struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	// Hand-written frontmatter is often not strict YAML, as in "description: Use when: ...".
	// Then the single-line values are used.
	if err := yaml.Unmarshal([]byte(block), &fm); err != nil {
		fm.Name, fm.Description = lineValue(block, "name"), lineValue(block, "description")
	}
	name, description = oneLine(fm.Name), oneLine(fm.Description)
	return name, description, name != "" && description != ""
}

// readRegular reads the start of a file, maxSkillFileBytes at most. It reports false for what is no regular file.
func readRegular(path string) ([]byte, bool) {
	// O_NONBLOCK keeps a FIFO from blocking the open.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	if fi, statErr := f.Stat(); statErr != nil || !fi.Mode().IsRegular() {
		return nil, false
	}
	head, err := io.ReadAll(io.LimitReader(f, maxSkillFileBytes))
	return head, err == nil
}

// frontmatterBlock returns the text between an opening "---" line and the next "---" line.
func frontmatterBlock(s string) (string, bool) {
	lines := strings.Split(strings.TrimPrefix(s, "\ufeff"), "\n")
	if strings.TrimSpace(lines[0]) != "---" {
		return "", false
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return strings.Join(lines[1:i], "\n"), true
		}
	}
	return "", false
}

// lineValue returns the value of an unindented "key: value" line, without surrounding quotes.
// A block scalar's text is on the following lines, so it returns "" for one.
func lineValue(block, key string) string {
	for line := range strings.SplitSeq(block, "\n") {
		if v, ok := strings.CutPrefix(line, key+":"); ok {
			v = strings.TrimSpace(v)
			if strings.HasPrefix(v, "|") || strings.HasPrefix(v, ">") {
				return ""
			}
			if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
				v = v[1 : len(v)-1]
			}
			return v
		}
	}
	return ""
}

// maxSkillFieldRunes bounds an announced name or description, the Agent Skills limit for a description.
const maxSkillFieldRunes = 1024

// oneLine collapses whitespace and control characters to single spaces and bounds the length.
func oneLine(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > maxSkillFieldRunes {
		s = string(r[:maxSkillFieldRunes]) + "..."
	}
	return s
}
