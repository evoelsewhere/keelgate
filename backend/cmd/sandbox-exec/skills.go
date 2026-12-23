package main

import (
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

// skillAnnouncer tells the agent about repository skills, each SKILL.md path once per process.
type skillAnnouncer struct {
	dir string
	// home is the sandbox's home, which may hold checkouts too.
	home      string
	mu        sync.Mutex
	announced map[string]bool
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
	return &skillAnnouncer{dir: filepath.Join(workspace, runfs.SandboxDir), home: runfs.LocalDir(workspace), announced: map[string]bool{}}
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
	for i, part := range parts {
		if a.announced[part.key()] {
			continue
		}
		if read == maxSkillsPerCommand {
			break
		}
		read++
		entry, ok := partLine(part)
		if !ok {
			a.announced[part.key()] = true
			continue
		}
		title := fmt.Sprintf("\n%s found in %s:\n", kindTitles[part.kind], part.repo)
		if part.kind == kindUnused {
			title = "\n"
		}
		if title != header {
			entry = title + entry
		}
		// Past the budget this part and the rest wait for a later command.
		if b.Len()+len(entry) > budget && (b.Len() > 0 || !forceFirst) {
			more = parts[i:]
			break
		}
		header = title
		a.announced[part.key()] = true
		b.WriteString(entry)
	}
	if n, word := a.unannounced(more); n > 0 && b.Len() > 0 {
		fmt.Fprintf(&b, "- and %d more %s, listed after the next command\n", n, word)
	}
	if hold {
		a.held += b.String()
		return ""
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
	// O_NONBLOCK keeps a FIFO from blocking the open, and only a regular file is read.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", "", false
	}
	defer func() { _ = f.Close() }()
	if fi, statErr := f.Stat(); statErr != nil || !fi.Mode().IsRegular() {
		return "", "", false
	}
	head, err := io.ReadAll(io.LimitReader(f, maxSkillFileBytes))
	if err != nil {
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
