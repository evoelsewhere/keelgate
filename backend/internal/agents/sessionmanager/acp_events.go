package sessionmanager

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/google/uuid"
)

// acpProgressEvery spaces tool_progress events; adapters send an update for
// every chunk of streamed input or output.
const acpProgressEvery = 5 * time.Second

// acpMaxTurnMessages bounds the adapter messages kept for ClassifyError; the
// terminal error is among the latest.
const acpMaxTurnMessages = 64

// maxTurnQuestions and maxQuestionBytes bound what a run records of the
// questions of MCP servers: a server can ask again and again when it is declined.
const (
	maxTurnQuestions = 20
	maxQuestionBytes = 4 << 10
)

// A question of an MCP server is recorded as a call of mcpQuestionTool, with an
// id that starts with mcpQuestionID and questionDeclinedText as its result.
const (
	mcpQuestionTool      = "MCP question"
	mcpQuestionID        = "question-"
	questionDeclinedText = "The question was declined: nobody can answer it in a run. The agent goes on without an answer."
)

// isMCPQuestion reports the call id of a recorded question. An MCP server asked
// it, so it says nothing about what the agent does.
func isMCPQuestion(callID string) bool { return strings.HasPrefix(callID, mcpQuestionID) }

type acpCallKey struct {
	parent, id string
}

type acpToolCall struct {
	skills    acpSkills
	location  string
	ambiguous bool
	name      string
	title     string
	parent    string
	kind      acp.ToolKind
	input     any
	// output is streamed output a profile collects across updates.
	output     strings.Builder
	recorded   bool // tool_use emitted
	command    bool // a call of the translator's commandTool
	done       bool // tool_result emitted
	startedAt  time.Time
	progressAt time.Time
}

// acpTranslator turns ACP updates and prompt responses into keelgate events. The
// SDK's notification goroutine, the prompt goroutine and Start all use it, so
// its state is guarded by mu.
type acpTranslator struct {
	mu        sync.Mutex
	text      turnText
	thinking  strings.Builder
	tools     map[acpCallKey]*acpToolCall
	skills    acpSkills
	subagents map[string]bool // child sessions already recorded
	root      string          // the run's session; empty until it is open
	retries   int             // api_retry events this turn
	messages  []acpAdapterMessage
	questions map[string]bool // questions recorded this turn, by tool call and text
	replaying bool
	emitFn    func(EventType, any)
	classify  func(acpTurnEnd) acpTurnVerdict
	hadText   bool   // text_block recorded this turn
	lastChunk string // the turn's latest reply chunk
	view      func(*acpToolCall, acp.ToolCallUpdate) acpToolView
	notice    func(chunk string) bool // a chunk to leave out of the reply
	planTool  string                  // records a plan as a call of this tool; empty drops it
	lastPlan  string                  // the plan recorded last
	// commandTool is the tool commandRunning looks for; empty finds none.
	commandTool string
	now         func() time.Time
}

func newACPTranslator(emit func(EventType, any), classify func(acpTurnEnd) acpTurnVerdict) *acpTranslator {
	return &acpTranslator{tools: make(map[acpCallKey]*acpToolCall), subagents: make(map[string]bool), emitFn: emit, classify: classify, view: acpDefaultToolView, notice: func(string) bool { return false }, now: time.Now}
}

// emit drops events while a session/load replays history already recorded.
func (t *acpTranslator) emit(typ EventType, payload any) {
	if !t.replaying {
		t.emitFn(typ, payload)
	}
}

func (t *acpTranslator) setReplaying(on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.replaying = on
	if !on {
		t.text.Reset()
		t.thinking.Reset()
		t.tools = make(map[acpCallKey]*acpToolCall)
		t.messages = nil
		t.questions = nil
		t.hadText = false
		t.lastChunk = ""
	}
}

// recordText takes the text streamed so far and hands it to record while no
// update is translated, so that what record emits comes behind the text's pieces.
func (t *acpTranslator) recordText(record func(string)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if text := t.text.take(); text != "" {
		record(text)
	}
}

// adapterMessage keeps msg for the turn's ClassifyError and emits its retry.
func (t *acpTranslator) adapterMessage(msg acpAdapterMessage, retry *APIRetryPayload) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.messages = append(t.messages, msg)
	if len(t.messages) > acpMaxTurnMessages {
		t.messages = t.messages[len(t.messages)-acpMaxTurnMessages:]
	}
	if retry != nil {
		t.retries++
		if retry.Attempt == 0 {
			retry.Attempt = t.retries
		}
		t.emit(EventTypeAPIRetry, *retry)
	}
}

// handleSessionUpdate translates an update and reports whether it was used. An
// announced child's calls nest and its text stays out; other sessions are dropped.
func (t *acpTranslator) handleSessionUpdate(u acp.SessionUpdate, session string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	parent, known := t.parentSession(session)
	if !known {
		return false
	}
	switch {
	case parent != "" && (u.AgentMessageChunk != nil || u.AgentThoughtChunk != nil):
	case u.AgentMessageChunk != nil:
		if c := u.AgentMessageChunk.Content.Text; c != nil && !t.notice(c.Text) {
			t.text.WriteString(c.Text)
			t.lastChunk = c.Text
			t.emit(EventTypeTextDelta, TextDeltaPayload{Delta: c.Text})
		}
	case u.AgentThoughtChunk != nil:
		if c := u.AgentThoughtChunk.Content.Text; c != nil {
			t.thinking.WriteString(c.Text)
			t.emit(EventTypeThinkingDelta, ThinkingDeltaPayload{Delta: c.Text})
		}
	case u.Plan != nil && parent == "":
		t.plan(u.Plan.Entries)
	case u.ToolCall != nil:
		c := u.ToolCall
		status := c.Status
		if status == "" {
			status = acp.ToolCallStatusPending // the spec's default for a new call
		}
		t.toolCall(acp.ToolCallUpdate{
			ToolCallId: c.ToolCallId, Title: acp.PatchSet(c.Title), Kind: acp.PatchSet(c.Kind), Status: acp.PatchSet(status),
			RawInput: acpPatchIfSet(c.RawInput), RawOutput: acpPatchIfSet(c.RawOutput),
			Content: acpPatchIfSet(c.Content), Meta: acpPatchIfSet(c.Meta), Locations: acpPatchIfSet(c.Locations),
		}, parent, true)
	case u.ToolCallUpdate != nil:
		c := u.ToolCallUpdate
		t.toolCall(acp.ToolCallUpdate{
			ToolCallId: c.ToolCallId, Title: c.Title, Kind: c.Kind, Status: c.Status,
			RawInput: c.RawInput, RawOutput: c.RawOutput, Content: c.Content, Meta: c.Meta, Locations: c.Locations,
		}, parent, false)
	}
	return true
}

// plan records the harness's to-do list as a finished call, when it changed.
func (t *acpTranslator) plan(entries []acp.PlanEntry) {
	if t.planTool == "" {
		return
	}
	todos := make([]map[string]string, 0, len(entries))
	for _, e := range entries {
		todos = append(todos, map[string]string{"content": e.Content, "status": string(e.Status)})
	}
	data, err := json.Marshal(todos)
	if err != nil || string(data) == t.lastPlan {
		return
	}
	t.lastPlan = string(data)
	id := "plan-" + uuid.NewString()
	t.recordToolUse(id, &acpToolCall{}, acpToolView{Name: t.planTool, Input: map[string]any{"todos": todos}})
	t.emit(EventTypeToolResult, newToolResult(id, "", false, ""))
}

// parentSession is session when it is an announced child's, and empty for the
// run's own. known is false for any other session.
func (t *acpTranslator) parentSession(session string) (parent string, known bool) {
	if t.subagents[session] {
		return session, true
	}
	return "", t.root == "" || session == t.root
}

func (t *acpTranslator) setRoot(session string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.root = session
}

// skillRead records a read the adapter did not report, as a finished call. It
// leaves the buffered reply alone.
func (t *acpTranslator) skillRead(read skillRead) {
	t.mu.Lock()
	defer t.mu.Unlock()
	input, err := json.Marshal(map[string]string{"package": read.pkg})
	if err != nil {
		input = []byte(`{}`)
	}
	t.emit(EventTypeToolUse, ToolUsePayload{ID: read.id, Name: codexSkillsTool, Input: input})
	result := newToolResult(read.id, read.resource, false, "")
	result.SkillLoad = &read.load
	t.emit(EventTypeToolResult, result)
}

// questionDeclined records a question of an MCP server as a finished call that
// failed, beside the tool call that asked. The same question of a call is
// recorded once a turn. It reports whether it recorded this one.
func (t *acpTranslator) questionDeclined(callID, question string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	question = bounded(question, maxQuestionBytes)
	asked := callID + "\x00" + question
	if t.questions[asked] || len(t.questions) >= maxTurnQuestions {
		return false
	}
	if t.questions == nil {
		t.questions = make(map[string]bool)
	}
	t.questions[asked] = true
	parent := ""
	if c := t.tools[t.callKey("", callID, false, nil)]; c != nil {
		parent = c.parent
	}
	id := mcpQuestionID + uuid.NewString()
	t.recordToolUse(id, &acpToolCall{parent: parent}, acpToolView{Name: mcpQuestionTool, Input: map[string]string{"question": question}})
	t.emit(EventTypeToolResult, newToolResult(id, questionDeclinedText, true, parent))
	return true
}

// subagent records a child session as a finished call keyed by its session id,
// so the child's calls nest under it. A child is recorded once.
func (t *acpTranslator) subagent(child string, view acpToolView, result string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.subagents[child] {
		return
	}
	t.subagents[child] = true
	t.recordToolUse(child, &acpToolCall{startedAt: t.now(), done: true}, view)
	t.emit(EventTypeToolResult, newToolResult(child, result, false, ""))
}

// Claude can omit the parent on a later update. Recover it only for a
// unique call in the same session. ACP child sessions have their own IDs.
func (t *acpTranslator) callKey(parent, id string, initial bool, claude map[string]any) acpCallKey {
	if p, _ := claude["parentToolUseId"].(string); p != "" {
		parent = p
	}
	key := acpCallKey{parent, id}
	if parent != "" || initial || t.tools[key] != nil {
		return key
	}
	for k := range t.tools {
		if k.id == id && !t.subagents[k.parent] {
			if key.parent != "" {
				return acpCallKey{id: id}
			}
			key = k
		}
	}
	return key
}

// acpCallMeta is what Claude's adapter says of a call, and the call's parent.
// Evo names, on each update, the call of a subagent's agent, or the run_code call
// whose program made this one.
func acpCallMeta(u acp.ToolCallUpdate, parent string) (claude map[string]any, of string) {
	meta := acpMeta(u)
	claude, _ = meta["claudeCode"].(map[string]any)
	if evo, _ := meta["evo"].(map[string]any); evo != nil && parent == "" {
		parent, _ = evo["parentToolCallId"].(string)
	}
	return claude, parent
}

// toolCall follows a tool call through its updates. Name, title and rawInput
// carry forward, since adapters stream the input over several updates after the
// pending one, and tool_use waits for the first update past pending that has a
// complete input (one the view does not mark streaming) or a running status.
func (t *acpTranslator) toolCall(u acp.ToolCallUpdate, parent string, initial bool) {
	id := string(u.ToolCallId)
	claude, parent := acpCallMeta(u, parent)
	key := t.callKey(parent, id, initial, claude)
	c, ok := t.tools[key]
	if !ok {
		c = &acpToolCall{startedAt: t.now(), parent: key.parent, skills: t.skills}
		t.tools[key] = c
	}
	c.carry(u, claude)
	view := t.view(c, u)
	status, _ := u.Status.Value()
	if c.done || status == acp.ToolCallStatusPending {
		return
	}
	terminal := status == acp.ToolCallStatusCompleted || status == acp.ToolCallStatusFailed
	if !c.recorded {
		if !terminal && status != acp.ToolCallStatusInProgress && (c.input == nil || view.Streaming) {
			return
		}
		t.recordToolUse(id, c, view)
	}
	switch {
	case terminal:
		c.done = true
		result := newToolResult(id, view.Output, view.IsError || status == acp.ToolCallStatusFailed, c.parent)
		if !result.IsError && id != "" {
			result.SkillLoad = view.SkillLoad
		}
		t.emit(EventTypeToolResult, result)
	case t.now().Sub(c.progressAt) >= acpProgressEvery:
		c.progressAt = t.now()
		t.emit(EventTypeToolProgress, ToolProgressPayload{
			ToolUseID:       id,
			ToolName:        view.Name,
			ParentToolUseID: c.parent,
			ElapsedSeconds:  int(t.now().Sub(c.startedAt).Seconds()),
		})
	}
}

// carry keeps the first title and kind, the name, the latest non-empty input
// and the read location. An adapter can retitle a call as it goes on.
func (c *acpToolCall) carry(u acp.ToolCallUpdate, claude map[string]any) {
	locations, _ := u.Locations.Value()
	for _, loc := range locations {
		if loc.Path == "" || c.location != "" && c.location != loc.Path {
			c.ambiguous = true
		}
		c.location = loc.Path
	}
	if v, ok := u.Title.Value(); ok && c.title == "" {
		c.title = v
	}
	if v, ok := u.Kind.Value(); ok && c.kind == "" {
		c.kind = v
	}
	if n, _ := claude["toolName"].(string); n != "" {
		c.name = n
	}
	if in := acpRaw(u.RawInput); hasACPInput(in) {
		c.input = in
	}
}

func (t *acpTranslator) recordToolUse(id string, c *acpToolCall, view acpToolView) {
	c.recorded, c.progressAt = true, t.now()
	c.command = t.commandTool != "" && view.Name == t.commandTool
	if c.parent == "" && t.text.wasTaken() {
		t.hadText = true
	}
	if t.text.Len() > 0 && c.parent == "" {
		t.emit(EventTypeTextBlock, TextBlockPayload{Content: t.text.String()})
		t.text.Reset()
		t.hadText = true
	}
	input := json.RawMessage(`{}`)
	if view.Input != nil {
		if b, err := json.Marshal(view.Input); err == nil {
			input = b
		}
	}
	t.emit(EventTypeToolUse, ToolUsePayload{ID: id, Name: view.Name, Input: input, ParentToolUseID: c.parent})
}

func (c *acpToolCall) toolName() string {
	if c.name != "" {
		return c.name
	}
	return c.title
}

// hasACPInput is false for a missing or empty rawInput, which Claude sends on
// the pending update before the real input streams in.
func hasACPInput(v any) bool {
	if m, ok := v.(map[string]any); ok {
		return len(m) > 0
	}
	return v != nil
}

// acpToolOutput is a tool's output as text.
func acpToolOutput(content []acp.ToolCallContent, raw any) string {
	var parts []string
	for _, c := range content {
		switch {
		case c.Content == nil:
		case c.Content.Content.Text != nil:
			parts = append(parts, c.Content.Content.Text.Text)
		case c.Content.Content.Image != nil:
			parts = append(parts, "[image]")
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "\n")
	}
	switch v := raw.(type) {
	case nil:
		return ""
	case string:
		return v
	case []any:
		for _, e := range v {
			if m, ok := e.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					parts = append(parts, s)
				}
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
	}
	b, _ := json.Marshal(raw)
	return string(b)
}

// cutShort records the reply of a turn that ends without an end of its own.
func (t *acpTranslator) cutShort() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.flushPartial()
}

// flushPartial emits the text of a cut-short turn, marked interrupted.
func (t *acpTranslator) flushPartial() {
	if t.text.Len() > 0 || t.thinking.Len() > 0 {
		t.emit(EventTypeMessageComplete, MessageCompletePayload{Text: t.text.String(), Thinking: t.thinking.String(), Interrupted: true})
	}
	t.text.Reset()
	t.thinking.Reset()
}

// pruneTools drops finished calls at the end of a turn. A turn cut short
// closes its running calls too, so a late update for one emits nothing.
func (t *acpTranslator) pruneTools(cutShort bool) {
	for id, c := range t.tools {
		switch {
		case c.done:
			delete(t.tools, id)
		case cutShort:
			c.done = true
		}
	}
}

// commandRunning reports a recorded call of commandTool that has not ended and
// is younger than the limit of background work.
func (t *acpTranslator) commandRunning() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, c := range t.tools {
		if c.command && !c.done && t.now().Sub(c.startedAt) < workHoldLimit {
			return true
		}
	}
	return false
}

// endTurn translates a session/prompt response.
func (t *acpTranslator) endTurn(stop acp.StopReason, rpcErr *acp.RequestError) {
	t.mu.Lock()
	defer t.mu.Unlock()
	turn := acpTurnEnd{StopReason: stop, RPCErr: rpcErr, Messages: t.messages, Text: t.text.String(), LastChunk: t.lastChunk, HadText: t.hadText || t.text.wasTaken()}
	t.messages = nil
	t.questions = nil
	t.retries = 0
	t.hadText = false
	t.lastChunk = ""
	v := t.classify(turn)
	if v.Text != nil {
		t.text.Reset()
		t.text.WriteString(*v.Text)
	}
	code := v.Code
	switch {
	case v.Complete:
		t.emit(EventTypeMessageComplete, MessageCompletePayload{Text: t.text.String(), Thinking: t.thinking.String()})
		t.text.Reset()
		t.thinking.Reset()
		t.pruneTools(false)
	case rpcErr == nil && stop == acp.StopReasonCancelled:
		t.flushPartial()
		t.pruneTools(true)
		t.emit(EventTypeTurnStopped, TurnStoppedPayload{Reason: "user"})
	case rpcErr != nil || code != "" || stop != acp.StopReasonEndTurn:
		t.flushPartial()
		t.pruneTools(true)
		if code == "" {
			code = acpDefaultErrorCode
		}
		msg := "agent stopped: " + string(stop)
		switch {
		case v.Message != "":
			msg = v.Message
		case rpcErr != nil:
			msg = fmt.Sprintf("agent error %d: %s", rpcErr.Code, rpcErr.Message)
		}
		t.emit(EventTypeRunError, RunErrorPayload{Code: code, Message: msg, CutOff: v.CutOff})
	default:
		t.emit(EventTypeMessageComplete, MessageCompletePayload{Text: t.text.String(), Thinking: t.thinking.String()})
		t.text.Reset()
		t.thinking.Reset()
		t.pruneTools(false)
	}
	t.emit(EventTypeMessageStop, nil)
}

// toolResultText returns a tool result's content as text. MCP, Agent, and
// runtime tools return an array of blocks: text blocks are joined, and other
// blocks (images) are named rather than inlined.
func toolResultText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return string(raw)
	}
	parts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		} else {
			parts = append(parts, "["+b.Type+"]")
		}
	}
	return strings.Join(parts, "\n")
}

// acpPatchIfSet is a set Patch for a non-nil value and an unset one otherwise,
// so a missing field stays distinguishable from a present one.
func acpPatchIfSet[T any](v T) acp.Patch[T] {
	if any(v) == nil || reflect.ValueOf(v).IsNil() {
		return acp.Patch[T]{}
	}
	return acp.PatchSet(v)
}

// acpRaw decodes a raw JSON patch to the generic value, nil when it is unset,
// null or not valid JSON.
func acpRaw(p acp.Patch[json.RawMessage]) any {
	b, ok := p.Value()
	if !ok || len(b) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil
	}
	return v
}

// acpMeta is the _meta map of an update with each value decoded, nil when it has none.
func acpMeta(u acp.ToolCallUpdate) map[string]any {
	m, _ := u.Meta.Value()
	return acpMetaValues(m)
}

// acpMetaValues decodes each value of a _meta map, skipping any that is not valid JSON.
func acpMetaValues(m acp.Meta) map[string]any {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, raw := range m {
		var v any
		if json.Unmarshal(raw, &v) == nil {
			out[k] = v
		}
	}
	return out
}

// acpNewMeta encodes values as a _meta map, nil when there are none or one does not encode.
func acpNewMeta(values map[string]any) acp.Meta {
	m, err := acp.NewMeta(values)
	if err != nil {
		return nil
	}
	return m
}

// acpContent is the content blocks of an update, nil when it has none.
func acpContent(u acp.ToolCallUpdate) []acp.ToolCallContent {
	c, _ := u.Content.Value()
	return c
}
