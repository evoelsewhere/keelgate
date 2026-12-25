package sessionmanager

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	acp "github.com/coder/acp-go-sdk"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

// EvoRunnerConfig holds the per-run settings of an Evo session.
type EvoRunnerConfig struct {
	// ExtraEnv is appended to the subprocess environment (WORKSPACE and the
	// keelgate-shell callback variables).
	ExtraEnv []string

	// SystemPrompt is added to Evo's own through an instructions file.
	SystemPrompt string

	// SessionManagerURL is where keelgate-runtime-mcp calls back to provision a
	// sandbox. Always http://localhost:{port}, since it runs in this container.
	SessionManagerURL string

	// ToolGatewayURL is the base URL of the MCP tool-gateway. Empty
	// disables the governed entries.
	ToolGatewayURL string

	// MCPServers are the governed MCP servers this agent holds tool grants on.
	MCPServers []string

	// Model is the agent type's model, served by the inference gateway.
	Model string

	// ReasoningEffort is Evo's thinking level. Empty sends none.
	ReasoningEffort string

	// InferenceGatewayURL is the inference gateway's base URL. Must be non-empty.
	InferenceGatewayURL string

	// RunID is the run identifier for this session.
	RunID string

	// plugins are the run's, set by the runner.
	plugins *runPlugins
}

// evoProfile runs `evo acp` on the acpRunner. Evo's config folder carries the
// model and the run's skills, and session/new declares the MCP servers.
//
// Evo runs commands with /bin/bash and has no setting for another shell. The
// image links /bin/bash to keelgate-shell, which runs them in the run's sandbox.
type evoProfile struct {
	cfg EvoRunnerConfig
}

func (p *evoProfile) usePlugins(plugins *runPlugins) { p.cfg.plugins = plugins }

const (
	// evoBinary is the Evo CLI in the session-manager image. It speaks ACP itself.
	evoBinary = "evo"
	// evoProvider is the only provider Evo is given: the inference gateway. It is
	// a table key and the model id prefix, not the product name.
	evoProvider = "keelgate"
)

// evoExcludedTools are left out of every session. The web tools fetch from this
// container, outside the sandbox's egress policy, and the others need Evo's own app.
var evoExcludedTools = []string{
	"web_search", "web_fetch",
	"docs", "document_preview", "show_widget", "ui_guide", "visualize_read_me",
	"ask", "cancel_node", "list_nodes", "message_agent", "reply", "send_message",
}

// evoDir is Evo's config folder, which the agent can read but not change.
func evoDir(workDir string) string {
	return filepath.Join(runfs.ConfigDir(workDir), runfs.EvoConfigDir)
}

// Command is `evo acp` with the run's model. The approval mode asks nothing,
// since policy is enforced outside the harness.
func (p *evoProfile) Command(workDir string) (string, []string) {
	args := []string{
		"acp", "--model", evoProvider + "/" + p.cfg.Model, "--approval", "auto", "--no-memory", "--no-mcp",
		"--exclude-tools", strings.Join(evoExcludedTools, ","),
		"--append-system-prompt", filepath.Join(evoDir(workDir), evoInstructionsFile),
	}
	if p.cfg.ReasoningEffort != "" {
		args = append(args, "--thinking", p.cfg.ReasoningEffort)
	}
	return evoBinary, args
}

const evoInstructionsFile = "instructions.md"

// evoAgentsFileNote stands in for Evo's own reading of the workspace's
// AGENTS.md, which it skips in a folder that is not trusted.
const evoAgentsFileNote = "If the root of the workspace has an AGENTS.md file, read it before you work there and follow it."

// Prepare validates the config, writes Evo's config folder and returns the environment.
func (p *evoProfile) Prepare(workDir string) ([]string, error) {
	if p.cfg.InferenceGatewayURL == "" {
		return nil, errors.New("InferenceGatewayURL must not be empty")
	}
	// Without a model Evo picks one of its own providers.
	if p.cfg.Model == "" {
		return nil, errors.New("model must not be empty")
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
		"EVO_CODING_AGENT_DIR="+evoDir(workDir),
		"EVO_CODING_AGENT_SESSION_DIR="+filepath.Join(home, ".evo", "sessions"),
		// No model catalog download and no update check.
		"EVO_OFFLINE=1",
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
	if err = config.MkdirAll(runfs.EvoConfigDir, 0o700); err != nil {
		return fmt.Errorf("create evo config folder: %w", err)
	}
	model := map[string]any{"id": p.cfg.Model}
	if p.cfg.ReasoningEffort != "" {
		model["reasoning"] = true
		// Evo lowers xhigh and max to high for a model that does not map them.
		model["thinkingLevelMap"] = map[string]string{p.cfg.ReasoningEffort: p.cfg.ReasoningEffort}
	}
	models := map[string]any{"providers": map[string]any{evoProvider: map[string]any{
		"baseUrl": fmt.Sprintf("%s/run/%s/v1", strings.TrimRight(p.cfg.InferenceGatewayURL, "/"), p.cfg.RunID),
		// Chat completions serves every gateway model.
		"api": "openai-completions",
		// Placeholder: the enforcement proxy replaces the Authorization header.
		"apiKey": "keelgate-managed",
		"models": []any{model},
	}}}
	settings := map[string]any{
		"skills":   append([]string{filepath.Join(runfs.SkillsDir(workDir), skillsClaudeDir)}, p.cfg.plugins.skillPaths()...),
		"webTools": false,
		// Language servers cannot start here, and each edit would wait 10 seconds for one.
		"editDiagnostics":            false,
		"disableSkillShellExecution": true,
	}
	// Evo looks a folder up by its real path.
	folder, err := filepath.EvalSymlinks(workDir)
	if err != nil {
		return fmt.Errorf("resolve workspace: %w", err)
	}
	for name, value := range map[string]any{
		"models.json":   models,
		"settings.json": settings,
		// Evo trusts a folder it does not know, and would load native libraries
		// from its .evo/extensions into this container.
		"trust.json": map[string]bool{folder: false},
	} {
		data, marshalErr := json.Marshal(value)
		if marshalErr != nil {
			return fmt.Errorf("encode %s: %w", name, marshalErr)
		}
		if err = config.WriteFile(filepath.Join(runfs.EvoConfigDir, name), data, 0o600); err != nil {
			return fmt.Errorf("write %s: %w", name, err)
		}
	}
	instructions := evoAgentsFileNote
	if p.cfg.SystemPrompt != "" {
		instructions = p.cfg.SystemPrompt + "\n\n" + instructions
	}
	// The plugins' rules follow the platform's and the agent's own.
	if rules := p.cfg.plugins.instructions(); rules != "" {
		instructions += "\n\n" + rules
	}
	if err = config.WriteFile(filepath.Join(runfs.EvoConfigDir, evoInstructionsFile), []byte(instructions), 0o600); err != nil {
		return fmt.Errorf("write instructions: %w", err)
	}
	// Evo exits when it cannot open this file for writing. It has to exist
	// before keelgate-session-runner opens it, and only it, to the agent.
	if err = config.WriteFile(filepath.Join(runfs.EvoConfigDir, runfs.EvoLeaseFile), nil, 0o600); err != nil {
		return fmt.Errorf("write lease file: %w", err)
	}
	return nil
}

// ClientCapabilities is empty: Evo runs its subagents inside a tool call.
func (p *evoProfile) ClientCapabilities() map[string]any { return nil }

// SessionParams declares the runtime server the agent provisions its sandbox
// through and one HTTP server per MCP server it holds tool grants on.
func (p *evoProfile) SessionParams(workDir string) acpSessionParams {
	servers := append([]acp.McpServer{acpRuntimeServer(p.cfg.SessionManagerURL, p.cfg.RunID)}, acpGatewayServers(p.cfg.ToolGatewayURL, p.cfg.MCPServers)...)
	servers = append(servers, acpPluginServers(p.cfg.plugins.serverNames(), p.cfg.SessionManagerURL, p.cfg.RunID, workDir)...)
	return acpSessionParams{CWD: workDir, MCPServers: servers}
}

// ClassifyError reads the budget denial from Evo's internal error, e.g.
// "http error 403: budget exceeded: ...".
func (p *evoProfile) ClassifyError(turn acpTurnEnd) acpTurnVerdict {
	if e := turn.RPCErr; e != nil && e.Code == acpInternalErrorCode && isBudgetExceededMessage(e.Message) {
		return acpTurnVerdict{Code: events.RunErrorBudgetExhausted}
	}
	return acpTurnVerdict{}
}

// IsNotice is false: Evo sends no notices as reply text.
func (p *evoProfile) IsNotice(string) bool { return false }

// IsQuestion is false: Evo asks nothing in its auto mode.
func (p *evoProfile) IsQuestion(acp.ToolCallUpdate) bool { return false }

// AdapterSignal reads nothing: Evo sends no retry or background-work signals.
func (p *evoProfile) AdapterSignal(acpAdapterMessage) acpSignal { return acpSignal{} }

var (
	// evoConnectorTitle is how Evo titles an MCP call: "server: tool".
	evoConnectorTitle = regexp.MustCompile(`^([^\s:]+): (\S+)$`)
	// evoFailedCommand is the result of a command that ended with an error.
	evoFailedCommand = regexp.MustCompile(`(?s)^tool error: (.*?)\s*Command exited with code (\d+)\s*$`)
	// evoSkillHead starts the result of the skill tool and names the manifest.
	evoSkillHead = regexp.MustCompile(`^<skill name="([^"]+)" location="([^"]+)">`)
)

// evoToolName reads the tool's name from the call's title, which is the only
// place Evo gives it. A command's title is the command itself.
func evoToolName(title string, kind acp.ToolKind) string {
	if kind == acp.ToolKindExecute {
		return "bash"
	}
	if m := evoConnectorTitle.FindStringSubmatch(title); m != nil {
		return "mcp__" + m[1] + "__" + m[2]
	}
	name, _, _ := strings.Cut(title, " ")
	return name
}

// ToolView names the call from its title and gives a failed command the
// "Exit code" line the other harnesses have.
func (p *evoProfile) ToolView(c *acpToolCall, u acp.ToolCallUpdate) acpToolView {
	view := acpDefaultToolView(c, u)
	view.Name = evoToolName(c.title, c.kind)
	switch view.Name {
	case "bash":
		if m := evoFailedCommand.FindStringSubmatch(view.Output); m != nil {
			view.Output, view.IsError = "Exit code "+m[2]+"\n"+m[1], true
		}
	case "skill":
		in, _ := c.input.(map[string]any)
		name, _ := in["name"].(string)
		m := evoSkillHead.FindStringSubmatch(view.Output)
		if m != nil && m[1] == name && filepath.Base(m[2]) == skillFile && c.skills.owns(name, filepath.Dir(m[2])) {
			view.SkillLoad = &SkillLoad{Name: name, Harness: harnesses.Evo, Kind: harnesses.SkillLoadNative}
		}
	}
	return view
}

var _ acpProfile = (*evoProfile)(nil)
