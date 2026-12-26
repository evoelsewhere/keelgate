package sessionmanager

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
)

// Load the same ACP updates the adapters send, including the fields stripped
// from the recorded tool input.
func TestACPSkillLoads(t *testing.T) {
	work := t.TempDir()
	dir := filepath.Join(runfs.SkillsDir(work), ".agents/skills/review")
	manifest := dir + "/SKILL.md"
	claude := `{"sessionUpdate":"tool_call","toolCallId":"c","title":"Preparing","_meta":{"claudeCode":{"toolName":"Skill"}},"rawInput":{}}`
	input := `{"sessionUpdate":"tool_call_update","toolCallId":"c","rawInput":{"skill":"review"}}`
	read := `{"sessionUpdate":"tool_call","toolCallId":"c","title":"Read file","kind":"read","status":"in_progress","locations":[{"path":"` + manifest + `"}]}`
	done := `{"sessionUpdate":"tool_call_update","toolCallId":"c","status":"completed"}`
	success := `{"sessionUpdate":"tool_call_update","toolCallId":"c","status":"completed","rawOutput":{"exit_code":0}}`
	failed := `{"sessionUpdate":"tool_call_update","toolCallId":"c","status":"failed"}`
	ev := `{"sessionUpdate":"tool_call","toolCallId":"c","title":"review","rawInput":{"name":"review"},"_meta":{"evo":{"toolName":"skill"}}}`
	evOut := `{"sessionUpdate":"tool_call_update","toolCallId":"c","status":"completed","_meta":{"evo":{"toolName":"skill","skill":{"name":"review","path":"` + manifest + `"}}}}`
	inProgram := func(update string) string {
		return strings.Replace(update, `"toolName":"skill"`, `"toolName":"skill","parentToolCallId":"p"`, 1)
	}
	cx, cc, eo := &codexProfile{}, &claudeProfile{}, &evoProfile{}
	for _, tt := range []struct {
		name    string
		profile acpProfile
		wire    []string
		want    string
	}{
		{"claude streamed input", cc, []string{claude, input, done, done}, `{"name":"review","harness":"claude-code","kind":"native"}`},
		{"claude failed", cc, []string{claude, input, failed}, ""},
		{"claude different skill", cc, []string{claude, strings.Replace(input, "review", "other", 1), done}, ""},
		{"title alone", cc, []string{`{"sessionUpdate":"tool_call","toolCallId":"c","title":"Skill"}`, input, done}, ""},
		{"evo", eo, []string{ev, evOut}, `{"name":"review","harness":"evo","kind":"native"}`},
		{"evo in a program", eo, []string{inProgram(ev), inProgram(evOut)}, `{"name":"review","harness":"evo","kind":"native"}`},
		{"evo checkout", eo, []string{ev, strings.Replace(evOut, dir, work+"/.agents/skills/review", 1)}, ""},
		{"evo different name", eo, []string{ev, strings.Replace(evOut, `"name":"review"`, `"name":"other"`, 1)}, ""},
		{"evo other file", eo, []string{ev, strings.Replace(evOut, "SKILL.md", "notes.md", 1)}, ""},
		{"evo no metadata", eo, []string{ev, done}, ""},
		{"evo failed", eo, []string{ev, strings.Replace(evOut, "completed", "failed", 1)}, ""},
		{"codex", cx, []string{read, success}, `{"name":"review","harness":"codex","kind":"manifest_read"}`},
		{"codex real path", cx, []string{strings.Replace(read, ".agents", ".claude", 1), success}, `{"name":"review","harness":"codex","kind":"manifest_read"}`},
		{"codex no status", cx, []string{read, done}, ""},
		{"codex failed", cx, []string{read, failed}, ""},
		{"codex nonzero exit", cx, []string{read, strings.Replace(success, ":0", ":1", 1)}, ""},
		{"codex checkout", cx, []string{strings.Replace(read, dir, work+"/.agents/skills/review", 1), success}, ""},
		{"codex different location", cx, []string{read, `{"sessionUpdate":"tool_call_update","toolCallId":"c","locations":[{"path":"/unrelated"}]}`, success}, ""},
		{"codex traversal", cx, []string{strings.Replace(read, "/SKILL.md", "/sub/../SKILL.md", 1), success}, ""},
		{"codex execute", cx, []string{strings.Replace(read, `"read"`, `"execute"`, 1), success}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var events []Event
			tr := newACPTranslator(func(typ EventType, value any) {
				ev, err := newEvent(typ, value)
				if err != nil {
					t.Fatal(err)
				}
				events = append(events, ev)
			}, nil)
			tr.view = tt.profile.ToolView
			tr.skills = indexACPSkills(work, &runPlugins{loose: []SessionSkill{skill(&fakeBlobs{}, "review", map[string]string{"SKILL.md": "instructions"})}})
			for _, b := range tt.wire {
				var u acp.SessionUpdate
				if err := json.Unmarshal([]byte(b), &u); err != nil {
					t.Fatal(err)
				}
				tr.handleSessionUpdate(u, "session")
			}
			wantTypes(t, events, EventTypeToolUse, EventTypeToolResult)
			got := payloadOf[map[string]json.RawMessage](t, events[1])
			if string(got["skill_load"]) != tt.want || string(got["tool_use_id"]) != `"c"` {
				t.Fatalf("result %s, want load %s", events[1].Payload, tt.want)
			}
		})
	}
}

func TestACPSkillLoadsPerSession(t *testing.T) {
	var results []ToolResultPayload
	tr := newACPTranslator(func(typ EventType, value any) {
		if typ == EventTypeToolResult {
			results = append(results, value.(ToolResultPayload))
		}
	}, nil)
	tr.setRoot("root")
	tr.subagent("child", acpToolView{Name: "worker"}, "started")
	results = nil
	tr.view = (&claudeProfile{}).ToolView
	tr.skills = indexACPSkills(t.TempDir(), &runPlugins{loose: []SessionSkill{skill(&fakeBlobs{}, "review", map[string]string{"SKILL.md": "instructions"})}})
	start := acp.SessionUpdate{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "same", Status: acp.ToolCallStatusPending, Meta: acp.Meta{"claudeCode": json.RawMessage(`{"toolName":"Skill"}`)}, RawInput: json.RawMessage(`{"skill":"review"}`)}}
	end := acp.SessionUpdate{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "same", Status: acp.PatchSet(acp.ToolCallStatusCompleted)}}
	tr.setReplaying(true)
	tr.handleSessionUpdate(start, "root")
	tr.handleSessionUpdate(end, "root")
	tr.setReplaying(false)
	tr.handleSessionUpdate(start, "root")
	tr.handleSessionUpdate(start, "child")
	tr.handleSessionUpdate(end, "child")
	tr.handleSessionUpdate(end, "root")
	if len(results) != 2 || results[0].ParentToolUseID != "child" || results[1].ParentToolUseID != "" || results[0].SkillLoad == nil || results[1].SkillLoad == nil {
		t.Fatalf("results = %+v", results)
	}
}

func TestClaudeSkillNameCollision(t *testing.T) {
	work := t.TempDir()
	skills := []SessionSkill{skill(&fakeBlobs{}, "review", map[string]string{"SKILL.md": "instructions"}), skill(&fakeBlobs{}, "skipped", map[string]string{"README.md": "instructions"})}
	index := indexACPSkills(work, &runPlugins{loose: skills})
	if !index.uniqueClaudeSkill("review") || index.uniqueClaudeSkill("skipped") {
		t.Fatal("expected only the written skill")
	}
	if err := os.MkdirAll(filepath.Join(work, skillsClaudeDir, "review"), 0700); err != nil {
		t.Fatal(err)
	}
	if index.uniqueClaudeSkill("review") {
		t.Fatal("attributed a skill shadowed by the checkout")
	}
}

func TestACPCallKeyMissingParent(t *testing.T) {
	tr := newACPTranslator(nil, nil)
	one := acpCallKey{parent: "one", id: "same"}
	tr.tools[one] = &acpToolCall{}
	if got := tr.callKey("", "same", false, nil); got != one {
		t.Fatalf("lost parent: %+v", got)
	}
	tr.tools[acpCallKey{parent: "two", id: "same"}] = &acpToolCall{}
	if got := tr.callKey("", "same", false, nil); got != (acpCallKey{id: "same"}) {
		t.Fatalf("guessed parent: %+v", got)
	}
}
