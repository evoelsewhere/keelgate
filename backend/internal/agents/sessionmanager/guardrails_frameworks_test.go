package sessionmanager

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
)

// Each runtime's calls, in the {name, input} its runner records, trip the
// repeated-call count; a different command does not.
func TestLoopGuard_RepeatedCallsPerRuntime(t *testing.T) {
	tests := []struct {
		runtime string
		name    string
		input   func(n int) map[string]any
	}{
		{"claude-code", "Bash", func(n int) map[string]any {
			return map[string]any{"command": "cat missing.txt", "description": fmt.Sprintf("try %d", n)}
		}},
		{"codex", "commandExecution", func(int) map[string]any {
			return map[string]any{"command": "cat missing.txt", "cwd": "/workspaces/r"}
		}},
		{"codex mcp", "mcp__runtime__provision_sandbox", func(int) map[string]any { return map[string]any{} }},
		{"evo", "bash", func(int) map[string]any {
			return map[string]any{"command": "cat missing.txt", "timeout": 5}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.runtime, func(t *testing.T) {
			g := &loopGuard{}
			var got []loopVerdict
			for n := range testLimits.RepeatedCallPause {
				if v, _ := g.observe(toolUse(t, fmt.Sprint(n), tt.name, tt.input(n)), testLimits, "Acme"); v != loopOK {
					got = append(got, v)
				}
			}
			if fmt.Sprint(got) != fmt.Sprint([]loopVerdict{loopWarn, loopPause}) {
				t.Errorf("verdicts = %v, want warn then pause", got)
			}
		})
	}
}

func TestNormaliseCall_DifferentCommandsDiffer(t *testing.T) {
	a := normaliseCall(ToolUsePayload{Name: "commandExecution", Input: []byte(`{"command":"ls","cwd":"/w"}`)})
	b := normaliseCall(ToolUsePayload{Name: "commandExecution", Input: []byte(`{"command":"pwd","cwd":"/w"}`)})
	if a.key == b.key || !a.shell || a.command != "ls" {
		t.Errorf("a = %+v, b = %+v", a, b)
	}
}

// Sleeps in every runtime's shell tool count as wait re-arms.
func TestLoopGuard_WaitsPerRuntime(t *testing.T) {
	for runtime, name := range map[string]string{"claude-code": "Bash", "codex": "commandExecution", "evo": "bash"} {
		t.Run(runtime, func(t *testing.T) {
			g := &loopGuard{}
			var got []loopVerdict
			for n := range testLimits.WaitRearmPause {
				in := map[string]any{"command": fmt.Sprintf("sleep %d; echo waiting", n+1), "cwd": "/w"}
				if v, _ := g.observe(toolUse(t, fmt.Sprint(n), name, in), testLimits, "Acme"); v != loopOK {
					got = append(got, v)
				}
			}
			if fmt.Sprint(got) != fmt.Sprint([]loopVerdict{loopWarn, loopPause}) {
				t.Errorf("verdicts = %v, want warn then pause", got)
			}
		})
	}
}

// A look-only Evo read between re-arms is not progress.
func TestLoopGuard_EvoReadIsNotProgress(t *testing.T) {
	g := &loopGuard{}
	var got []loopVerdict
	for n := range testLimits.WaitRearmPause {
		r, s := fmt.Sprintf("r%d", n), fmt.Sprintf("s%d", n)
		for _, ev := range []Event{
			toolUse(t, r, "read", map[string]any{"path": fmt.Sprintf("/w/log%d", n)}), toolResult(t, r, false),
			toolUse(t, s, "bash", map[string]any{"command": fmt.Sprintf("sleep %d", n+1)}), toolResult(t, s, false),
		} {
			if v, _ := g.observe(ev, testLimits, "Acme"); v != loopOK {
				got = append(got, v)
			}
		}
	}
	if fmt.Sprint(got) != fmt.Sprint([]loopVerdict{loopWarn, loopPause}) {
		t.Errorf("verdicts = %v, want warn then pause", got)
	}
}

// The loop guard reads the shell call each profile records from its adapter's
// updates as a shell command, so its repeated-call and wait counts apply to all three.
func TestRunnerParity_GuardSeesEachRunnersShellCall(t *testing.T) {
	for _, subject := range []paritySubject{claudeACPSubject(), codexACPSubject(), evoACPSubject()} {
		t.Run(subject.name, func(t *testing.T) {
			var use *ToolUsePayload
			for _, ev := range subject.toolCall(t) {
				if ev.Type == EventTypeToolUse {
					use = &ToolUsePayload{}
					if err := json.Unmarshal(ev.Payload, use); err != nil {
						t.Fatal(err)
					}
				}
			}
			if use == nil {
				t.Fatal("no tool_use recorded")
			}
			if call := normaliseCall(*use); !call.shell || call.command != "echo hi" {
				t.Errorf("guard sees %+v from %s's %q call", call, subject.name, use.Name)
			}
		})
	}
}

// A Monitor's result names a new task every time. Re-arming the same Monitor
// is still one streak: warned once at each threshold, then paused, and a wait
// warning due on the same call as a repeat warning is not lost.
func TestLoopGuard_MonitorRearmsWithChangingResults(t *testing.T) {
	limits := Guardrails{RepeatedCallWarn: 2, RepeatedCallPause: 3, WaitRearmWarn: 2, WaitRearmPause: 6}.withDefaults()
	g := &loopGuard{}
	var kinds []string
	var got []loopVerdict
	for n := range 3 {
		id := fmt.Sprintf("m%d", n)
		for _, ev := range []Event{
			toolUse(t, id, "Monitor", map[string]any{"command": "sleep 3; test -f ready.flag", "timeout_ms": 10000}),
			func() Event {
				ev, _ := newEvent(EventTypeToolResult, ToolResultPayload{ToolUseID: id, Content: "Monitor started (task b" + id + ")"})
				return ev
			}(),
		} {
			if v, f := g.observe(ev, limits, "Acme"); v != loopOK {
				got = append(got, v)
				kinds = append(kinds, f.kind)
			}
		}
	}
	if fmt.Sprint(got) != fmt.Sprint([]loopVerdict{loopWarn, loopPause}) {
		t.Errorf("verdicts = %v (%v), want one warning then a pause", got, kinds)
	}
}

// When the repeat warning takes a call, the wait warning due on it follows on
// the next call instead of being skipped.
func TestLoopGuard_SimultaneousThresholdsBothFire(t *testing.T) {
	limits := Guardrails{RepeatedCallWarn: 3, RepeatedCallPause: 20, WaitRearmWarn: 3, WaitRearmPause: 20}.withDefaults()
	g := &loopGuard{}
	var kinds []string
	for n := range 5 {
		if v, f := g.observe(toolUse(t, fmt.Sprint(n), "Bash", map[string]any{"command": "sleep 5"}), limits, "Acme"); v == loopWarn {
			kinds = append(kinds, f.kind)
		}
	}
	if fmt.Sprint(kinds) != fmt.Sprint([]string{events.GuardrailRepeatedCall, events.GuardrailWaitRearm}) {
		t.Errorf("warnings = %v, want a repeat warning then a wait warning", kinds)
	}
}

// program is one run_code call of Evo: the program's call, what it called itself
// and its result, which says how long it ran.
func program(t *testing.T, n int, code string, inner ...ToolUsePayload) []Event {
	t.Helper()
	id := fmt.Sprintf("p%d", n)
	add := func(out []Event, typ EventType, payload any) []Event {
		ev, err := newEvent(typ, payload)
		if err != nil {
			t.Fatal(err)
		}
		return append(out, ev)
	}
	out := []Event{toolUse(t, id, "run_code", map[string]string{"code": code})}
	for i, call := range inner {
		call.ID, call.ParentToolUseID = fmt.Sprintf("%s/tp-%d", id, i), id
		out = add(out, EventTypeToolUse, call)
		out = add(out, EventTypeToolResult, newToolResult(call.ID, "out", false, id))
	}
	return add(out, EventTypeToolResult, newToolResult(id, fmt.Sprintf("Script completed\nWall time %d.5 seconds\nOutput:\nsame", n), false, ""))
}

func shellCall(command string) ToolUsePayload {
	return ToolUsePayload{Name: "bash", Input: json.RawMessage(fmt.Sprintf(`{"command":%q}`, command))}
}

func loopVerdicts(g *loopGuard, events []Event) (got []loopVerdict) {
	for _, ev := range events {
		if v, _ := g.observe(ev, testLimits, "Acme"); v != loopOK {
			got = append(got, v)
		}
	}
	return got
}

// The same program again and again is a loop, whatever it calls in between and
// however long it takes.
func TestLoopGuard_SameEvoProgramIsALoop(t *testing.T) {
	var events []Event
	for n := range testLimits.RepeatedCallPause {
		events = append(events, program(t, n, "await $`make`; await $`make test`", shellCall("make"), shellCall("make test"))...)
	}
	if got := loopVerdicts(&loopGuard{}, events); fmt.Sprint(got) != fmt.Sprint([]loopVerdict{loopWarn, loopPause}) {
		t.Errorf("verdicts = %v, want warn then pause", got)
	}
}

// The calls of programs count as the agent's own do: the same one in a row, in
// one program or over several that differ.
func TestLoopGuard_CallsOfEvoProgramsCount(t *testing.T) {
	same := make([]ToolUsePayload, testLimits.RepeatedCallPause)
	var several []Event
	for n := range same {
		same[n] = shellCall("cat missing.txt")
		several = append(several, program(t, n, fmt.Sprintf("// try %d", n), same[n])...)
	}
	want := fmt.Sprint([]loopVerdict{loopWarn, loopPause})
	for name, events := range map[string][]Event{"one program": program(t, 0, "loop", same...), "several": several} {
		if got := loopVerdicts(&loopGuard{}, events); fmt.Sprint(got) != want {
			t.Errorf("%s: verdicts = %v, want %s", name, got, want)
		}
	}
}

// A program that only waits is no progress because it completed. One that did
// something is.
func TestLoopGuard_EvoProgramsThatWait(t *testing.T) {
	var waiting, working []Event
	for n := range testLimits.WaitRearmPause {
		nap := shellCall(fmt.Sprintf("sleep %d", n+1))
		code := fmt.Sprintf("await $`sleep %d`", n+1)
		waiting = append(waiting, program(t, n, code, nap)...)
		working = append(working, program(t, n, code, nap, shellCall(fmt.Sprintf("git push origin b%d", n)))...)
	}
	if got := loopVerdicts(&loopGuard{}, waiting); fmt.Sprint(got) != fmt.Sprint([]loopVerdict{loopWarn, loopPause}) {
		t.Errorf("waiting: verdicts = %v, want warn then pause", got)
	}
	if got := loopVerdicts(&loopGuard{}, working); len(got) != 0 {
		t.Errorf("working: verdicts = %v, want none", got)
	}
}
