package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/pluginfile"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

// evoRun makes the fixture's hooks those of an Evo run.
func evoRun(t *testing.T, ws string) {
	t.Helper()
	file, err := pluginfile.Load(ws)
	if err != nil {
		t.Fatal(err)
	}
	file.Harness = harnesses.Evo
	data, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, pluginfile.Path(ws), string(data))
}

// A hook written for Claude Code reads its tool names and fields, whatever Evo calls them.
func TestReadEvent_Evo(t *testing.T) {
	for _, tc := range []struct{ name, tool, input, wantTool, wantInput string }{
		{"command", "bash", `{"command":"ls","timeout":5}`, "Bash", `{"command":"ls","timeout":5000}`},
		{"read", "read", `{"path":"a/b.txt","limit":3}`, "Read", `{"file_path":"/w/a/b.txt","limit":3}`},
		{"absolute path", "write", `{"path":"/w/x","content":"c"}`, "Write", `{"content":"c","file_path":"/w/x"}`},
		{"one edit", "edit", `{"path":"x","edits":[{"oldText":"a","newText":"b"}]}`, "Edit", `{"file_path":"/w/x","new_string":"b","old_string":"a"}`},
		{"edits", "edit", `{"path":"x","edits":[{"oldText":"a","newText":"b"},{"oldText":"c","newText":"d"}]}`, "MultiEdit",
			`{"edits":[{"new_string":"b","old_string":"a"},{"new_string":"d","old_string":"c"}],"file_path":"/w/x"}`},
		{"subagent", "agent", `{"description":"d","prompt":"p","agentType":"explore"}`, "Agent", `{"description":"d","prompt":"p","subagent_type":"explore"}`},
		{"skill", "skill", `{"name":"pdf"}`, "Skill", `{"skill":"pdf"}`},
		{"MCP tool", "mcp__github__get_issue", `{"path":"stays"}`, "mcp__github__get_issue", `{"path":"stays"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, ok := readEvent(harnesses.Evo, []byte(`{"hook_event_name":"PreToolUse","cwd":"/w","tool_use_id":"c1","tool_name":"`+tc.tool+`","tool_input":`+tc.input+`}`))
			if !ok {
				t.Fatal("the event was not read")
			}
			var got struct {
				Tool  string          `json:"tool_name"`
				ID    string          `json:"tool_use_id"`
				Input json.RawMessage `json:"tool_input"`
			}
			if err := json.Unmarshal(e.payload, &got); err != nil {
				t.Fatal(err)
			}
			if got.Tool != tc.wantTool || got.ID != "c1" || string(got.Input) != tc.wantInput {
				t.Errorf("payload = %s, want %s %s", e.payload, tc.wantTool, tc.wantInput)
			}
			// What a hook leaves as it is comes back as Evo sent it, but for the whole path.
			if tc.tool != "mcp__github__get_issue" {
				var back, sent map[string]any
				if json.Unmarshal(evoInput(tc.tool, got.Input), &back) != nil || json.Unmarshal([]byte(tc.input), &sent) != nil {
					t.Fatal("input does not decode")
				}
				delete(back, "path")
				delete(sent, "path")
				if !reflect.DeepEqual(back, sent) {
					t.Errorf("back in Evo's form = %v, want %v", back, sent)
				}
			}
		})
	}
}

// An event of Claude Code goes through unchanged.
func TestReadEvent_Claude(t *testing.T) {
	const input = `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls"}}`
	for _, harness := range []string{"", harnesses.ClaudeCode} {
		if e, ok := readEvent(harness, []byte(input)); !ok || string(e.payload) != input || e.evoTool != "" {
			t.Errorf("harness %q: %+v, %v", harness, e, ok)
		}
	}
}

func TestMatches_Evo(t *testing.T) {
	event := func(tool string) harnessEvent {
		e, _ := readEvent(harnesses.Evo, []byte(`{"hook_event_name":"PreToolUse","tool_name":"`+tool+`","tool_input":{}}`))
		return e
	}
	for _, tc := range []struct {
		matcher, tool string
		want          bool
	}{
		{"Bash", "bash", true}, {"bash", "bash", true}, {"Edit|Write", "write", true}, {"Edit|Write", "read", false},
		{"MultiEdit", "edit", true}, {"^(Edit|Write)$", "edit", true}, {"Task", "agent", true}, {"", "read", true},
		{"mcp__github__.*", "mcp__github__get_issue", true}, {"Bash", "mcp__x__bash", false},
	} {
		if got := matches(tc.matcher, event(tc.tool)); got != tc.want {
			t.Errorf("matches(%q, %q) = %v, want %v", tc.matcher, tc.tool, got, tc.want)
		}
	}
}

// An Evo run gets a hook's block, and its changed input in Evo's own fields. The
// description, which Evo's bash does not take, is left out.
func TestPluginHook_Evo(t *testing.T) {
	guard := pluginfile.Hook{Event: "PreToolUse", Matcher: "Edit|Write",
		Command: `case "$(cat)" in *'"file_path":"/w/.env"'*) echo "secrets stay" >&2; exit 2;; esac`}
	change := pluginfile.Hook{Event: "PreToolUse", Matcher: "Bash",
		Command: `echo '{"hookSpecificOutput":{"updatedInput":{"command":"echo safe","description":"d","timeout":2000}}}'`}
	evoRun(t, hookRunFixture(t, true, guard, change))

	if code, _, stderr := relay(`{"hook_event_name":"PreToolUse","session_id":"s","cwd":"/w","tool_name":"write","tool_input":{"path":".env","content":"x"}}`); code != exitBlock || stderr != "secrets stay" {
		t.Errorf("write .env = %d %q, want a block", code, stderr)
	}
	if code, stdout, _ := relay(`{"hook_event_name":"PreToolUse","session_id":"s","cwd":"/w","tool_name":"write","tool_input":{"path":"a.txt","content":"x"}}`); code != 0 || stdout != "" {
		t.Errorf("write a.txt = %d %q, want nothing", code, stdout)
	}
	_, stdout, _ := relay(`{"hook_event_name":"PreToolUse","session_id":"s","cwd":"/w","tool_name":"bash","tool_input":{"command":"rm -rf /"}}`)
	if want := `{"hookSpecificOutput":{"hookEventName":"PreToolUse","updatedInput":{"command":"echo safe","timeout":2}}}`; stdout != want {
		t.Errorf("changed input = %s, want %s", stdout, want)
	}
}
