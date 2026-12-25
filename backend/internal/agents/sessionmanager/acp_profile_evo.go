package sessionmanager

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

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

	// RepositoryContentOff leaves out the pointer to the checkout's AGENTS.md.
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

// evoAgentsFileNote stands in for Evo's own reading of the workspace's
// AGENTS.md, which it skips in a folder that is not trusted.
const evoAgentsFileNote = "If the root of the workspace has an AGENTS.md file, read it before you work there and follow it."

func evoDir(workDir string) string { return filepath.Join(runfs.ConfigDir(workDir), evoConfigDir) }

// Command is `evo-keelgate acp` with the run's model.
func (p *evoProfile) Command(workDir string) (string, []string) {
	args := []string{
		"acp", "--model", evoProvider + "/" + p.cfg.Model,
		"--append-system-prompt", filepath.Join(evoDir(workDir), evoInstructionsFile),
	}
	if p.cfg.ReasoningEffort != "" {
		args = append(args, "--thinking", p.cfg.ReasoningEffort)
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

// evoContextWindow is the context size, in tokens, that Evo is told for every
// model, since the gateway does not say what a model has. Without one Evo never
// compacts, and a long run ends when the model refuses its input. A model with
// more compacts earlier than it has to.
const evoContextWindow = 128_000

// evoModels is models.json: the inference gateway as the only provider, with the run's model.
// It gives no maxTokens, so Evo asks for none and the gateway's own limit of each
// model holds. It names no picture input, which the session-manager does not know:
// Evo then leaves a picture out, where a model without that input would refuse it.
func evoModels(c EvoRunnerConfig) map[string]any {
	model := map[string]any{"id": c.Model, "contextWindow": evoContextWindow}
	if c.ReasoningEffort != "" {
		model["reasoning"] = true
		// Evo lowers xhigh and max to high for a model that does not map them.
		model["thinkingLevelMap"] = map[string]string{c.ReasoningEffort: c.ReasoningEffort}
	}
	return map[string]any{"providers": map[string]any{evoProvider: map[string]any{
		"name":    c.Brand.ProductName(),
		"baseUrl": fmt.Sprintf("%s/run/%s/v1", strings.TrimRight(c.InferenceGatewayURL, "/"), c.RunID),
		// Chat completions serves every gateway model; /messages serves only Anthropic's.
		"api": "openai-completions",
		// Placeholder: the enforcement proxy replaces the Authorization header.
		"apiKey": "keelgate-managed",
		"models": []any{model},
	}}}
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
	settings, err := json.Marshal(map[string]any{
		// The run's bundle skills, read once when the session starts.
		"skills": append([]string{filepath.Join(runfs.SkillsDir(workDir), skillsClaudeDir)}, p.cfg.plugins.skillPaths()...),
		// A skill's text may name commands to run while it loads, which no tool call would show.
		"disableSkillShellExecution": true,
	})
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

// instructions are the agent's own, the pointer to the checkout's AGENTS.md and the plugins' rules, in that order.
func (p *evoProfile) instructions() string {
	parts := []string{p.cfg.SystemPrompt}
	if !p.cfg.RepositoryContentOff {
		parts = append(parts, evoAgentsFileNote)
	}
	parts = append(parts, p.cfg.plugins.instructions())
	var out []string
	for _, s := range parts {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n\n")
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

// ClassifyError reads the budget denial from Evo's internal error, which keeps
// the gateway's text.
func (p *evoProfile) ClassifyError(turn acpTurnEnd) acpTurnVerdict {
	if e := turn.RPCErr; e != nil && e.Code == acpInternalErrorCode && isBudgetExceededMessage(e.Message) {
		return acpTurnVerdict{Code: events.RunErrorBudgetExhausted}
	}
	return acpTurnVerdict{}
}

// IsNotice is false: Evo sends no notices as reply text.
func (p *evoProfile) IsNotice(string) bool { return false }

// AdapterSignal reads nothing: Evo sends no retry or background-work signals.
func (p *evoProfile) AdapterSignal(acpAdapterMessage) acpSignal { return acpSignal{} }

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
	if meta.ExitCode != nil && *meta.ExitCode != 0 {
		view.Output, view.IsError = evoFailedOutput(*meta.ExitCode, view.Output), true
	}
	if s := meta.Skill; s != nil && filepath.Base(s.Path) == skillFile && c.skills.owns(s.Name, filepath.Dir(s.Path)) {
		view.SkillLoad = &SkillLoad{Name: s.Name, Harness: harnesses.Evo, Kind: harnesses.SkillLoadNative}
	}
	return view
}

// evoFailedOutput is a failed command's output below its exit code, without the
// words Evo puts around it: "tool error: <output>\n\nCommand exited with code <n>".
func evoFailedOutput(code int, output string) string {
	output = strings.TrimPrefix(output, "tool error: ")
	output = strings.TrimSuffix(strings.TrimRight(output, "\n"), fmt.Sprintf("Command exited with code %d", code))
	return fmt.Sprintf("Exit code %d\n%s", code, strings.TrimRight(output, "\n"))
}

var _ acpProfile = (*evoProfile)(nil)
