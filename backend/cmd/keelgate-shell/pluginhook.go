package main

// `keelgate-shell plugin-hook` is the one hook that Claude Code's managed settings
// and Evo's settings declare for every event.
// It runs the run's accepted plugin hooks in the sandbox and hands the harness
// only a block, a denial, changed input and added context. It runs nothing
// here, never provisions a sandbox, and does nothing when it cannot work.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/execclient"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/pluginfile"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

const (
	hookArg = "plugin-hook"

	defaultHookTimeout = 60 * time.Second
	maxHookTimeout     = 600 * time.Second
	// relayLimit bounds the whole relay. The timeout in the managed settings is above it.
	relayLimit = 1200 * time.Second

	maxEventBytes  = 32 << 20
	maxStdoutBytes = 64 << 10
	maxStderrBytes = 8 << 10
	// maxContextBytes is what Claude Code keeps of added context.
	maxContextBytes = 10000
	maxParallel     = 8
	// maxStopBlocks ends a Stop hook that would keep the agent going for good.
	maxStopBlocks = 10

	exitBlock = 2
)

const (
	eventPreToolUse         = "PreToolUse"
	eventPostToolUse        = "PostToolUse"
	eventPostToolUseFailure = "PostToolUseFailure"
	eventUserPromptSubmit   = "UserPromptSubmit"
	eventSessionStart       = "SessionStart"
	eventSubagentStart      = "SubagentStart"
	eventStop               = "Stop"
	eventSubagentStop       = "SubagentStop"
)

// hookEvent is what the relay reads of a harness's hook input.
type hookEvent struct {
	Event          string `json:"hook_event_name"`
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	Cwd            string `json:"cwd"`
	ToolName       string `json:"tool_name"`
	Source         string `json:"source"`
	Trigger        string `json:"trigger"`
	AgentType      string `json:"agent_type"`
	Reason         string `json:"reason"`
}

// matchValues are what a matcher is compared with, per event, or nil for an
// event without one.
func (e harnessEvent) matchValues() []string {
	switch e.Event {
	case eventPreToolUse, eventPostToolUse, eventPostToolUseFailure:
		return e.names
	case eventSessionStart:
		return []string{e.Source}
	case "PreCompact":
		return []string{e.Trigger}
	case eventSubagentStart, eventSubagentStop:
		return []string{e.AgentType}
	case "SessionEnd":
		return []string{e.Reason}
	}
	return nil
}

// matches is Claude Code's matcher: empty or * is all, names with | or , are
// exact, and anything else is a regular expression. An event without a value to
// match takes every hook. A pattern Go cannot read matches nothing.
func matches(matcher string, e harnessEvent) bool {
	values := e.matchValues()
	if values == nil || matcher == "" || matcher == "*" {
		return true
	}
	if harnesses.ExactHookMatcher(matcher) {
		return slices.ContainsFunc(strings.FieldsFunc(matcher, func(r rune) bool { return r == '|' || r == ',' }),
			func(name string) bool { return slices.Contains(values, strings.TrimSpace(name)) })
	}
	re, err := regexp.Compile(matcher)
	return err == nil && slices.ContainsFunc(values, re.MatchString)
}

// hookRun is what one hook did.
type hookRun struct {
	event    string
	exit     int
	stdout   string
	stderr   string
	async    bool
	finished bool
}

// runPluginHook answers one event. It returns the exit code.
func runPluginHook(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer) int {
	workspace := os.Getenv("WORKSPACE")
	file, err := pluginfile.Load(workspace)
	if err != nil || len(file.Hooks) == 0 {
		// Read the event so that the harness's write does not fail.
		_, _ = io.Copy(io.Discard, io.LimitReader(stdin, maxEventBytes))
		return 0
	}
	input, err := io.ReadAll(io.LimitReader(stdin, maxEventBytes))
	if err != nil {
		return 0
	}
	event, ok := readEvent(file.Harness, input)
	if !ok {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, relayLimit)
	defer cancel()
	state := hookState{workspace: workspace, session: event.SessionID}
	if state.silenced(event.Event) {
		return 0
	}
	result := relayEvent(ctx, state, file.Hooks, event)
	state.count(event.Event, result)
	if result.exit2 != "" {
		_, _ = io.WriteString(stderr, result.exit2)
		return exitBlock
	}
	if result.input != nil && event.evoTool != "" {
		result.input = evoInput(event.evoTool, result.input)
	}
	if out := result.json(event.Event); out != nil {
		_, _ = stdout.Write(out)
	}
	return 0
}

func isStop(event string) bool { return event == eventStop || event == eventSubagentStop }

// silenced reports a Stop hook that has blocked too often in a row. A new
// prompt asks it again.
func (s hookState) silenced(event string) bool {
	if event == eventUserPromptSubmit {
		s.reset(eventStop)
		s.reset(eventSubagentStop)
	}
	return isStop(event) && s.blocks(event) >= maxStopBlocks
}

// count keeps how often in a row a Stop hook has blocked.
func (s hookState) count(event string, result hookResult) {
	switch {
	case !isStop(event):
	case result.blocked():
		s.block(event)
	default:
		s.reset(event)
	}
}

// deferredStart is the SessionStart hooks still to run before event's own, and
// the source they are matched with. They wait for a sandbox, then run once
// before the hooks of the next prompt or tool result.
func deferredStart(state hookState, hooks []pluginfile.Hook, event harnessEvent) ([]pluginfile.Hook, string) {
	if event.Event != eventUserPromptSubmit && event.Event != eventPostToolUse || state.started() {
		return nil, ""
	}
	start := event
	start.Event, start.Source = eventSessionStart, "startup"
	return selectHooks(hooks, start), start.Source
}

// relayEvent runs the hooks of event in the sandbox and combines what they say.
// Without hooks to run or a sandbox it says nothing.
func relayEvent(ctx context.Context, state hookState, hooks []pluginfile.Hook, event harnessEvent) hookResult {
	selected := selectHooks(hooks, event)
	deferred, source := deferredStart(state, hooks, event)
	if len(selected) == 0 && len(deferred) == 0 {
		return hookResult{}
	}
	sb, ok, err := execclient.Find(ctx, state.workspace)
	if err != nil || !ok {
		return hookResult{}
	}
	var runs []hookRun
	if len(deferred) > 0 && state.claimStart() {
		payload, err := json.Marshal(map[string]string{
			"hook_event_name": eventSessionStart, "source": source, "session_id": event.SessionID,
			"transcript_path": event.TranscriptPath, "cwd": event.Cwd,
		})
		if err == nil {
			runs = runHooks(ctx, sb, state.workspace, event.Cwd, deferred, payload)
			if !slices.ContainsFunc(runs, func(r hookRun) bool { return r.finished }) {
				state.releaseStart()
			}
		}
	}
	if len(selected) > 0 {
		if event.Event == eventSessionStart {
			state.claimStart()
		}
		runs = append(runs, runHooks(ctx, sb, state.workspace, event.Cwd, selected, event.payload)...)
	}
	return combine(event.Event, runs)
}

func selectHooks(hooks []pluginfile.Hook, event harnessEvent) []pluginfile.Hook {
	var out []pluginfile.Hook
	for _, h := range hooks {
		if h.Event == event.Event && h.Command != "" && matches(h.Matcher, event) {
			out = append(out, h)
		}
	}
	return out
}

// runHooks runs hooks side by side, as Claude Code does, and returns them in
// their order.
func runHooks(ctx context.Context, sb execclient.Sandbox, workspace, cwd string, hooks []pluginfile.Hook, input []byte) []hookRun {
	runs := make([]hookRun, len(hooks))
	slots := make(chan struct{}, maxParallel)
	var wg sync.WaitGroup
	for i, h := range hooks {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			runs[i] = runHook(ctx, sb, workspace, cwd, h, input)
		})
	}
	wg.Wait()
	return runs
}

func hookTimeout(secs int) time.Duration {
	if secs <= 0 {
		return defaultHookTimeout
	}
	return min(time.Duration(secs)*time.Second, maxHookTimeout)
}

// hookCommand is the shell command of h. A command with args is one program and
// its arguments, in which only the plugin's variables are filled.
func hookCommand(h pluginfile.Hook) string {
	command := h.Command
	if h.Args != nil {
		words := []string{"exec", pluginfile.Word(h.Command, pluginfile.IsPluginVar)}
		for _, a := range h.Args {
			words = append(words, pluginfile.Word(a, pluginfile.IsPluginVar))
		}
		command = strings.Join(words, " ")
	}
	if h.Async {
		command = detached(command, hookTimeout(h.TimeoutSecs))
	}
	return `mkdir -p "$CLAUDE_PLUGIN_DATA" 2>/dev/null` + "\n" + command
}

// detached is a shell command that starts command with this one's input and
// does not wait for it. A session of its own keeps it when the exec server ends
// what is left of this one. An image without setsid waits.
func detached(command string, limit time.Duration) string {
	run := `timeout "$2" "${SHELL:-/bin/sh}" -c "$1" <"$0" >/dev/null 2>&1; rm -f "$0"`
	return `input=$(mktemp) && cat >"$input" || exit 0
if command -v setsid >/dev/null; then
  setsid sh -c ` + pluginfile.Quote(run) + ` "$input" ` + pluginfile.Quote(command) + " " + strconv.Itoa(int(limit.Seconds())) + ` >/dev/null 2>&1 </dev/null &
else
  sh -c ` + pluginfile.Quote(run) + ` "$input" ` + pluginfile.Quote(command) + " " + strconv.Itoa(int(limit.Seconds())) + `
fi`
}

// runHook runs one hook. A hook that did not finish, on its timeout or a lost
// sandbox, has no say.
func runHook(ctx context.Context, sb execclient.Sandbox, workspace, cwd string, h pluginfile.Hook, input []byte) hookRun {
	run := hookRun{event: h.Event, async: h.Async}
	ctx, cancel := context.WithTimeout(ctx, hookTimeout(h.TimeoutSecs))
	defer cancel()
	if cwd == "" {
		cwd = workspace
	}
	p, err := execclient.Attach(ctx, sb, execclient.Command{Command: hookCommand(h), WorkingDir: cwd, Env: append(pluginfile.Assignments(h.Env), pluginfile.Env(workspace, h.Plugin, h.Root)...)})
	if err != nil {
		return run
	}
	defer p.Close()
	// A hook may exit without reading its input, so a failed send is not an error.
	go func() {
		if _, err := p.Write(input); err == nil {
			_ = p.CloseStdin()
		}
	}()
	var stdout, stderr []byte
	for {
		out, err := p.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return run
		}
		stdout = appendBounded(stdout, out.Stdout, maxStdoutBytes)
		stderr = appendBounded(stderr, out.Stderr, maxStderrBytes)
		if out.Exit != nil {
			run.exit, run.finished = *out.Exit, true
		}
	}
	run.stdout, run.stderr = string(stdout), string(stderr)
	return run
}

func appendBounded(dst, src []byte, limit int) []byte {
	return append(dst, src[:min(len(src), limit-len(dst))]...)
}

// hookResult is what the hooks of an event say together.
type hookResult struct {
	exit2    string
	block    []string
	blockSet bool
	deny     []string
	denied   bool
	input    json.RawMessage
	context  []string
}

func (r hookResult) blocked() bool { return r.exit2 != "" || r.blockSet }

// hookOutput is the part of a hook's JSON answer the relay passes on.
type hookOutput struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
	Specific struct {
		PermissionDecision string          `json:"permissionDecision"`
		Reason             string          `json:"permissionDecisionReason"`
		UpdatedInput       json.RawMessage `json:"updatedInput"`
		AdditionalContext  string          `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

// combine reads the runs of event. A deferred SessionStart run can only add
// context: it must not block the event it runs before.
func combine(event string, runs []hookRun) hookResult {
	var r hookResult
	var blocking []string
	for _, run := range runs {
		if !run.finished || run.async {
			continue
		}
		own := run.event == event
		if run.exit == exitBlock && own && event != eventSessionStart {
			blocking = append(blocking, strings.TrimSpace(run.stderr))
		}
		if run.exit == 0 {
			r.read(run, own)
		}
	}
	if len(blocking) > 0 {
		r.exit2 = strings.Join(blocking, "\n")
		if r.exit2 == "" {
			r.exit2 = "A plugin hook blocked this."
		}
	}
	return r
}

// read adds what a successful run printed. own marks a hook of the event being
// answered, the only kind that may decide about it.
func (r *hookResult) read(run hookRun, own bool) {
	text := strings.TrimSpace(run.stdout)
	var out hookOutput
	if !strings.HasPrefix(text, "{") || json.Unmarshal([]byte(text), &out) != nil {
		if text != "" && (run.event == eventUserPromptSubmit || run.event == eventSessionStart) {
			r.context = append(r.context, text)
		}
		return
	}
	if out.Specific.AdditionalContext != "" {
		r.context = append(r.context, out.Specific.AdditionalContext)
	}
	if !own {
		return
	}
	if out.Decision == "block" {
		r.blockSet = true
		r.block = append(r.block, out.Reason)
	}
	if run.event != eventPreToolUse {
		return
	}
	if out.Specific.PermissionDecision == "deny" {
		r.denied = true
		r.deny = append(r.deny, out.Specific.Reason)
	}
	if len(out.Specific.UpdatedInput) > 0 && out.Specific.UpdatedInput[0] == '{' {
		r.input = out.Specific.UpdatedInput
	}
}

// contextEvents are the events whose answer may add context.
var contextEvents = []string{eventPreToolUse, eventPostToolUse, eventPostToolUseFailure, eventUserPromptSubmit, eventSessionStart, eventSubagentStart}

// json is the answer for the harness, or nil for none. Nothing but the fields
// built here can reach it.
func (r hookResult) json(event string) []byte {
	out := map[string]any{}
	if r.blockSet {
		out["decision"], out["reason"] = "block", bounded(strings.Join(r.block, "\n"), maxContextBytes)
	}
	specific := map[string]any{}
	if r.denied {
		specific["permissionDecision"] = "deny"
		specific["permissionDecisionReason"] = bounded(strings.Join(r.deny, "\n"), maxContextBytes)
	} else if r.input != nil {
		specific["updatedInput"] = r.input
	}
	if len(r.context) > 0 && slices.Contains(contextEvents, event) {
		specific["additionalContext"] = bounded(strings.Join(r.context, "\n"), maxContextBytes)
	}
	if len(specific) > 0 {
		specific["hookEventName"] = event
		out["hookSpecificOutput"] = specific
	}
	if len(out) == 0 {
		return nil
	}
	data, err := json.Marshal(out)
	if err != nil {
		return nil
	}
	return data
}

func bounded(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return strings.ToValidUTF8(s[:limit], "")
}

// hookState is what the relay remembers between events, in the run's home. The
// agent can change it, which only changes when its own hooks run.
type hookState struct {
	workspace, session string
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// name is the path of a state file below the workspace.
func (s hookState) name(kind string) string {
	home, err := filepath.Rel(s.workspace, runfs.HomeDir(s.workspace))
	if err != nil {
		home = "."
	}
	session := unsafeName.ReplaceAllString(s.session, "_")
	return filepath.Join(home, ".plugin-hooks", session[:min(len(session), 100)]+"-"+kind)
}

// open is the workspace, so that no link in it leads a write out.
func (s hookState) open() (*os.Root, bool) {
	root, err := os.OpenRoot(s.workspace)
	if err != nil {
		return nil, false
	}
	if err := root.MkdirAll(filepath.Dir(s.name("")), 0o700); err != nil {
		_ = root.Close()
		return nil, false
	}
	return root, true
}

func (s hookState) started() bool {
	root, ok := s.open()
	if !ok {
		return true
	}
	defer func() { _ = root.Close() }()
	_, err := root.Lstat(s.name(eventSessionStart))
	return err == nil
}

// claimStart marks the SessionStart hooks as run. Of calls side by side one wins.
func (s hookState) claimStart() bool {
	root, ok := s.open()
	if !ok {
		return false
	}
	defer func() { _ = root.Close() }()
	f, err := root.OpenFile(s.name(eventSessionStart), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	return f.Close() == nil
}

func (s hookState) releaseStart() { s.reset(eventSessionStart) }

// blocks is how often in a row the hooks of event have blocked.
func (s hookState) blocks(event string) int {
	root, ok := s.open()
	if !ok {
		return 0
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(s.name(event))
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return n
}

func (s hookState) block(event string) {
	n := s.blocks(event) + 1
	root, ok := s.open()
	if !ok {
		return
	}
	defer func() { _ = root.Close() }()
	_ = root.WriteFile(s.name(event), []byte(strconv.Itoa(n)), 0o600)
}

func (s hookState) reset(kind string) {
	root, ok := s.open()
	if !ok {
		return
	}
	defer func() { _ = root.Close() }()
	_ = root.Remove(s.name(kind))
}
