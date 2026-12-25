package agents

import (
	"errors"
	"fmt"
)

// ErrNoStartingRunAllowance means no starting-run allowance is configured for an agent's framework.
var ErrNoStartingRunAllowance = errors.New("no starting-run allowance for the agent's framework")

// StartingRunAllowances is the memory in bytes a run is assumed to take between its start
// and the next memory reading, by framework.
type StartingRunAllowances map[AgentFramework]int64

// NewStartingRunAllowances keys the claudeCode, codex, openCode and evo values by the framework each names.
func NewStartingRunAllowances(claudeCode, codex, openCode, evo int64) StartingRunAllowances {
	return StartingRunAllowances{
		AgentFrameworkClaudeCode: claudeCode, AgentFrameworkCodex: codex, AgentFrameworkOpenCode: openCode, AgentFrameworkEvo: evo,
	}
}

// For returns the allowance for framework in bytes. Empty is claude-code, as the session-manager treats it.
func (a StartingRunAllowances) For(framework AgentFramework) (int64, error) {
	if framework == "" {
		framework = AgentFrameworkClaudeCode
	}
	q, ok := a[framework]
	if !ok {
		return 0, fmt.Errorf("%w: %q", ErrNoStartingRunAllowance, framework)
	}
	return q, nil
}
