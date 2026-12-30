package sessionmanager

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const (
	// sandboxWaitLimit is how long a run that a trigger started waits for its sandbox while the host has no memory or
	// keelgate-agents gives no answer. Nobody is there to start such a run again. The wait does not count for the
	// provision budget. A run with a person in it waits within the budget.
	sandboxWaitLimit = 24 * time.Hour
	// provisionHold is how long one tool call waits for a sandbox. It is below the timeout of keelgate-runtime-mcp and
	// keelgate-shell (720s), and above the default provision budget (600s) with the egress canary (90s).
	provisionHold = 700 * time.Second
	// commandHold is how long a shell command waits for a sandbox that has no room yet. Harnesses end a command after two
	// minutes unless the model asks for more, and the model then reads no reason.
	commandHold = 90 * time.Second
)

// errSandboxPending answers a tool call that ends before its sandbox is there. The provision goes on, and the next call
// joins it.
var errSandboxPending = errors.New("the sandbox is not ready yet")

// sandboxWait is what a run's provision waits for before keelgate-agents can start on it.
type sandboxWait struct {
	since  time.Time
	reason string
	// long marks a wait of up to sandboxWaitLimit.
	long bool
	// told is set once the run's log names the reason.
	told bool
}

// noteWait records that the run waits for reason after err, for the run's log and for the calls that end before the wait.
func (reg *Registry) noteWait(ctx context.Context, s *session, w sandboxWait, reason string, err error) sandboxWait {
	if w.reason != reason {
		w.reason, w.told = reason, false
		reg.logger.Info(ctx, "The sandbox has to wait", logging.Field{Key: "run_id", Value: s.runID},
			logging.Field{Key: "reason", Value: reason}, logging.Field{Key: "error", Value: err.Error()})
	}
	seen := w
	s.sandboxWait.Store(&seen)
	// While keelgate-agents is away it does not take the status either, so it is told once it can be.
	w.told = w.told || reg.sandboxStatus(ctx, s.runID, SandboxPhaseProvisioning, w.since, reason)
	return w
}

// waitReason says what a provision waits for after err, or "" when err is an answer to it.
func waitReason(err error) string {
	switch {
	case unschedulableReason(err) != "":
		return "waiting for memory on the host"
	case errors.Is(err, errUnanswered):
		return "waiting for the platform to answer"
	}
	return ""
}

// provisionTime is what one provision may still take. A wait comes out of wait when the run has a long one, and out of
// budget otherwise.
type provisionTime struct {
	budget, wait time.Duration
	long         bool
	mark         time.Time
}

// spend takes the time since the last call off what is left.
func (p *provisionTime) spend(waiting bool) {
	now := time.Now()
	if waiting && p.long {
		p.wait -= now.Sub(p.mark)
	} else {
		p.budget -= now.Sub(p.mark)
	}
	p.mark = now
}

func (p *provisionTime) over() bool { return p.budget <= 0 || p.long && p.wait <= 0 }

// waitFor is how long a pause of d may take in a wait.
func (p *provisionTime) waitFor(d time.Duration) time.Duration {
	if p.long {
		return min(d, p.wait)
	}
	return min(d, p.budget)
}

// awaitSandbox provisions the run's sandbox and waits for it as long as a tool call may. command marks a call from a
// shell command, which can wait less. The provision outlives the call, and an equal request joins it.
func (reg *Registry) awaitSandbox(ctx context.Context, runID, environment string, replace, command bool) (string, error) {
	// Only runs this instance hosts: loopback tells the /internal routes that the
	// caller is in this container, not which run it belongs to.
	reg.mu.RLock()
	s, ok := reg.sessions[runID]
	reg.mu.RUnlock()
	if !ok {
		return "", ErrSessionNotFound
	}
	done := s.provisions.DoChan(fmt.Sprintf("%t %s", replace, environment), func() (any, error) {
		jobCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		defer cancel()
		if s.runCtx != nil {
			defer context.AfterFunc(s.runCtx, cancel)()
		}
		s.provisionStarted()
		endpoint, err := reg.provisionSandbox(jobCtx, s, environment, replace)
		reg.provisionEnded(jobCtx, s, err)
		return endpoint, err
	})
	hold := time.NewTimer(reg.provisionHold)
	defer hold.Stop()
	var short <-chan time.Time
	if command {
		ticker := time.NewTicker(reg.commandHold)
		defer ticker.Stop()
		short = ticker.C
	}
	for {
		select {
		case r := <-done:
			endpoint, _ := r.Val.(string)
			return endpoint, r.Err
		case <-hold.C:
			return "", s.pendingError()
		case <-short:
			if w := s.sandboxWait.Load(); w != nil && w.long {
				return "", s.pendingError()
			}
		}
	}
}

// pendingError tells the agent that its sandbox is on its way and how to wait on. The time in it changes with each call,
// so that the loop guard does not take the calls for a loop.
func (s *session) pendingError() error {
	w := s.sandboxWait.Load()
	if w == nil {
		return fmt.Errorf("%w. Nothing is lost. Call provision_sandbox again to wait for it", errSandboxPending)
	}
	then := ""
	if w.long {
		then = ". If you end your turn instead, the run waits by itself and you are told when the sandbox is ready"
	}
	return fmt.Errorf("%w: %s for %s so far. Nothing is lost. Call provision_sandbox again to wait on, then repeat what needs the sandbox%s",
		errSandboxPending, w.reason, time.Since(w.since).Round(time.Second), then)
}

// keepAlive reports the run alive until ctx ends. keelgate-agents fails a run that is silent for 15 minutes. After an
// outage the report must come before its next look, so a report it did not take is repeated after retry.
func (reg *Registry) keepAlive(ctx context.Context, runID string, retry time.Duration) {
	for ctx.Err() == nil {
		next := reg.workHeartbeat
		if err := reg.notifier.Notify(ctx, runID, Event{Type: EventTypeWorkHeartbeat}); err != nil {
			next = min(retry, next)
		}
		pause(ctx, next)
	}
}

func (s *session) provisionStarted() {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	s.provisioning++
}

// Prompts that start the next turn of an agent that ended its turn while its sandbox was on its way.
const (
	sandboxReadyPrompt   = "Your sandbox is ready. Continue from where you stopped."
	sandboxPendingPrompt = "Your sandbox is not ready yet. Continue from where you stopped: call provision_sandbox again to get it."
)

// provisionEnded wakes the agent of a run that had ended its turn to wait for this provision.
func (reg *Registry) provisionEnded(ctx context.Context, s *session, err error) {
	s.waitMu.Lock()
	s.provisioning--
	wake := s.turnWaits && s.provisioning == 0
	if wake {
		s.turnWaits = false
	}
	s.waitMu.Unlock()
	if !wake || ctx.Err() != nil {
		return
	}
	if !errors.Is(err, ErrSandboxLost) {
		prompt := sandboxReadyPrompt
		if err != nil {
			prompt = sandboxPendingPrompt
		}
		sendErr := s.runner.Prompt(ctx, prompt)
		if sendErr == nil {
			return
		}
		reg.logger.Warn(ctx, "Failed to tell the agent about its sandbox",
			logging.Field{Key: "run_id", Value: s.runID}, logging.Field{Key: "error", Value: sendErr.Error()})
	}
	s.endWait()
}

// endWait has the drain end the turn that waited for a sandbox.
func (s *session) endWait() {
	select {
	case s.rearm <- s.messages.Load():
	default:
	}
}

// stopWaiting sends a run idle whose agent ended its turn and waits for its sandbox, and reports whether there was one: a
// person stopped it, and no turn runs that could be stopped.
func (s *session) stopWaiting() bool {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	if !s.turnWaits {
		return false
	}
	s.turnWaits = false
	s.personStopped.Store(true)
	s.endWait()
	return true
}

// waitsForSandbox reports whether a provision is under way, and if so notes that the turn has ended without it.
func (s *session) waitsForSandbox() bool {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	s.turnWaits = s.provisioning > 0
	return s.turnWaits
}

// mayIdle reports whether a run whose turn ended goes idle. In a run that a trigger started nobody replies, so the idle
// timer would end it as completed. While its sandbox is on its way it stays active, and without one it fails. A run that a
// person wrote to or stopped goes idle, for the person to answer.
func (reg *Registry) mayIdle(ctx context.Context, s *session) bool {
	if !s.triggered.Load() || s.personStopped.Load() {
		return true
	}
	if s.waitsForSandbox() {
		reg.logger.Info(ctx, "Turn ended before the sandbox was ready, staying active", logging.Field{Key: "run_id", Value: s.runID})
		return false
	}
	if !s.sandboxLost.Load() {
		return true
	}
	// A replacement that failed can leave the sandbox before it in use.
	if sb, ok := reg.sandboxFromDisk(s.runID); ok && reg.checkExecToken(ctx, sb) == nil {
		return true
	}
	reg.failWithoutSandbox(ctx, s)
	return false
}

// failWithoutSandbox closes the session so teardown ends the run failed with sandbox_lost.
func (reg *Registry) failWithoutSandbox(ctx context.Context, s *session) {
	reg.logger.Error(ctx, "Agent turn ended without a sandbox, failing the run", logging.Field{Key: "run_id", Value: s.runID})
	message := "The run had no sandbox to work in and could not get one, so its work is not finished."
	if cause, _ := s.lostReason.Load().(string); cause != "" {
		message += " " + cause
	}
	s.failure.Store(&RunErrorPayload{Code: events.RunErrorSandboxLost, Message: message + " Start a new run to try again.", Ended: true, CutOff: true})
	s.cancel()
	_ = s.runner.Close()
}
