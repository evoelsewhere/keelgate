package source

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// A path that is a file and a folder cannot be written to a run.
func TestUpload_FileThatIsAFolder(t *testing.T) {
	if _, err := ReadZip(zipFile(t, zipEntry{name: "a/x", content: "1"}, zipEntry{name: "a/X/y.md", content: "2"}), rules, DefaultUploadLimits); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("zip = %v", err)
	}
	if _, err := ReadFiles([]UploadedFile{{Name: "x/y.md"}, {Name: "x"}}, rules, DefaultUploadLimits); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("folder = %v", err)
	}
	if _, err := ReadFiles([]UploadedFile{{Name: "x/y.md"}, {Name: "x/z\n.md"}}, rules, DefaultUploadLimits); !errors.Is(err, ErrUnsafeArchive) {
		t.Errorf("control character = %v", err)
	}
}

// Half a command does something else, so one that is too long is not cut.
func TestReadPlugin_LongArguments(t *testing.T) {
	many := strings.TrimSuffix(strings.Repeat(`"a",`, maxListed+1), ",")
	long := strings.Repeat("a", maxCommandBytes+1)
	p := ReadPlugin(fullTree(map[string]string{
		".mcp.json": `{"mcpServers":{"many":{"command":"x","args":[` + many + `]}}}`,
		"hooks/hooks.json": `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"x","args":[` + many + `]}]}],
			"PreToolUse":[{"hooks":[{"type":"command","command":"x","args":["` + long + `"]}]}],
			"PostToolUse":[{"hooks":[{"type":"command","command":"sh","args":["-c","` + strings.Repeat("b", 3000) + `"]}]}]}}`,
	}), Entry{Name: "p"}, FormatClaude, false)
	for _, id := range []string{"mcp_server:many", "hook:Stop-1", "hook:PreToolUse-1"} {
		if c := find(t, p, id); c.Problem == "" {
			t.Errorf("%s was cut and has no problem", id)
		}
	}
	if c := find(t, p, "hook:PostToolUse-1"); c.Problem != "" || len(c.Hook.Args[1]) != 3000 {
		t.Errorf("an argument of 3000 characters = %q, %d", c.Problem, len(c.Hook.Args[1]))
	}
}

// A plugin of many small files, or with many references, costs seconds at most.
func TestReadPlugin_ManyFiles(t *testing.T) {
	files := map[string]string{"skills/s/SKILL.md": strings.Repeat("$PLUGIN_ROOT/no ", 60_000)}
	for i := range 30_000 {
		files[fmt.Sprintf("agents/a%d.toml", i)] = "name = \"a\"\ndescription = \"d\"\ndeveloper_instructions = \"x\"\n"
	}
	start := time.Now()
	p := ReadPlugin(fullTree(files), Entry{Name: "p"}, FormatClaude, false)
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("read in %s", took)
	}
	if len(p.Components) != maxComponents {
		t.Errorf("components = %d", len(p.Components))
	}
}
