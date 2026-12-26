package sessionmanager

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

// EvoRunnerConfig holds the per-run settings of an Evo Harness session.
type EvoRunnerConfig struct {
	// ShellPath is the keelgate-shell proxy Evo runs every command with, so that
	// it runs in the run's sandbox. Must be non-empty.
	ShellPath string

	// ExtraEnv is appended to the subprocess environment (WORKSPACE and the
	// keelgate-shell callback variables).
	ExtraEnv []string

	// SystemPrompt is added to Evo's own through an instructions file.
	SystemPrompt string

	// RepositoryContentOff keeps Evo from reading the instructions and skills a checkout brings.
	RepositoryContentOff bool

	// SessionManagerURL is where keelgate-runtime-mcp calls back to provision a
	// sandbox. Always http://localhost:{port}, since it runs in this container.
	SessionManagerURL string

	// ToolGatewayURL is the base URL of the MCP tool-gateway. Empty
	// disables the governed entries.
	ToolGatewayURL string

	// Brand names the product as the provider Evo shows the agent.
	Brand brand.Brand

	// MCPServers are the governed MCP servers this agent holds tool grants on.
	MCPServers []string

	// Model is the agent type's model, served by the inference gateway. It is
	// the only model Evo is given.
	Model string

	// Facts are what the gateway's catalog says about Model, nil when it is not known.
	Facts *ModelFacts

	// ReasoningEffort is Evo's thinking level. Empty sends none.
	ReasoningEffort string

	// InferenceGatewayURL is the inference gateway's base URL. Must be non-empty.
	InferenceGatewayURL string

	// RunID is the run identifier for this session.
	RunID string

	// plugins are the run's, set by the runner.
	plugins *runPlugins
}

// evoProfile runs `evo-keelgate acp`, the build of Evo made for the platform, on
// the acpRunner. Its config folder carries the model and the run's skills, and
// session/new declares the MCP servers. The build itself never trusts the
// workspace, calls no other host and asks for no approval.
//
// The agent can also write a program that calls its tools (evoProgramTool). Evo runs
// it in a process of its own with no environment, files or network. Each call of
// a program is one of Evo's tool calls, with the same hooks and limits, and comes
// here as a call below the program's.
type evoProfile struct {
	cfg EvoRunnerConfig
}

func (p *evoProfile) usePlugins(plugins *runPlugins) { p.cfg.plugins = plugins }

// evoBinary is Evo's CLI in the session-manager image. It speaks ACP itself.
const evoBinary = "evo-keelgate"

// evoProvider is the only provider Evo is given: the inference gateway. It is
// the provider's table key and the model id prefix, not the product name.
const evoProvider = "keelgate"

// evoConfigDir is Evo's folder in the run's config dir, which the agent can
// read but not change.
const evoConfigDir = "evo"

const evoInstructionsFile = "instructions.md"

func evoDir(workDir string) string { return filepath.Join(runfs.ConfigDir(workDir), evoConfigDir) }

// Command is `evo-keelgate acp` with the run's model.
func (p *evoProfile) Command(workDir string) (string, []string) {
	args := []string{
		"acp", "--model", evoProvider + "/" + p.cfg.Model,
		"--append-system-prompt", filepath.Join(evoDir(workDir), evoInstructionsFile),
	}
	if level := evoThinking(p.cfg); level != "" {
		args = append(args, "--thinking", level)
	}
	return evoBinary, args
}

// Prepare validates the config, writes Evo's config folder and returns the environment.
func (p *evoProfile) Prepare(workDir string) ([]string, error) {
	switch {
	case p.cfg.InferenceGatewayURL == "":
		return nil, errors.New("InferenceGatewayURL must not be empty")
	case p.cfg.Model == "":
		return nil, errors.New("model must not be empty")
	case p.cfg.ShellPath == "":
		// Without it no command runs, which would show only in the middle of a run.
		return nil, errors.New("ShellPath must not be empty")
	}
	if _, err := runHomeDirs(workDir); err != nil {
		return nil, err
	}
	if err := p.writeConfig(workDir); err != nil {
		return nil, err
	}
	home := runfs.HomeDir(workDir)
	// The platform's values last, so ExtraEnv cannot override them.
	return append(append([]string{}, p.cfg.ExtraEnv...),
		"EVO_SHELL_PATH="+p.cfg.ShellPath,
		"EVO_CODING_AGENT_DIR="+evoDir(workDir),
		"EVO_CODING_AGENT_SESSION_DIR="+filepath.Join(home, ".evo", "sessions"),
		// Evo reads skills from HOME too. The agent cannot write this one.
		"HOME="+runfs.ConfigDir(workDir),
		"XDG_CONFIG_HOME="+runfs.ConfigDir(workDir),
		"XDG_DATA_HOME="+filepath.Join(home, ".local", "share"),
		"XDG_STATE_HOME="+filepath.Join(home, ".local", "state"),
		"XDG_CACHE_HOME="+filepath.Join(home, ".cache"),
		"TMPDIR="+runfs.TmpDir(workDir),
	), nil
}

// writeConfig writes the files of Evo's config folder.
func (p *evoProfile) writeConfig(workDir string) error {
	config, err := openConfigDir(workDir)
	if err != nil {
		return err
	}
	defer func() { _ = config.Close() }()
	if err = config.MkdirAll(evoConfigDir, 0o700); err != nil {
		return fmt.Errorf("create evo config folder: %w", err)
	}
	models, err := json.Marshal(evoModels(p.cfg))
	if err != nil {
		return fmt.Errorf("encode models.json: %w", err)
	}
	settings, err := json.Marshal(p.settings(workDir))
	if err != nil {
		return fmt.Errorf("encode settings.json: %w", err)
	}
	for name, data := range map[string][]byte{
		"models.json": models, "settings.json": settings, evoInstructionsFile: []byte(p.instructions()),
	} {
		if err = config.WriteFile(filepath.Join(evoConfigDir, name), data, 0o600); err != nil {
			return fmt.Errorf("write %s: %w", name, err)
		}
	}
	return nil
}

// settings is settings.json: the run's skills, whether Evo reads what a checkout
// brings, and the relay of the plugins' accepted hooks.
func (p *evoProfile) settings(workDir string) map[string]any {
	out := map[string]any{
		// The run's bundle skills, read once when the session starts.
		"skills": append([]string{filepath.Join(runfs.SkillsDir(workDir), skillsClaudeDir)}, p.cfg.plugins.skillPaths()...),
	}
	if p.cfg.RepositoryContentOff {
		out["repositoryContent"] = false
	}
	if p.cfg.plugins.hasHooks() {
		out["hooks"] = evoHooks()
	}
	return out
}

// evoHookRelay runs a run's accepted plugin hooks in its sandbox. It is what
// claude-managed-settings.json declares for Claude Code.
const evoHookRelay = "/usr/local/bin/keelgate-shell"

// evoHookTimeoutSecs is above the bound the relay has on itself.
const evoHookTimeoutSecs = 1260

// evoHooks declares the relay for each event. The relay reads which hooks the
// run has, and which of them a person accepted, from the run's config folder.
func evoHooks() map[string]any {
	relay := []any{map[string]any{"hooks": []any{map[string]any{
		"type": "command", "command": evoHookRelay, "args": []string{"plugin-hook"}, "timeout": evoHookTimeoutSecs,
	}}}}
	out := make(map[string]any, len(harnesses.ClaudeHookEvents))
	for _, event := range harnesses.ClaudeHookEvents {
		out[event] = relay
	}
	return out
}

// instructions are the agent's own, then the plugins' rules.
func (p *evoProfile) instructions() string {
	return p.cfg.plugins.appendInstructions(p.cfg.SystemPrompt)
}

// ClientCapabilities is empty: Evo runs its subagents inside a tool call.
func (p *evoProfile) ClientCapabilities() map[string]any { return nil }

// SessionParams declares the runtime server the agent provisions its sandbox
// through and one HTTP server per MCP server it holds tool grants on.
func (p *evoProfile) SessionParams(workDir string) acpSessionParams {
	servers := append([]acp.McpServer{acpRuntimeServer(p.cfg.SessionManagerURL, p.cfg.RunID)}, acpGatewayServers(p.cfg.ToolGatewayURL, p.cfg.MCPServers)...)
	servers = append(servers, acpPluginServers(p.cfg.plugins.serverNames(), p.cfg.SessionManagerURL, p.cfg.RunID, workDir)...)
	return acpSessionParams{
		CWD: workDir, MCPServers: servers,
		// With very many tools Evo offers a search in their place. The one that
		// provisions the sandbox must not need a search.
		Meta: map[string]any{"evo": map[string]any{"directMcpServers": []string{reservedServerName}}},
	}
}

// evoGatewayLost is in Evo's error for a request that got no answer at all. Every request of a run goes to the inference
// gateway, so it was not there, as during a deployment. An answer with an error, also one of the provider, reads otherwise.
const evoGatewayLost = "http transport error: error sending request"

// ClassifyError reads the budget denial from Evo's internal error, which keeps
// the gateway's text, tells a gateway that is not there from an error of the
// agent, and says in words why a model's answer ended early.
func (p *evoProfile) ClassifyError(turn acpTurnEnd) acpTurnVerdict {
	switch e := turn.RPCErr; {
	case e != nil && e.Code == acpInternalErrorCode && isBudgetExceededMessage(e.Message):
		return acpTurnVerdict{Code: events.RunErrorBudgetExhausted}
	case e != nil && e.Code == acpInternalErrorCode && strings.Contains(e.Message, evoGatewayLost):
		return acpTurnVerdict{CutOff: true, Message: "The model gateway of the platform did not answer. Start a new run to continue."}
	case e != nil:
	case turn.StopReason == acp.StopReasonMaxTokens:
		return acpTurnVerdict{Code: events.RunErrorAgentError, Message: "The model's answer was cut off at its output limit."}
	case turn.StopReason == acp.StopReasonRefusal:
		return acpTurnVerdict{Code: events.RunErrorAgentError, Message: "The model refused to answer."}
	}
	return acpTurnVerdict{}
}

// IsNotice is false: Evo sends no notices as reply text.
func (p *evoProfile) IsNotice(string) bool { return false }

// PlanTool is Evo's tool for its to-do list, which reaches the client as a plan
// and not as a call.
func (p *evoProfile) PlanTool() string { return "update_todos" }

// CommandTool is Evo's shell. A command ends at the time limit the agent gave
// it, which has no upper bound.
func (p *evoProfile) CommandTool() string { return "bash" }

// evoSessionInfo is the _meta.evo of a session_info_update. One update carries
// one of its fields.
type evoSessionInfo struct {
	Retry *struct {
		Attempt    int    `json:"attempt"`
		MaxRetries int    `json:"maxRetries"`
		DelayMs    int    `json:"delayMs"`
		HTTPStatus *int   `json:"httpStatus"`
		Error      string `json:"error"`
	} `json:"retry"`
	Work *struct {
		InFlight int   `json:"inFlight"`
		IdleMs   int64 `json:"idleMs"`
		Tasks    []struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		} `json:"tasks"`
	} `json:"work"`
}

// evoWorkIdle is how long Evo's subagents may do nothing before they no longer
// count as work. The run is then silent, and ends at its silence timeout like
// that of any harness, so a subagent whose provider hangs does not hold it for good.
const evoWorkIdle = time.Minute

// AdapterSignal reads provider retries and the subagents at work.
func (p *evoProfile) AdapterSignal(msg acpAdapterMessage) acpSignal {
	var n struct {
		Update struct {
			Meta struct {
				Evo evoSessionInfo `json:"evo"`
			} `json:"_meta"`
		} `json:"update"`
	}
	if msg.Method != acp.ClientMethodSessionUpdate {
		return acpSignal{}
	}
	if err := json.Unmarshal(msg.Params, &n); err != nil {
		return acpSignal{Malformed: err.Error()}
	}
	info := n.Update.Meta.Evo
	switch {
	case info.Retry != nil:
		r := info.Retry
		return acpSignal{Retry: &APIRetryPayload{Attempt: r.Attempt, MaxRetries: r.MaxRetries, RetryDelayMs: r.DelayMs, ErrorStatus: r.HTTPStatus, Error: r.Error}}
	case info.Work != nil:
		working, tasks := info.Work.InFlight, make([]string, 0, len(info.Work.Tasks))
		for _, t := range info.Work.Tasks {
			tasks = append(tasks, t.ID+":"+t.Type)
		}
		if time.Duration(info.Work.IdleMs)*time.Millisecond >= evoWorkIdle {
			working = 0
		}
		return acpSignal{InFlightWork: &working, WorkGoesOn: working > 0, Tasks: strings.Join(tasks, ",")}
	}
	return acpSignal{}
}

// evoToolMeta is what Evo says of a tool call in _meta.evo.
type evoToolMeta struct {
	ToolName string `json:"toolName"`
	ExitCode *int   `json:"exitCode"`
	Skill    *struct {
		Name string `json:"name"`
		Path string `json:"path"`
	} `json:"skill"`
}

func evoMeta(u acp.ToolCallUpdate) evoToolMeta {
	var m evoToolMeta
	meta, _ := u.Meta.Value()
	// Meta that does not decode names no tool, exit code or skill.
	if json.Unmarshal(meta["evo"], &m) != nil {
		return evoToolMeta{}
	}
	return m
}

// ToolView names the call from its _meta, gives a failed command the "Exit
// code" line the other harnesses have, and records a loaded skill.
func (p *evoProfile) ToolView(c *acpToolCall, u acp.ToolCallUpdate) acpToolView {
	meta := evoMeta(u)
	if meta.ToolName != "" {
		c.name = meta.ToolName
	}
	view := acpDefaultToolView(c, u)
	if status, _ := u.Status.Value(); status == acp.ToolCallStatusFailed {
		view.Output = strings.TrimPrefix(view.Output, "tool error: ")
	}
	if meta.ExitCode != nil && *meta.ExitCode != 0 {
		view.Output, view.IsError = evoFailedOutput(*meta.ExitCode, view.Output), true
	}
	if s := meta.Skill; s != nil && filepath.Base(s.Path) == skillFile && c.skills.owns(s.Name, filepath.Dir(s.Path)) {
		view.SkillLoad = &SkillLoad{Name: s.Name, Harness: harnesses.Evo, Kind: harnesses.SkillLoadNative}
	}
	return view
}

// evoFailedOutput is a failed command's output below its exit code, without the
// line Evo ends it with: "<output>\n\nCommand exited with code <n>".
func evoFailedOutput(code int, output string) string {
	output = strings.TrimSuffix(strings.TrimRight(output, "\n"), fmt.Sprintf("Command exited with code %d", code))
	return fmt.Sprintf("Exit code %d\n%s", code, strings.TrimRight(output, "\n"))
}

var _ acpProfile = (*evoProfile)(nil)
