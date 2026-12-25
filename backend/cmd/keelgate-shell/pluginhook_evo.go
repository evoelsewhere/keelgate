package main

import (
	"encoding/json"
	"maps"
	"path/filepath"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

// Plugins are written for Claude Code: their matchers name its tools, and their
// scripts read its fields. Evo Harness has other names and fields. So the relay
// gives a hook of an Evo run the event as Claude Code would send it, and gives
// Evo the changed input of a hook in Evo's own form.

// evoToolNames are the names a matcher can mean by a tool of Evo.
var evoToolNames = map[string][]string{
	"bash": {"Bash"}, "read": {"Read"}, "write": {"Write"}, "edit": {"Edit", "MultiEdit"},
	"agent": {"Agent", "Task"}, "skill": {"Skill"}, "message_agent": {"SendMessage"}, "update_todos": {"TodoWrite"},
}

// evoField pairs a field of a tool's input in Evo with Claude Code's.
type evoField struct{ evo, claude string }

// evoFields are the fields whose names differ, by Evo's tool.
var evoFields = map[string][]evoField{
	"read": {{"path", "file_path"}}, "write": {{"path", "file_path"}}, "edit": {{"path", "file_path"}},
	"agent": {{"agentType", "subagent_type"}, {"background", "run_in_background"}},
	"skill": {{"name", "skill"}, {"arguments", "args"}},
}

// evoOnlyFields are the fields Evo takes. It refuses an input with another one,
// such as the description of a Claude Code command.
var evoOnlyFields = map[string][]string{
	"bash": {"command", "timeout"}, "read": {"path", "offset", "limit"}, "write": {"path", "content"}, "edit": {"path", "edits"},
	"agent": {"description", "prompt", "agentType", "model", "background"}, "skill": {"name", "arguments"},
}

// msPerSecond: Claude Code's Bash counts its timeout in milliseconds, Evo's in seconds.
const msPerSecond = 1000

// harnessEvent is an event as one harness sent it.
type harnessEvent struct {
	hookEvent
	// names are what a matcher can call the tool. The first is the event's own.
	names []string
	// evoTool is Evo's name of the tool, empty in a run of Claude Code.
	evoTool string
	// payload is what a hook reads.
	payload []byte
}

// readEvent decodes the event a harness sent. An event of Evo is put in Claude Code's form.
func readEvent(harness string, input []byte) (harnessEvent, bool) {
	e := harnessEvent{payload: input}
	if json.Unmarshal(input, &e.hookEvent) != nil || e.Event == "" {
		return e, false
	}
	e.names = []string{e.ToolName}
	if harness != harnesses.Evo || e.ToolName == "" {
		return e, true
	}
	var fields map[string]any
	if json.Unmarshal(input, &fields) != nil {
		return e, false
	}
	e.evoTool = e.ToolName
	e.names = append(e.names, evoToolNames[e.evoTool]...)
	args, _ := fields["tool_input"].(map[string]any)
	name, args := claudeInput(e.evoTool, e.Cwd, args)
	e.ToolName, fields["tool_name"], fields["tool_input"] = name, name, args
	if text, ok := fields["tool_response"].(string); ok && e.evoTool == "bash" {
		fields["tool_response"] = map[string]any{"stdout": text, "stderr": "", "interrupted": false}
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return e, false
	}
	e.payload = data
	return e, true
}

// claudeInput is the name and input Claude Code has for a call of Evo's tool. A
// tool without a counterpart, such as one of an MCP server, stays as it is.
func claudeInput(tool, cwd string, in map[string]any) (string, map[string]any) {
	names := evoToolNames[tool]
	if len(names) == 0 {
		return tool, in
	}
	name, out := names[0], maps.Clone(in)
	if out == nil {
		out = map[string]any{}
	}
	for _, f := range evoFields[tool] {
		if v, ok := out[f.evo]; ok {
			delete(out, f.evo)
			out[f.claude] = v
		}
	}
	// Claude Code always names a file by its whole path.
	if path, ok := out["file_path"].(string); ok && path != "" && !filepath.IsAbs(path) && cwd != "" {
		out["file_path"] = filepath.Join(cwd, path)
	}
	if seconds, ok := out["timeout"].(float64); ok && tool == "bash" {
		out["timeout"] = seconds * msPerSecond
	}
	if edits, ok := out["edits"].([]any); ok && tool == "edit" {
		changes := make([]any, 0, len(edits))
		for _, e := range edits {
			edit, _ := e.(map[string]any)
			changes = append(changes, map[string]any{"old_string": edit["oldText"], "new_string": edit["newText"]})
		}
		if len(changes) == 1 {
			delete(out, "edits")
			maps.Copy(out, changes[0].(map[string]any))
		} else {
			name, out["edits"] = "MultiEdit", changes
		}
	}
	return name, out
}

// evoInput is input a hook changed, in Evo's form.
func evoInput(tool string, changed json.RawMessage) json.RawMessage {
	allowed, known := evoOnlyFields[tool]
	var in map[string]any
	if !known || json.Unmarshal(changed, &in) != nil {
		return changed
	}
	for _, f := range evoFields[tool] {
		if v, ok := in[f.claude]; ok {
			in[f.evo] = v
		}
	}
	if ms, ok := in["timeout"].(float64); ok && tool == "bash" {
		in["timeout"] = ms / msPerSecond
	}
	if tool == "edit" {
		edits, several := in["edits"].([]any)
		if !several {
			edits = []any{map[string]any{"old_string": in["old_string"], "new_string": in["new_string"]}}
		}
		changes := make([]any, 0, len(edits))
		for _, e := range edits {
			edit, _ := e.(map[string]any)
			changes = append(changes, map[string]any{"oldText": edit["old_string"], "newText": edit["new_string"]})
		}
		in["edits"] = changes
	}
	out := map[string]any{}
	for _, field := range allowed {
		if v, ok := in[field]; ok {
			out[field] = v
		}
	}
	data, err := json.Marshal(out)
	if err != nil {
		return changed
	}
	return data
}
