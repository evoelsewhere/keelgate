package sessionmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/canary"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/execauth"
	execpb "github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/proto"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	smclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/sync/singleflight"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const execTokenCheckTimeout = 5 * time.Second

// egressCanaryMaxWait is the upper bound for waiting on egress to settle after
// a sandbox container is ready. The enforcement proxy must first learn the new
// container's address and identity, so agents never receive the "ready" signal
// until a real outbound call can actually succeed.
const egressCanaryMaxWait = 90 * time.Second

// egressCanaryInterval is the retry interval for the egress canary probe.
const egressCanaryInterval = 5 * time.Second

// egressCanaryResult is how the egress readiness check ended.
type egressCanaryResult string

const (
	egressCanaryPassed egressCanaryResult = "passed"
	// egressCanarySkipped means the check does not apply: the agent has no host to probe.
	egressCanarySkipped  egressCanaryResult = "skipped"
	egressCanaryTimedOut egressCanaryResult = "timed_out"
)

// canaryHostPattern admits the hosts the canary command takes.
var canaryHostPattern = canary.HostPattern

// egressCanaryCommand is the shell command run inside the sandbox to check outbound egress to host, which must
// already match canaryHostPattern.
func egressCanaryCommand(host string) string {
	command, _ := canary.Command(host)
	return command
}

// stopNote prefixes the first message after an interrupt. Without it the
// resumed model sees only the harness's tool-rejection text and reads the stop
// as the user refusing its work.
func stopNote(product string) string {
	return "[" + product + ": the user stopped your previous turn before it finished. That was their choice, not a tool error or a refusal. Their next message follows.]\n\n"
}

// tasksEndedNote prefixes the first message after endWork, for an agent that still counts on its background tasks.
func tasksEndedNote(product string) string {
	return "[" + product + ": the background tasks of your previous turns ran for too long and were ended. The next message follows.]\n\n"
}

// tasksStoppedNote prefixes the first message after a stop that ended background work. It stands in for stopNote: the
// agent's turn may have ended long before the stop.
func tasksStoppedNote(product string) string {
	return "[" + product + ": the user pressed Stop, which ended your background tasks and any turn that was still running. That was their choice, not a tool error or a refusal. Their next message follows.]\n\n"
}

// Why the platform ends the agent process while it still has background tasks.
const (
	tasksKept int32 = iota
	tasksOverLimit
	tasksStoppedByUser
)

var (
	ErrSessionNotFound = errors.New("session not found")
	ErrSessionExists   = errors.New("session already exists")
	// ErrResuming means a call arrived while the session was starting, or resuming
	// after an interrupt, and that did not finish within resumeWaitTimeout.
	ErrResuming = errors.New("session is starting or resuming")
	// ErrDraining refuses a new session on an instance that is shutting down.
	ErrDraining = errors.New("session-manager is draining")
	// ErrStartAborted means the session was closed, or killed for memory, while it started.
	ErrStartAborted = errors.New("the session was closed while it started")
	// ErrSandboxIncomplete means keelgate-agents answered without both halves of the
	// descriptor. An endpoint with no token cannot be used, so it is not cached.
	ErrSandboxIncomplete = errors.New("sandbox response missing endpoint or exec token")
)

const (
	// sessionStartLimit bounds a session start: initialize, the new or resumed session and its mode.
	sessionStartLimit = smclient.SessionStartLimit
	// closeReportWait is how long a close waits for the report of the run's end. The report goes on without it.
	closeReportWait = time.Second
	// stoppedTurnWait is how long a stop that also ends background work waits for the cancelled turn to end.
	stoppedTurnWait = 10 * time.Second
	// finalReportWait is how long CloseAll waits for the reports of the runs' ends. The engine kills the container
	// after its stop timeout.
	finalReportWait = 10 * time.Second
	closePushWait   = finalReportWait / 2
	// reportAgainWait is the pause before a report keelgate-agents did not take for reportOutageLimit is made again.
	reportAgainWait = 5 * time.Second
)

// resumeWaitTimeout bounds how long a call waits for a session to start, or to
// resume after an interrupt. A variable so tests can shorten it.
var resumeWaitTimeout = 30 * time.Second

// SessionConfig holds parameters for creating a new session.
type SessionConfig struct {
	Record      *StartRecord
	RunID       string
	AgentTypeID string
	TenantID    string
	Runner      Runner
	// Model is the effective model the agent runs with; used to generate the
	// run's task summary with the same model. Empty disables summarization.
	Model string
	// InferenceURL is the per-run inference base ({gateway}/run/{runID}) the agent
	// uses. The summary call reuses it so it inherits the agent's platform
	// token, OPA grant, and per-run budget. Empty disables summarization.
	InferenceURL string
	// MessagesAPI marks a run whose harness speaks the Messages API, which the
	// summary call then uses too.
	MessagesAPI bool
	// Guardrails are this run's thresholds; unset fields take the registry's.
	Guardrails Guardrails
	// IdleTimeout is how long the session may sit idle before it closes. Zero
	// takes the registry's, from session.idleTimeoutSecs.
	IdleTimeout time.Duration
	// Triggered marks a run a trigger started.
	Triggered bool
}

// session represents one active run backed by a CLI subprocess.
type session struct {
	tenantID         string
	agentTypeID      string
	record           *StartRecord
	runID            string
	runner           Runner
	startedAt        time.Time       // when the run started; the pressure monitor kills the newest first
	runCtx           context.Context // canceled when the session closes
	cancel           context.CancelFunc
	done             chan struct{}
	model            string
	inferenceURL     string
	messagesAPI      bool
	summarizeOnce    sync.Once   // ensures only the first user message triggers summarization
	intentionalClose atomic.Bool // true when closed by timeout or explicit request
	cutByShutdown    atomic.Bool // true when a drain hit its deadline, which fails the run
	interruptClose   atomic.Bool // true when stopped by user interrupt: leaves run idle, not completed
	// handoff is set while an interrupted session's resume is in flight and closed
	// once the registry holds the resumed session, or none. Senders wait on it.
	handoff atomic.Pointer[chan struct{}]
	// stopWork tells the drain, which closes handoff again if no work is left, that a stop found work in flight.
	stopWork chan struct{}
	// drained is set once the process has ended, after which no stop claims the session. reg.mu guards it.
	drained bool
	// starting is set while the runner starts and closed once the start is over. Callers wait on it.
	starting atomic.Pointer[chan struct{}]
	// reported is closed once the run's end has been reported, or given up on.
	reported chan struct{}
	// sending counts the messages on their way to the runner, and messages those ever taken: the idle
	// timer closes a session only when neither moved since it was armed.
	sending, messages atomic.Int64
	// messaged tells the drain a message was taken, so the idle timer stops before the turn's first
	// event: a provider retrying for minutes emits no turn activity.
	messaged chan struct{}
	isIdle   atomic.Bool // true when the agent has completed a turn and is waiting for input
	// resend fires when the last report of isIdle, which keelgate-agents did not take, is to be made again. It is nil
	// without one. Only the drain uses it.
	resend          <-chan time.Time
	budgetExhausted atomic.Bool // true when the runner surfaced a BUDGET_EXCEEDED rejection — run ends budget_exhausted, not failed
	stoppedByUser   atomic.Bool // true on a session resumed after an interrupt, until the next message carries stopNote
	// resumed is set on a session that takes the place of a stopped one. It does not change.
	resumed bool
	// tasksEnded says why a session's background tasks are ended. It stays set on the session resumed after it until
	// the next message carries the note.
	tasksEnded atomic.Int32
	// idleTimeout is how long the session may sit idle, in nanoseconds. A person
	// messaging a trigger run changes it, so it is read when the timer is armed.
	idleTimeout atomic.Int64
	// rearm tells drain that the work holding the session active has ended. It carries the count of
	// messages at that moment: a later message has started a turn.
	rearm chan int64
	// held is set when a turn ended with work in flight, so no idle timer is armed.
	// activity counts the turn events seen, to tell a quiet session from a waking one.
	held     atomic.Bool
	activity atomic.Int64
	// lastActive is when the harness last did something, in Unix nanoseconds. workOverdue tells the drain that only
	// background work has held the session for longer than its limit.
	lastActive  atomic.Int64
	workOverdue chan struct{}
	// sandbox is this run's descriptor, once provisioned. Kept in memory because
	// the copy in the workspace is one the agent can delete.
	sandbox atomic.Value // Sandbox
	// sandboxLost makes provision requests fail fast once the sandbox could not
	// be replaced, until the user's next message. lostAttempts is how many
	// attempts that took; sandboxEpoch counts user messages, so a retry that
	// fails after the user replied does not re-block them. lostReason is
	// why provisioning ended, as a sentence, or empty when the error names no cause.
	guardrails   Guardrails // this run's thresholds, before the registry's fallback
	sandboxLost  atomic.Bool
	lostAttempts atomic.Int64
	lostReason   atomic.Value // string
	sandboxEpoch atomic.Int64
	lostMu       sync.Mutex // orders userReplied against markSandboxLost
	provisionMu  sync.Mutex
	// provisions joins equal sandbox requests. sandboxWait is what the provision under way waits for, nil while it waits
	// for nothing. waitMu guards provisioning, the provisions under way, and turnWaits, which is set when the turn of a
	// trigger's run ended before them.
	provisions   singleflight.Group
	sandboxWait  atomic.Pointer[sandboxWait]
	waitMu       sync.Mutex
	provisioning int
	turnWaits    bool
	// personStopped is set when a person stopped the latest turn, until the next message.
	personStopped atomic.Bool
	// guardStopped is set while a loop-guard pause is in flight, so the runner's
	// turn_stopped is recorded as the guardrail's stop, not the user's.
	guardStopped atomic.Bool
	// guardGoesOn is set with guardStopped when the next turn starts with messages that waited. Only the drain uses it.
	guardGoesOn bool
	guard       loopGuard
	emptyTurns  emptyTurnGuard
	// failure is the run_error teardown records when the session closed to fail
	// the run. Unset means the process exited on its own.
	failure atomic.Pointer[RunErrorPayload]
	// failureSent is set when the run already reported why it failed.
	failureSent atomic.Bool
	// triggered is set for a run a trigger started, until a person messages it.
	// A turn that errors with no output fails only such a run.
	triggered atomic.Bool
}

// Registry manages all active sessions for this session-manager instance.
type Registry struct {
	logger     logging.Logger
	workspaces string // base path for workspace directories
	notifier   Notifier
	// brand supplies the product name for text sent to the agent.
	brand       productNamer
	summarizer  *summarizer
	idleTimeout time.Duration
	guardrails  Guardrails
	// workGrace is workIdleGrace, a field so tests can shorten it.
	workGrace time.Duration
	// workHeartbeat is workHeartbeatEvery, a field so tests can shorten it.
	workHeartbeat time.Duration
	// workLimit and triggeredWorkLimit bound background work after a turn, see workHoldLimit. Tests shorten them.
	workLimit, triggeredWorkLimit time.Duration
	// startLimit bounds a session start. closeReportWait is how long a close waits for the report of the run's end,
	// and finalReportWait how long CloseAll waits for the reports before the instance stops. Tests shorten them.
	startLimit, closeReportWait, finalReportWait, closePushWait time.Duration
	// stopTurnWait is stoppedTurnWait, a field so tests can shorten it.
	stopTurnWait time.Duration
	// reportAgainWait is the pause before a report not taken is made again. The holds and the limit bound the wait for
	// a sandbox, see sandboxWaitLimit. Tests shorten them.
	reportAgainWait, provisionHold, commandHold, sandboxWaitLimit time.Duration
	// draining is set on SIGTERM. The instance then takes no new sessions and reports itself unhealthy.
	draining atomic.Bool
	mu       sync.RWMutex
	sessions map[string]*session
	// unreported holds each session from its start until the end of its run is reported, so past its time in sessions.
	unreported map[string]*session
	// deleting holds the ended runs whose folders are being deleted, which deleteMu does one by one.
	deleting map[string]bool
	deleteMu sync.Mutex
	// reports counts the drains and the reports of runs' ends still on their way. A drain counts from before its
	// session can leave the registry, so that CloseAll also waits for one that is closing.
	reports sync.WaitGroup
}

// productNamer is the one brand method the registry calls.
type productNamer interface {
	ProductName() string
}

// NewRegistry creates a session registry.
func NewRegistry(logger logging.Logger, workspacesBase string, notifier Notifier, idleTimeout time.Duration, brand productNamer) *Registry {
	return &Registry{
		logger:        logger,
		workspaces:    workspacesBase,
		notifier:      notifier,
		brand:         brand,
		summarizer:    newSummarizer(logger),
		idleTimeout:   idleTimeout,
		guardrails:    DefaultGuardrails(),
		workGrace:     workIdleGrace,
		workHeartbeat: workHeartbeatEvery,
		startLimit:    sessionStartLimit,
		stopTurnWait:  stoppedTurnWait,
		sessions:      make(map[string]*session),
		unreported:    make(map[string]*session),
		deleting:      make(map[string]bool),

		workLimit:          workHoldLimit,
		triggeredWorkLimit: triggeredWorkHoldLimit,

		closeReportWait:  closeReportWait,
		finalReportWait:  finalReportWait,
		closePushWait:    closePushWait,
		reportAgainWait:  reportAgainWait,
		provisionHold:    provisionHold,
		commandHold:      commandHold,
		sandboxWaitLimit: sandboxWaitLimit,
	}
}

// startRecord only discloses the original record to a retry for the same agent.
func (reg *Registry) startRecord(runID, tenantID, agentTypeID string) (*StartRecord, bool) {
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	s := reg.sessions[runID]
	// A session still starting has no record to answer with yet.
	if s == nil || s.starting.Load() != nil {
		return nil, false
	}
	if s.tenantID != tenantID || s.agentTypeID != agentTypeID {
		return nil, true
	}
	return s.record, true
}

// Create starts a new session for the given run. The CLI subprocess is spawned
// immediately and begins listening for messages.
//
// The runner starts outside the registry lock, so one slow start holds up no other
// run. Until it is over the session is registered as starting: callers for the run
// wait for it, and a second Create for the run answers once it knows the outcome.
func (reg *Registry) Create(ctx context.Context, cfg SessionConfig) error {
	s, err := reg.register(ctx, cfg)
	if err != nil {
		_ = cfg.Runner.Close()
		return err
	}
	workDir := filepath.Join(reg.workspaces, cfg.RunID)
	err = reg.startRunner(s, cfg.Runner, workDir)

	reg.mu.Lock()
	// A close, a drain deadline or the memory monitor cancels the session while it starts.
	kept := reg.sessions[cfg.RunID] == s && s.runCtx.Err() == nil
	started := *s.starting.Load()
	if err == nil && kept {
		s.starting.Store(nil)
		reg.unreported[cfg.RunID] = s
		reg.reports.Go(func() { reg.drain(s.runCtx, s, cfg, false) })
		reg.mu.Unlock()
		close(started)
		reg.logger.Info(ctx, "Session created",
			logging.Field{Key: "run_id", Value: cfg.RunID},
			logging.Field{Key: "agent_type_id", Value: cfg.AgentTypeID},
			logging.Field{Key: "tenant_id", Value: cfg.TenantID},
		)
		return nil
	}
	aborted := s.runCtx.Err() != nil && !errors.Is(err, errStartTimeout)
	if reg.sessions[cfg.RunID] == s {
		delete(reg.sessions, cfg.RunID)
	}
	reg.mu.Unlock()
	s.cancel()
	switch {
	case err == nil:
		_ = cfg.Runner.Close()
		err = ErrStartAborted
	case aborted:
		err = fmt.Errorf("%w: %w", ErrStartAborted, err)
	default:
		err = fmt.Errorf("start runner: %w", err)
	}
	close(started)
	close(s.done)
	close(s.reported)
	return err
}

// register adds a starting session for the run. It waits for another start of the
// run to end, and returns ErrSessionExists when the run has a session.
func (reg *Registry) register(ctx context.Context, cfg SessionConfig) (*session, error) {
	for {
		reg.mu.Lock()
		existing, exists := reg.sessions[cfg.RunID]
		if !exists {
			break
		}
		starting := existing.starting.Load()
		reg.mu.Unlock()
		if starting == nil {
			return nil, ErrSessionExists
		}
		select {
		case <-*starting:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	defer reg.mu.Unlock()

	if reg.draining.Load() {
		return nil, ErrDraining
	}
	if reg.deleting[cfg.RunID] {
		return nil, ErrStartAborted
	}
	workDir := filepath.Join(reg.workspaces, cfg.RunID)
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return nil, fmt.Errorf("create workspace %s: %w", workDir, err)
	}

	// The session outlives the create request but stays in its trace.
	runCtx, cancel := context.WithCancel(trace.ContextWithSpanContext(context.Background(), trace.SpanContextFromContext(ctx)))

	s := newSession(cfg.Runner, runCtx, cancel)
	s.runID, s.tenantID, s.agentTypeID, s.record = cfg.RunID, cfg.TenantID, cfg.AgentTypeID, cfg.Record
	s.model, s.inferenceURL, s.messagesAPI, s.guardrails, s.startedAt = cfg.Model, cfg.InferenceURL, cfg.MessagesAPI, cfg.Guardrails, time.Now()
	s.idleTimeout.Store(int64(positiveOr(cfg.IdleTimeout, reg.idleTimeout)))
	s.triggered.Store(cfg.Triggered)
	started := make(chan struct{})
	s.starting.Store(&started)
	// Registered before the runner starts. Start spawns the agent, which calls
	// back to /internal/runs/{id}/provision-sandbox, and that route answers only
	// for runs this instance hosts — so the entry has to exist before the process that
	// asks does. A failed Start takes it back out.
	reg.sessions[cfg.RunID] = s
	return s, nil
}

// newSession is a session on runner with its channels.
func newSession(runner Runner, runCtx context.Context, cancel context.CancelFunc) *session {
	return &session{
		runner: runner, runCtx: runCtx, cancel: cancel,
		done: make(chan struct{}), reported: make(chan struct{}),
		messaged: make(chan struct{}, 1), rearm: make(chan int64, 1), workOverdue: make(chan struct{}, 1),
		stopWork: make(chan struct{}, 1),
	}
}

// errStartTimeout reports a session start past the start limit.
var errStartTimeout = errors.New("the agent was not ready within the start limit")

// startRunner starts the runner on the session's context, which it cancels when the start takes longer than the
// start limit: that ends the agent process. A start that succeeds keeps the context.
func (reg *Registry) startRunner(s *session, runner Runner, workDir string) error {
	limit := time.AfterFunc(reg.startLimit, s.cancel)
	err := runner.Start(s.runCtx, workDir)
	if limit.Stop() {
		return err
	}
	if err == nil {
		_ = runner.Close()
	}
	return errStartTimeout
}

// positiveOr returns d, or fallback when d is not positive.
func positiveOr(d, fallback time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return fallback
}

// SetIdleTimeout replaces a session's idle timeout. It applies the next time the
// session goes idle; a timer already armed keeps its deadline, and a message
// disarms it anyway.
func (reg *Registry) SetIdleTimeout(runID string, d time.Duration) error {
	reg.mu.RLock()
	s, ok := reg.sessions[runID]
	reg.mu.RUnlock()
	if !ok {
		return ErrSessionNotFound
	}
	s.idleTimeout.Store(int64(positiveOr(d, reg.idleTimeout)))
	return nil
}

// SetTriggered sets whether a run counts as started by a trigger and returns
// the previous value. A person messaging a trigger run clears it.
func (reg *Registry) SetTriggered(runID string, triggered bool) bool {
	reg.mu.RLock()
	s, ok := reg.sessions[runID]
	reg.mu.RUnlock()
	return ok && s.triggered.Swap(triggered)
}

// lookupReady returns the session for runID. It waits while the session starts, and,
// when its process exited on an interrupt and its resume is in flight, for the
// resumed session, so a call does not go to a process that is not there. It returns
// ErrSessionNotFound if the start or resume failed or was abandoned, ErrResuming if
// the wait times out, and the context error if ctx ends first.
func (reg *Registry) lookupReady(ctx context.Context, runID string) (*session, error) {
	timer := time.NewTimer(resumeWaitTimeout)
	defer timer.Stop()
	var waited *chan struct{}
	for {
		reg.mu.RLock()
		s, ok := reg.sessions[runID]
		reg.mu.RUnlock()
		if !ok {
			return nil, ErrSessionNotFound
		}
		ch := s.starting.Load()
		if ch == nil {
			ch = s.handoff.Load()
		}
		// A resumed session takes the place of the one waited for, so the same channel means it stayed.
		if ch == nil || ch == waited {
			return s, nil
		}
		select {
		case <-*ch:
			waited = ch
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return nil, ErrResuming
		}
	}
}

// Send delivers a user text message to an existing session.
//
// header is the sender line for the agent, or empty for none. It goes to the agent
// after any stop note and before text. tagged goes after text. The task summary is built from text alone.
func (reg *Registry) Send(ctx context.Context, runID, header, text string, tagged ...string) error {
	s, err := reg.lookupReady(ctx, runID)
	if err != nil {
		return err
	}
	if err := s.recordText(ctx); err != nil {
		return err
	}
	// Counted while the session is still registered: the idle timer closes it under the same lock.
	if !reg.countMessage(s) {
		return ErrSessionNotFound
	}
	defer s.sending.Add(-1)
	toAgent := header + text
	for _, block := range tagged {
		if block != "" {
			toAgent += "\n\n" + block
		}
	}
	noted := s.stoppedByUser.CompareAndSwap(true, false)
	if noted {
		toAgent = stopNote(reg.brand.ProductName()) + toAgent
	}
	ended := s.tasksEnded.Swap(tasksKept)
	switch ended {
	case tasksOverLimit:
		toAgent = tasksEndedNote(reg.brand.ProductName()) + toAgent
	case tasksStoppedByUser:
		toAgent = tasksStoppedNote(reg.brand.ProductName()) + toAgent
	}
	if err := s.runner.Send(ctx, toAgent); err != nil {
		if noted {
			s.stoppedByUser.Store(true)
		}
		if ended != tasksKept {
			s.tasksEnded.Store(ended)
		}
		return err
	}
	select {
	case s.messaged <- struct{}{}:
	default:
	}
	reg.userReplied(s)
	// The first user message is the run's task. Generate its summary once, in the
	// background, over the agent's own authorized inference path.
	s.summarizeOnce.Do(func() {
		if s.inferenceURL == "" || s.model == "" {
			return
		}
		go reg.summarizeRun(s.traceCtx(), s, text)
	})
	return nil
}

// recordText records the text the agent wrote before a message, and waits until the drain has pushed it behind its
// pieces. keelgate-agents records the message once Send returns, so the streams and a replay keep that order.
func (s *session) recordText(ctx context.Context) error {
	pushed := s.runner.RecordText()
	if pushed == nil {
		return nil
	}
	select {
	case <-pushed:
	case <-s.done: // The drain ended. countMessage then finds no session.
	case <-ctx.Done():
		return fmt.Errorf("record the text before the message: %w", ctx.Err())
	}
	return nil
}

// countMessage counts a message on its way to s and reports whether s still takes it.
func (reg *Registry) countMessage(s *session) bool {
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	if reg.sessions[s.runID] != s {
		return false
	}
	s.sending.Add(1)
	s.messages.Add(1)
	s.personStopped.Store(false)
	s.waitMu.Lock()
	s.turnWaits = false
	s.waitMu.Unlock()
	return true
}

// summarizeRun generates the run's task summary and reports it to keelgate-agents.
// Detached and best-effort: failures are logged at WARN and never affect the run.
func (reg *Registry) summarizeRun(ctx context.Context, s *session, initialMessage string) {
	ctx, cancel := context.WithTimeout(ctx, summarizerTimeout)
	defer cancel()

	summary, err := reg.summarizer.Summarize(ctx, s.inferenceURL, s.model, initialMessage, s.messagesAPI)
	if err != nil {
		reg.logger.Warn(ctx, "Run summarization failed",
			logging.Field{Key: "run_id", Value: s.runID},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return
	}
	if err := reg.notifier.SetSummary(ctx, s.runID, summary); err != nil {
		reg.logger.Warn(ctx, "Failed to report run summary",
			logging.Field{Key: "run_id", Value: s.runID},
			logging.Field{Key: "error", Value: err.Error()},
		)
	}
}

// Interrupt stops the agent's work and leaves the run idle. It signals the CLI subprocess to stop its current
// in-progress turn. A subprocess with no background work is expected to remain alive and return to its input loop, at
// which point the drain loop arms the idle timer. One with background work is ended with it, see stopBackgroundWork.
//
// If the subprocess exits despite the signal, completeDrain treats it as an
// intentional idle transition rather than a failure.
func (reg *Registry) Interrupt(ctx context.Context, runID string) error {
	s, err := reg.lookupReady(ctx, runID)
	if err != nil {
		return err
	}
	if s.stopWaiting() {
		return nil
	}
	if _, err = reg.interrupt(ctx, runID); err != nil {
		return err
	}
	reg.stopBackgroundWork(s)
	return nil
}

// stopBackgroundWork has a user's stop end the subagents and background tasks too, which would otherwise hold the run
// active and go on spending. From here a message waits for the session that takes this one's place. The drain ends
// the process once it has recorded the cancelled turn.
func (reg *Registry) stopBackgroundWork(s *session) {
	if s.workInFlight() == 0 {
		return
	}
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if reg.sessions[s.runID] != s || s.drained || s.handoff.Load() != nil || s.intentionalClose.Load() {
		return
	}
	handoff := make(chan struct{})
	s.handoff.Store(&handoff)
	s.stopWork <- struct{}{}
}

// interrupt is Interrupt, and reports whether a turn was in flight to stop.
func (reg *Registry) interrupt(ctx context.Context, runID string) (bool, error) {
	return reg.stopTurn(ctx, runID, Runner.Interrupt)
}

// stopTurn stops the turn in flight with stop, and reports whether there was one.
func (reg *Registry) stopTurn(ctx context.Context, runID string, stop func(Runner) error) (bool, error) {
	s, err := reg.lookupReady(ctx, runID)
	if err != nil {
		return false, err
	}
	s.interruptClose.Store(true)
	if err := stop(s.runner); err != nil {
		s.interruptClose.Store(false)
		if errors.Is(err, ErrNoPromptInFlight) {
			return false, nil
		}
		return false, fmt.Errorf("interrupt runner: %w", err)
	}
	reg.logger.Info(ctx, "Session interrupted",
		logging.Field{Key: "run_id", Value: runID},
	)
	return true, nil
}

// Close terminates a session and cleans up its resources. A session still starting
// stops its start.
func (reg *Registry) Close(ctx context.Context, runID string) error {
	reg.mu.Lock()
	s, ok := reg.sessions[runID]
	if !ok {
		reg.mu.Unlock()
		return ErrSessionNotFound
	}
	// Set under the lock that the drain reads it with before it resumes a stopped session.
	s.intentionalClose.Store(true)
	if starting := s.starting.Load(); starting != nil {
		s.cancel()
		reg.mu.Unlock()
		// The start gives up with its context, and Create removes the session.
		<-*starting
		return nil
	}
	delete(reg.sessions, runID)
	reg.mu.Unlock()

	s.cancel()
	closeErr := s.runner.Close()
	// The drain ends and the run's end is reported before the close returns, unless keelgate-agents is away: a report
	// then repeats, and both go on alone.
	waitCtx, cancelWait := context.WithTimeout(ctx, reg.closeReportWait)
	defer cancelWait()
	for _, over := range []<-chan struct{}{s.done, s.reported} {
		select {
		case <-over:
		case <-waitCtx.Done():
		}
	}
	if closeErr != nil {
		return closeErr
	}
	reg.logger.Info(ctx, "Session closed", logging.Field{Key: "run_id", Value: runID})
	return nil
}

// Drain stops new sessions and returns when every session has ended or ctx ends.
// The runtime's drain grace period caps the wait.
func (reg *Registry) Drain(ctx context.Context, poll time.Duration) {
	reg.draining.Store(true)
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for reg.ActiveCount() > 0 {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// CloseAll ends every session as failed. A drain that hits its deadline uses it, and waits up to finalReportWait for
// the reports of the runs' ends.
func (reg *Registry) CloseAll(ctx context.Context) {
	reg.mu.RLock()
	ids := slices.Collect(maps.Keys(reg.sessions))
	for _, s := range reg.sessions {
		s.cutByShutdown.Store(true)
	}
	reg.mu.RUnlock()
	// At once, so one slow close does not spend the others' time.
	var closing sync.WaitGroup
	for _, id := range ids {
		closing.Go(func() {
			if err := reg.Close(ctx, id); err != nil && !errors.Is(err, ErrSessionNotFound) {
				reg.logger.Warn(ctx, "close session at drain deadline failed",
					logging.Field{Key: "run_id", Value: id}, logging.Field{Key: "error", Value: err.Error()})
			}
		})
	}
	closing.Wait()
	reported := make(chan struct{})
	go func() {
		reg.reports.Wait()
		close(reported)
	}()
	select {
	case <-reported:
	case <-time.After(reg.finalReportWait):
		reg.logger.Warn(ctx, "some runs' ends were not reported before the instance stops")
	}
}

// Draining reports whether the instance is shutting down.
func (reg *Registry) Draining() bool { return reg.draining.Load() }

// ActiveCount returns the number of currently active sessions.
func (reg *Registry) ActiveCount() int {
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	return len(reg.sessions)
}

// Sandbox is what keelgate-agents returns for a provisioned sandbox: where its exec
// server listens, and the token that server requires.
type Sandbox struct {
	Endpoint  string `json:"endpoint"`
	ExecToken string `json:"exec_token"`
	// CanaryHost is a host the agent may reach, probed before the sandbox is
	// handed over. Empty when the agent has none, which skips the probe.
	CanaryHost string `json:"canary_host,omitempty"`
	// Software is what the agent is told about the sandbox's tools and services, empty without any.
	Software string `json:"software,omitempty"`
}

// ProvisionSandbox requests keelgate-agents to provision a sandbox container for the
// given run, then writes the returned gRPC endpoint and exec token under
// $workspaces/{runID}/.sandbox-exec/ so keelgate-shell can discover both.
//
// The token goes in the run's workspace because Landlock already confines each
// agent to its own directory, putting a sibling run's token out of reach.
//
// After a fresh provision, ProvisionSandbox gates on egress readiness: it probes
// outbound connectivity from inside the sandbox (via its gRPC exec server) and
// retries until a canary request to one of the agent's own allowed hosts gets an
// answer or the wait runs out. An agent with no named host skips the probe. Without the gate
// a git clone right after the provision could fail, and agents fell back to git-init.
func (reg *Registry) ProvisionSandbox(ctx context.Context, runID string, environment string, replace bool) (string, error) {
	return reg.awaitSandbox(ctx, runID, environment, replace, false)
}

// provisionSandbox is one provision of ProvisionSandbox.
func (reg *Registry) provisionSandbox(ctx context.Context, s *session, environment string, replace bool) (string, error) {
	runID := s.runID
	// One provision per run at a time: parallel Bash calls that all find the
	// sandbox dead then share one replacement instead of racing for several.
	s.provisionMu.Lock()
	defer s.provisionMu.Unlock()

	// A named environment or a replacement always asks keelgate-agents, and so does a sandbox with software: a service
	// that stopped is started again there, and the agent is told of it.
	if environment == "" && !replace && reg.softwareGuide(runID) == "" {
		if endpoint, ok := reg.cachedSandbox(ctx, runID); ok {
			return endpoint, nil
		}
	}

	runDir, pathsOK := reg.runDir(runID)
	if !pathsOK {
		return "", fmt.Errorf("run id %q is not a single path segment", runID)
	}

	started := time.Now()
	reg.sandboxStatus(ctx, runID, SandboxPhaseProvisioning, started, "")
	sandbox, err := reg.provision(ctx, s, environment, replace)
	if err != nil {
		phase, msg := provisionOutcome(err)
		reg.sandboxStatus(ctx, runID, phase, started, msg)
		return "", err
	}

	reg.sandboxStatus(ctx, runID, SandboxPhaseContainerReady, started, "")

	// Gate on egress readiness before handing the endpoint to the agent.
	// The container runs and its gRPC exec server accepts connections, but the
	// enforcement proxy may not know it yet. Returning before a call out succeeds
	// makes the agent's first git/GitHub calls fail, the failure that triggered
	// orphan-branch PRs in issue #161.
	result, canaryErr := reg.awaitEgressReady(ctx, runID, sandbox)
	egressPhase, egressNote := SandboxPhaseEgressReady, ""
	switch result {
	case egressCanarySkipped:
		egressPhase, egressNote = SandboxPhaseEgressSkipped, "egress check does not apply to this agent"
	case egressCanaryTimedOut:
		egressPhase, egressNote = SandboxPhaseEgressSkipped, "egress check did not pass in time"
		reg.logger.Warn(ctx, "Egress canary did not pass within timeout — proceeding anyway",
			logging.Field{Key: "run_id", Value: runID},
			logging.Field{Key: "error", Value: canaryErr.Error()},
		)
		// Non-fatal: if the canary times out (e.g. no outbound access configured,
		// or the context was canceled), hand back the endpoint unchanged so the
		// agent can still run local-only work. The agent will retry git operations
		// on its own if they fail.
	}
	if err := writeSandboxDescriptor(runDir, sandbox); err != nil {
		reg.sandboxStatus(ctx, runID, SandboxPhaseFailed, started, "sandbox provisioning failed")
		return "", err
	}
	if err := writeSoftwareGuide(runDir, sandbox.Software); err != nil {
		// The provision's own answer still names the services.
		reg.logger.Warn(ctx, "Writing the sandbox's software file failed",
			logging.Field{Key: "run_id", Value: runID}, logging.Field{Key: "error", Value: err.Error()})
	}
	// Recorded only once the agent can use the sandbox, so the log never ends
	// on a success phase for a provision that failed.
	reg.sandboxStatus(ctx, runID, egressPhase, started, egressNote)
	reg.rememberSandbox(runID, sandbox)
	return sandbox.Endpoint, nil
}

// provisionOutcome is what the run records of a provision that gave no sandbox. The error names internal addresses, and
// anyone who can read the run reads the event.
func provisionOutcome(err error) (phase, message string) {
	if errors.Is(err, ErrSandboxPreparing) {
		return SandboxPhaseProvisioning, "the environment's software or setup script takes longer"
	}
	// A refused environment choice keeps its message for the agent.
	message = "sandbox provisioning failed"
	if errors.Is(err, ErrEnvironmentRejected) {
		message = err.Error()
	}
	if reason := unschedulableReason(err); reason != "" {
		message = reason
	}
	if detail := notReadyDetail(err); detail != "" {
		message = "sandbox container did not become ready: " + detail
	}
	if errors.Is(err, errUnanswered) {
		message = "the platform did not answer"
	}
	return SandboxPhaseFailed, message
}

func (reg *Registry) cachedSandbox(ctx context.Context, runID string) (string, bool) {
	disk, ok := reg.sandboxFromDisk(runID)
	if !ok {
		return "", false
	}
	if err := reg.checkExecToken(ctx, disk); err != nil {
		reg.logger.Warn(ctx, "Cached sandbox did not accept its exec token, re-provisioning",
			logging.Field{Key: "run_id", Value: runID},
			logging.Field{Key: "endpoint", Value: disk.Endpoint},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return "", false
	}
	reg.logger.Info(ctx, "Sandbox endpoint cache hit",
		logging.Field{Key: "run_id", Value: runID},
		logging.Field{Key: "endpoint", Value: disk.Endpoint},
	)
	reg.rememberSandbox(runID, disk)
	return disk.Endpoint, true
}

// ListEnvironments returns keelgate-agents' list of the environments the run's agent may use.
func (reg *Registry) ListEnvironments(ctx context.Context, runID string) (json.RawMessage, error) {
	reg.mu.RLock()
	_, ok := reg.sessions[runID]
	reg.mu.RUnlock()
	if !ok {
		return nil, ErrSessionNotFound
	}
	return reg.notifier.ListEnvironments(ctx, runID)
}

// Memories passes a request of a live run about its memories on. See Notifier.
func (reg *Registry) Memories(ctx context.Context, runID, action string, body json.RawMessage) (json.RawMessage, error) {
	reg.mu.RLock()
	_, ok := reg.sessions[runID]
	reg.mu.RUnlock()
	if !ok {
		return nil, ErrSessionNotFound
	}
	return reg.notifier.Memories(ctx, runID, action, body)
}

// writeSandboxDescriptor writes the exec token, then the endpoint: keelgate-shell
// keys off the endpoint, so it never sees one whose token is still missing.
//
// The files are written through an os.Root on the run's workspace. The run can
// write its descriptor folder, and a symlink it plants there that leads out of
// its workspace is refused, so this instance's writes never land in another run.
func writeSandboxDescriptor(runDir string, sandbox Sandbox) error {
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		return fmt.Errorf("create run workspace: %w", err)
	}
	root, err := os.OpenRoot(runDir)
	if err != nil {
		return fmt.Errorf("open run workspace: %w", err)
	}
	defer root.Close()
	if err := root.MkdirAll(runfs.ExecDir, 0o700); err != nil {
		return fmt.Errorf("create sandbox dir: %w", err)
	}
	if err := root.WriteFile(filepath.Join(runfs.ExecDir, runfs.ExecTokenFile), []byte(sandbox.ExecToken), 0o600); err != nil {
		return fmt.Errorf("write exec token: %w", err)
	}
	if err := root.WriteFile(filepath.Join(runfs.ExecDir, runfs.EndpointFile), []byte(sandbox.Endpoint), 0o600); err != nil {
		return fmt.Errorf("write endpoint: %w", err)
	}
	return nil
}

// sandboxStatus reports a provisioning phase to keelgate-agents. Best-effort, and
// detached from ctx so a caller that gave up still leaves the phase recorded. It
// reports whether keelgate-agents took it.
func (reg *Registry) sandboxStatus(ctx context.Context, runID, phase string, started time.Time, message string) bool {
	ev, err := newEvent(EventTypeSandboxStatus, SandboxStatusPayload{
		Phase:     phase,
		ElapsedMs: time.Since(started).Milliseconds(),
		Message:   message,
	})
	if err != nil {
		return false
	}
	return reg.pushEvent(context.WithoutCancel(ctx), runID, ev)
}

// provision gets a sandbox from keelgate-agents. The request retries within the
// guardrail, and a final failure marks the sandbox lost.
//
// The retries outlive the caller: Claude Code kills a Bash call after its own
// timeout, and the outcome must still be recorded.
func (reg *Registry) provision(ctx context.Context, s *session, environment string, replace bool) (Sandbox, error) {
	if s.sandboxLost.Load() {
		return Sandbox{}, ErrSandboxLost
	}
	epoch := s.sandboxEpoch.Load()
	runCtx := s.runCtx
	if runCtx == nil {
		runCtx = context.Background()
	}
	sandbox, attempts, err := reg.provisionWithRetry(runCtx, s, environment, replace)
	if err == nil {
		return sandbox, nil
	}
	// A closed or replaced session is not evidence the sandbox is gone. A
	// refused environment choice leaves the sandbox as it was, and one that is
	// still being prepared is there for the next request.
	if runCtx.Err() != nil || errors.Is(err, ErrEnvironmentRejected) || errors.Is(err, ErrSandboxPreparing) {
		return Sandbox{}, err
	}
	if !reg.markSandboxLost(context.WithoutCancel(ctx), s, attempts, sandboxLostCause(err), epoch) {
		return Sandbox{}, err
	}
	return Sandbox{}, fmt.Errorf("%w: %w", ErrSandboxLost, err)
}

// rememberSandbox records the run's descriptor on its session.
func (reg *Registry) rememberSandbox(runID string, sandbox Sandbox) {
	reg.mu.RLock()
	s, ok := reg.sessions[runID]
	reg.mu.RUnlock()
	if ok {
		s.sandbox.Store(sandbox)
	}
}

// Sandbox returns the run's sandbox descriptor and whether it has one. The
// session answers first, so an agent deleting its workspace copy cannot make
// its run look like it never had one.
//
// keelgate-agents answers when this instance's memory does not, which is the case after
// a restart. Reading the run's workspace instead would answer nothing: that is
// the same file keelgate-shell has already failed to find, since it only asks when
// its own copy is missing. keelgate-agents reads the sandbox container, which outlives
// both this instance's memory and anything the agent can delete.
//
// A miss in both places reports no sandbox, the answer for a run that never
// asked for one.
func (reg *Registry) Sandbox(ctx context.Context, runID string) (Sandbox, bool, error) {
	reg.mu.RLock()
	s, ok := reg.sessions[runID]
	reg.mu.RUnlock()
	if ok {
		if sandbox, loaded := s.sandbox.Load().(Sandbox); loaded {
			return sandbox, true, nil
		}
	}

	// The error is returned rather than folded into found=false. "No sandbox"
	// tells the agent to provision one, which it may already have.
	sandbox, found, err := reg.notifier.GetSandbox(ctx, runID)
	if err != nil {
		return Sandbox{}, false, fmt.Errorf("look up sandbox: %w", err)
	}
	if !found {
		return Sandbox{}, false, nil
	}
	// Not cached: rememberSandbox stores through an existing session, and this
	// path runs when there is none. A registry-level cache would need its own
	// eviction, for a 2ms call on the rare command whose descriptor is gone.
	return sandbox, true, nil
}

// runDir returns the run's workspace directory, where its sandbox descriptor
// lives. ok is false for a run ID that is not a single path segment.
func (reg *Registry) runDir(runID string) (string, bool) {
	if !runfs.IsRunID(runID) {
		return "", false
	}
	return filepath.Join(reg.workspaces, runID), true
}

// sandboxFromDisk reads the run's sandbox descriptor out of its workspace.
// Both halves or neither: an endpoint without its token cannot be used, and a
// half-written descriptor must not read as a usable sandbox.
func (reg *Registry) sandboxFromDisk(runID string) (Sandbox, bool) {
	dir, ok := reg.runDir(runID)
	if !ok {
		return Sandbox{}, false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Sandbox{}, false
	}
	defer root.Close()
	read := func(file string) string { return readTrimmedIn(root, filepath.Join(runfs.ExecDir, file)) }
	endpoint, token := read(runfs.EndpointFile), read(runfs.ExecTokenFile)
	if endpoint == "" || token == "" {
		return Sandbox{}, false
	}
	return Sandbox{Endpoint: endpoint, ExecToken: token}, true
}

// readTrimmedIn returns the trimmed contents of a file under root, or empty if it
// cannot be read. A symlink out of root reads as empty.
func readTrimmedIn(root *os.Root, name string) string {
	return strings.TrimSpace(readSmallIn(root, name))
}

// maxWorkspaceNote bounds the files the platform reads back from a run's workspace.
const maxWorkspaceNote = 256 << 10

// readSmallIn returns the contents of a small regular file under root, or empty
// without one. The run can put anything at the name: a named pipe would hold the
// caller for ever, and an endless file would take the memory of every run here.
func readSmallIn(root *os.Root, name string) string {
	// Without O_NONBLOCK the open of a pipe waits for its writer.
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxWorkspaceNote {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(file, maxWorkspaceNote))
	if err != nil {
		return ""
	}
	return string(data)
}

// awaitEgressReady polls outbound connectivity from inside the sandbox by running
// a canary curl command via the sandbox gRPC exec server. It retries on any
// non-zero exit or exec error until the command succeeds (exit 0) or
// egressCanaryMaxWait elapses. The canary is bounded by a sub-context so
// individual probes don't outlive the overall wait budget.
func (reg *Registry) awaitEgressReady(ctx context.Context, runID string, sandbox Sandbox) (egressCanaryResult, error) {
	return reg.awaitEgressReadyWithInterval(ctx, runID, sandbox, egressCanaryInterval, egressCanaryMaxWait)
}

// awaitEgressReadyWithInterval is the testable core of awaitEgressReady.
// interval controls how long to wait between probe attempts; maxWait caps the
// total wait. Tests pass short values to avoid slow tests.
func (reg *Registry) awaitEgressReadyWithInterval(ctx context.Context, runID string, sandbox Sandbox, interval, maxWait time.Duration) (egressCanaryResult, error) {
	if !canaryHostPattern.MatchString(sandbox.CanaryHost) {
		reg.logger.Info(ctx, "Sandbox egress canary skipped: no probeable host for this agent",
			logging.Field{Key: "run_id", Value: runID},
			logging.Field{Key: "canary_host", Value: sandbox.CanaryHost},
		)
		return egressCanarySkipped, nil
	}
	command := egressCanaryCommand(sandbox.CanaryHost)
	deadline := time.Now().Add(maxWait)
	canaryCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	attempt := 0
	for {
		attempt++
		ok, execErr := reg.sandboxExec(canaryCtx, sandbox, command)
		if execErr == nil && ok {
			reg.logger.Info(ctx, "Sandbox egress canary passed",
				logging.Field{Key: "run_id", Value: runID},
				logging.Field{Key: "canary_host", Value: sandbox.CanaryHost},
				logging.Field{Key: "attempt", Value: attempt},
			)
			return egressCanaryPassed, nil
		}

		msg := "non-zero exit"
		if execErr != nil {
			msg = execErr.Error()
		}
		reg.logger.Info(ctx, "Sandbox egress canary pending — retrying",
			logging.Field{Key: "run_id", Value: runID},
			logging.Field{Key: "attempt", Value: attempt},
			logging.Field{Key: "reason", Value: msg},
		)

		select {
		case <-canaryCtx.Done():
			return egressCanaryTimedOut, fmt.Errorf("egress canary timed out after %d attempt(s): %w", attempt, canaryCtx.Err())
		case <-time.After(interval):
		}
	}
}

// sandboxExec dials the sandbox gRPC exec server, runs the given shell command,
// and returns (true, nil) when the command exits 0. A non-zero exit returns
// (false, nil); an infrastructure error (dial/stream) returns (false, err).
func (reg *Registry) sandboxExec(ctx context.Context, sandbox Sandbox, command string) (bool, error) {
	conn, err := grpc.NewClient(sandbox.Endpoint, grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()))
	if err != nil {
		return false, fmt.Errorf("dial sandbox %s: %w", sandbox.Endpoint, err)
	}
	defer conn.Close() //nolint:errcheck

	client := execpb.NewExecServiceClient(conn)
	stream, err := client.Execute(execauth.AsPlatform(execauth.WithToken(ctx, sandbox.ExecToken)), &execpb.ExecuteRequest{Command: command})
	if err != nil {
		return false, fmt.Errorf("execute in sandbox: %w", err)
	}

	exitCode := 0
	for {
		resp, recvErr := stream.Recv()
		if errors.Is(recvErr, io.EOF) {
			break
		}
		if recvErr != nil {
			return false, fmt.Errorf("receive from sandbox: %w", recvErr)
		}
		if ec, ok := resp.Output.(*execpb.ExecuteResponse_ExitCode); ok {
			exitCode = int(ec.ExitCode)
		}
	}
	return exitCode == 0, nil
}

func (reg *Registry) checkExecToken(ctx context.Context, sandbox Sandbox) error {
	if _, err := netip.ParseAddrPort(sandbox.Endpoint); err != nil {
		return fmt.Errorf("sandbox endpoint: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, execTokenCheckTimeout)
	defer cancel()
	_, err := reg.sandboxExec(ctx, sandbox, ":")
	return err
}

// drain reads events from a session's runner, persists durable events to the DB,
// pushes all events to keelgate-agents for live SSE fan-out, and manages the idle
// timeout that closes the session after inactivity.
//
// Durable events (message_complete, tool_use, tool_result) → DB + push.
// Ephemeral events (text_delta, thinking_delta, message_stop) → push only.
//
// After message_stop, an idle timer is armed. Any subsequent event from the
// runner cancels it (new turn started). If the timer fires, the session is
// closed and the run is marked completed.
//
// Runs in its own goroutine; ctx is the session-scoped context. startIdle arms
// the idle timer at once, for a session resumed after an interrupt, whose run
// the caller has already moved to idle.
func (reg *Registry) drain(ctx context.Context, s *session, cfg SessionConfig, startIdle bool) {
	defer func() {
		reg.completeDrain(s, cfg)
	}()

	var idleTimerC <-chan time.Time // nil = no timer armed (blocks in select)
	var idleTimer *time.Timer
	var armedAt int64 // the messages taken when the timer was armed

	idleTimeout := func() time.Duration { return time.Duration(s.idleTimeout.Load()) }
	startTimer := func() {
		stopTimer(idleTimer)
		armedAt = s.messages.Load()
		idleTimer = time.NewTimer(idleTimeout())
		idleTimerC = idleTimer.C
		s.isIdle.Store(true)
	}
	if startIdle {
		startTimer()
		reg.logger.Info(ctx, "Session idle timer armed",
			logging.Field{Key: "run_id", Value: cfg.RunID},
			logging.Field{Key: "idle_timeout", Value: idleTimeout().String()},
		)
	}
	armIdle := func() {
		startTimer()
		reg.reportRunState(ctx, s, true)
		reg.logger.Info(ctx, "Session idle timer armed",
			logging.Field{Key: "run_id", Value: cfg.RunID},
			logging.Field{Key: "idle_timeout", Value: idleTimeout().String()},
		)
	}
	disarmIdle := func() {
		if idleTimer != nil {
			// Timer was running — a new turn has started; log once per resumption.
			idleTimer.Stop()
			idleTimer = nil
			idleTimerC = nil
			reg.newTurn(ctx, s, cfg.RunID)
		}
	}

	go reg.watchWork(ctx, s)

	// Set while a stop that ends background work waits for the cancelled turn to end.
	var turnEndBy <-chan time.Time

	pushCtx, endPushes := withCancelGrace(ctx, reg.closePushWait)
	defer endPushes()

	events := s.runner.Events()
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}

			// The signal of a message can be queued beside the events of its turn. It is taken first: read after the
			// turn's end, it would stop the idle timer for good.
			takeMessaged(s, disarmIdle)
			s.noteStop(ev.Type)
			reg.handleTurn(ctx, s, ev, armIdle, disarmIdle)

			// A budget_exhausted run_error marks the session so teardown
			// transitions the run to budget_exhausted instead of failed —
			// and closes the session immediately: every further LLM call for
			// this run will be rejected, so idling would strand the run. When
			// the subprocess exits on its own after a budget error this just
			// accelerates the same teardown.
			if isBudgetExhausted(ev) {
				s.budgetExhausted.Store(true)
				reg.pushEvent(pushCtx, cfg.RunID, ev)
				reg.logger.Info(ctx, "Session budget exhausted — closing",
					logging.Field{Key: "run_id", Value: cfg.RunID},
				)
				s.cancel()
				_ = s.runner.Close()
				return
			}

			reg.pushEvent(pushCtx, cfg.RunID, s.labelGuardStop(ev))
			reg.applyLoopGuard(ctx, s, ev)
			if turnEndBy != nil && ev.Type == EventTypeMessageStop {
				turnEndBy = nil
				reg.endStoppedWork(pushCtx, s)
			}

		case <-s.stopWork:
			// noteStop clears interruptClose when the cancelled turn's end has been read.
			if s.interruptClose.Load() {
				turnEndBy = time.After(reg.stopTurnWait)
				continue
			}
			reg.endStoppedWork(pushCtx, s)

		case <-turnEndBy:
			turnEndBy = nil
			reg.endStoppedWork(pushCtx, s)

		case <-s.messaged:
			messageTaken(s, disarmIdle)

		case <-s.resend:
			reg.reportRunState(ctx, s, s.isIdle.Load())

		case seen := <-s.rearm:
			reg.handleRearm(ctx, s, seen, armIdle)

		case <-s.workOverdue:
			if reg.endWork(ctx, s) {
				return
			}

		case <-idleTimerC:
			if !reg.closeIdle(s, armedAt) {
				startTimer()
				continue
			}
			reg.logger.Info(ctx, "Session idle timeout — closing",
				logging.Field{Key: "run_id", Value: cfg.RunID},
				logging.Field{Key: "idle_timeout", Value: idleTimeout().String()},
			)
			s.cancel()
			_ = s.runner.Close()
			return
		}
	}
}

// endStoppedWork ends the process, and the background work with it, after a stop. The drain reads on, so what the
// process still says is recorded, and the session resumes as an idle one. A subagent that the cancelled turn waited
// for has ended with it: with no work left the process stays.
func (reg *Registry) endStoppedWork(ctx context.Context, s *session) {
	if s.workInFlight() == 0 {
		reg.releaseHandoff(s)
		return
	}
	// With no turn to cancel the harness records no stop.
	if !s.personStopped.Swap(true) {
		if stop, err := newEvent(EventTypeTurnStopped, TurnStoppedPayload{Reason: "user"}); err == nil {
			reg.pushEvent(ctx, s.runID, stop)
		}
	}
	reg.logger.Info(ctx, "Stop ends the background work",
		logging.Field{Key: "run_id", Value: s.runID},
		logging.Field{Key: "in_flight", Value: s.workInFlight()},
	)
	s.tasksEnded.Store(tasksStoppedByUser)
	_ = s.runner.Close()
}

// releaseHandoff lets the calls that wait for another session go on with this one.
func (reg *Registry) releaseHandoff(s *session) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if handoff := s.handoff.Swap(nil); handoff != nil {
		close(*handoff)
	}
}

// handleTurn arms the idle timer when ev ends a turn, and stops it when ev shows that one runs.
func (reg *Registry) handleTurn(ctx context.Context, s *session, ev Event, armIdle, disarmIdle func()) {
	switch {
	case reg.turnEnds(ctx, s, ev):
		armIdle()
	case !isStatusEvent(ev.Type):
		disarmIdle()
	}
}

// stopTimer stops t, which may be nil.
func stopTimer(t *time.Timer) {
	if t != nil {
		t.Stop()
	}
}

// reportRunState reports the run idle or active. The drain makes a report keelgate-agents did not take again, with what
// the session is by then, so that it never undoes a newer one.
func (reg *Registry) reportRunState(ctx context.Context, s *session, idle bool) {
	state, report := "active", reg.notifier.ActivateRun
	if idle {
		state, report = "idle", reg.notifier.IdleRun
	}
	err := report(ctx, s.runID)
	s.resend = nil
	if errors.Is(err, errReportNotTaken) {
		s.resend = time.After(reg.reportAgainWait)
	}
	if err != nil {
		reg.logger.Warn(ctx, "Failed to report the run state",
			logging.Field{Key: "run_id", Value: s.runID},
			logging.Field{Key: "state", Value: state},
			logging.Field{Key: "error", Value: err.Error()},
		)
	}
}

// newTurn reports an idle session active again, since a turn has started.
func (reg *Registry) newTurn(ctx context.Context, s *session, runID string) {
	if s.isIdle.Swap(false) {
		reg.reportRunState(ctx, s, false)
	}
	reg.logger.Info(ctx, "Session new turn started", logging.Field{Key: "run_id", Value: runID})
}

// cannotContinueMessage is what a person reads when a stopped agent could not go on. The cause goes to the log.
const cannotContinueMessage = "The agent could not continue after the stop. Start a new run to go on."

// takeMessaged handles the signal of a taken message, if one is queued.
func takeMessaged(s *session, disarmIdle func()) {
	select {
	case <-s.messaged:
		messageTaken(s, disarmIdle)
	default:
	}
}

// turnReporter is a runner that can tell whether a turn runs or waits to run. One that cannot is taken to have one.
type turnReporter interface {
	TurnPending() bool
}

// messageTaken stops the idle timer for a taken message. The signal can come after the message's turn has ended,
// as when the message went into a running turn that ended before Send returned. The timer that end armed then stays.
func messageTaken(s *session, disarmIdle func()) {
	if r, ok := s.runner.(turnReporter); ok && !r.TurnPending() {
		return
	}
	disarmIdle()
}

// handleRearm arms the idle timer once the work, or the wait for a sandbox, that held the session active has ended. seen counts the messages
// taken at that moment: a later message has started a turn, and the session stays active.
func (reg *Registry) handleRearm(ctx context.Context, s *session, seen int64, armIdle func()) {
	if s.messages.Load() == seen && reg.mayIdle(ctx, s) {
		armIdle()
	}
}

// closeIdle marks an idle session closed and removes it, unless a message was taken since its timer was armed or is
// on its way. A message sent later finds no session.
func (reg *Registry) closeIdle(s *session, armedAt int64) bool {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if s.sending.Load() > 0 || s.messages.Load() != armedAt {
		return false
	}
	s.intentionalClose.Store(true)
	if reg.sessions[s.runID] == s {
		delete(reg.sessions, s.runID)
	}
	return true
}

func withCancelGrace(ctx context.Context, grace time.Duration) (context.Context, context.CancelFunc) {
	late, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() { time.AfterFunc(grace, cancel) })
	return late, func() {
		stop()
		cancel()
	}
}

// traceCtx carries the session's trace without its cancellation, for work that outlives the session.
func (s *session) traceCtx() context.Context {
	if s.runCtx == nil {
		return context.Background()
	}
	return context.WithoutCancel(s.runCtx)
}

// endedFailed reports whether the run of a session that ended failed: it was not
// closed on purpose, or a drain cut it off.
func (s *session) endedFailed() bool {
	return !s.intentionalClose.Load() || s.cutByShutdown.Load()
}

// completeDrain removes the session from the registry, notifies keelgate-agents of
// the final run state, and closes the done channel. Called from the drain defer.
func (reg *Registry) completeDrain(s *session, cfg SessionConfig) {
	bgCtx := s.traceCtx()
	// The process is gone: stop work still bound to this session, such as a
	// sandbox retry, before a resumed session takes over or the run ends.
	s.cancel()
	// Close waits on the adapter process, so a crashed or killed harness does
	// not stay a zombie. Close is idempotent, so the explicit Close path is safe.
	_ = s.runner.Close()

	// Interrupt: subprocess exited after an interrupt. Immediately resume the
	// session in a new process so the next message reaches a warm one. Run transitions to idle.
	//
	// s stays registered until the resumed session is swapped in (or we give up), so
	// a concurrent Close() always finds a session to claim. Otherwise Close could land
	// in the gap between removing s and re-registering newS, return ErrSessionNotFound,
	// and leave the freshly-started runner untracked and never terminated.
	if handoff, resume := reg.beginResume(s); resume {
		// Idle is reported before the resumed session starts: a message it takes
		// right away must find its activation after this, not before.
		reg.reportRunState(bgCtx, s, true)
		resumed := false
		sessionID := s.runner.SessionID()
		if sessionID == "" {
			reg.logger.Info(bgCtx, "Session interrupted before init — it cannot continue",
				logging.Field{Key: "run_id", Value: cfg.RunID},
			)
		} else {
			newRunner := s.runner.NewResumeRunner()
			newCtx, newCancel := context.WithCancel(s.traceCtx())
			newS := newSession(newRunner, newCtx, newCancel)
			workDir := filepath.Join(reg.workspaces, s.runID)
			if startErr := reg.startRunner(newS, newRunner, workDir); startErr != nil {
				newCancel()
				reg.logger.Error(bgCtx, "Failed to restart session after interrupt",
					logging.Field{Key: "run_id", Value: cfg.RunID},
					logging.Field{Key: "error", Value: startErr.Error()},
				)
			} else {
				newS.runID, newS.tenantID, newS.agentTypeID, newS.record, newS.startedAt = s.runID, s.tenantID, s.agentTypeID, s.record, s.startedAt
				newS.resumed = true
				newS.idleTimeout.Store(s.idleTimeout.Load())
				newS.triggered.Store(s.triggered.Load())
				newS.isIdle.Store(true)
				newS.resend = s.resend
				why := s.tasksEnded.Load()
				newS.stoppedByUser.Store(why == tasksKept || why == tasksOverLimit && s.stoppedByUser.Load())
				newS.tasksEnded.Store(why)
				carrySandboxState(s, newS)
				// Swap only if s is still the registered session. If a concurrent
				// Close() already claimed it, abandon the new runner so it is not
				// leaked as an untracked process.
				reg.mu.Lock()
				if reg.sessions[s.runID] == s {
					// Under the lock CloseAll flags either s, copied here, or newS.
					newS.cutByShutdown.Store(s.cutByShutdown.Load())
					reg.sessions[s.runID], reg.unreported[s.runID] = newS, newS
					reg.reports.Go(func() { reg.drain(newCtx, newS, cfg, true) })
					reg.mu.Unlock()
					resumed = true
					reg.logger.Info(bgCtx, "Session restarted after interrupt — now idle",
						logging.Field{Key: "run_id", Value: cfg.RunID},
						logging.Field{Key: "session_id", Value: sessionID},
					)
				} else {
					reg.mu.Unlock()
					newCancel()
					_ = newRunner.Close()
					reg.logger.Info(bgCtx, "Resume abandoned — session closed concurrently",
						logging.Field{Key: "run_id", Value: cfg.RunID},
					)
				}
			}
		}
		if resumed {
			close(s.reported)
		} else {
			if s.tasksEnded.Load() == tasksOverLimit {
				// The run's turn had ended, so the run is over and has not failed.
				s.intentionalClose.Store(true)
			}
			reg.endStopped(s, cfg.RunID)
		}
		close(handoff)
		close(s.done)
		return
	}

	// Normal/failed teardown: remove s from the registry before notifying.
	reg.mu.Lock()
	if reg.sessions[s.runID] == s {
		delete(reg.sessions, s.runID)
	}
	reg.mu.Unlock()

	fromState := "active"
	if s.isIdle.Load() {
		fromState = "idle"
	}
	reg.reportEnd(s, cfg.RunID, fromState)
	close(s.done)
}

// endStopped ends the run of a stopped session that no session takes over: as closed when a close or a shutdown
// landed meanwhile, as failed otherwise. A session that failed stays registered until its end is reported, so that
// a message meanwhile waits: told there is no session, keelgate-agents would end the run as completed.
func (reg *Registry) endStopped(s *session, runID string) {
	reg.mu.Lock()
	// A close that landed during the resume ends the run, which the run's idle state does not.
	closed := s.intentionalClose.Load() || s.cutByShutdown.Load()
	if closed && reg.sessions[s.runID] == s {
		delete(reg.sessions, s.runID)
	}
	reg.mu.Unlock()
	if !closed {
		s.failure.Store(&RunErrorPayload{Code: events.RunErrorStartFailed, Message: cannotContinueMessage})
	}
	reg.reportEnd(s, runID, "idle")
	if closed {
		return
	}
	<-s.reported
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if reg.sessions[s.runID] == s {
		delete(reg.sessions, s.runID)
	}
}

// reportEnd reports how the run of a session that is not resumed ended. It goes on in the background, since it can
// take as long as keelgate-agents is away: s.reported closes when it is over.
func (reg *Registry) reportEnd(s *session, runID, fromState string) {
	ctx := s.traceCtx()
	failed := s.endedFailed()
	budgetExhausted := failed && s.budgetExhausted.Load()
	reg.logger.Info(ctx, "Session drain complete",
		logging.Field{Key: "run_id", Value: runID},
		logging.Field{Key: "failed", Value: failed},
		logging.Field{Key: "budget_exhausted", Value: budgetExhausted},
	)
	reg.reports.Go(func() {
		defer close(s.reported)
		defer reg.endReported(s)
		if failed && !budgetExhausted {
			reg.reportFailure(ctx, s)
		}
		err := reg.untilTaken(func() error {
			if budgetExhausted {
				return reg.notifier.ExhaustRun(ctx, runID, fromState)
			}
			return reg.notifier.CompleteRun(ctx, runID, fromState, failed)
		})
		if err != nil {
			reg.logger.Warn(ctx, "Failed to notify run completion",
				logging.Field{Key: "run_id", Value: runID},
				logging.Field{Key: "failed", Value: failed},
				logging.Field{Key: "error", Value: err.Error()},
			)
		}
	})
}

// untilTaken makes a report about a run's end until keelgate-agents takes or refuses it, however long it is away: nothing
// else in this process knows how the run ended.
func (reg *Registry) untilTaken(report func() error) error {
	for {
		err := report()
		if !errors.Is(err, errReportNotTaken) {
			return err
		}
		time.Sleep(reg.reportAgainWait)
	}
}

// endReported forgets a session whose run's end was reported, or refused.
func (reg *Registry) endReported(s *session) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if reg.unreported[s.runID] == s {
		delete(reg.unreported, s.runID)
	}
}

// RunIDs returns the runs this instance still answers for: those with a session, and those whose end is not reported yet.
func (reg *Registry) RunIDs() []string {
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	// Never nil: the caller must tell an empty list from none.
	ids := slices.AppendSeq([]string{}, maps.Keys(reg.sessions))
	for id := range reg.unreported {
		if _, ok := reg.sessions[id]; !ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// beginResume reports whether an interrupted session, or one that endWork stopped, resumes, and sets the handoff
// its senders wait on. It holds reg.mu so the pressure monitor either fails s
// first, and the run ends failed, or sees the handoff and leaves s to its resume.
func (reg *Registry) beginResume(s *session) (chan struct{}, bool) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	s.drained = true
	set := s.handoff.Load() // by endWork or stopBackgroundWork
	stopped := s.interruptClose.Load() || s.tasksEnded.Load() != tasksKept && set != nil
	// A session closed during the stop, by a request or a drain deadline, is not resumed.
	if !stopped || s.failure.Load() != nil || s.intentionalClose.Load() || s.cutByShutdown.Load() {
		if set != nil {
			close(*set)
		}
		return nil, false
	}
	if set != nil {
		return *set, true
	}
	handoff := make(chan struct{})
	s.handoff.Store(&handoff)
	return handoff, true
}

// pushEvent hands one event to keelgate-agents. Everything is pushed, including
// events no subscriber sees: keelgate-agents decides what to record and what to
// fan out. It reports whether keelgate-agents took the event.
func (reg *Registry) pushEvent(ctx context.Context, runID string, ev Event) bool {
	err := reg.notifier.Notify(ctx, runID, ev)
	if err != nil {
		reg.logger.Warn(ctx, "Failed to push event to keelgate-agents",
			logging.Field{Key: "run_id", Value: runID},
			logging.Field{Key: "event_type", Value: string(ev.Type)},
			logging.Field{Key: "error", Value: err.Error()},
		)
	}
	if ev.pushed != nil {
		close(ev.pushed)
	}
	return err == nil
}

// emitRunError reports a run_error event to keelgate-agents, which persists it.
func (reg *Registry) emitRunError(ctx context.Context, runID, code, message string) {
	ev, err := newEvent(EventTypeRunError, RunErrorPayload{Code: code, Message: message})
	if err != nil {
		return
	}
	reg.pushEvent(ctx, runID, ev)
}

// isDurableEvent returns true for events keelgate-agents records in run_events.
// Used here to pick a delivery timeout. internal/agents/pubsub.go holds the authoritative copy.
func isDurableEvent(t EventType) bool {
	switch t {
	case EventTypeMessageComplete, EventTypeTextBlock, EventTypeToolUse, EventTypeToolResult, EventTypeRunError,
		EventTypeAPIRetry, EventTypeSandboxStatus, EventTypeTurnStopped, EventTypeGuardrailWarning:
		return true
	}
	return false
}

// noteStop records a user stop. The next message tells the model the user
// stopped it, unless the message is already on its way with the guard's note. A runtime that survives a stop (Codex turn/interrupt, ACP
// session/cancel) ends the stopped turn with message_stop, so the session goes
// on without the restart an exited process needs.
func (s *session) noteStop(t EventType) {
	switch t {
	case EventTypeTurnStopped:
		s.stoppedByUser.Store(!s.guardGoesOn)
		s.guardGoesOn = false
		s.personStopped.Store(!s.guardStopped.Load())
	case EventTypeMessageStop:
		s.interruptClose.Store(false)
		// The turn can have ended by itself just before the guard's stop reached it. A later stop is not the guard's.
		s.guardStopped.Store(false)
		s.guardGoesOn = false
	}
}

// workReporter is implemented by runners that can tell whether the agent has
// subagents or background tasks in flight.
type workReporter interface {
	// InFlightWork is the number of subagents and background tasks still running.
	InFlightWork() int
	// WorkChanged signals, without blocking the runner, that the count changed or the work reported progress.
	WorkChanged() <-chan struct{}
}

// workIdleGrace is how long the agent gets to start a new turn after its last
// subagent or background task ends. It normally does at once, to read the result.
const workIdleGrace = 10 * time.Second

// workHeartbeatEvery is how often a run with work in flight is reported alive. keelgate-agents fails a run that has
// been silent for its silence timeout, 15 minutes.
const workHeartbeatEvery = time.Minute

// workHoldLimit is how long background work holds a session after the harness last did something, which a heartbeat is
// not. triggeredWorkHoldLimit is the limit of a run that a trigger started and no person wrote to: nobody watches it.
const (
	workHoldLimit          = 12 * time.Hour
	triggeredWorkHoldLimit = time.Hour
)

// workLimitOf is the limit of the session's background work.
func (reg *Registry) workLimitOf(s *session) time.Duration {
	if s.triggered.Load() {
		return reg.triggeredWorkLimit
	}
	return reg.workLimit
}

// heldTooLong reports a session whose turn has ended and that only background work has held for longer than its limit.
func (reg *Registry) heldTooLong(s *session) bool {
	if r, ok := s.runner.(turnReporter); ok && r.TurnPending() {
		return false
	}
	return s.held.Load() && s.workInFlight() > 0 && time.Since(time.Unix(0, s.lastActive.Load())) >= reg.workLimitOf(s)
}

// reportOverdue tells the drain when background work has held the session for too long.
func (reg *Registry) reportOverdue(s *session) {
	if !reg.heldTooLong(s) {
		return
	}
	select {
	case s.workOverdue <- struct{}{}:
	default:
	}
}

// endWork ends background work that has held the session for too long. No harness can end every kind of task on request,
// so the agent process ends with its tasks, and the drain resumes the session as an idle one. It reports false, and
// changes nothing, when the session is not to end now, such as with a message on its way.
func (reg *Registry) endWork(ctx context.Context, s *session) bool {
	// An event still queued is something the harness did.
	if len(s.runner.Events()) > 0 || !reg.heldTooLong(s) || !reg.mayIdle(ctx, s) {
		return false
	}
	reg.mu.Lock()
	claimed := reg.sessions[s.runID] == s && s.handoff.Load() == nil && s.sending.Load() == 0 && !s.intentionalClose.Load()
	if claimed {
		// From here a message waits for the resumed session.
		handoff := make(chan struct{})
		s.handoff.Store(&handoff)
		s.tasksEnded.Store(tasksOverLimit)
	}
	reg.mu.Unlock()
	if !claimed {
		return false
	}
	limit := reg.workLimitOf(s)
	reg.logger.Warn(ctx, "Background work outlived its limit, ending it",
		logging.Field{Key: "run_id", Value: s.runID},
		logging.Field{Key: "in_flight", Value: s.workInFlight()},
		logging.Field{Key: "limit", Value: limit.String()},
	)
	hours := "1 hour"
	if limit != time.Hour {
		hours = fmt.Sprintf("%.0f hours", limit.Hours())
	}
	reg.emitRunError(ctx, s.runID, events.RunErrorTasksEnded,
		"The agent's background tasks were ended: they were still running "+hours+" after the agent last did something.")
	// Closed before its context ends, so that the harness can end its tasks.
	_ = s.runner.Close()
	return true
}

// watchWork reports a run with work in flight as alive, has work that outlives its limit ended, and arms the idle timer for
// a session held active by that work once it has ended and the agent has not
// started a turn within the grace. A runner that does not report work has nothing
// to watch.
func (reg *Registry) watchWork(ctx context.Context, s *session) {
	r, ok := s.runner.(workReporter)
	if !ok {
		return
	}
	heartbeat := time.NewTicker(reg.workHeartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			if r.InFlightWork() > 0 {
				reg.pushEvent(ctx, s.runID, Event{Type: EventTypeWorkHeartbeat})
			}
			reg.reportOverdue(s)
			continue
		case <-r.WorkChanged():
			s.lastActive.Store(time.Now().UnixNano())
		}
		if !s.held.Load() || r.InFlightWork() > 0 {
			continue
		}
		seen, messages := s.activity.Load(), s.messages.Load()
		select {
		case <-ctx.Done():
			return
		case <-time.After(reg.workGrace):
		}
		if s.held.Load() && r.InFlightWork() == 0 && s.activity.Load() == seen {
			select {
			case s.rearm <- messages:
			default:
			}
		}
	}
}

// holdForWork reports whether the agent ended its turn with subagents or
// background tasks still running. They will wake it, so the run stays active
// until they end.
func (reg *Registry) holdForWork(ctx context.Context, s *session) bool {
	n := s.workInFlight()
	reg.logger.Debug(ctx, "Turn end work check",
		logging.Field{Key: "run_id", Value: s.runID},
		logging.Field{Key: "in_flight", Value: n},
	)
	if n > 0 {
		reg.logger.Info(ctx, "Turn ended with work in flight, staying active",
			logging.Field{Key: "run_id", Value: s.runID},
			logging.Field{Key: "in_flight", Value: n},
		)
	}
	return n > 0
}

// workInFlight is how many subagents or background tasks the agent still has
// running. A runner that cannot tell reports none.
func (s *session) workInFlight() int {
	if r, ok := s.runner.(workReporter); ok {
		return r.InFlightWork()
	}
	return 0
}

// isBudgetExhausted reports a run_error for a run whose budget ceiling was met.
func isBudgetExhausted(ev Event) bool {
	if ev.Type != EventTypeRunError {
		return false
	}
	var p RunErrorPayload
	return json.Unmarshal(ev.Payload, &p) == nil && p.Code == events.RunErrorBudgetExhausted
}

// isStatusEvent reports events that describe the run without being turn
// activity. They leave idle state alone: a background tool's heartbeat
// arriving after message_stop must not reopen the turn.
func isStatusEvent(t EventType) bool {
	switch t {
	case EventTypeAPIRetry, EventTypeToolProgress:
		return true
	}
	return false
}

// softwareGuide returns what the run's workspace says about its sandbox's software, empty without any.
func (reg *Registry) softwareGuide(runID string) string {
	runDir, ok := reg.runDir(runID)
	if !ok {
		return ""
	}
	root, err := os.OpenRoot(runDir)
	if err != nil {
		return ""
	}
	defer root.Close()
	return readSmallIn(root, software.GuideFile)
}

// writeSoftwareGuide writes what the agent is told about the software into the run's workspace, where it, and a helper
// it starts, read it again. An empty guide removes the file of an earlier sandbox. It is written through an os.Root,
// as the descriptor is.
func writeSoftwareGuide(runDir, guide string) error {
	root, err := os.OpenRoot(runDir)
	if err != nil {
		return fmt.Errorf("open run workspace: %w", err)
	}
	defer root.Close()
	// Removed first, so that a link planted at the name is replaced and not followed.
	if err := root.Remove(software.GuideFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove the software file: %w", err)
	}
	if guide == "" {
		return nil
	}
	if err := root.MkdirAll(path.Dir(software.GuideFile), 0o755); err != nil {
		return fmt.Errorf("create the software folder: %w", err)
	}
	if err := root.WriteFile(software.GuideFile, []byte(guide), 0o644); err != nil {
		return fmt.Errorf("write the software file: %w", err)
	}
	return nil
}
