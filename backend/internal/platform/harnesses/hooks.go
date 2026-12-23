package harnesses

// ClaudeHookEvents are the Claude Code hook events a plugin's hooks run on. The
// managed settings of the session-manager image declare one hook for each, so a
// hook of any other event never runs.
var ClaudeHookEvents = []string{
	"PreToolUse", "PostToolUse", "PostToolUseFailure", "UserPromptSubmit", "SessionStart",
	"Stop", "SubagentStart", "SubagentStop", "PreCompact", "SessionEnd",
}
