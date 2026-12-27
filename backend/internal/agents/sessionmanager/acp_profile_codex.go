package sessionmanager

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	acp "github.com/coder/acp-go-sdk"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	smclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// codexACPBinary is the Codex ACP adapter in the session-manager image.
const codexACPBinary = "codex-acp"

// codexPath is the pinned codex the adapter runs, the binary the Landlock
// wrapper lets codex-acp execute.
const codexPath = "/usr/local/bin/codex"

// codexFullAccessMode skips codex-acp's approval review: the platform's gateways
// enforce policy, and its default mode sends every command to a review model.
const codexFullAccessMode = "agent-full-access"

// CodexRunnerConfig holds the per-run settings of a Codex session.
type CodexRunnerConfig struct {
	// ExtraEnv is appended to the subprocess environment (WORKSPACE and the
	// keelgate-shell callback variables).
	ExtraEnv []string

	// SessionManagerURL is where keelgate-runtime-mcp calls back to provision a
	// sandbox. Always http://localhost:{port}, since it runs in this container.
	SessionManagerURL string

	// ToolGatewayURL is the base URL of the MCP tool-gateway. Empty
	// disables the governed entries.
	ToolGatewayURL string

	// Brand names the product as the model provider Codex shows the agent.
	Brand brand.Brand

	// MCPServers are the governed MCP servers this agent holds tool grants on,
	// one streamable-HTTP entry each.
	MCPServers []string

	// Model is written into config.toml. May be empty.
	Model string

	// ReasoningEffort is written into config.toml. Empty leaves the model's default.
	ReasoningEffort string

	// InferenceGatewayURL is written into config.toml as the custom provider's
	// base_url, so Codex sends every Responses API call through the gateway.
	InferenceGatewayURL string

	// SystemPrompt, when non-empty, leads the developer instructions in config.toml.
	SystemPrompt string

	// Logger is used to emit structured log events.
	Logger logging.Logger

	// TraceCtx carries the create-session request's trace into the profile's log lines.
	TraceCtx context.Context

	// RunID is the run identifier for this session.
	RunID string

	// plugins are the run's, set by the runner.
	plugins *runPlugins
}

// codexProfile runs codex-acp on the acpRunner, with the config.toml that
// writeCodexHome rewrites in CODEX_HOME before every start.
type codexProfile struct {
	cfg CodexRunnerConfig
	// rollout is the session file of the open thread.
	rollout *codexRollout
}

func (p *codexProfile) threadOpened(workDir, session string, resumed bool) {
	p.rollout = &codexRollout{workDir: workDir, thread: session}
	if resumed {
		p.rollout.skip()
	}
}

func (p *codexProfile) turnSkillReads(skills acpSkills) []skillRead {
	if p.rollout == nil {
		return nil
	}
	return p.rollout.reads(skills)
}

func (p *codexProfile) usePlugins(plugins *runPlugins) { p.cfg.plugins = plugins }

// Command is the adapter; CODEX_PATH in Prepare names the codex it wraps.
func (p *codexProfile) Command(string) (string, []string) { return codexACPBinary, nil }

// Prepare writes config.toml with the developer instructions and the runtime MCP server into CODEX_HOME.
func (p *codexProfile) Prepare(workDir string) ([]string, error) {
	home, err := writeCodexHome(p.cfg, workDir)
	if err != nil {
		return nil, fmt.Errorf("write codex config: %w", err)
	}
	homeEnv, err := runHomeDirs(workDir)
	if err != nil {
		return nil, err
	}
	env := append([]string{"CODEX_HOME=" + home, "CODEX_PATH=" + codexPath, "KEELGATE_INFERENCE_KEY=keelgate-managed",
		// codex-acp leaves out a server of session/new that config.toml names, and
		// codexGatewayMCPTOML names those of the gateway.
		"DISABLE_MCP_CONFIG_FILTERING=true"}, p.cfg.ExtraEnv...)
	// HOME and TMPDIR last: nothing earlier may move the agent off the only
	// directory Landlock makes writable.
	return append(env, homeEnv...), nil
}

// ClientCapabilities declares child sessions, so codex-acp sends a subagent's
// tool calls on its own session.
func (p *codexProfile) ClientCapabilities() map[string]any {
	return map[string]any{"subagents": map[string]any{}}
}

// SessionParams declares the gateway MCP servers, switches off the approval
// review and adds the run's skills root, whose .agents/skills Codex reads.
func (p *codexProfile) SessionParams(workDir string) acpSessionParams {
	return acpSessionParams{
		CWD: workDir, MCPServers: codexGatewayServers(p.cfg), Mode: codexFullAccessMode,
		AdditionalDirectories: []string{runfs.SkillsDir(workDir)},
	}
}

// codexError is codex-acp's session_info_update._meta.codex.error.
type codexError struct {
	Message           string          `json:"message"`
	CodexErrorInfo    json.RawMessage `json:"codexErrorInfo"`
	AdditionalDetails json.RawMessage `json:"additionalDetails"`
	WillRetry         bool            `json:"willRetry"`
}

func codexErrorOf(msg acpAdapterMessage) *codexError {
	var n struct {
		Update struct {
			Meta struct {
				Codex struct {
					Error *codexError `json:"error"`
				} `json:"codex"`
			} `json:"_meta"`
		} `json:"update"`
	}
	if msg.Method != acp.ClientMethodSessionUpdate || json.Unmarshal(msg.Params, &n) != nil {
		return nil
	}
	return n.Update.Meta.Codex.Error
}

// codexTurnFailed is the data.message of the error codex-acp rejects a failed
// turn with. That error says no more than "Internal error".
const codexTurnFailed = "Codex turn failed."

// ClassifyError reads why a turn failed. codex-acp sends the provider's error as
// the last reply chunk and then rejects the prompt, so that chunk becomes the
// run_error message instead of the agent's text. The gateway's budget denial is
// in the chunk, or in the details of the retries before it.
func (p *codexProfile) ClassifyError(turn acpTurnEnd) acpTurnVerdict {
	var v acpTurnVerdict
	if codexRejectedTurn(turn.RPCErr) && strings.HasSuffix(turn.LastChunk, "\n\n") {
		text := strings.TrimSuffix(turn.Text, turn.LastChunk)
		reason := strings.TrimSpace(turn.LastChunk)
		if isBudgetExceededMessage(reason) {
			v.Code = events.RunErrorBudgetExhausted
		}
		v.Text, v.Message = &text, codexErrorText(reason)
	}
	for _, msg := range turn.Messages {
		if e := codexErrorOf(msg); e != nil && isBudgetExceededMessage(p.details(e)) {
			v.Code = events.RunErrorBudgetExhausted
			break
		}
	}
	return v
}

// codexErrorText is the message of the gateway's error envelope, which Codex
// passes on as it is, or s itself.
func codexErrorText(s string) string {
	var envelope struct {
		Message string `json:"message"`
	}
	if json.Unmarshal([]byte(s), &envelope) == nil && envelope.Message != "" {
		return envelope.Message
	}
	return s
}

// codexRejectedTurn reports whether e is codex-acp's error for a failed turn,
// not a lost connection or a refused request.
func codexRejectedTurn(e *acp.RequestError) bool {
	var data struct {
		Message string `json:"message"`
	}
	return e != nil && e.Code == acpInternalErrorCode && json.Unmarshal(e.Data, &data) == nil && data.Message == codexTurnFailed
}

// details is additionalDetails as text. codex-acp 2.6.0 to 2.16.2 send a
// string; any other shape is logged and read as raw JSON.
func (p *codexProfile) details(e *codexError) string {
	var s string
	if len(e.AdditionalDetails) == 0 || json.Unmarshal(e.AdditionalDetails, &s) == nil {
		return s
	}
	p.cfg.Logger.Warn(p.cfg.TraceCtx, "Codex error details are not a string",
		logging.Field{Key: "run_id", Value: p.cfg.RunID}, logging.Field{Key: "details", Value: string(e.AdditionalDetails)})
	return string(e.AdditionalDetails)
}

// IsNotice drops the warning Codex sends on every turn of a model its catalog
// does not list. The gateway's model names are never in it.
func (p *codexProfile) IsNotice(chunk string) bool {
	return strings.HasPrefix(chunk, "Warning: Model metadata for ") && strings.HasSuffix(chunk, "\n\n")
}

// AdapterSignal reads a stream retry with the counts from the message
// ("Reconnecting... 2/5"). Without them the translator counts the turn's retries.
func (p *codexProfile) AdapterSignal(msg acpAdapterMessage) acpSignal {
	e := codexErrorOf(msg)
	if e == nil || !e.WillRetry {
		return acpSignal{}
	}
	class, status := codexErrorClass(e.CodexErrorInfo)
	retry := APIRetryPayload{ErrorStatus: status, Error: class}
	if m := codexRetryCount.FindStringSubmatch(e.Message); m != nil {
		retry.Attempt, _ = strconv.Atoi(m[1])
		retry.MaxRetries, _ = strconv.Atoi(m[2])
	}
	return acpSignal{Retry: &retry}
}

const codexCommandExecution = "commandExecution"

// ToolView rebuilds the App Server item behind a codex-acp tool call and records
// it through the App Server item mapping.
func (p *codexProfile) ToolView(c *acpToolCall, u acp.ToolCallUpdate) acpToolView {
	if delta, _ := acpMeta(u)["terminal_output_delta"].(map[string]any); delta != nil {
		data, _ := delta["data"].(string)
		c.output.WriteString(data)
	}
	if changes := codexDiffChanges(acpContent(u)); changes != nil && c.input == nil {
		c.input = map[string]any{"changes": changes}
	}
	it, ok := codexACPItem(c, u)
	if !ok {
		return acpDefaultToolView(c, u)
	}
	name, input := codexToolCall(it)
	out, failed := codexItemResult(it, c.output.String())
	view := acpToolView{Name: name, Input: input, Output: out, IsError: failed}
	if it.Type == codexCommandExecution && c.kind == acp.ToolKindRead {
		view.SkillLoad = c.codexSkillRead(it.ExitCode)
	}
	return view
}

// Codex sends the read location before its exit status. A command that
// reports several different locations cannot identify one skill load.
func (c *acpToolCall) codexSkillRead(exit *int) *SkillLoad {
	if exit == nil || *exit != 0 || c.ambiguous || filepath.Base(c.location) != "SKILL.md" {
		return nil
	}
	dir := filepath.Dir(c.location)
	name := c.skills.loadName(dir)
	if c.location != filepath.Join(dir, "SKILL.md") || name == "" {
		return nil
	}
	return &SkillLoad{Name: name, Harness: harnesses.Codex, Kind: harnesses.SkillLoadManifestRead}
}

// codexACPItem is the App Server item behind a codex-acp call: its own fields
// from rawInput, an MCP result from rawOutput, and the exit code from
// terminal_exit or, for a read, search or list command, rawOutput.
func codexACPItem(c *acpToolCall, u acp.ToolCallUpdate) (codexItem, bool) {
	var it codexItem
	decodeAs(c.input, &it)
	decodeAs(acpRaw(u.RawOutput), &it)
	switch {
	case it.Server != "" && it.Tool != "":
		it.Type = "mcpToolCall"
	case it.ReceiverThreadIDs != nil:
		it.Type, it.Tool = "collabAgentToolCall", c.title
	case c.kind == acp.ToolKindExecute || c.kind == acp.ToolKindRead || c.kind == acp.ToolKindSearch:
		it.Type = codexCommandExecution
		exit, _ := acpMeta(u)["terminal_exit"].(map[string]any)
		raw, _ := acpRaw(u.RawOutput).(map[string]any)
		for _, m := range []map[string]any{exit, raw} {
			if code, ok := m["exit_code"].(float64); ok {
				n := int(code)
				it.ExitCode = &n
				break
			}
		}
	case c.kind == acp.ToolKindEdit:
		it.Type = "fileChange"
	default:
		return it, false
	}
	return it, true
}

// codexDiffChanges is a file change's path and kind per file, from the diff
// blocks codex-acp sends in place of the App Server's changes. The diff text is
// not rebuilt.
func codexDiffChanges(content []acp.ToolCallContent) []map[string]any {
	var changes []map[string]any
	seen := map[string]bool{}
	for _, c := range content {
		if d := c.Diff; d != nil && !seen[d.Path] {
			seen[d.Path] = true
			kind, _ := acpMetaValues(d.Meta)["kind"].(string)
			changes = append(changes, map[string]any{"path": d.Path, "kind": map[string]string{"type": kind}})
		}
	}
	return changes
}

// codexSubagentView records a child session as the spawnAgent call it replaces.
// The child's id is "<root>:subagent:<thread>".
func codexSubagentView(child, description string) (acpToolView, string) {
	_, thread, ok := strings.Cut(child, ":subagent:")
	if !ok {
		thread = child
	}
	it := codexItem{Type: "collabAgentToolCall", Tool: "spawnAgent", Prompt: &description, ReceiverThreadIDs: []string{thread}}
	name, input := codexToolCall(it)
	return acpToolView{Name: name, Input: input}, collabResult(it)
}

// decodeAs copies the JSON fields of v into out; v of another shape adds nothing.
func decodeAs(v any, out *codexItem) {
	if b, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(b, out)
	}
}

var _ acpProfile = (*codexProfile)(nil)

// sandboxToolInstructions tells a Codex agent to provision a sandbox, and where
// to find the tool. Codex keeps MCP tools out of the model's tool list until
// they are searched for. Claude Code and Evo list them directly.
const sandboxToolInstructions = `Commands run only in a sandbox. Provision one with the provision_sandbox tool before your first command. If the tool is not already in your tool list, search for it by name. The tools recall, remember and memory_feedback are found the same way.`

// codexDeveloperInstructions is the agent's own prompt with the sandbox
// instructions appended, or those instructions alone when the agent has no prompt.
func codexDeveloperInstructions(systemPrompt string) string {
	if systemPrompt == "" {
		return sandboxToolInstructions
	}
	return systemPrompt + "\n\n" + sandboxToolInstructions
}

// codexRuntimeMCPTOML renders the runtime server's table. It stays in the config
// file because Codex passes an MCP server only the variables env_vars names.
func codexRuntimeMCPTOML(cfg CodexRunnerConfig) string {
	return fmt.Sprintf(`
[mcp_servers.runtime]
command = "keelgate-runtime-mcp"
args    = []
default_tools_approval_mode = "approve"
# provision_sandbox waits for the sandbox, past Codex's own default.
tool_timeout_sec = %d
# Codex starts MCP servers with a filtered env; the run token proves the run on /internal calls.
env_vars = ["KEELGATE_RUN_TOKEN"]

[mcp_servers.runtime.env]
KEELGATE_SESSION_MANAGER_URL = %q
KEELGATE_RUN_ID              = %q
`, codexToolTimeoutSecs, cfg.SessionManagerURL, cfg.RunID)
}

// codexGatewayServers are the gateway's MCP servers. One with the name of the
// runtime server would take its table in config.toml, so it is left out.
func codexGatewayServers(cfg CodexRunnerConfig) []acp.McpServer {
	return slices.DeleteFunc(acpGatewayServers(cfg.ToolGatewayURL, cfg.MCPServers), func(s acp.McpServer) bool { return s.Http.Name == reservedServerName })
}

// codexGatewayMCPTOML gives the tools of the gateway's MCP servers their time,
// which session/new has no field for. Codex waits 5 minutes otherwise. It merges
// a server of session/new into the table of its name, and refuses a table
// without a url.
func codexGatewayMCPTOML(cfg CodexRunnerConfig) string {
	var b strings.Builder
	for _, s := range codexGatewayServers(cfg) {
		fmt.Fprintf(&b, "\n[mcp_servers.%s]\nurl = %s\ntool_timeout_sec = %d\n", tomlString(s.Http.Name), tomlString(s.Http.Url), codexToolTimeoutSecs)
	}
	return b.String()
}

// codexPluginsTOML renders the roles of the plugins' agents and the plugins'
// local MCP servers. A name is made of letters, digits, '.', '_' and '-' only,
// so it is a quoted key that ends where it should.
func codexPluginsTOML(cfg CodexRunnerConfig, workDir string) string {
	if cfg.plugins == nil {
		return ""
	}
	var b strings.Builder
	for _, rp := range cfg.plugins.plugins {
		for _, a := range rp.agents {
			name := smclient.PluginPartName(harnesses.Codex, skillsclient.KindAgent, rp.folder, a.name)
			fmt.Fprintf(&b, "\n[agents.%s]\ndescription = %s\nconfig_file = %s\n", tomlString(name),
				tomlString(partDescription(a.component)), tomlString(filepath.Join(runfs.ConfigDir(workDir), codexAgentsDir, name+".toml")))
		}
	}
	for _, name := range cfg.plugins.serverNames() {
		fmt.Fprintf(&b, `
[mcp_servers.%s]
command = "keelgate-runtime-mcp"
args    = ["plugin-server", %s]
default_tools_approval_mode = "approve"
# A call waits for a program that starts in the sandbox.
tool_timeout_sec = %d
env_vars = ["KEELGATE_RUN_TOKEN"]

[mcp_servers.%s.env]
KEELGATE_SESSION_MANAGER_URL = %s
KEELGATE_RUN_ID              = %s
WORKSPACE                    = %s
`, tomlString(name), tomlString(name), codexToolTimeoutSecs, tomlString(name),
			tomlString(cfg.SessionManagerURL), tomlString(cfg.RunID), tomlString(workDir))
	}
	return b.String()
}

// codexToolTimeoutSecs is above the stand-in's own limits to start and call, above provisionTimeout in
// cmd/keelgate-runtime-mcp, and above the 12 minutes that the tool gateway gives a call at most. A run
// without an event for 15 minutes is ended.
const codexToolTimeoutSecs = 780

// codexItem holds the App Server ThreadItem fields the profile rebuilds from a
// codex-acp call. The protocol's ThreadItem is a union keyed by type; unused
// fields stay zero.
type codexItem struct {
	Type             string          `json:"type"`
	Command          string          `json:"command"`
	Cwd              string          `json:"cwd"`
	AggregatedOutput *string         `json:"aggregatedOutput"`
	ExitCode         *int            `json:"exitCode"`
	Changes          json.RawMessage `json:"changes"`
	Server           string          `json:"server"`
	Tool             string          `json:"tool"`
	Arguments        json.RawMessage `json:"arguments"`
	Result           *struct {
		Content json.RawMessage `json:"content"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Prompt            *string                              `json:"prompt"`
	ReceiverThreadIDs []string                             `json:"receiverThreadIds"`
	AgentsStates      map[string]struct{ Message *string } `json:"agentsStates"`
}

// codexShellWrap matches Codex's command line for a shell call: the configured
// shell run with -lc, or -c for a non-login shell, and the agent's command as
// one quoted argument.
var codexShellWrap = regexp.MustCompile(`(?s)^\S*/(?:ba|z)?sh -l?c (.+)$`)

// unwrapShell returns the command the agent asked for, without the shell Codex
// wraps it in; anything else is returned as it is.
func unwrapShell(command string) string {
	if m := codexShellWrap.FindStringSubmatch(command); m != nil {
		if word, ok := unquoteShellWord(m[1]); ok {
			return word
		}
	}
	return command
}

// unquoteShellWord undoes POSIX shell quoting, with which Codex joins a command
// line; ok is false when s is not exactly one complete word.
func unquoteShellWord(s string) (word string, ok bool) {
	var b strings.Builder
	for len(s) > 0 {
		c := s[0]
		s = s[1:]
		switch {
		case c == '\'':
			quoted, rest, closed := strings.Cut(s, "'")
			if !closed {
				return "", false
			}
			b.WriteString(quoted)
			s = rest
		case c == '"':
			closed := false
			for len(s) > 0 && !closed {
				switch {
				case s[0] == '"':
					closed = true
				case s[0] == '\\' && len(s) > 1 && strings.IndexByte("$`\"\\", s[1]) >= 0:
					s = s[1:]
					b.WriteByte(s[0])
				default:
					b.WriteByte(s[0])
				}
				s = s[1:]
			}
			if !closed {
				return "", false
			}
		case c == '\\' && len(s) > 0:
			b.WriteByte(s[0])
			s = s[1:]
		case strings.IndexByte(" \t\n\\", c) >= 0:
			return "", false
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), true
}

// codexToolCall names a tool item and gives its own arguments as the recorded
// input, in the same shape every profile records: what the tool was asked to do.
// Items that are not tool calls (messages, reasoning, plans) have no name.
func codexToolCall(it codexItem) (name string, input any) {
	switch it.Type {
	case codexCommandExecution:
		return codexCommandExecution, map[string]string{"command": unwrapShell(it.Command), "cwd": it.Cwd}
	case "fileChange":
		return "fileChange", map[string]json.RawMessage{"changes": it.Changes}
	case "mcpToolCall":
		return "mcp__" + it.Server + "__" + it.Tool, it.Arguments
	case "collabAgentToolCall":
		return it.Tool, map[string]any{"prompt": it.Prompt, "receiver_thread_ids": it.ReceiverThreadIDs}
	}
	return "", nil
}

// codexItemResult is a finished tool item's result as text, and whether it failed.
func codexItemResult(it codexItem, streamed string) (string, bool) {
	switch it.Type {
	case codexCommandExecution:
		out := streamed
		if it.AggregatedOutput != nil {
			out = *it.AggregatedOutput
		}
		if it.ExitCode != nil && *it.ExitCode != 0 {
			return fmt.Sprintf("Exit code %d\n%s", *it.ExitCode, out), true
		}
		return out, false
	case "mcpToolCall":
		if it.Error != nil {
			return it.Error.Message, true
		}
		if it.Result != nil {
			return toolResultText(it.Result.Content), false
		}
	case "fileChange":
		return string(it.Changes), false
	case "collabAgentToolCall":
		return collabResult(it), false
	}
	return "", false
}

// collabResult is what a subagent call reported: its agents' messages, or, for
// a spawn, which answers before the subagent does, the thread it started.
func collabResult(it codexItem) string {
	// Sorted by thread, so the recorded result does not depend on map order.
	var parts []string
	for _, thread := range slices.Sorted(maps.Keys(it.AgentsStates)) {
		if m := it.AgentsStates[thread].Message; m != nil {
			parts = append(parts, *m)
		}
	}
	if len(parts) == 0 && len(it.ReceiverThreadIDs) > 0 {
		return "Started subagent thread " + strings.Join(it.ReceiverThreadIDs, ", ")
	}
	return strings.Join(parts, "\n")
}

// codexRetryCount reads "attempt/max" from a retry message such as
// "Reconnecting... 2/5"; Codex puts the counts only in the text.
var codexRetryCount = regexp.MustCompile(`(\d+)/(\d+)`)

// codexErrorClass reads Codex's error info: a bare string ("unauthorized") or an
// object keyed by the class carrying the upstream HTTP status.
func codexErrorClass(raw json.RawMessage) (string, *int) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, nil
	}
	var obj map[string]struct {
		HTTPStatusCode *int `json:"httpStatusCode"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		for k, v := range obj {
			return k, v.HTTPStatusCode
		}
	}
	return "", nil
}

// codexProvider is Codex's config-table key for the inference gateway, not the product name.
const codexProvider = "keelgate"

// writeCodexHome writes the run's config.toml into CODEX_HOME (workDir/.codex)
// and returns that directory.
func writeCodexHome(cfg CodexRunnerConfig, workDir string) (string, error) {
	if cfg.InferenceGatewayURL == "" {
		return "", fmt.Errorf("InferenceGatewayURL must not be empty")
	}
	// A JSON string is also a valid TOML basic string.
	instructions, err := json.Marshal(codexDeveloperInstructions(cfg.plugins.appendInstructions(cfg.SystemPrompt)))
	if err != nil {
		return "", fmt.Errorf("encode developer instructions: %w", err)
	}
	gatewayURL := strings.TrimRight(cfg.InferenceGatewayURL, "/")
	// Codex treats base_url as already containing the API version segment (its
	// own default is "https://api.openai.com/v1") and appends "/responses" to
	// it. Without the trailing /v1, requests are missing the version segment
	// and are rejected by the gateway.
	perRunURL := fmt.Sprintf("%s/run/%s/v1", gatewayURL, cfg.RunID)

	// Written through an os.Root on the workspace the agent can write, so a
	// symlink it plants that leads out of the workspace is refused.
	root, err := os.OpenRoot(workDir)
	if err != nil {
		return "", fmt.Errorf("open workspace: %w", err)
	}
	defer root.Close()
	if err := root.MkdirAll(".codex", 0o700); err != nil {
		return "", fmt.Errorf("create codex home dir: %w", err)
	}

	// The vocabulary is Codex's own, so no level needs another name.
	var effortTOML string
	if cfg.ReasoningEffort != "" {
		effortTOML = fmt.Sprintf("model_reasoning_effort = %q\n", cfg.ReasoningEffort)
	}

	// Build minimal config.toml: one custom provider pointing at the gateway.
	// wire_api = "responses" is required: Codex only speaks the Responses API.
	// env_key names an environment variable that holds the bearer token; the
	// enforcement proxy replaces that placeholder with the agent's platform token,
	// so the actual secret value never appears on the command line or in the file.
	configContent := fmt.Sprintf(`model_provider = %q
model = %q
%s# Codex refuses to run a command unless it can sandbox it with bubblewrap, which
# this image does not carry: without this it panics with "bubblewrap is
# unavailable" and no command runs at all. The platform's boundary is the sandbox
# container and the Landlock wrapper around this process, so a second sandbox nested
# inside them would add nothing.
# Stays above the first table header: a key after one belongs to that table.
sandbox_mode = "danger-full-access"
# Headless: no human can answer an approval, and the platform's gateways enforce policy.
approval_policy = "never"
# An agent instance reaches only platform services:
# no update check, and no
# hosted web search tool, as for Claude Code.
check_for_update_on_startup = false
web_search = "disabled"
%s
[analytics]
enabled = false

[feedback]
enabled = false

[model_providers.%s]
name     = %q
base_url = %q
env_key  = "KEELGATE_INFERENCE_KEY"
wire_api = "responses"

# Nobody can answer a question in a headless run, so the turn would wait on it.
[tools.experimental_request_user_input]
enabled = false

[projects.%q]
trust_level = "trusted"

# Unified exec is off through the image's /etc/codex/requirements.toml: Codex
# ignores features.unified_exec here.
[features]
shell_tool = true
# The shell snapshot is taken by a login shell in this container, whose /etc/profile
# resets PATH; replayed in the sandbox it would hide the toolchains and user
# installs. Without it, commands get the sandbox's own environment.
shell_snapshot = false
# The curated plugin sync clones github.com/openai/plugins at start.
plugins = false
# A skill cannot install the MCP servers it declares, and no hook runs: either
# would execute in this container instead of the sandbox.
skill_mcp_dependency_install = false
hooks = false
# An open goal makes Codex start turns no prompt asked for. The run would read
# as idle while it spends.
goals = false
# Without it Codex lists skills to the model by name alone.
omit_skill_descriptions = false
%s`, codexProvider, cfg.Model, effortTOML, "developer_instructions = "+string(instructions)+"\n", codexProvider, cfg.Brand.ProductName(), perRunURL, workDir,
		codexRuntimeMCPTOML(cfg)+codexGatewayMCPTOML(cfg)+codexPluginsTOML(cfg, workDir))

	if err := root.WriteFile(filepath.Join(".codex", "config.toml"), []byte(configContent), 0o600); err != nil {
		return "", fmt.Errorf("write codex config.toml: %w", err)
	}
	return filepath.Join(workDir, ".codex"), nil
}
