package agents

import (
	"errors"
	"testing"
)

func TestStartingRunAllowancesFor(t *testing.T) {
	const mi = 1 << 20
	a := NewStartingRunAllowances(180*mi, 60*mi, 440*mi, 200*mi)
	for framework, want := range map[AgentFramework]int64{
		AgentFrameworkClaudeCode: 180 * mi,
		AgentFrameworkCodex:      60 * mi,
		AgentFrameworkOpenCode:   440 * mi,
		AgentFrameworkEvo:        200 * mi,
		"":                       180 * mi, // empty is claude-code, as the session-manager treats it
	} {
		if got, err := a.For(framework); err != nil || got != want {
			t.Errorf("For(%q) = %d, %v; want %d", framework, got, err, want)
		}
	}
	if _, err := a.For("unknown"); !errors.Is(err, ErrNoStartingRunAllowance) {
		t.Errorf("For(unknown) err = %v, want ErrNoStartingRunAllowance", err)
	}
}
