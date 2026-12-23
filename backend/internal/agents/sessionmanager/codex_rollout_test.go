package sessionmanager

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
)

// The fixture is what Codex 0.179.0 wrote for one skills.read call of a
// plugin's skill; codex-acp 2.16.2 sent nothing for it.
func TestCodexRollout(t *testing.T) {
	workDir := filepath.Join(t.TempDir(), "run-1")
	skillsDir := runfs.SkillsDir(workDir)
	data, err := os.ReadFile("testdata/acp/codex/skill_read_rollout.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	recorded := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "{SKILLS}", skillsDir)
	sessions := filepath.Join(workDir, ".codex", "sessions", "2026", "12", "23")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sessions, "rollout-2026-12-23T00-00-00-thread-1.jsonl")
	write := func(content string) {
		f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(content); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	skills := acpSkills{plugin: map[string]string{filepath.Join(skillsDir, ".agents/skills/run-plugins/plug/skills/psk"): "plug:psk"}}
	c := &codexRollout{workDir: workDir, thread: "thread-1"}
	if got := c.reads(skills); len(got) != 0 {
		t.Fatalf("without a file = %+v", got)
	}
	// The call and its output can end in different turns, and a line can be half written.
	lines := strings.SplitAfter(recorded, "\n")
	write(lines[0] + lines[1][:20])
	if got := c.reads(skills); len(got) != 0 {
		t.Fatalf("before the output = %+v", got)
	}
	write(lines[1][20:])
	got := c.reads(skills)
	want := SkillLoad{Name: "plug:psk", Harness: "codex", Kind: "manifest_read"}
	if len(got) != 1 || got[0].load != want || got[0].id != "call_1" || got[0].pkg != "e0/run-plugins/plug/skills/psk" {
		t.Fatalf("reads = %+v", got)
	}
	if again := c.reads(skills); len(again) != 0 {
		t.Errorf("read twice: %+v", again)
	}
	// A resumed thread counts what is new only.
	resumed := &codexRollout{workDir: workDir, thread: "thread-1"}
	resumed.skip()
	if got := resumed.reads(skills); len(got) != 0 {
		t.Errorf("after a resume = %+v", got)
	}
	write(recorded)
	if got := resumed.reads(skills); len(got) != 1 {
		t.Errorf("after a resume, a new read = %+v", got)
	}
	// A skill the run does not hold is not counted, and no link leads the read away.
	write(recorded)
	if got := resumed.reads(acpSkills{}); len(got) != 0 {
		t.Errorf("a skill not delivered = %+v", got)
	}
	outside := filepath.Join(t.TempDir(), "thread-2.jsonl")
	if err := os.WriteFile(outside, []byte(recorded), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(sessions, "rollout-thread-2.jsonl")); err != nil {
		t.Fatal(err)
	}
	if got := (&codexRollout{workDir: workDir, thread: "thread-2"}).reads(skills); len(got) != 0 {
		t.Errorf("through a link = %+v", got)
	}
}

// The read is recorded as a finished call, and the reply text stays buffered.
func TestTranslatorSkillRead(t *testing.T) {
	var events []EventType
	tr := newACPTranslator(func(typ EventType, _ any) { events = append(events, typ) }, nil)
	tr.text.WriteString("reply")
	tr.skillRead(skillRead{id: "call_1", load: SkillLoad{Name: "pdf"}})
	if !slices.Equal(events, []EventType{EventTypeToolUse, EventTypeToolResult}) || tr.text.String() != "reply" {
		t.Errorf("events = %v, text %q", events, tr.text.String())
	}
}
