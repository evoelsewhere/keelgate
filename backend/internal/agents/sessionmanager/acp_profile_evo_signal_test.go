package sessionmanager

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

// A run without repository content says so, and one with an accepted hook
// declares the relay, as a program without a shell, for each event.
func TestEvoProfile_SettingsOfPlugins(t *testing.T) {
	p := testEvoProfile()
	p.cfg.RepositoryContentOff = true
	p.cfg.plugins = &runPlugins{harness: harnesses.Evo, plugins: []*runPlugin{{hooks: []skillsclient.Component{{Kind: skillsclient.KindHook}}}}}
	data, err := json.Marshal(p.settings(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		RepositoryContent *bool                      `json:"repositoryContent"`
		Hooks             map[string]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.RepositoryContent == nil || *got.RepositoryContent {
		t.Errorf("repositoryContent = %v, want false", got.RepositoryContent)
	}
	if len(got.Hooks) != len(harnesses.ClaudeHookEvents) {
		t.Errorf("hooks for %d events, want %d", len(got.Hooks), len(harnesses.ClaudeHookEvents))
	}
	const relay = `[{"hooks":[{"args":["plugin-hook"],"command":"/usr/local/bin/keelgate-shell","timeout":1260,"type":"command"}]}]`
	for _, event := range harnesses.ClaudeHookEvents {
		if string(got.Hooks[event]) != relay {
			t.Errorf("%s = %s, want %s", event, got.Hooks[event], relay)
		}
	}
}

func evoInfo(meta string) acpAdapterMessage {
	return acpAdapterMessage{
		Method: acp.ClientMethodSessionUpdate,
		Params: json.RawMessage(`{"sessionId":"s","update":{"sessionUpdate":"session_info_update","_meta":{"evo":` + meta + `}}}`),
	}
}

func TestEvoProfile_Retry(t *testing.T) {
	p := testEvoProfile()
	r := p.AdapterSignal(evoInfo(`{"retry":{"attempt":2,"maxRetries":10,"delayMs":2000,"httpStatus":529,"error":"http error 529: overloaded"}}`)).Retry
	if r == nil || r.Attempt != 2 || r.MaxRetries != 10 || r.RetryDelayMs != 2000 || r.ErrorStatus == nil || *r.ErrorStatus != 529 || !strings.Contains(r.Error, "overloaded") {
		t.Errorf("retry = %+v", r)
	}
	if r = p.AdapterSignal(evoInfo(`{"retry":{"attempt":1,"maxRetries":3,"delayMs":5,"error":"reset"}}`)).Retry; r == nil || r.ErrorStatus != nil {
		t.Errorf("a retry without an answer = %+v, want no status", r)
	}
	if sig := p.AdapterSignal(evoInfo(`{"title":"x"}`)); sig != (acpSignal{}) {
		t.Errorf("another update = %+v, want nothing", sig)
	}
}

// Subagents hold a run alive while they do something. One that does nothing for
// a minute no longer does, so the run's silence timeout ends a hanging provider.
func TestEvoProfile_Work(t *testing.T) {
	for _, tc := range []struct {
		work     string
		inFlight int
		tasks    string
	}{
		{`{"inFlight":2,"idleMs":350,"tasks":[{"id":"a_1","type":"explore"},{"id":"a_2","type":"general"}]}`, 2, "a_1:explore,a_2:general"},
		{`{"inFlight":1,"idleMs":60000,"tasks":[{"id":"a_1","type":"explore"}]}`, 0, "a_1:explore"},
		{`{"inFlight":0,"idleMs":0,"tasks":[]}`, 0, ""},
	} {
		sig := testEvoProfile().AdapterSignal(evoInfo(`{"work":` + tc.work + `}`))
		if sig.InFlightWork == nil || *sig.InFlightWork != tc.inFlight || sig.WorkGoesOn != (tc.inFlight > 0) || sig.Tasks != tc.tasks {
			t.Errorf("work %s = %+v", tc.work, sig)
		}
	}
}

// evoCalls runs a turn that sends updates and returns the calls and results it recorded.
func evoCalls(t *testing.T, profile acpProfile, updates ...map[string]any) []string {
	t.Helper()
	a := newFakeACPAgent(t)
	a.onRequest["session/prompt"] = func(a *fakeACPAgent, id, _ json.RawMessage) {
		for _, u := range updates {
			a.update(u)
		}
		a.respond(id, map[string]any{"stopReason": "end_turn"})
	}
	r := startACP(t, a, profile, nil)
	prompt(t, r, "go")
	var got []string
	for _, e := range eventsUntilStop(t, r) {
		switch e.Type {
		case EventTypeToolUse:
			u := payloadOf[ToolUsePayload](t, e)
			got = append(got, "<"+u.ParentToolUseID+"> "+u.Name+" "+string(u.Input))
		case EventTypeToolResult:
			u := payloadOf[ToolResultPayload](t, e)
			got = append(got, "<"+u.ParentToolUseID+"> = "+u.Content)
		}
	}
	return got
}

// A subagent's calls are recorded under the call that started it, also after that call ended. A picture is named.
func TestEvo_SubagentCalls(t *testing.T) {
	meta := func(tool, parent string) map[string]any {
		m := map[string]any{"toolName": tool}
		if parent != "" {
			m["parentToolCallId"] = parent
		}
		return map[string]any{"evo": m}
	}
	got := evoCalls(t, testEvoProfile(),
		map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "Look", "status": "in_progress", "rawInput": map[string]string{"prompt": "look"}, "_meta": meta("agent", "")},
		map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "completed", "_meta": meta("agent", "")},
		map[string]any{"sessionUpdate": "tool_call", "toolCallId": "a_1/c1", "title": "read a.png", "status": "in_progress", "rawInput": map[string]string{"path": "a.png"}, "_meta": meta("read", "c1")},
		map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "a_1/c1", "status": "completed", "_meta": meta("read", "c1"),
			"content": []any{map[string]any{"type": "content", "content": map[string]string{"type": "image", "data": "aQ==", "mimeType": "image/png"}}}},
	)
	want := []string{`<> agent {"prompt":"look"}`, "<> = ", `<c1> read {"path":"a.png"}`, "<c1> = [image]"}
	if !slices.Equal(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
}

// A failed call says what went wrong without Evo's own prefix. A result that starts like it stays as it is.
func TestEvo_FailedCall(t *testing.T) {
	const text = "tool error: started\n\n\nCommand aborted"
	call := func(id, status string) map[string]any {
		return map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "x", "status": status, "rawInput": map[string]string{"command": "x"},
			"content": []any{map[string]any{"type": "content", "content": map[string]string{"type": "text", "text": text}}},
			"_meta":   map[string]any{"evo": map[string]any{"toolName": "bash"}}}
	}
	got := evoCalls(t, testEvoProfile(), call("c1", "failed"), call("c2", "completed"))
	want := []string{`<> bash {"command":"x"}`, "<> = started\n\n\nCommand aborted", `<> bash {"command":"x"}`, "<> = " + text}
	if !slices.Equal(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
}

// Evo sends nothing while a quiet command runs, so the command itself keeps the
// run alive, also a subagent's. Its own time limit ends it. Another tool does not.
func TestEvo_RunningCommandIsWork(t *testing.T) {
	step := make(chan struct{})
	a := newFakeACPAgent(t)
	a.onRequest["session/prompt"] = func(a *fakeACPAgent, id, _ json.RawMessage) {
		go func() {
			for _, c := range [][2]string{{"r1", "read"}, {"a_1/c1", "bash"}} {
				call := map[string]any{"sessionUpdate": "tool_call", "toolCallId": c[0], "title": "x", "status": "in_progress", "rawInput": map[string]string{"x": "y"}, "_meta": map[string]any{"evo": map[string]any{"toolName": c[1]}}}
				a.update(call)
				<-step
				call["sessionUpdate"], call["status"] = "tool_call_update", "completed"
				a.update(call)
				<-step
			}
			a.respond(id, map[string]any{"stopReason": "end_turn"})
		}()
	}
	r := startACP(t, a, testEvoProfile(), nil)
	prompt(t, r, "go")
	for i, want := range []int{0, 0, 1, 0} {
		nextACPEvent(t, r)
		if got := r.InFlightWork(); got != want {
			t.Errorf("work after event %d = %d, want %d", i, got, want)
		}
		step <- struct{}{}
	}
	eventsUntilStop(t, r)
	if got := r.InFlightWork(); got != 0 {
		t.Errorf("work after the turn = %d", got)
	}
}

// Evo's to-do list is recorded as a finished call each time it changes. Codex's plans are left out as before.
func TestEvo_Plan(t *testing.T) {
	plan := func(status string) map[string]any {
		return map[string]any{"sessionUpdate": "plan", "entries": []any{map[string]string{"content": "Read", "priority": "medium", "status": status}}}
	}
	updates := []map[string]any{plan("in_progress"), plan("in_progress"), plan("completed")}
	want := []string{
		`<> update_todos {"todos":[{"content":"Read","status":"in_progress"}]}`, "<> = ",
		`<> update_todos {"todos":[{"content":"Read","status":"completed"}]}`, "<> = ",
	}
	if got := evoCalls(t, testEvoProfile(), updates...); !slices.Equal(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
	if got := evoCalls(t, testCodexProfile(), updates...); len(got) != 0 {
		t.Errorf("codex: calls = %q, want none", got)
	}
}
