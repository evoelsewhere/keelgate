package sessionmanager

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
)

func testEvoProfile() *evoProfile {
	return &evoProfile{cfg: EvoRunnerConfig{
		InferenceGatewayURL: "http://inference-gateway.test/",
		Model:               "anthropic/claude-sonnet-5",
		RunID:               "run-1",
		SystemPrompt:        "Be brief.",
		SessionManagerURL:   "http://localhost:8090",
		ToolGatewayURL:      "http://tool-gateway.test/run/run-1/",
		MCPServers:          []string{"github"},
		ExtraEnv:            []string{"WORKSPACE=/w", "HOME=/evil", "EVO_CODING_AGENT_DIR=/evil"},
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

	if a.lastBin != cfg.WrapperPath || !slices.Equal(a.lastArgs[:3], []string{workDir, "evo", "acp"}) {
		t.Errorf("command = %s %v", a.lastBin, a.lastArgs)
	}
	args := strings.Join(a.lastArgs, " ")
	for _, want := range []string{"--model keelgate/anthropic/claude-sonnet-5", "--approval auto", "--no-memory", "--no-mcp", "--thinking high",
		"--exclude-tools web_search,web_fetch,"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q: %s", want, args)
		}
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

func TestEvoProfile_PrepareValidates(t *testing.T) {
	p := testEvoProfile()
	p.cfg.Model = ""
	if _, err := p.Prepare(t.TempDir()); err == nil || !strings.Contains(err.Error(), "model") {
		t.Errorf("Prepare without a model = %v", err)
	}
	p = testEvoProfile()
	p.cfg.InferenceGatewayURL = ""
	if _, err := p.Prepare(t.TempDir()); err == nil || !strings.Contains(err.Error(), "InferenceGatewayURL") {
		t.Errorf("Prepare without a gateway URL = %v", err)
	}
}

// Evo's config folder is where the agent cannot write, holds only the gateway's
// model and the run's skills, and does not trust the workspace.
func TestEvoProfile_Prepare(t *testing.T) {
	for _, effort := range []string{"", "max"} {
		p := testEvoProfile()
		p.cfg.ReasoningEffort = effort
		workDir := t.TempDir()
		env, err := p.Prepare(workDir)
		if err != nil {
			t.Fatalf("Prepare: %v", err)
		}
		got := map[string]string{}
		for _, e := range withRunEnv(nil, env) {
			k, v, _ := strings.Cut(e, "=")
			got[k] = v
		}
		dir := filepath.Join(runfs.ConfigDir(workDir), "evo")
		if got["EVO_CODING_AGENT_DIR"] != dir || got["HOME"] != runfs.ConfigDir(workDir) || got["WORKSPACE"] != "/w" || got["EVO_OFFLINE"] != "1" {
			t.Errorf("env = %v", got)
		}
		if !strings.HasPrefix(got["EVO_CODING_AGENT_SESSION_DIR"], runfs.HomeDir(workDir)) {
			t.Errorf("session dir = %q, want it under the writable run home", got["EVO_CODING_AGENT_SESSION_DIR"])
		}

		reasoning := ""
		if effort != "" {
			reasoning = `,"reasoning":true,"thinkingLevelMap":{"max":"max"}`
		}
		if got, want := readFile(t, filepath.Join(dir, "models.json")), `{"providers":{"keelgate":{"api":"openai-completions","apiKey":"keelgate-managed",`+
			`"baseUrl":"http://inference-gateway.test/run/run-1/v1","models":[{"id":"anthropic/claude-sonnet-5"`+reasoning+`}]}}}`; got != want {
			t.Errorf("models.json = %s\nwant %s", got, want)
		}
		_, args := p.Command(workDir)
		if slices.Contains(args, "--thinking") != (effort != "") {
			t.Errorf("effort %q: args = %v", effort, args)
		}

		var settings struct {
			Skills          []string `json:"skills"`
			WebTools        *bool    `json:"webTools"`
			EditDiagnostics *bool    `json:"editDiagnostics"`
		}
		if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "settings.json"))), &settings); err != nil {
			t.Fatal(err)
		}
		if want := []string{filepath.Join(runfs.SkillsDir(workDir), ".claude", "skills")}; !slices.Equal(settings.Skills, want) {
			t.Errorf("skills = %v, want %v", settings.Skills, want)
		}
		if settings.WebTools == nil || *settings.WebTools || settings.EditDiagnostics == nil || *settings.EditDiagnostics {
			t.Errorf("settings = %+v, want web tools and edit diagnostics off", settings)
		}

		real, err := filepath.EvalSymlinks(workDir)
		if err != nil {
			t.Fatal(err)
		}
		var trust map[string]bool
		if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "trust.json"))), &trust); err != nil {
			t.Fatal(err)
		}
		if trusted, known := trust[real]; !known || trusted {
			t.Errorf("trust = %v, want %s marked untrusted", trust, real)
		}
		if got := readFile(t, filepath.Join(dir, "instructions.md")); !strings.HasPrefix(got, "Be brief.\n\n") || !strings.Contains(got, "AGENTS.md") {
			t.Errorf("instructions = %q", got)
		}
		if got := readFile(t, filepath.Join(dir, ".resource-lease")); got != "" {
			t.Errorf("lease = %q, want an empty file", got)
		}
	}
}

func TestEvoToolName(t *testing.T) {
	for _, tc := range []struct {
		title string
		kind  acp.ToolKind
		want  string
	}{
		{"runtime: provision_sandbox", "", "mcp__runtime__provision_sandbox"},
		{"github: get_issue", acp.ToolKindOther, "mcp__github__get_issue"},
		// A command that looks like another tool's title stays a command.
		{"skill", acp.ToolKindExecute, "bash"},
		{"runtime: provision_sandbox", acp.ToolKindExecute, "bash"},
		{"read a: b", acp.ToolKindRead, "read"},
		{"agent look: here", "", "agent"},
		{"skill", "", "skill"},
	} {
		if got := evoToolName(tc.title, tc.kind); got != tc.want {
			t.Errorf("evoToolName(%q, %q) = %q, want %q", tc.title, tc.kind, got, tc.want)
		}
	}
}

// evoTurnWire is recorded from evo 4.21.1 over ACP: an MCP call, a command that
// exits 3, a read, an edit and the reply. Paths and ids are shortened.
const evoTurnWire = "testdata/acp/evo/turn.jsonl"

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

func TestEvoProfile_ClassifyError(t *testing.T) {
	p := testEvoProfile()
	for _, tc := range []struct {
		turn acpTurnEnd
		want string
	}{
		{acpTurnEnd{RPCErr: &acp.RequestError{Code: -32603, Message: "http error 403: budget exceeded: agent monthly budget"}}, "budget_exhausted"},
		{acpTurnEnd{RPCErr: &acp.RequestError{Code: -32603, Message: "http error 500: upstream"}}, ""},
		{acpTurnEnd{StopReason: acp.StopReasonEndTurn}, ""},
	} {
		if got := p.ClassifyError(tc.turn).Code; got != tc.want {
			t.Errorf("ClassifyError(%+v) = %q, want %q", tc.turn.RPCErr, got, tc.want)
		}
	}
}
