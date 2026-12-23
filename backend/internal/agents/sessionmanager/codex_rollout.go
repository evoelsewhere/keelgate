package sessionmanager

// Codex 0.179 reads a skill with its own skills.read tool, which codex-acp does
// not report. The thread's session file under CODEX_HOME does, so it is read at
// the end of each turn. The agent can write that file: it could count a read
// that did not happen, only of a skill the run holds, as it can by printing one.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

const (
	codexSessionsDir = ".codex/sessions"
	// maxRolloutRead bounds what one turn's end reads. The rest follows at the next.
	maxRolloutRead = 16 << 20
	// maxRolloutEntries bounds the search for the thread's file.
	maxRolloutEntries = 5000
	// maxPendingReads bounds the calls waiting for their output.
	maxPendingReads = 100
	codexSkillsTool = "skills.read"
)

// codexRollout follows the session file of one Codex thread.
type codexRollout struct {
	workDir, thread string
	file            string
	offset          int64
	// pending holds the package of each skills.read call without an output yet.
	pending map[string]string
}

// skillRead is a read of a delivered skill that only the session file shows.
type skillRead struct {
	id, pkg, resource string
	load              SkillLoad
}

// open is the thread's file below the workspace, through a root that no link leaves.
func (c *codexRollout) open() (*os.File, bool) {
	root, err := os.OpenRoot(c.workDir)
	if err != nil {
		return nil, false
	}
	defer func() { _ = root.Close() }()
	if c.file == "" && c.thread != "" {
		seen := 0
		_ = fs.WalkDir(root.FS(), codexSessionsDir, func(p string, d fs.DirEntry, err error) error {
			if seen++; err != nil || seen > maxRolloutEntries {
				return fs.SkipAll
			}
			if d.Type().IsRegular() && strings.HasSuffix(path.Base(p), c.thread+".jsonl") {
				c.file = p
				return fs.SkipAll
			}
			return nil
		})
	}
	if c.file == "" {
		return nil, false
	}
	// Without O_NONBLOCK a FIFO in the file's place would block the turn's end.
	f, err := root.OpenFile(c.file, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false
	}
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, false
	}
	return f, true
}

// skip passes over what a resumed thread recorded before this process.
func (c *codexRollout) skip() {
	f, ok := c.open()
	if !ok {
		return
	}
	defer func() { _ = f.Close() }()
	if fi, err := f.Stat(); err == nil {
		c.offset = fi.Size()
	}
}

// rolloutLine is the part of a session file's line that a skill read has.
type rolloutLine struct {
	Type    string `json:"type"`
	Payload struct {
		Type      string          `json:"type"`
		Namespace string          `json:"namespace"`
		Name      string          `json:"name"`
		CallID    string          `json:"call_id"`
		Arguments string          `json:"arguments"`
		Output    json.RawMessage `json:"output"`
	} `json:"payload"`
}

// reads returns the delivered skills read since the last call.
func (c *codexRollout) reads(skills acpSkills) []skillRead {
	f, ok := c.open()
	if !ok {
		return nil
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Seek(c.offset, io.SeekStart); err != nil {
		return nil
	}
	var out []skillRead
	r := bufio.NewReader(io.LimitReader(f, maxRolloutRead))
	for {
		line, err := r.ReadBytes('\n')
		// A line without its end is still being written.
		if err != nil {
			// One longer than a read takes would be read again for ever.
			if len(line) >= maxRolloutRead {
				c.offset += int64(len(line))
			}
			return out
		}
		c.offset += int64(len(line))
		if read, ok := c.line(line, skills); ok {
			out = append(out, read)
		}
	}
}

// line takes one line of the session file. A call is kept until its output,
// which names the file that was read and the folder of its skill.
func (c *codexRollout) line(line []byte, skills acpSkills) (skillRead, bool) {
	var l rolloutLine
	if !bytes.Contains(line, []byte(`"call_id"`)) || json.Unmarshal(line, &l) != nil || l.Type != "response_item" {
		return skillRead{}, false
	}
	p := l.Payload
	switch p.Type {
	case "function_call":
		if p.Namespace == "skills" && p.Name == "read" {
			c.wait(p.CallID, p.Arguments)
		}
	case "function_call_output":
		pkg, ok := c.pending[p.CallID]
		if !ok {
			return skillRead{}, false
		}
		delete(c.pending, p.CallID)
		return deliveredRead(p.CallID, pkg, p.Output, skills)
	}
	return skillRead{}, false
}

// wait keeps a call of skills.read until its output.
func (c *codexRollout) wait(id, arguments string) {
	var args struct {
		Package string `json:"package"`
	}
	if len(c.pending) >= maxPendingReads || json.Unmarshal([]byte(arguments), &args) != nil {
		return
	}
	if c.pending == nil {
		c.pending = map[string]string{}
	}
	c.pending[id] = args.Package
}

// deliveredRead is the read that a skills.read output shows, when it is of the
// SKILL.md of a skill the run holds. A failed read answers with plain text.
func deliveredRead(id, pkg string, raw json.RawMessage, skills acpSkills) (skillRead, bool) {
	var text string
	var output struct {
		Resource  string `json:"resource"`
		SkillRoot string `json:"skill_root"`
	}
	if json.Unmarshal(raw, &text) != nil || json.Unmarshal([]byte(text), &output) != nil || path.Base(output.Resource) != skillFile {
		return skillRead{}, false
	}
	name := skills.loadName(output.SkillRoot)
	if name == "" {
		return skillRead{}, false
	}
	return skillRead{
		id: id, pkg: pkg, resource: output.Resource,
		load: SkillLoad{Name: name, Harness: harnesses.Codex, Kind: harnesses.SkillLoadManifestRead},
	}, true
}
