package sessionmanager

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordingNotifier struct {
	NoopNotifier
	mu    sync.Mutex
	taken []string
}

func (n *recordingNotifier) Notify(ctx context.Context, _ string, ev Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var p struct {
		Code        string `json:"code"`
		CutOff      bool   `json:"cut_off"`
		Interrupted bool   `json:"interrupted"`
	}
	if len(ev.Payload) > 0 {
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return err
		}
	}
	line := string(ev.Type)
	if p.Code != "" {
		line += " " + p.Code
	}
	if p.CutOff {
		line += " cut_off"
	}
	if p.Interrupted {
		line += " interrupted"
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.taken = append(n.taken, line)
	return nil
}

func (n *recordingNotifier) events() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.taken)
}

type slowToBeReaped struct{ acpProc }

func (p slowToBeReaped) Wait() error {
	time.Sleep(100 * time.Millisecond)
	return p.acpProc.Wait()
}

type oneSkillRead struct {
	*fakeACPProfile
	read bool
}

func (*oneSkillRead) threadOpened(string, string, bool) {}

func (p *oneSkillRead) turnSkillReads(acpSkills) []skillRead {
	if p.read {
		return nil
	}
	p.read = true
	return []skillRead{{id: "read-1", pkg: "notes"}}
}

func TestClose_AddsNoEndToTheTurnItCutsShort(t *testing.T) {
	toolCall := map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "Bash", "status": "in_progress"}
	reply := map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "half a reply"}}
	thought := map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]string{"type": "text", "text": "thinking"}}

	closeRun := func(reg *Registry) { _ = reg.Close(context.Background(), "run-1") }
	shutdown := func(reg *Registry) { reg.CloseAll(context.Background()) }
	outOfMemory := func(reg *Registry) {
		full := MemoryReport{WorkingSetBytes: 100, LimitBytes: 100}
		reg.relieveMemory(context.Background(), &memorySequence{reports: []MemoryReport{full, {}}}, 0.9)
	}

	tests := []struct {
		name      string
		update    map[string]any
		triggered bool
		queued    bool
		skillRead bool
		close     func(*Registry)
		want      []string
	}{
		{name: "close during a tool call", update: toolCall, close: closeRun, want: []string{"tool_use"}},
		{name: "close during a reply", update: reply, close: closeRun,
			want: []string{"text_delta", "message_complete interrupted"}},
		{name: "close with a message queued", update: toolCall, queued: true, close: closeRun, want: []string{"tool_use"}},
		{name: "close with a skill read the turn had not recorded", update: toolCall, skillRead: true, close: closeRun,
			want: []string{"tool_use", "tool_use", "tool_result"}},
		{name: "shutdown during a tool call", update: toolCall, close: shutdown,
			want: []string{"tool_use", "run_error subprocess_exit cut_off"}},
		{name: "shutdown of a triggered run that is thinking", update: thought, triggered: true, close: shutdown,
			want: []string{"thinking_delta", "message_complete interrupted", "run_error subprocess_exit cut_off"}},
		{name: "memory monitor during a reply", update: reply, close: outOfMemory,
			want: []string{"text_delta", "message_complete interrupted", "run_error out_of_memory"}},
	}
	for _, tt := range tests {
		for order, killedByContext := range map[string]bool{"process gone first": true, "turn ends first": false} {
			t.Run(tt.name+"/"+order, func(t *testing.T) {
				a := newFakeACPAgent(t)
				a.onRequest["session/prompt"] = func(a *fakeACPAgent, _, _ json.RawMessage) { a.update(tt.update) }
				var profile acpProfile = &fakeACPProfile{}
				if tt.skillRead {
					profile = &oneSkillRead{fakeACPProfile: &fakeACPProfile{}}
				}
				cfg := testACPConfig(a, profile)
				if spawn := cfg.Spawn; killedByContext {
					cfg.Spawn = func(ctx context.Context, bin string, args []string, dir string, env []string) (acpProc, error) {
						context.AfterFunc(ctx, a.exit)
						p, err := spawn(ctx, bin, args, dir, env)
						return slowToBeReaped{p}, err
					}
				}
				a.ignoreEOF = !killedByContext
				r := newACPRunner(cfg)
				n := &recordingNotifier{}
				reg, _ := newTestRegistry(t, n)
				if err := reg.Create(context.Background(), SessionConfig{RunID: "run-1", Runner: r, Triggered: tt.triggered}); err != nil {
					t.Fatalf("Create: %v", err)
				}
				prompt(t, r, "go")
				if tt.queued {
					prompt(t, r, "and then")
				}
				for deadline := time.Now().Add(5 * time.Second); len(n.events()) == 0; time.Sleep(time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatal("the agent's update was not recorded")
					}
				}

				tt.close(reg)
				reg.reports.Wait()

				if got := n.events(); !slices.Equal(got, tt.want) {
					t.Errorf("recorded %q, want %q", strings.Join(got, ", "), strings.Join(tt.want, ", "))
				}
			})
		}
	}
}
