package sessionmanager

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
)

func testEvoProfile() *evoProfile {
	return &evoProfile{cfg: EvoRunnerConfig{
		ShellPath:           "/opt/keelgate/shell/bash",
		InferenceGatewayURL: "http://inference-gateway.test/",
		Model:               "anthropic/claude-sonnet-5",
		RunID:               "run-1",
		SystemPrompt:        "Be brief.",
		SessionManagerURL:   "http://localhost:8090",
		ToolGatewayURL:      "http://tool-gateway.test/run/run-1/",
		MCPServers:          []string{"github"},
		ExtraEnv:            []string{"WORKSPACE=/w", "HOME=/evil", "EVO_CODING_AGENT_DIR=/evil", "EVO_SHELL_PATH=/bin/bash"},
	}}
}

// Evo starts through the sandbox wrapper, and session/new carries the MCP servers.
func TestEvoProfile_Launch(t *testing.T) {
	a := newFakeACPAgent(t)
	workDir := t.TempDir()
	p := testEvoProfile()
	p.cfg.ReasoningEffort = "high"
	cfg := testACPConfig(a, p)
	cfg.WrapperPath = "/usr/local/bin/keelgate-session-runner"
	r := newACPRunner(cfg)
	if err := r.Start(t.Context(), workDir); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })

	want := []string{
		workDir, "evo-keelgate", "acp", "--model", "keelgate/anthropic/claude-sonnet-5",
		"--append-system-prompt", filepath.Join(runfs.ConfigDir(workDir), "evo", "instructions.md"), "--thinking", "high",
	}
	if a.lastBin != cfg.WrapperPath || !slices.Equal(a.lastArgs, want) {
		t.Errorf("command = %s %v, want the wrapper and %v", a.lastBin, a.lastArgs, want)
	}
	var req acp.NewSessionRequest
	if err := json.Unmarshal(a.waitMethod("session/new").Params, &req); err != nil {
		t.Fatal(err)
	}
	if len(req.McpServers) != 2 || req.Cwd != workDir || req.McpServers[0].Stdio == nil || req.McpServers[0].Stdio.Name != "runtime" ||
		req.McpServers[1].Http == nil || req.McpServers[1].Http.Url != "http://tool-gateway.test/run/run-1/v1/mcp/github" {
		t.Errorf("session/new = %+v, want the runtime and github servers", req)
	}
}

// Without a gateway, a model or the sandbox's shell, a run does not start.
func TestEvoProfile_PrepareValidates(t *testing.T) {
	for want, unset := range map[string]func(*EvoRunnerConfig){
		"model":               func(c *EvoRunnerConfig) { c.Model = "" },
		"InferenceGatewayURL": func(c *EvoRunnerConfig) { c.InferenceGatewayURL = "" },
		"ShellPath":           func(c *EvoRunnerConfig) { c.ShellPath = "" },
	} {
		p := testEvoProfile()
		unset(&p.cfg)
		if _, err := p.Prepare(t.TempDir()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Prepare without %s = %v", want, err)
		}
	}
}

// The environment points Evo at the sandbox's shell, at a config folder the
// agent cannot write and at a writable session folder. ExtraEnv changes none.
func TestEvoProfile_PrepareEnv(t *testing.T) {
	workDir := t.TempDir()
	env, err := testEvoProfile().Prepare(workDir)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	got := map[string]string{}
	for _, e := range withRunEnv(nil, env) {
		k, v, _ := strings.Cut(e, "=")
		got[k] = v
	}
	for k, want := range map[string]string{
		"EVO_SHELL_PATH": "/opt/keelgate/shell/bash", "EVO_CODING_AGENT_DIR": filepath.Join(runfs.ConfigDir(workDir), "evo"),
		"HOME": runfs.ConfigDir(workDir), "XDG_CONFIG_HOME": runfs.ConfigDir(workDir), "WORKSPACE": "/w", "TMPDIR": runfs.TmpDir(workDir),
	} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
	for _, k := range []string{"EVO_CODING_AGENT_SESSION_DIR", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
		if !strings.HasPrefix(got[k], runfs.HomeDir(workDir)) {
			t.Errorf("%s = %q, want it under the writable run home", k, got[k])
		}
	}
	// Nothing of the run's setup lies in the workspace.
	if files, err := os.ReadDir(workDir); err != nil || slices.ContainsFunc(files, func(f os.DirEntry) bool { return !f.IsDir() }) {
		t.Errorf("workspace = %v, %v", files, err)
	}
}

// Evo knows one provider, the gateway, with the run's model and a placeholder key.
func TestEvoProfile_Models(t *testing.T) {
	for effort, reasoning := range map[string]string{"": "", "max": `,"reasoning":true,"thinkingLevelMap":{"max":"max"}`} {
		p := testEvoProfile()
		p.cfg.ReasoningEffort, p.cfg.Brand = effort, brand.MustNew("Example")
		workDir := t.TempDir()
		if _, err := p.Prepare(workDir); err != nil {
			t.Fatalf("Prepare: %v", err)
		}
		want := `{"providers":{"keelgate":{"api":"openai-completions","apiKey":"keelgate-managed",` +
			`"baseUrl":"http://inference-gateway.test/run/run-1/v1","models":[{"contextWindow":128000,"id":"anthropic/claude-sonnet-5"` + reasoning + `}],"name":"Example"}}}`
		if got := readFile(t, filepath.Join(evoDir(workDir), "models.json")); got != want {
			t.Errorf("effort %q: models.json = %s\nwant %s", effort, got, want)
		}
	}
}

func TestEvoProfile_Settings(t *testing.T) {
	workDir := t.TempDir()
	if _, err := testEvoProfile().Prepare(workDir); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	skills, err := json.Marshal([]string{filepath.Join(runfs.SkillsDir(workDir), ".claude", "skills")})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, filepath.Join(evoDir(workDir), "settings.json")), `{"disableSkillShellExecution":true,"skills":`+string(skills)+`}`; got != want {
		t.Errorf("settings.json = %s\nwant %s", got, want)
	}
}

// The agent's own prompt comes first. A run without repository content is not pointed at the checkout's AGENTS.md.
func TestEvoProfile_Instructions(t *testing.T) {
	for _, tc := range []struct {
		prompt string
		off    bool
		want   string
	}{
		{"Be brief.", false, "Be brief.\n\n" + evoAgentsFileNote},
		{"", false, evoAgentsFileNote},
		{"Be brief.", true, "Be brief."},
		{"", true, ""},
	} {
		p := testEvoProfile()
		p.cfg.SystemPrompt, p.cfg.RepositoryContentOff = tc.prompt, tc.off
		workDir := t.TempDir()
		if _, err := p.Prepare(workDir); err != nil {
			t.Fatalf("Prepare: %v", err)
		}
		if got := readFile(t, filepath.Join(evoDir(workDir), "instructions.md")); got != tc.want {
			t.Errorf("prompt %q, off %v: instructions = %q, want %q", tc.prompt, tc.off, got, tc.want)
		}
	}
}

// evoTurnWire is one turn of evo-keelgate over ACP: an MCP call, a command that
// exits 3, a read, an edit and the reply. Paths and ids are shortened.
const evoTurnWire = "testdata/acp/evo/turn.jsonl"

// Every call is recorded by the name in _meta.evo, whatever its title says, and
// a failed command has its exit code.
func TestEvoReplay(t *testing.T) {
	a := newFakeACPAgent(t)
	lines := readWire(t, evoTurnWire)
	a.onRequest["session/prompt"] = func(a *fakeACPAgent, id, _ json.RawMessage) {
		for _, l := range lines {
			a.writeLine(l)
		}
		a.respond(id, map[string]any{"stopReason": "end_turn"})
	}
	r := startACP(t, a, testEvoProfile(), nil)
	prompt(t, r, "go")
	var got []string
	for _, e := range eventsUntilStop(t, r) {
		switch e.Type {
		case EventTypeToolUse:
			u := payloadOf[ToolUsePayload](t, e)
			got = append(got, u.Name+" "+string(u.Input))
		case EventTypeToolResult:
			res := payloadOf[ToolResultPayload](t, e)
			failed := ""
			if res.IsError {
				failed = "FAILED "
			}
			got = append(got, failed+res.Content)
		}
	}
	want := []string{
		`mcp__runtime__provision_sandbox {}`, "sandbox ready",
		`bash {"command":"echo hi; exit 3"}`, "FAILED Exit code 3\nhi",
		`read {"path":"AGENTS.md"}`, "WSRULES here\n",
		`edit {"edits":[{"newText":"WSRULEZ","oldText":"WSRULES"}],"path":"AGENTS.md"}`, "",
	}
	if !slices.Equal(got, want) {
		t.Errorf("events =\n%q\nwant\n%q", got, want)
	}
}

// A title says nothing about the tool: a command can be titled like another tool.
func TestEvoToolView_NameFromMeta(t *testing.T) {
	for _, tc := range []struct{ title, meta, want string }{
		{"skill", `{"evo":{"toolName":"bash"}}`, "bash"},
		{"runtime: provision_sandbox", `{"evo":{"toolName":"mcp__runtime__provision_sandbox"}}`, "mcp__runtime__provision_sandbox"},
		{"read a: b", `{"evo":{"toolName":"read"}}`, "read"},
		{"ls", `{"evo":"broken"}`, "ls"},
	} {
		c := &acpToolCall{title: tc.title}
		var u acp.ToolCallUpdate
		if err := json.Unmarshal([]byte(`{"toolCallId":"c","_meta":`+tc.meta+`}`), &u); err != nil {
			t.Fatal(err)
		}
		if got := testEvoProfile().ToolView(c, u).Name; got != tc.want {
			t.Errorf("%s with %s = %q, want %q", tc.title, tc.meta, got, tc.want)
		}
		// A later update without the name keeps it.
		if got := testEvoProfile().ToolView(c, acp.ToolCallUpdate{ToolCallId: "c"}).Name; got != tc.want {
			t.Errorf("%s after an update without meta = %q, want %q", tc.title, got, tc.want)
		}
	}
}

func TestEvoProfile_ClassifyError(t *testing.T) {
	p := testEvoProfile()
	for _, tc := range []struct {
		turn acpTurnEnd
		want string
	}{
		{acpTurnEnd{RPCErr: &acp.RequestError{Code: -32603, Message: "http error 403: budget exceeded: agent monthly budget"}}, "budget_exhausted"},
		{acpTurnEnd{RPCErr: &acp.RequestError{Code: -32603, Message: "http error 500: upstream"}}, ""},
		{acpTurnEnd{RPCErr: &acp.RequestError{Code: -32000, Message: "budget exceeded"}}, ""},
		{acpTurnEnd{StopReason: acp.StopReasonEndTurn}, ""},
	} {
		if got := p.ClassifyError(tc.turn).Code; got != tc.want {
			t.Errorf("ClassifyError(%+v) = %q, want %q", tc.turn.RPCErr, got, tc.want)
		}
	}
}
