package sessionmanager

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// acpInitializeTimeout bounds the harness's answer to initialize. Tests shorten it.
var acpInitializeTimeout = 30 * time.Second

const (
	acpCloseGrace     = 5 * time.Second
	acpSteeringMethod = "_session/steering"
	// acpUnhandledSystemPrefix starts the stderr line claude-agent-acp writes
	// for a system SDK message it does not handle and drops, such as
	// ui_invalidate. Other "Unexpected case:" lines can mean a failed turn.
	acpUnhandledSystemPrefix = `Unexpected case: {"type":"system"`
	// acpEventBuffer matches the Claude runner's event channel; the outbox
	// absorbs bursts beyond it.
	acpEventBuffer = 64
)

var (
	errACPNotRunning      = errors.New("acp runner is not running")
	errACPNoSessionID     = errors.New("session/new returned no session id")
	errACPCannotResume    = errors.New("agent advertises neither session/resume nor loadSession")
	errACPRequestTooLarge = errors.New("acp request exceeded the line cap")
)

// acpProc is the adapter subprocess as the runner sees it.
type acpProc interface {
	Stdin() io.WriteCloser
	Stdout() io.Reader
	Stderr() io.Reader
	Wait() error
	Kill()
	Pid() int
}

// acpSpawner starts the adapter. Tests substitute an in-memory one.
type acpSpawner func(ctx context.Context, bin string, args []string, dir string, env []string) (acpProc, error)

type acpExecProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.Reader
	stderr io.Reader
}

func acpExecSpawn(ctx context.Context, bin string, args []string, dir string, env []string) (acpProc, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir, cmd.Env = dir, env
	// The adapter leads its own process group, so a kill also ends the harness and MCP servers it started.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("stdin pipe: %w", err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	errOut, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("stderr pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start: %w", err)
	}
	return &acpExecProc{cmd: cmd, stdin: in, stdout: out, stderr: errOut}, nil
}

func (p *acpExecProc) Stdin() io.WriteCloser { return p.stdin }
func (p *acpExecProc) Stdout() io.Reader     { return p.stdout }
func (p *acpExecProc) Stderr() io.Reader     { return p.stderr }
func (p *acpExecProc) Wait() error           { return p.cmd.Wait() }
func (p *acpExecProc) Kill()                 { _ = p.cmd.Cancel() }
func (p *acpExecProc) Pid() int              { return p.cmd.Process.Pid }

// acpRunnerConfig configures an acpRunner.
type acpRunnerConfig struct {
	Profile     acpProfile
	Framework   string // labels log lines
	WrapperPath string // keelgate-session-runner; empty runs the binary directly
	RunID       string
	Model       string // labels the start log line
	Logger      logging.Logger
	// ResumeSessionID makes Start resume or load that session instead of creating one.
	ResumeSessionID string
	// Skills are copied from SkillStore into the run's skills root before the
	// harness starts.
	Skills     []SessionSkill
	SkillStore *skillStore
	// Plugins are written beside them. GatewayServers are the names the run's
	// gateway MCP servers hold.
	Plugins        []SessionPlugin
	GatewayServers []string
	// RepositoryContentOff is a run that must not use what a checkout brings.
	RepositoryContentOff bool

	// Test seams; zero values are the production defaults.
	Spawn      acpSpawner
	CloseGrace time.Duration
}

// acpMessage waits for the turn in flight to end. own marks a prompt of the platform, which no Pause keeps.
type acpMessage struct {
	text string
	own  bool
}

// acpRunner is the Runner for every ACP harness. It drives the adapter through
// acp-go-sdk and translates to keelgate events. Harness differences live in the
// profile, apart from the Claude tool name and parent in the translator.
type acpRunner struct {
	cfg acpRunnerConfig
	log logging.Logger
	tr  *acpTranslator
	out *acpOutbox

	// turn counts the prompts begun. It moves on, under mu, as soon as a turn is over and the next one has its
	// message. Every event carries it, so that a Pause for a turn that is over does not stop the next.
	turn atomic.Int64

	workChanged  chan struct{}
	inFlightWork atomic.Int64

	ctx       context.Context // Start's context, for logs and requests
	filter    *acpLineFilter
	waitOnce  sync.Once
	waitErr   error
	closeOnce sync.Once
	exitOnce  sync.Once
	// stderrRead tracks logStderr. Close lets it reach EOF before Wait closes the pipe, to keep a crash trace's last lines.
	stderrRead sync.WaitGroup

	// cancelMu is held while a turn is cancelled. A prompt waits for it, so that a cancel does not reach the adapter
	// after the prompt that follows and stop that one. It is taken before mu.
	cancelMu sync.Mutex
	// sideMu guards the profile's side reader: a turn's end and the close of the events both record its reads.
	sideMu sync.Mutex

	mu        sync.Mutex
	proc      acpProc
	conn      *acp.Connection
	sessionID acp.SessionId
	canClose  bool
	steering  bool
	inFlight  bool
	// ending marks the window after a turn cleared inFlight and before its
	// message_stop is emitted. A message sent then queues, so the next turn
	// cannot start before the stop.
	ending bool
	// ownTurn is a turn the agent took on its own with no prompt open, such as
	// after a background task finished; ownStopped marks it cancelled.
	ownTurn    bool
	ownStopped bool
	ownTurns   bool
	// answered marks the prompt's response handled. turnResult marks a turn end
	// sent before it. lateResult marks a prompt answered cancelled without one,
	// which the adapter can still send until the next prompt.
	answered   bool
	turnResult bool
	lateResult bool
	queue      []acpMessage
	closing    bool
	gone       bool
}

func newACPRunner(cfg acpRunnerConfig) *acpRunner {
	if cfg.Spawn == nil {
		cfg.Spawn = acpExecSpawn
	}
	if cfg.CloseGrace <= 0 {
		cfg.CloseGrace = acpCloseGrace
	}
	r := &acpRunner{
		cfg:         cfg,
		log:         cfg.Logger,
		out:         newACPOutbox(),
		workChanged: make(chan struct{}, 1),
		ctx:         context.Background(),
	}
	r.tr = newACPTranslator(r.emit, cfg.Profile.ClassifyError)
	r.tr.view = cfg.Profile.ToolView
	r.tr.notice = cfg.Profile.IsNotice
	if p, ok := cfg.Profile.(planner); ok {
		r.tr.planTool = p.PlanTool()
	}
	if p, ok := cfg.Profile.(commander); ok {
		r.tr.commandTool = p.CommandTool()
	}
	go r.out.run()
	return r
}

func (r *acpRunner) emit(t EventType, payload any) {
	if payload == nil {
		r.out.push(Event{Type: t, turn: r.turn.Load()})
		return
	}
	if ev, err := newEvent(t, payload); err == nil {
		ev.turn = r.turn.Load()
		r.out.push(ev)
	}
}

func (r *acpRunner) fields(extra ...logging.Field) []logging.Field {
	return append([]logging.Field{{Key: "run_id", Value: r.cfg.RunID}, {Key: "framework", Value: r.cfg.Framework}}, extra...)
}

func (r *acpRunner) warn(msg string, err error) {
	f := r.fields()
	if err != nil {
		f = append(f, logging.Field{Key: "error", Value: err.Error()})
	}
	r.log.Warn(r.ctx, msg, f...)
}

// Start spawns the adapter, initializes, and opens the session.
func (r *acpRunner) Start(ctx context.Context, workDir string) error {
	r.ctx = ctx
	// A resumed session keeps the run's original files. Its source blobs
	// may have aged out of the store since this session was created.
	plugins := planPlugins(workDir, r.cfg.Framework, r.cfg.Plugins, r.cfg.Skills, r.cfg.GatewayServers)
	if r.cfg.RepositoryContentOff {
		plugins.wrapLoose(workDir)
	}
	if user, ok := r.cfg.Profile.(pluginUser); ok {
		user.usePlugins(plugins)
	}
	if r.cfg.ResumeSessionID == "" {
		skipped, err := writeRunSkills(workDir, plugins.loose, r.cfg.SkillStore)
		if err == nil {
			err = plugins.write(workDir, r.cfg.SkillStore)
		}
		if err != nil {
			r.out.close() // no process, so nothing else ends the event stream
			return fmt.Errorf("write skills: %w", err)
		}
		for _, s := range skipped {
			r.log.Warn(ctx, "bundle skill not written", r.fields(logging.Field{Key: "skill", Value: s.name}, logging.Field{Key: "reason", Value: s.reason})...)
		}
	}
	r.tr.skills = indexACPSkills(workDir, plugins)
	env, err := r.cfg.Profile.Prepare(workDir)
	if err != nil {
		r.out.close() // no process, so nothing else ends the event stream
		return fmt.Errorf("prepare: %w", err)
	}
	bin, args := r.cfg.Profile.Command(workDir)
	bin, args = wrapExec(r.cfg.WrapperPath, workDir, bin, args...)
	proc, err := r.cfg.Spawn(ctx, bin, args, workDir, withRunEnv(os.Environ(), env))
	if err != nil {
		r.out.close()
		return fmt.Errorf("spawn: %w", err)
	}
	r.filter = newACPLineFilter(proc.Stdout(), r.warn)
	conn := acp.NewConnection(r.handle, proc.Stdin(), r.filter)
	conn.SetLogger(logging.NewSlogLogger(r.log).With("run_id", r.cfg.RunID, "framework", r.cfg.Framework))
	close(r.filter.ready)
	r.mu.Lock()
	r.proc, r.conn = proc, conn
	r.mu.Unlock()
	r.log.Info(ctx, "ACP agent started", r.fields(logging.Field{Key: "pid", Value: proc.Pid()}, logging.Field{Key: "model", Value: r.cfg.Model})...)
	stderr := proc.Stderr()
	r.stderrRead.Go(func() { r.logStderr(stderr) })
	go r.watchConn(conn, proc)

	if err := r.openSession(ctx, workDir); err != nil {
		r.mu.Lock()
		r.closing = true
		r.mu.Unlock()
		proc.Kill()
		_ = proc.Stdin().Close()
		r.awaitStderr()
		_ = r.reap()
		r.stderrRead.Wait()
		return err
	}
	if side, ok := r.cfg.Profile.(sideReader); ok {
		r.sideMu.Lock()
		side.threadOpened(workDir, r.SessionID(), r.cfg.ResumeSessionID != "")
		r.sideMu.Unlock()
	}
	r.log.Info(ctx, "ACP session ready", r.fields(logging.Field{Key: "session_id", Value: r.SessionID()})...)
	return nil
}

// logStderr logs the adapter's stderr, the only trace a crashed adapter leaves.
// A dropped system message is not a failure, so its line logs at Debug.
func (r *acpRunner) logStderr(stderr io.Reader) {
	sc := bufio.NewScanner(stderr)
	sc.Buffer(nil, maxAgentLineBytes)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
		case strings.HasPrefix(line, acpUnhandledSystemPrefix):
			r.log.Debug(r.ctx, "agent subprocess stderr", r.fields(logging.Field{Key: "line", Value: line})...)
		default:
			r.log.Error(r.ctx, "agent subprocess stderr", r.fields(logging.Field{Key: "line", Value: line})...)
		}
	}
	// os.ErrClosed is Wait closing the pipe on a child that kept stderr open, the expected end after awaitStderr.
	if err := sc.Err(); err != nil && !errors.Is(err, os.ErrClosed) {
		r.log.Error(r.ctx, "agent subprocess stderr scan error", r.fields(logging.Field{Key: "error", Value: err.Error()})...)
		// Keep reading, or the adapter blocks once the pipe fills.
		_, _ = io.Copy(io.Discard, stderr)
	}
}

// watchConn ends the run when the SDK stops reading before stdout ended, as on
// a notification queue overflow, since the end-of-stream marker never arrives.
func (r *acpRunner) watchConn(conn *acp.Connection, proc acpProc) {
	<-conn.Done()
	if !r.filter.ended.Load() {
		r.warn("ACP connection closed before the adapter's stdout ended", nil)
		proc.Kill()
		r.onExit()
	}
}

// openSession runs initialize, then creates the session or resumes or loads the
// one being resumed, then applies the profile's mode. Only initialize has a
// deadline: a session/load replays the whole history.
func (r *acpRunner) openSession(ctx context.Context, workDir string) error {
	init, err := r.initialize(ctx)
	if err != nil {
		return err
	}
	agentCaps := init.AgentCapabilities
	sp := r.cfg.Profile.SessionParams(workDir)
	if sp.MCPServers == nil {
		sp.MCPServers = []acp.McpServer{}
	}
	if len(r.cfg.Skills) > 0 && len(sp.AdditionalDirectories) > 0 && agentCaps.SessionCapabilities.AdditionalDirectories == nil {
		// The directories are still sent; an adapter that ignores them starts without the run's skills.
		r.warn("adapter does not advertise additional directories", nil)
	}
	sid := acp.SessionId(r.cfg.ResumeSessionID)
	switch {
	case sid == "":
		res, err := acp.SendRequest[acp.NewSessionResponse](r.conn, ctx, acp.AgentMethodSessionNew,
			acp.NewSessionRequest{Cwd: sp.CWD, McpServers: sp.MCPServers, Meta: acpNewMeta(sp.Meta), AdditionalDirectories: sp.AdditionalDirectories})
		if err != nil {
			return fmt.Errorf("session/new: %w", err)
		}
		if sid = res.SessionId; sid == "" {
			return errACPNoSessionID
		}
	case agentCaps.SessionCapabilities.Resume != nil:
		if _, err := acp.SendRequest[acp.ResumeSessionResponse](r.conn, ctx, acp.AgentMethodSessionResume,
			acp.ResumeSessionRequest{SessionId: sid, Cwd: sp.CWD, McpServers: sp.MCPServers, Meta: acpNewMeta(sp.Meta), AdditionalDirectories: sp.AdditionalDirectories}); err != nil {
			return fmt.Errorf("session/resume: %w", err)
		}
	case agentCaps.LoadSession:
		// The SDK answers after the replayed updates are handled, so the
		// translator is back to empty before the first prompt.
		r.tr.setReplaying(true)
		_, err := acp.SendRequest[acp.LoadSessionResponse](r.conn, ctx, acp.AgentMethodSessionLoad,
			acp.LoadSessionRequest{SessionId: sid, Cwd: sp.CWD, McpServers: sp.MCPServers, Meta: acpNewMeta(sp.Meta), AdditionalDirectories: sp.AdditionalDirectories})
		r.tr.setReplaying(false)
		if err != nil {
			return fmt.Errorf("session/load: %w", err)
		}
	default:
		return fmt.Errorf("resume session %q: %w", sid, errACPCannotResume)
	}
	if sp.Mode != "" {
		if _, err := acp.SendRequest[acp.SetSessionConfigOptionResponse](r.conn, ctx, acp.AgentMethodSessionSetConfigOption,
			acp.SetSessionConfigOptionRequest{ValueId: &acp.SetSessionConfigOptionValueId{
				ConfigId: "mode", SessionId: sid, Value: acp.SessionConfigValueId(sp.Mode),
			}}); err != nil {
			return fmt.Errorf("set mode %q: %w", sp.Mode, err)
		}
	}
	steering, _ := acpMetaValues(init.Meta)["steering"].(map[string]any)
	r.tr.setRoot(string(sid))
	r.mu.Lock()
	r.sessionID = sid
	r.canClose = agentCaps.SessionCapabilities.Close != nil
	r.steering, _ = steering["supported"].(bool)
	r.ownTurns = sp.OwnTurns
	r.mu.Unlock()
	return nil
}

// initialize tells the adapter what the platform can do and returns what the adapter can. It names no elicitation:
// nobody can answer an MCP server's question, so the adapter answers it itself instead of asking here.
func (r *acpRunner) initialize(ctx context.Context) (acp.InitializeResponse, error) {
	caps := map[string]any{
		"fs":       map[string]bool{"readTextFile": false, "writeTextFile": false},
		"terminal": false,
	}
	maps.Copy(caps, r.cfg.Profile.ClientCapabilities())
	ictx, cancel := context.WithTimeout(ctx, acpInitializeTimeout)
	init, err := acp.SendRequest[acp.InitializeResponse](r.conn, ictx, acp.AgentMethodInitialize, map[string]any{
		"protocolVersion":    acp.ProtocolVersionNumber,
		"clientCapabilities": caps,
		"clientInfo":         map[string]string{"name": "session-manager", "version": "1"},
	})
	slow := ictx.Err() != nil && ctx.Err() == nil
	cancel()
	if err != nil && slow {
		// The SDK's error does not say that the time was up.
		return init, fmt.Errorf("%w: initialize: %w", errStartTimeout, err)
	}
	if err != nil {
		return init, fmt.Errorf("initialize: %w", err)
	}
	return init, nil
}

// handle answers everything the adapter sends. Notifications run in order on
// one SDK goroutine whose queue closes the connection on overflow, so they only
// translate and enqueue; requests run on their own goroutines.
func (r *acpRunner) handle(_ context.Context, method string, params json.RawMessage) (any, *acp.RequestError) {
	switch method {
	case acp.ClientMethodSessionUpdate:
		r.onUpdate(params)
		return nil, nil
	case acp.ClientMethodSessionRequestPermission:
		return r.onPermission(params)
	case acp.ClientMethodElicitationCreate:
		return r.onElicitation(params)
	case acpEOFMethod:
		if r.filter.ended.Load() {
			r.onExit()
		}
		return nil, nil
	case acpOversizedMethod:
		return nil, acp.NewInvalidRequest(errACPRequestTooLarge.Error())
	case acpSubagentMethod:
		r.onSubagent(params)
		return nil, nil
	}
	if strings.HasPrefix(method, "_") {
		r.onAdapterMessage(acpAdapterMessage{Method: method, Params: params})
		return nil, nil
	}
	return nil, acp.NewMethodNotFound(method)
}

func (r *acpRunner) onUpdate(params json.RawMessage) {
	var n acp.SessionNotification
	if err := json.Unmarshal(params, &n); err != nil {
		r.log.Debug(r.ctx, "ACP session/update not understood", r.fields(logging.Field{Key: "error", Value: err.Error()})...)
		return
	}
	if n.Update.SessionInfoUpdate != nil {
		r.onAdapterMessage(acpAdapterMessage{Method: acp.ClientMethodSessionUpdate, Params: params})
		return
	}
	if u := n.Update; u.AgentMessageChunk != nil || u.AgentThoughtChunk != nil || u.ToolCall != nil || u.ToolCallUpdate != nil {
		r.mu.Lock()
		r.ownTurn = r.ownTurn || (r.ownTurns && !r.inFlight)
		r.mu.Unlock()
	}
	if !r.tr.handleSessionUpdate(n.Update, string(n.SessionId)) {
		r.log.Debug(r.ctx, "ACP update from an unknown session dropped", r.fields(logging.Field{Key: "session_id", Value: string(n.SessionId)})...)
	}
}

// onSubagent records a child session that a subagent_update announces. Only
// codex-acp sends one.
func (r *acpRunner) onSubagent(params json.RawMessage) {
	var n struct {
		Update struct {
			SessionID   string `json:"sessionId"`
			Description string `json:"description"`
		} `json:"update"`
	}
	if json.Unmarshal(params, &n) != nil || n.Update.SessionID == "" {
		return
	}
	view, result := codexSubagentView(n.Update.SessionID, n.Update.Description)
	r.tr.subagent(n.Update.SessionID, view, result)
}

func (r *acpRunner) onAdapterMessage(msg acpAdapterMessage) {
	sig := r.cfg.Profile.AdapterSignal(msg)
	if sig.Malformed != "" {
		r.log.Warn(r.ctx, "Adapter message failed to decode, dropping it", r.fields(
			logging.Field{Key: "method", Value: msg.Method},
			logging.Field{Key: "error", Value: sig.Malformed},
			logging.Field{Key: "params_bytes", Value: len(msg.Params)},
		)...)
	}
	endOwn, drop, stop := false, false, acp.StopReasonEndTurn
	if sig.TurnEnded {
		endOwn, drop, stop = r.turnEnd()
	}
	if drop {
		return
	}
	r.tr.adapterMessage(msg, sig.Retry)
	if endOwn {
		r.tr.endTurn(stop, nil)
	}
	if sig.InFlightWork != nil {
		r.log.Debug(r.ctx, "Background tasks changed", r.fields(
			logging.Field{Key: "in_flight", Value: *sig.InFlightWork},
			logging.Field{Key: "tasks", Value: sig.Tasks},
		)...)
		r.inFlightWork.Store(int64(*sig.InFlightWork))
	}
	if sig.InFlightWork != nil || sig.WorkGoesOn {
		select {
		case r.workChanged <- struct{}{}:
		default:
		}
	}
}

// turnEnd places a turn end the profile read. It ends an own turn, or is
// dropped as a cancelled prompt's late turn end, which ends cancelled an own
// turn opened since the stop.
func (r *acpRunner) turnEnd() (endOwn, drop bool, stop acp.StopReason) {
	r.mu.Lock()
	defer r.mu.Unlock()
	open := r.inFlight && !r.answered
	late := !open && r.lateResult
	r.turnResult = r.turnResult || open
	r.lateResult = r.lateResult && !late
	endOwn = !r.inFlight && (r.ownTurn || !late)
	stop = acp.StopReasonEndTurn
	if r.ownStopped || late {
		stop = acp.StopReasonCancelled
	}
	if !r.inFlight {
		r.ownTurn, r.ownStopped = false, false
	}
	return endOwn, late && !endOwn, stop
}

// onExit runs after the last update of an adapter whose stdout has ended, or
// once the connection closed early. It runs at most once.
func (r *acpRunner) onExit() {
	r.exitOnce.Do(r.exit)
}

// exit ends no turn: the session reports the failed run from the closed
// stream, or resumes the session after a user stop.
func (r *acpRunner) exit() {
	r.mu.Lock()
	r.inFlight, r.ending, r.queue, r.gone = false, false, nil, true
	r.mu.Unlock()
	r.closeEvents()
}

// closeEvents ends the event stream. When the session has ended, it first records what a turn cut short has not.
func (r *acpRunner) closeEvents() {
	if r.ctx.Err() != nil {
		r.recordSkillReads()
		r.tr.cutShort()
	}
	r.out.close()
}

// onPermission auto-allows (D7).
func (r *acpRunner) onPermission(params json.RawMessage) (any, *acp.RequestError) {
	var req acp.RequestPermissionRequest
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, acp.NewInvalidParams(err.Error())
	}
	title := ""
	if v, ok := req.ToolCall.Title.Value(); ok {
		title = v
	}
	for _, kind := range []acp.PermissionOptionKind{acp.PermissionOptionKindAllowAlways, acp.PermissionOptionKindAllowOnce} {
		for _, o := range req.Options {
			if o.Kind == kind {
				r.log.Info(r.ctx, "ACP permission granted", r.fields(logging.Field{Key: "tool", Value: title}, logging.Field{Key: "option", Value: string(o.OptionId)})...)
				return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(o.OptionId)}, nil
			}
		}
	}
	r.log.Warn(r.ctx, "ACP permission request has no allow option", r.fields(logging.Field{Key: "tool", Value: title})...)
	return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}, nil
}

// onElicitation declines an MCP server's question at once, since nobody can answer it: the server's tool call would
// wait until the run is taken for silent and failed. The run records what was asked.
func (r *acpRunner) onElicitation(params json.RawMessage) (any, *acp.RequestError) {
	var req struct {
		Mode       string `json:"mode"`
		ToolCallID string `json:"toolCallId"`
		Message    string `json:"message"`
	}
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, acp.NewInvalidParams(err.Error())
	}
	if r.recordQuestion(req.ToolCallID, req.Message) {
		r.log.Warn(r.ctx, "ACP elicitation declined", r.fields(logging.Field{Key: "mode", Value: req.Mode})...)
	}
	return map[string]string{"action": "decline"}, nil
}

// recordQuestion records a declined question while a turn runs, and reports whether it did. It holds mu, so that the
// record comes before the turn's message_stop: an event after it would mark an idle run active, with no turn to end.
func (r *acpRunner) recordQuestion(callID, question string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return (r.inFlight || r.ownTurn) && r.tr.questionDeclined(callID, question)
}

// Send starts a turn. Mid-turn it steers when the adapter advertises steering
// and otherwise queues the message for the next turn (D3).
func (r *acpRunner) Send(ctx context.Context, text string) error {
	return r.send(ctx, acpMessage{text: text})
}

// Prompt is Send for the platform's own prompts; see Runner.
func (r *acpRunner) Prompt(ctx context.Context, text string) error {
	return r.send(ctx, acpMessage{text: text, own: true})
}

func (r *acpRunner) send(ctx context.Context, msg acpMessage) error {
	r.mu.Lock()
	conn, steering, sid := r.conn, r.steering, r.sessionID
	switch {
	case r.closing || conn == nil || r.exited():
		r.mu.Unlock()
		return errACPNotRunning
	case r.ending:
		r.queue = append(r.queue, msg)
		r.mu.Unlock()
		return nil
	case !r.inFlight:
		r.startTurn(msg)
		r.mu.Unlock()
		return nil
	case !steering:
		r.queue = append(r.queue, msg)
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()
	res, err := acp.SendRequest[struct {
		Outcome string `json:"outcome"`
	}](conn, ctx, acpSteeringMethod, map[string]any{
		"sessionId": sid,
		"prompt":    []acp.ContentBlock{acp.TextBlock(msg.text)},
		// Both adapters read the opt-in from _meta. Without it a steer that
		// arrives after the turn ended starts a turn keelgate never sees.
		"_meta": map[string]any{"steering": map[string]any{"idleBehavior": "promptRequired"}},
	})
	if err != nil {
		return fmt.Errorf("steer: %w", err)
	}
	switch res.Outcome {
	case "injected":
	case "promptRequired", "failed":
		// failed is a steer the adapter could not apply: the message still runs,
		// as the next prompt.
		r.queueOrStart(msg)
	default:
		r.log.Warn(r.ctx, "ACP steer outcome not understood", r.fields(logging.Field{Key: "outcome", Value: res.Outcome})...)
	}
	return nil
}

// startTurn starts a turn with msg. The caller holds mu, and no turn is in flight.
func (r *acpRunner) startTurn(msg acpMessage) {
	r.inFlight = true
	r.turn.Add(1)
	go r.runTurns(msg.text)
}

// nextQueued takes the message that the next turn starts with. The caller holds mu, and the queue is not empty.
func (r *acpRunner) nextQueued() string {
	next := r.queue[0]
	r.queue = r.queue[1:]
	r.turn.Add(1)
	return next.text
}

// queueOrStart queues msg behind the turn in flight, or starts a turn with it
// when the turn ended while the steering request was answered.
func (r *acpRunner) queueOrStart(msg acpMessage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inFlight || r.ending {
		r.queue = append(r.queue, msg)
		return
	}
	r.startTurn(msg)
}

// exited reports whether the adapter has exited. The event stream can close
// before the connection reports done, so exit sets gone too. Callers hold mu.
func (r *acpRunner) exited() bool {
	if r.gone {
		return true
	}
	select {
	case <-r.conn.Done():
		return true
	default:
		return false
	}
}

// runTurns prompts with text, then with each message queued meanwhile.
func (r *acpRunner) runTurns(text string) {
	for {
		r.mu.Lock()
		sid := r.sessionID
		r.answered, r.turnResult, r.lateResult = false, false, false
		r.mu.Unlock()
		r.awaitCancel()
		res, err := acp.SendRequest[acp.PromptResponse](r.conn, r.ctx, acp.AgentMethodSessionPrompt,
			acp.PromptRequest{SessionId: sid, Prompt: []acp.ContentBlock{acp.TextBlock(text)}})
		r.mu.Lock()
		gone := r.exited()
		// The SDK has handled every message sent before the response. A turn end seen after it is late.
		r.answered = true
		r.lateResult = err == nil && res.StopReason == acp.StopReasonCancelled && !r.turnResult
		r.mu.Unlock()
		// A session that ended cut the turn short: the turn gets no end, and closeEvents records what it had.
		if gone || (err != nil && r.ctx.Err() != nil) {
			return // the session reports the exit
		}
		var rpcErr *acp.RequestError
		if err != nil && !errors.As(err, &rpcErr) {
			rpcErr = &acp.RequestError{Code: acpInternalErrorCode, Message: err.Error()}
		}
		if err == nil && res.Usage != nil {
			r.log.Info(r.ctx, "ACP turn completed", r.fields(
				logging.Field{Key: "stop_reason", Value: string(res.StopReason)},
				logging.Field{Key: "input_tokens", Value: res.Usage.InputTokens},
				logging.Field{Key: "output_tokens", Value: res.Usage.OutputTokens})...)
		}
		// Decide under the lock whether the queue is empty and clear inFlight
		// before endTurn emits message_stop, so a client that interrupts right
		// after the stop never finds a turn in flight. A queued next turn
		// keeps inFlight set.
		r.recordSkillReads()
		r.mu.Lock()
		if len(r.queue) == 0 || r.closing {
			r.inFlight, r.ending, r.queue = false, true, nil
			r.ownTurn, r.ownStopped = false, false
			r.mu.Unlock()
			r.tr.endTurn(res.StopReason, rpcErr)
			// A message sent while the stop was emitted queued behind it.
			r.mu.Lock()
			r.ending = false
			if len(r.queue) == 0 || r.closing || r.gone {
				r.queue = nil
				r.mu.Unlock()
				return
			}
			r.inFlight = true
			text = r.nextQueued()
			r.mu.Unlock()
			continue
		}
		text = r.nextQueued()
		r.mu.Unlock()
		r.tr.endTurn(res.StopReason, rpcErr)
	}
}

// awaitCancel returns once no cancel of an earlier turn is on its way to the adapter.
func (r *acpRunner) awaitCancel() {
	r.cancelMu.Lock()
	defer r.cancelMu.Unlock()
}

// recordSkillReads records, before a turn ends, the skill reads the profile
// learns of apart from the protocol.
func (r *acpRunner) recordSkillReads() {
	side, ok := r.cfg.Profile.(sideReader)
	if !ok {
		return
	}
	r.sideMu.Lock()
	defer r.sideMu.Unlock()
	for _, read := range side.turnSkillReads(r.tr.skills) {
		r.tr.skillRead(read)
	}
}

// Events returns the keelgate event channel, closed when the adapter's stdout ends
// or Close is called.
func (r *acpRunner) Events() <-chan Event { return r.out.out }

// Interrupt cancels the prompt in flight, or the agent's own turn. The process
// stays alive. With neither it sends nothing and returns ErrNoPromptInFlight.
func (r *acpRunner) Interrupt() error {
	r.cancelMu.Lock()
	defer r.cancelMu.Unlock()
	r.mu.Lock()
	return r.stopTurn(nil)
}

// Pause stops the turn of ev and keeps the messages that wait; see Runner.
func (r *acpRunner) Pause(ev Event, note string) (bool, error) {
	r.cancelMu.Lock()
	defer r.cancelMu.Unlock()
	r.mu.Lock()
	if r.inFlight && ev.turn != r.turn.Load() {
		r.mu.Unlock()
		return false, ErrNoPromptInFlight
	}
	var kept []acpMessage
	for _, msg := range r.queue {
		if !msg.own {
			kept = append(kept, msg)
		}
	}
	if len(kept) > 0 {
		kept[0].text = note + kept[0].text
	}
	return len(kept) > 0, r.stopTurn(kept)
}

// stopTurn cancels the turn in flight and leaves queue to wait for its end. The caller holds cancelMu, and mu, which it
// releases.
func (r *acpRunner) stopTurn(queue []acpMessage) error {
	switch {
	case r.inFlight:
	case r.ownTurn && !r.ownStopped:
		r.ownStopped = true
	default:
		r.mu.Unlock()
		return ErrNoPromptInFlight
	}
	conn, sid := r.conn, r.sessionID
	r.queue = queue
	r.mu.Unlock()
	if err := conn.SendNotification(r.ctx, acp.AgentMethodSessionCancel, acp.CancelNotification{SessionId: sid}); err != nil {
		return fmt.Errorf("session/cancel: %w", err)
	}
	return nil
}

// awaitStderr waits for the stderr reader to reach EOF, for at most the close grace. A child that keeps stderr open
// past that loses its later lines when Wait closes the pipe.
func (r *acpRunner) awaitStderr() {
	done := make(chan struct{})
	go func() {
		r.stderrRead.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(r.cfg.CloseGrace):
	}
}

func (r *acpRunner) reap() error {
	r.waitOnce.Do(func() { r.waitErr = r.proc.Wait() })
	return r.waitErr
}

// Close ends the session and the process. It is idempotent and bounded: an
// adapter that ignores EOF is killed after the grace period.
func (r *acpRunner) Close() error {
	var err error
	r.closeOnce.Do(func() {
		r.mu.Lock()
		r.closing = true
		proc, conn, sid, canClose := r.proc, r.conn, r.sessionID, r.canClose
		gone := proc != nil && r.exited()
		r.mu.Unlock()
		defer r.closeEvents()
		if proc == nil {
			return
		}
		if canClose && sid != "" && !gone {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.ctx), r.cfg.CloseGrace)
			if _, cerr := acp.SendRequest[acp.CloseSessionResponse](conn, ctx, acp.AgentMethodSessionClose, acp.CloseSessionRequest{SessionId: sid}); cerr != nil {
				r.warn("ACP session/close failed", cerr)
			}
			cancel()
		}
		_ = proc.Stdin().Close()
		done := make(chan struct{})
		go func() {
			r.awaitStderr()
			_ = r.reap()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(r.cfg.CloseGrace):
			proc.Kill()
			<-done
		}
		// Wait has closed the stderr pipe, which ends a reader that outlived awaitStderr.
		r.stderrRead.Wait()
		if err = r.waitErr; isExitKilled(err) {
			err = nil
		}
	})
	return err
}

// SessionID is the ACP session id, empty until Start has succeeded.
func (r *acpRunner) SessionID() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.sessionID)
}

// TurnPending reports whether a prompt runs or waits to run. It is false once the last turn's message_stop is
// emitted.
func (r *acpRunner) TurnPending() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.inFlight || len(r.queue) > 0
}

// RecordText emits the text streamed so far; see Runner.
func (r *acpRunner) RecordText() <-chan struct{} {
	var pushed chan struct{}
	r.tr.recordText(func(text string) {
		if ev, err := newEvent(EventTypeTextBlock, TextBlockPayload{Content: text}); err == nil {
			pushed = make(chan struct{})
			ev.pushed = pushed
			r.out.push(ev)
		}
	})
	return pushed
}

// NewResumeRunner returns an unstarted runner that resumes this session, or nil
// if no session was opened.
func (r *acpRunner) NewResumeRunner() Runner {
	sid := r.SessionID()
	if sid == "" {
		return nil
	}
	cfg := r.cfg
	cfg.ResumeSessionID = sid
	return newACPRunner(cfg)
}

// InFlightWork is the background task count the profile last read. In a turn, a
// command of a commander's harness is work too.
func (r *acpRunner) InFlightWork() int {
	n := int(r.inFlightWork.Load())
	if n == 0 && r.TurnPending() && r.tr.commandRunning() {
		return 1
	}
	return n
}

// WorkChanged signals that InFlightWork, or the work's progress, was reported.
func (r *acpRunner) WorkChanged() <-chan struct{} { return r.workChanged }

var (
	_ Runner       = (*acpRunner)(nil)
	_ workReporter = (*acpRunner)(nil)
	_ turnReporter = (*acpRunner)(nil)
)

// acpOutbox hands events to the Events channel without blocking the sender, so
// the SDK's notification goroutine never waits on a slow consumer.
type acpOutbox struct {
	mu     sync.Mutex
	queue  []Event
	closed bool
	wake   chan struct{}
	out    chan Event
}

func newACPOutbox() *acpOutbox {
	return &acpOutbox{wake: make(chan struct{}, 1), out: make(chan Event, acpEventBuffer)}
}

func (o *acpOutbox) push(ev Event) {
	o.mu.Lock()
	if !o.closed {
		o.queue = append(o.queue, ev)
	}
	o.mu.Unlock()
	o.signal()
}

// close ends the channel once everything pushed before it is delivered.
func (o *acpOutbox) close() {
	o.mu.Lock()
	o.closed = true
	o.mu.Unlock()
	o.signal()
}

func (o *acpOutbox) signal() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

func (o *acpOutbox) run() {
	defer close(o.out)
	for {
		o.mu.Lock()
		q, closed := o.queue, o.closed
		o.queue = nil
		o.mu.Unlock()
		for _, ev := range q {
			o.out <- ev
		}
		if len(q) == 0 {
			if closed {
				return
			}
			<-o.wake
		}
	}
}
