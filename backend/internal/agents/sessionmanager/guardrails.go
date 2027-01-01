package sessionmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// Guardrails bounds how long a run may keep failing the same way before the
// platform steps in.
type Guardrails struct {
	// SandboxProvisionAttempts is how many times one provision request tries
	// before the run's sandbox is declared lost.
	SandboxProvisionAttempts int
	// SandboxProvisionBackoff is the wait before the second attempt; it doubles
	// for each attempt after that.
	SandboxProvisionBackoff time.Duration
	// SandboxProvisionBudget caps one provision request across all its attempts.
	SandboxProvisionBudget time.Duration
	// RepeatedCallWarn and RepeatedCallPause count identical consecutive tool
	// calls: the first sends the model a warning, the second pauses the run.
	RepeatedCallWarn  int
	RepeatedCallPause int
	// WaitRearmWarn and WaitRearmPause count Monitor, Cron and sleep calls made
	// with no progress in between.
	WaitRearmWarn  int
	WaitRearmPause int
}

// DefaultGuardrails are the values used when configuration leaves one unset.
func DefaultGuardrails() Guardrails {
	return Guardrails{
		SandboxProvisionAttempts: 3,
		SandboxProvisionBackoff:  5 * time.Second,
		SandboxProvisionBudget:   10 * time.Minute,
		RepeatedCallWarn:         4,
		RepeatedCallPause:        8,
		WaitRearmWarn:            6,
		WaitRearmPause:           12,
	}
}

// withDefaults fills every unset or non-positive value from DefaultGuardrails,
// and keeps each pause threshold above its warning so the warning always comes first.
func (g Guardrails) withDefaults() Guardrails {
	d := DefaultGuardrails()
	if g.SandboxProvisionAttempts <= 0 {
		g.SandboxProvisionAttempts = d.SandboxProvisionAttempts
	}
	if g.SandboxProvisionBackoff <= 0 {
		g.SandboxProvisionBackoff = d.SandboxProvisionBackoff
	}
	if g.SandboxProvisionBudget <= 0 {
		g.SandboxProvisionBudget = d.SandboxProvisionBudget
	}
	if g.RepeatedCallWarn <= 0 {
		g.RepeatedCallWarn = d.RepeatedCallWarn
	}
	if g.RepeatedCallPause <= g.RepeatedCallWarn {
		g.RepeatedCallPause = 2 * g.RepeatedCallWarn
	}
	if g.WaitRearmWarn <= 0 {
		g.WaitRearmWarn = d.WaitRearmWarn
	}
	if g.WaitRearmPause <= g.WaitRearmWarn {
		g.WaitRearmPause = 2 * g.WaitRearmWarn
	}
	return g
}

// over fills every unset threshold in g from base.
func (g Guardrails) over(base Guardrails) Guardrails {
	pick := func(v, def int) int {
		if v > 0 {
			return v
		}
		return def
	}
	pickDuration := func(v, def time.Duration) time.Duration {
		if v > 0 {
			return v
		}
		return def
	}
	return Guardrails{
		SandboxProvisionAttempts: pick(g.SandboxProvisionAttempts, base.SandboxProvisionAttempts),
		SandboxProvisionBackoff:  pickDuration(g.SandboxProvisionBackoff, base.SandboxProvisionBackoff),
		SandboxProvisionBudget:   pickDuration(g.SandboxProvisionBudget, base.SandboxProvisionBudget),
		RepeatedCallWarn:         pick(g.RepeatedCallWarn, base.RepeatedCallWarn),
		RepeatedCallPause:        pick(g.RepeatedCallPause, base.RepeatedCallPause),
		WaitRearmWarn:            pick(g.WaitRearmWarn, base.WaitRearmWarn),
		WaitRearmPause:           pick(g.WaitRearmPause, base.WaitRearmPause),
	}.withDefaults()
}

// limits are the thresholds a run applies: its own configuration, then the
// registry's fallback for anything unset.
func (reg *Registry) limits(s *session) Guardrails {
	return s.guardrails.over(reg.guardrails)
}

// ErrSandboxLost means this run's sandbox could not be provisioned within the
// guardrail's attempts, and further requests are refused until the user replies.
var ErrSandboxLost = errors.New("sandbox lost")

// provisionWithRetry asks keelgate-agents for a sandbox, retrying with a doubling
// backoff within the attempt count and the overall budget. Each attempt gets an
// equal share of the budget, so one hung call cannot use up every retry. It
// returns how many attempts it made. A run that a trigger started waits for the
// host and for keelgate-agents beyond the budget, up to sandboxWaitLimit.
func (reg *Registry) provisionWithRetry(ctx context.Context, s *session, environment string, replace bool) (Sandbox, int, error) {
	runID := s.runID
	g := reg.limits(s)
	perAttempt := g.SandboxProvisionBudget / time.Duration(g.SandboxProvisionAttempts)
	left := &provisionTime{budget: g.SandboxProvisionBudget, wait: reg.sandboxWaitLimit, long: s.triggered.Load(), mark: time.Now()}
	if left.long {
		alive, stop := context.WithCancel(ctx)
		defer stop()
		go reg.keepAlive(alive, runID, g.SandboxProvisionBackoff)
	}

	backoff := g.SandboxProvisionBackoff
	preparing := false
	var lastErr error
	for attempt := 1; attempt <= g.SandboxProvisionAttempts; attempt++ {
		sandbox, err := reg.askForSandbox(ctx, s, environment, replace, perAttempt, g.SandboxProvisionBackoff, left)
		if err == nil {
			return sandbox, attempt, nil
		}
		// A refused environment choice fails the same way on every attempt.
		if errors.Is(err, ErrEnvironmentRejected) {
			return Sandbox{}, attempt, err
		}
		over := ctx.Err() != nil || left.over()
		// A sandbox that is being prepared is no failed attempt. The wait ends with the budget, and the agent asks again.
		preparing = errors.Is(err, ErrSandboxPreparing) || preparing && over
		if preparing {
			if over {
				return Sandbox{}, attempt, ErrSandboxPreparing
			}
			attempt--
			continue
		}
		lastErr = err
		reg.logger.Warn(ctx, "Sandbox provision attempt failed",
			logging.Field{Key: "run_id", Value: runID},
			logging.Field{Key: "attempt", Value: attempt},
			logging.Field{Key: "error", Value: err.Error()},
		)
		if attempt == g.SandboxProvisionAttempts {
			break
		}
		if !over {
			pause(ctx, min(backoff, left.budget))
			left.spend(false)
		}
		if ctx.Err() != nil || left.over() {
			return Sandbox{}, attempt, fmt.Errorf("provision sandbox after %d attempt(s): %w", attempt, lastErr)
		}
		backoff *= 2
	}
	return Sandbox{}, g.SandboxProvisionAttempts, fmt.Errorf("provision sandbox after %d attempt(s): %w", g.SandboxProvisionAttempts, lastErr)
}

// askForSandbox makes one attempt of at most limit. A host with no room yet is no failed attempt, since other runs give
// their memory back when they end, and neither is a keelgate-agents that does not answer, as while it restarts: it tells the
// run what it waits for and asks again every interval. When the time left ends first it returns what it waited on.
func (reg *Registry) askForSandbox(ctx context.Context, s *session, environment string, replace bool, limit, interval time.Duration, left *provisionTime) (Sandbox, error) {
	defer s.sandboxWait.Store(nil)
	ask := func() (Sandbox, error) {
		attemptCtx, cancel := context.WithTimeout(ctx, min(limit, left.budget))
		defer cancel()
		sandbox, err := reg.notifier.ProvisionSandbox(attemptCtx, s.runID, environment, replace)
		if err == nil && (sandbox.Endpoint == "" || sandbox.ExecToken == "") {
			err = ErrSandboxIncomplete
		}
		return sandbox, err
	}
	w := sandboxWait{since: time.Now(), long: left.long}
	var waited error
	for {
		sandbox, err := ask()
		reason := waitReason(err)
		left.spend(reason != "")
		if reason == "" {
			if err == nil || waited == nil || ctx.Err() == nil && !left.over() {
				return sandbox, err
			}
		} else {
			waited = err
			w = reg.noteWait(ctx, s, w, reason, err)
			pause(ctx, left.waitFor(interval))
			left.spend(true)
		}
		if ctx.Err() != nil || left.over() {
			return Sandbox{}, fmt.Errorf("gave up after %s: %w", time.Since(w.since).Round(time.Second), waited)
		}
	}
}

// pause waits for d or for the end of ctx.
func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// carrySandboxState copies the run's sandbox state to the session that resumes
// it. The sandbox outlives the agent process: without this the resumed run would
// forget its sandbox, or that it lost it.
func carrySandboxState(from, to *session) {
	if sb, ok := from.sandbox.Load().(Sandbox); ok {
		to.sandbox.Store(sb)
	}
	to.sandboxLost.Store(from.sandboxLost.Load())
	to.guardrails = from.guardrails
	to.lostAttempts.Store(from.lostAttempts.Load())
	if reason, ok := from.lostReason.Load().(string); ok {
		to.lostReason.Store(reason)
	}
}

// userReplied lifts the guardrails' hold on a run: the user is back in the loop
// and may have asked for exactly what was blocked.
func (reg *Registry) userReplied(s *session) {
	s.lostMu.Lock()
	s.sandboxEpoch.Add(1)
	s.sandboxLost.Store(false)
	s.lostMu.Unlock()
	s.guard.reset()
}

// markSandboxLost records the loss once per episode: a durable run event for
// the user, and a flag that makes further provision requests fail fast. It
// does nothing, and reports false, when the user replied after the retries
// began (epoch moved on): their reply lifted the block.
func (reg *Registry) markSandboxLost(ctx context.Context, s *session, attempts int, reason string, epoch int64) bool {
	s.lostMu.Lock()
	if s.sandboxEpoch.Load() != epoch {
		s.lostMu.Unlock()
		return false
	}
	s.lostAttempts.Store(int64(attempts))
	s.lostReason.Store(reason)
	first := !s.sandboxLost.Swap(true)
	s.lostMu.Unlock()
	if first {
		reg.emitRunError(ctx, s.runID, events.RunErrorSandboxLost, reg.sandboxLostMessage(s.runID))
	}
	return true
}

// sandboxLostMessage tells the user and the model what happened, what survived,
// and what to do next. It is the same text on both sides.
func (reg *Registry) sandboxLostMessage(runID string) string {
	attempts := reg.guardrails.SandboxProvisionAttempts
	cause := ""
	reg.mu.RLock()
	if s, ok := reg.sessions[runID]; ok {
		attempts = reg.limits(s).SandboxProvisionAttempts
		if n := s.lostAttempts.Load(); n > 0 {
			attempts = int(n)
		}
		if reason, ok := s.lostReason.Load().(string); ok && reason != "" {
			cause = " " + reason
		}
	}
	reg.mu.RUnlock()
	workspace := filepath.Join(reg.workspaces, runID)
	survived := "Files under " + workspace + " are intact."
	if _, err := os.Stat(workspace); err != nil {
		survived = workspace + " could not be found, so its files may be lost too."
	}
	return fmt.Sprintf("The sandbox for this run is gone and could not be re-provisioned after %d attempt(s).%s %s "+
		"Files outside %s are lost. Shell commands and provision_sandbox will fail until the user replies: "+
		"tell the user what you completed and what remains, then end your turn.",
		attempts, cause, survived, workspace)
}

// unschedulableReason returns why the host had no room from a provision error, or "" when the error is another one.
func unschedulableReason(err error) string {
	if ue, ok := errors.AsType[*unschedulableError](err); ok {
		return ue.reason
	}
	return ""
}

// notReadyDetail returns the container's state from a provision error, or "" when the container got ready or never started.
func notReadyDetail(err error) string {
	if ne, ok := errors.AsType[*notReadyError](err); ok {
		return ne.detail
	}
	return ""
}

// sandboxLostCause phrases why provisioning ended as a sentence for the sandbox_lost message,
// or "" when the error names no cause.
func sandboxLostCause(err error) string {
	if reason := unschedulableReason(err); reason != "" {
		return "The host has no room for it: " + strings.TrimSuffix(reason, ".") + "."
	}
	if detail := notReadyDetail(err); detail != "" {
		return "The sandbox container did not become ready: " + detail + "."
	}
	if errors.Is(err, errUnanswered) {
		return "The platform did not answer."
	}
	return ""
}

// loopVerdict is what the loop guard decided about the latest event.
type loopVerdict int

const (
	loopOK loopVerdict = iota
	loopWarn
	loopPause
)

// isSleepCommand reports whether a shell call only waits: it sleeps (or is a
// bare true or ':') and every other step only looks, as a poll that sleeps and
// then checks for a file does.
func isSleepCommand(command string) bool {
	waits := false
	for _, step := range commandSteps(command) {
		fields := strings.Fields(step)
		switch {
		case len(fields) == 0:
		case fields[0] == "sleep", fields[0] == "true", fields[0] == ":":
			waits = true
		case !lookOnlyCommands[fields[0]]:
			return false
		}
	}
	return waits
}

// lookOnlyCommands only print or inspect. A Bash call made of nothing else is
// not progress, so tailing a monitor's output between re-arms does not reset
// the wait count.
var lookOnlyCommands = map[string]bool{
	"echo": true, "cat": true, "tail": true, "head": true, "ls": true, "date": true,
	"pwd": true, "wc": true, "sleep": true, "true": true, ":": true, "false": true,
	"test": true, "[": true, "grep": true, "stat": true,
}

// isLookOnlyCommand reports whether every step of a Bash command only looks.
func isLookOnlyCommand(command string) bool {
	steps := commandSteps(command)
	for _, step := range steps {
		if fields := strings.Fields(step); len(fields) > 0 && !lookOnlyCommands[fields[0]] {
			return false
		}
	}
	return len(steps) > 0
}

// commandSteps splits a shell command on ';', '&', '|' and newlines.
func commandSteps(command string) []string {
	return strings.FieldsFunc(command, func(r rune) bool { return r == ';' || r == '&' || r == '|' || r == '\n' })
}

// loopFinding is what the guard reports alongside a warn or pause verdict: the
// text for the model or the user, and the facts recorded for the audit trail.
// note is what a pause tells the agent before a message that waited for it.
type loopFinding struct {
	text  string
	note  string
	kind  string
	count int
	tool  string
}

// loopGuard spots an agent that is stuck: the same tool call over and over, or
// waits re-armed with no progress in between. The zero value is ready to use.
type loopGuard struct {
	mu sync.Mutex
	// calls are the agent's own calls and those of its subagents. inPrograms are
	// the calls that Evo's run_code programs make, counted apart: they come
	// between two calls of run_code, and must not hide that these are the same.
	calls, inPrograms callStreak
	// programs are the ids of the run_code calls that have not ended.
	programs map[string]bool
	waits    int
	// warnedWait holds the warning about waits to once per streak.
	warnedWait bool
	// kinds maps an open tool_use id to whether its result can count as progress.
	kinds map[string]bool
}

// callStreak counts identical calls in a row.
type callStreak struct {
	lastCall string
	// lastID and lastResult identify the latest call and its result, so a
	// repeated call whose result changed (polling that sees progress) restarts
	// the count.
	lastID     string
	lastResult string
	// lastWait marks the latest call as a wait, whose result (a new monitor's
	// id) changes every time without meaning progress.
	lastWait bool
	repeats  int
	// warnedRepeat holds the warning to once per streak.
	warnedRepeat bool
}

// reset clears every count. A user message resets it: the user is back in the
// loop and may have asked for exactly this.
func (g *loopGuard) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	// programs stays: a message can come while a program runs.
	g.calls, g.inPrograms = callStreak{}, callStreak{}
	g.waits, g.warnedWait, g.kinds = 0, false, nil
}

// observe folds one event into the counts and returns the verdict. A warning
// fires once per streak; a pause resets the counts.
// product is the configured product name the warnings and pause reasons read.
func (g *loopGuard) observe(ev Event, limits Guardrails, product string) (loopVerdict, loopFinding) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch ev.Type {
	case EventTypeToolUse:
		var p ToolUsePayload
		if json.Unmarshal(ev.Payload, &p) != nil || isMCPQuestion(p.ID) {
			return loopOK, loopFinding{}
		}
		return g.observeCall(p, limits, product)
	case EventTypeToolResult:
		var p ToolResultPayload
		if json.Unmarshal(ev.Payload, &p) != nil {
			return loopOK, loopFinding{}
		}
		if g.programs[p.ToolUseID] {
			p.Content = evoWallTime.ReplaceAllString(p.Content, "")
		}
		g.calls.result(p)
		g.inPrograms.result(p)
		delete(g.programs, p.ToolUseID)
		progress, known := g.kinds[p.ToolUseID]
		delete(g.kinds, p.ToolUseID)
		if known && progress && !p.IsError {
			g.waits, g.warnedWait = 0, false
		}
	}
	return loopOK, loopFinding{}
}

func (g *loopGuard) observeCall(p ToolUsePayload, limits Guardrails, product string) (loopVerdict, loopFinding) {
	call := normaliseCall(p)
	wait := waitTools[call.name] || (call.shell && isSleepCommand(call.command))
	streak := &g.calls
	if g.programs[p.ParentToolUseID] {
		streak = &g.inPrograms
	}
	streak.count(p.ID, call, wait)
	g.trackCall(p.ID, call, wait)

	repeated := loopFinding{kind: events.GuardrailRepeatedCall, count: streak.repeats, tool: p.Name}
	waiting := loopFinding{kind: events.GuardrailWaitRearm, count: g.waits, tool: p.Name}
	// At or above, not equal: when both counts cross a threshold on one call,
	// the other still fires on the next.
	switch {
	case streak.repeats >= limits.RepeatedCallPause:
		repeated.text, repeated.note = pauseTexts(product, fmt.Sprintf("made the same %s call %d times in a row", p.Name, streak.repeats))
		return loopPause, repeated
	case wait && g.waits >= limits.WaitRearmPause:
		waiting.text, waiting.note = pauseTexts(product, fmt.Sprintf("re-armed a wait (Monitor, Cron or sleep) %d times with no progress", g.waits))
		return loopPause, waiting
	case streak.repeats >= limits.RepeatedCallWarn && !streak.warnedRepeat:
		streak.warnedRepeat = true
		repeated.text = fmt.Sprintf("%s guardrail: your last %d tool calls were the same %s call with the same input. Repeating it will not change the result. Try a different approach, or stop and tell the user what is blocking you. If the repetition continues, %s will pause this run for the user.", product, streak.repeats, p.Name, product)
		return loopWarn, repeated
	case wait && g.waits >= limits.WaitRearmWarn && !g.warnedWait:
		g.warnedWait = true
		waiting.text = fmt.Sprintf("%s guardrail: you have re-armed a wait (Monitor, Cron or sleep) %d times with no progress in between. More waiting will not unblock this. Stop waiting: tell the user what you are waiting for and why, then end your turn. If the waiting continues, %s will pause this run for the user.", product, g.waits, product)
		return loopWarn, waiting
	}
	return loopOK, loopFinding{}
}

// pauseTexts are what a pause tells the user, and what it tells the agent when the user has already written.
func pauseTexts(product, cause string) (text, note string) {
	return fmt.Sprintf("%s paused this run: the agent %s. Send a message to continue.", product, cause),
		fmt.Sprintf("[%s: your previous turn was stopped because you %s. The next message was sent before that.]\n\n", product, cause)
}

// trackCall records whether the call's result can count as progress and
// counts it when it re-arms a wait.
func (g *loopGuard) trackCall(id string, call toolCall, wait bool) {
	if g.kinds == nil {
		g.kinds = make(map[string]bool)
	}
	g.kinds[id] = !wait && !observeTools[call.name] && (!call.shell || !isLookOnlyCommand(call.command))
	if wait {
		g.waits++
	}
	if call.name == evoProgramTool {
		if g.programs == nil {
			g.programs = make(map[string]bool)
		}
		g.programs[id] = true
	}
}

// count extends the streak when call matches the last one.
func (s *callStreak) count(id string, call toolCall, wait bool) {
	if call.key == s.lastCall {
		s.repeats++
	} else {
		s.lastCall, s.lastResult, s.repeats, s.warnedRepeat = call.key, "", 1, false
	}
	s.lastID, s.lastWait = id, wait
}

// result starts the streak again when the latest call has another result than
// the one before it.
func (s *callStreak) result(p ToolResultPayload) {
	if p.ToolUseID != s.lastID {
		return
	}
	result := fmt.Sprint(p.IsError, "\x00", p.Content)
	if s.repeats > 1 && result != s.lastResult && !s.lastWait {
		s.repeats, s.warnedRepeat = 1, false
	}
	s.lastResult = result
}

// applyLoopGuard acts on the guard's verdict for one event. A warning is
// recorded as a guardrail_warning event and sent to the model as a user
// message; a pause stops the turn. Messages that wait for the agent answer the
// pause, so the next turn starts with them. Without any the run is idle for the
// user, and a run error asks for a message.
func (reg *Registry) applyLoopGuard(ctx context.Context, s *session, ev Event) {
	// A user's stop is ending the session. A pause would wait for the next one, which only this drain can start.
	if s.handoff.Load() != nil {
		return
	}
	verdict, finding := s.guard.observe(ev, reg.limits(s), reg.brand.ProductName())
	switch verdict {
	case loopWarn:
		reg.logger.Warn(ctx, "Loop guard warning sent to the agent",
			logging.Field{Key: "run_id", Value: s.runID},
			logging.Field{Key: "kind", Value: finding.kind},
			logging.Field{Key: "count", Value: finding.count},
			logging.Field{Key: "tool", Value: finding.tool},
		)
		if warning, err := newEvent(EventTypeGuardrailWarning, GuardrailWarningPayload{Kind: finding.kind, Count: finding.count, Tool: finding.tool}); err == nil {
			reg.pushEvent(ctx, s.runID, warning)
		}
		// Every runtime reads a message sent mid-turn at its next step: Claude Code
		// from stdin, Codex through turn/steer, Evo through its steering request.
		if err := s.runner.Prompt(ctx, finding.text); err != nil {
			reg.logger.Warn(ctx, "Failed to send loop guard warning",
				logging.Field{Key: "run_id", Value: s.runID},
				logging.Field{Key: "error", Value: err.Error()},
			)
		}
	case loopPause:
		s.guard.reset()
		s.guardStopped.Store(true)
		// The turn can have ended while its last events waited here. Only a stopped turn is the guard's stop.
		goesOn := false
		stopped, err := reg.stopTurn(ctx, s.runID, func(r Runner) (err error) {
			goesOn, err = r.Pause(ev, finding.note)
			return err
		})
		if err != nil {
			reg.logger.Warn(ctx, "Failed to pause a looping run",
				logging.Field{Key: "run_id", Value: s.runID},
				logging.Field{Key: "error", Value: err.Error()},
			)
		}
		if !stopped {
			s.guardStopped.Store(false)
			return
		}
		s.guardGoesOn = goesOn
		if goesOn {
			reg.logger.Info(ctx, "A looping run goes on with the messages that waited", logging.Field{Key: "run_id", Value: s.runID})
			return
		}
		// Before the turn_stopped of this stop, which this goroutine pushes next.
		reg.emitRunError(ctx, s.runID, events.RunErrorLoopDetected, finding.text)
	}
}

// turnStoppedByGuardrail is the turn_stopped reason for a loop-guard pause.
const turnStoppedByGuardrail = "guardrail"

// labelGuardStop records the turn_stopped that a loop-guard pause causes with
// the guardrail as its reason. Runners report every stop as the user's.
func (s *session) labelGuardStop(ev Event) Event {
	if ev.Type != EventTypeTurnStopped || !s.guardStopped.Swap(false) {
		return ev
	}
	stop, err := newEvent(EventTypeTurnStopped, TurnStoppedPayload{Reason: turnStoppedByGuardrail})
	if err != nil {
		return ev
	}
	return stop
}
