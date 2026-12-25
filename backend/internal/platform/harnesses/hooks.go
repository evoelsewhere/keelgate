package harnesses

import "regexp"

// ClaudeHookEvents are the Claude Code hook events a plugin's hooks run on. The
// managed settings of the session-manager image declare one hook for each, so a
// hook of any other event never runs.
var ClaudeHookEvents = []string{
	"PreToolUse", "PostToolUse", "PostToolUseFailure", "UserPromptSubmit", "SessionStart",
	"Stop", "SubagentStart", "SubagentStop", "PreCompact", "SessionEnd",
}

// RunsHooks reports whether the harness runs a plugin's accepted hooks. Codex has no such hooks.
func RunsHooks(id string) bool { return id == ClaudeCode || id == Evo }

// exactMatcher is a hook matcher that names tools and is no pattern.
var exactMatcher = regexp.MustCompile(`^[A-Za-z0-9_\-, |]+$`)

// ExactHookMatcher reports a matcher that is a list of names, with | or , between them.
func ExactHookMatcher(matcher string) bool { return exactMatcher.MatchString(matcher) }

// ReadableHookMatcher reports a matcher the platform's hook relay can apply. It
// reads patterns in Go's syntax, which has no lookahead and no backreference.
func ReadableHookMatcher(matcher string) bool {
	if matcher == "" || matcher == "*" || ExactHookMatcher(matcher) {
		return true
	}
	_, err := regexp.Compile(matcher)
	return err == nil
}
