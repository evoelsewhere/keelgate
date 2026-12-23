package sessionmanager

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Each harness is told the agent's effort in its own way, and nothing when the agent has none.
func TestHarnessReasoningEffort(t *testing.T) {
	for _, effort := range []string{"", "max"} {
		claude := testClaudeProfile()
		claude.cfg.ReasoningEffort = effort
		env, err := claude.Prepare(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		set := slices.Contains(env, "CLAUDE_CODE_EFFORT_LEVEL=max") && slices.Contains(env, "CLAUDE_CODE_ALWAYS_ENABLE_EFFORT=1")
		named := slices.ContainsFunc(env, func(e string) bool { return strings.Contains(e, "EFFORT") })
		if set != (effort != "") || named != (effort != "") {
			t.Errorf("claude with effort %q: env %v", effort, env)
		}

		codex := testCodexProfile().cfg
		codex.ReasoningEffort = effort
		home, err := writeCodexHome(codex, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(home, "config.toml"))
		if err != nil {
			t.Fatal(err)
		}
		// A key after a table header would belong to that table.
		top, _, _ := strings.Cut(string(data), "\n[")
		if strings.Contains(top, `model_reasoning_effort = "max"`) != (effort != "") || strings.Contains(string(data), "model_reasoning_effort") != (effort != "") {
			t.Errorf("codex with effort %q:\n%s", effort, data)
		}

		openCode := testOpenCodeProfile().cfg
		openCode.ReasoningEffort = effort
		config, err := openCodeConfig(openCode, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(config), `"options":{"reasoningEffort":"max"}`) != (effort != "") {
			t.Errorf("opencode with effort %q: %s", effort, config)
		}
	}
}
