package sessionmanager

import (
	"encoding/json"
	"regexp"
)

// The loop guard compares tool calls from Claude Code, Codex and Evo Harness. Each
// runner records a call as the tool's name and its own arguments; these tables
// name each runtime's tools.

// shellTools run a shell command: Claude Code's Bash, Codex's commandExecution,
// Evo's bash.
var shellTools = map[string]bool{"Bash": true, "commandExecution": true, "bash": true}

// waitTools re-arm a wait. Each call counts as one re-arm. Codex and Evo
// have none of their own; their waits are shell sleeps.
var waitTools = map[string]bool{"Monitor": true, "CronCreate": true, "ScheduleWakeup": true}

// evoProgramTool is Evo's tool that runs a program of the agent. The program's own
// calls are recorded below it, each as a call like any other.
const evoProgramTool = "run_code"

// evoWallTime is what differs between two results of the same program: how long
// it ran, and how long a command of it did.
var evoWallTime = regexp.MustCompile(`(?m)^Wall time [0-9.]+ seconds$|"wall_time_seconds":[0-9.]+`)

// observeTools only look or keep notes. Their results are not progress, so a
// loop of reading the same monitor output and re-arming still counts as a loop.
var observeTools = map[string]bool{
	// Claude Code
	"Read": true, "Glob": true, "Grep": true, "BashOutput": true, "TaskOutput": true,
	"TaskList": true, "TaskGet": true, "TaskStop": true, "CronList": true, "CronDelete": true,
	"TodoWrite": true, "TaskCreate": true, "TaskUpdate": true,
	// Evo. What a program did is in its own calls.
	"read": true, "update_todos": true, evoProgramTool: true,
}

// toolCall is one tool call as the loop guard sees it.
type toolCall struct {
	name    string
	key     string // name and input, without the description
	shell   bool
	command string
}

// normaliseCall keys a call on its name and input, dropping the free-text
// description Claude Code rewrites on every call.
func normaliseCall(p ToolUsePayload) toolCall {
	var fields map[string]any
	if json.Unmarshal(p.Input, &fields) != nil {
		return toolCall{name: p.Name, key: p.Name + "\x00" + string(p.Input)}
	}
	delete(fields, "description")
	canonical, _ := json.Marshal(fields) // map keys marshal sorted
	call := toolCall{name: p.Name, key: p.Name + "\x00" + string(canonical), shell: shellTools[p.Name]}
	if call.shell {
		call.command, _ = fields["command"].(string)
	}
	return call
}
