package sessionmanager

import (
	"encoding/json"
	"strings"

	acp "github.com/coder/acp-go-sdk"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
)

// acpProfile is everything that differs between ACP harnesses, so a new harness
// is a profile and not a new parser.
type acpProfile interface {
	// Command is the adapter binary and its arguments, before the sandbox wrapper.
	Command(workDir string) (binary string, args []string)
	// Prepare writes the run's config files and returns environment entries
	// applied over the process environment.
	Prepare(workDir string) (env []string, err error)
	// ClientCapabilities are clientCapabilities keys the harness declares at
	// initialize on top of the runner's own, such as subagents for Codex.
	ClientCapabilities() map[string]any
	// SessionParams are sent on session/new, session/resume and session/load.
	SessionParams(workDir string) acpSessionParams
	// ClassifyError is how a finished turn ends: a run_error code, or none when
	// the turn carries no error the profile recognizes.
	ClassifyError(turn acpTurnEnd) acpTurnVerdict
	// AdapterSignal reads provider retries, background work and the end of the
	// agent's own turn from an adapter message.
	AdapterSignal(msg acpAdapterMessage) acpSignal
	// IsNotice marks a reply chunk as the harness's own notice, which is not the
	// agent's text and is left out of the reply.
	IsNotice(chunk string) bool
	// ToolView is keelgate's name, input and result for a tool call, given what its
	// updates carried so far and the latest update u. It runs once per update.
	ToolView(c *acpToolCall, u acp.ToolCallUpdate) acpToolView
}

// pluginUser is a profile that declares the run's plugins to its harness. The
// runner calls it before Prepare.
type pluginUser interface {
	usePlugins(plugins *runPlugins)
}

// acpPluginServers declares each local MCP server of the run's plugins as the
// platform's stand-in, which runs the program in the sandbox.
func acpPluginServers(names []string, sessionManagerURL, runID, workDir string) []acp.McpServer {
	servers := []acp.McpServer{}
	for _, name := range names {
		servers = append(servers, acp.McpServer{Stdio: &acp.McpServerStdio{
			Name:    name,
			Command: "keelgate-runtime-mcp",
			Args:    []string{"plugin-server", name},
			Env: []acp.EnvVariable{
				{Name: "KEELGATE_SESSION_MANAGER_URL", Value: sessionManagerURL},
				{Name: "KEELGATE_RUN_ID", Value: runID},
				{Name: "WORKSPACE", Value: workDir},
			},
		}})
	}
	return servers
}

// planner is a profile whose harness sends its to-do list as an ACP plan.
type planner interface {
	// PlanTool is the tool the list is recorded as a call of.
	PlanTool() string
}

// commander is a profile whose harness says nothing while a command runs, and
// lets it run for longer than a run may be silent.
type commander interface {
	// CommandTool is the tool a running call of which counts as work.
	CommandTool() string
}

// sideReader is a profile that learns of skill reads apart from the protocol.
type sideReader interface {
	// threadOpened is called once the session is open, resumed or new.
	threadOpened(workDir, session string, resumed bool)
	// turnSkillReads returns the reads since the last call.
	turnSkillReads(skills acpSkills) []skillRead
}

// acpToolView is a tool call as keelgate records it. Output and IsError matter once
// the call has ended.
type acpToolView struct {
	SkillLoad *SkillLoad
	Name      string
	Input     any
	Output    string
	IsError   bool
	// Streaming marks input that is still arriving: tool_use waits for an
	// update without it, or for the call to run.
	Streaming bool
}

// acpDefaultToolView names the call by its first title (or Claude's tool name),
// records its latest input and reads the result from rawOutput or the content
// blocks. Profiles whose adapter needs nothing else use it.
func acpDefaultToolView(c *acpToolCall, u acp.ToolCallUpdate) acpToolView {
	return acpToolView{Name: c.toolName(), Input: c.input, Output: acpToolOutput(acpContent(u), acpRaw(u.RawOutput))}
}

// acpSessionParams is what a profile contributes to the ACP session.
type acpSessionParams struct {
	CWD        string
	MCPServers []acp.McpServer
	Meta       map[string]any
	// AdditionalDirectories are extra roots the harness reads, such as the run's skills root.
	AdditionalDirectories []string
	// Mode is set with session/set_config_option after the session opens; Start
	// fails if the adapter refuses it.
	Mode string
	// OwnTurns marks an adapter that takes turns with no prompt open and ends
	// them through AdapterSignal.TurnEnded. Other adapters' late updates start no turn.
	OwnTurns bool
}

// acpAdapterMessage is an extension notification or a session_info_update: the
// adapter-specific signals outside the mapped session/update variants.
type acpAdapterMessage struct {
	Method string
	Params json.RawMessage
}

// acpTurnEnd is what ClassifyError sees of a finished turn. RPCErr is nil and
// StopReason empty when they do not apply.
type acpTurnEnd struct {
	StopReason acp.StopReason
	RPCErr     *acp.RequestError
	Messages   []acpAdapterMessage
	// Text is the reply text still buffered. HadText is set when the turn
	// recorded text earlier, before a tool call or through RecordText.
	Text    string
	HadText bool
	// LastChunk is the latest reply chunk as the adapter sent it. Some adapters
	// send a terminal error as one.
	LastChunk string
}

// acpTurnVerdict is how a profile ends a turn. The zero value lets the response decide.
type acpTurnVerdict struct {
	// Code is the run_error code, empty when the profile recognizes no error.
	Code string
	// Message replaces the runner's run_error message when set.
	Message string
	// CutOff says that the platform and not the agent ended the turn, so its trigger may start the run again.
	CutOff bool
	// Complete ends the turn as a finished one whatever the response said.
	Complete bool
	// Text replaces the buffered reply text when set, for text the adapter
	// added that is not the agent's.
	Text *string
}

// acpSignal is what a profile reads from one adapter message.
type acpSignal struct {
	Retry *APIRetryPayload
	// InFlightWork is the number of background tasks running, nil when the
	// message does not report it.
	InFlightWork *int
	// TurnEnded marks the end of a turn the agent took on its own, such as
	// after a background task finished. It ends the turn when no prompt is open.
	TurnEnded bool
	// WorkGoesOn marks a report that a subagent or a workflow in the background makes progress.
	WorkGoesOn bool
	// Tasks lists the background tasks of an InFlightWork report as
	// "id:type" pairs, for the debug log.
	Tasks string
	// Malformed describes a raw adapter message the profile could not decode.
	Malformed string
}

// acpRuntimeServer declares keelgate-runtime-mcp, the stdio server the agent
// provisions its sandbox through.
func acpRuntimeServer(sessionManagerURL, runID string) acp.McpServer {
	return acp.McpServer{Stdio: &acp.McpServerStdio{
		Name:    "runtime",
		Command: "keelgate-runtime-mcp",
		Args:    []string{},
		Env: []acp.EnvVariable{
			{Name: "KEELGATE_SESSION_MANAGER_URL", Value: sessionManagerURL},
			{Name: "KEELGATE_RUN_ID", Value: runID},
		},
	}}
}

// acpGatewayServers declares one HTTP server per MCP server the agent holds
// tool grants on. The enforcement proxy adds the platform token on the
// way out.
func acpGatewayServers(gatewayURL string, names []string) []acp.McpServer {
	servers := []acp.McpServer{}
	if url := strings.TrimRight(gatewayURL, "/"); url != "" {
		for _, name := range names {
			servers = append(servers, acp.McpServer{Http: &acp.McpServerHttpInline{
				Type: "http", Name: name, Url: url + "/v1/mcp/" + name, Headers: []acp.HttpHeader{},
			}})
		}
	}
	return servers
}

// acpDefaultErrorCode is the run_error code when the profile has no better one.
const acpDefaultErrorCode = events.RunErrorRunnerError
