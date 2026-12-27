package sessionmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/landlockmode"
	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	smclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"go.opentelemetry.io/otel/propagation"
)

// ControllerConfig holds defaults that the controller applies to new sessions.
type ControllerConfig struct {
	// WrapperPath is the path to keelgate-session-runner. When set, every agent
	// subprocess runs through it, applying Landlock.
	WrapperPath string
	// ShellPath is the keelgate-shell proxy Evo is pointed at. Claude Code and
	// Codex resolve it from the image.
	ShellPath string
	// ClaudeBare enables Claude Code's bare mode (required in containers).
	ClaudeBare bool
	// SelfPort is the port this session-manager listens on. keelgate-runtime-mcp
	// uses it to call back for provision_sandbox requests.
	SelfPort int
	// WorkspacesBasePath is the base directory for run workspaces (e.g. /workspaces).
	// Used to set WORKSPACE env var for Claude and to write sandbox endpoint files.
	WorkspacesBasePath string

	// InferenceGatewayURL is the base URL of the keelgate inference gateway.
	// Written into the per-run Codex config.toml and Evo models.json.
	InferenceGatewayURL string

	// ToolGatewayURL is the base URL of the MCP tool-gateway, written
	// into the per-run MCP config so agents reach governed tools through it.
	ToolGatewayURL string

	// OTLPEndpoint is the platform collector Claude Code exports to. Empty
	// disables its telemetry.
	OTLPEndpoint string
	// OTLPProtocol is the OTLP protocol of OTLPEndpoint, passed to Claude Code.
	OTLPProtocol string

	// Landlock is the mode keelgate-session-runner applies to every run.
	Landlock landlockmode.Mode

	// IsolationErr, when set, is why this instance cannot confine agents. It
	// fails readiness with it, so no run lands here.
	IsolationErr error

	// Brand names the product where a runner shows the agent a provider name.
	Brand brand.Brand

	// Memory reads the instance's working set and memory limit for GET /memory.
	Memory memoryReader

	// SkillFiles fetches the files of a run's skills from skills-service. Nil
	// starts a run with the skills the store already holds files for.
	SkillFiles blobFetcher
}

// Controller implements the session-manager's internal HTTP API.
// keelgate-agents calls this API to create sessions, send messages, and
// terminate runs. It is NOT exposed to external traffic.
// expectedCaller is the SYSTEM principal permitted to drive sessions. Only
// keelgate-agents calls this API (internal/platform/clients/sessionmanager), so
// this is a constant rather than configuration: there is no deployment in which
// a different component should be able to start, message or kill a run, and a
// config key for it would only be a way to widen that by accident.
const expectedCaller = "keelgate-agents"

type Controller struct {
	logger logging.Logger
	cfg    ControllerConfig
	// verifier validates the platform token on every session route. Always set:
	// there is no unauthenticated mode.
	verifier *token.Verifier
	registry *Registry
	// skills holds the files of the skills this instance's runs start with.
	skills *skillStore
}

// NewController creates a session-manager HTTP controller.
//
// verifier is required. Authentication is not optional and has no off switch:
// local development runs the same Compose bundle with a real identity service,
// so there is no configuration in which this API should answer an unauthenticated caller.
func NewController(logger logging.Logger, cfg ControllerConfig, registry *Registry, verifier *token.Verifier) *Controller {
	return &Controller{
		logger:   logger,
		cfg:      cfg,
		verifier: verifier,
		registry: registry,
		skills:   newSkillStore(cfg.WorkspacesBasePath, cfg.SkillFiles, logger),
	}
}

func (c *Controller) GroupedBy() string { return "" }

// Middleware authenticates the session-control API.
//
// Three route classes, three postures:
//
//   - GET /health is open, so a probe needs no platform token. It exposes liveness and a session count only.
//
//   - /internal/* is open at the application layer but restricted to the
//     container's own loopback interface. Its only callers are
//     keelgate-runtime-mcp and keelgate-shell, which are child processes of the
//     agent subprocess inside THIS container calling http://localhost:8090.
//     They hold no platform token and cannot obtain one: the call never leaves
//     the container, so the enforcement proxy never sees it, and there is no
//     inbound request to forward a bearer from. Loopback is therefore the only
//     identity signal available. A call from another container on the tenant
//     network has that container's address as its source and is rejected.
//
//   - Everything else — the session-control surface that can start, message,
//     interrupt, and kill any run — requires a valid platform token AND that
//     the token belongs to keelgate-agents, the sole intended caller.
//
// There is no unauthenticated mode. The token check and the caller check are
// one decision, not two switches: the caller check reads the identity the
// token check establishes, so it can never run without it.
func (c *Controller) Middleware() mw.MiddlewareHandler {
	return func(next http.Handler) http.Handler {
		authed := mw.MiddlewareChain(
			mw.AuthMiddleware(c.verifier, c.logger),
			mw.RequireSystemCaller(c.logger, expectedCaller),
		)(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/health":
				next.ServeHTTP(w, r)
			case strings.HasPrefix(r.URL.Path, "/internal/"):
				if !isLoopbackRequest(r) {
					ctx := r.Context()
					c.logger.Warn(ctx, "Rejected non-loopback call to session-manager internal route",
						logging.Field{Key: "path", Value: r.URL.Path},
						logging.Field{Key: "remote_addr", Value: r.RemoteAddr},
					)
					apiErr := api.ForbiddenError(api.ErrCodeForbidden, "internal routes are reachable only from within the agent instance", nil)
					api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
					return
				}
				next.ServeHTTP(w, r)
			default:
				authed.ServeHTTP(w, r)
			}
		})
	}
}

// isLoopbackRequest reports whether the request originated on this container's
// loopback interface.
//
// Only 127.0.0.1 and ::1 count, the addresses the callers dial, so the check is
// an explicit match and not IsLoopback, which accepts all of 127.0.0.0/8.
func isLoopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr == netip.MustParseAddr("127.0.0.1") || addr == netip.MustParseAddr("::1")
}

func (c *Controller) Boot(mux *api.Mux) {
	mux.Handle("GET /health", c.handleHealth)
	mux.Handle("GET /memory", c.handleMemory)
	mux.Handle("GET /sessions", c.handleListSessions)
	mux.Handle("GET /run-folders", c.handleListRunFolders)
	mux.Handle("DELETE /run-folders/{runID}", c.handleDeleteRunFolders)
	mux.Handle("GET /health/bound", c.handleBound)
	mux.Handle("POST /session", c.handleCreateSession)
	mux.Handle("POST /session/{runID}/messages", c.handleSendMessage)
	mux.Handle("GET /session/{runID}/files", c.handleSearchFiles)
	mux.Handle("POST /session/{runID}/interrupt", c.handleInterruptSession)
	mux.Handle("DELETE /session/{runID}", c.handleCloseSession)
	mux.Handle("POST /internal/session/{runID}/provision-sandbox", c.handleProvisionSandbox)
	mux.Handle("POST /internal/session/{runID}/replace-environment", c.handleReplaceEnvironment)
	mux.Handle("GET /internal/session/{runID}/environments", c.handleListEnvironments)
	mux.Handle("POST /internal/session/{runID}/memories/{action}", c.handleMemories)
	mux.Handle("GET /internal/session/{runID}/sandbox", c.handleGetSandbox)
}

// handleHealth reports whether the instance takes runs, with the active session count. A draining
// instance, or one that cannot confine agents, answers 503.
func (c *Controller) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if c.cfg.IsolationErr != nil {
		api.JSON(ctx, w, c.logger, http.StatusServiceUnavailable, map[string]any{
			"status":  "isolation_unavailable",
			"message": c.cfg.IsolationErr.Error(),
		})
		return
	}
	// A draining instance is unhealthy, so new runs go to another instance.
	if c.registry.Draining() {
		api.JSON(ctx, w, c.logger, http.StatusServiceUnavailable, map[string]any{
			"status":          "draining",
			"active_sessions": c.registry.ActiveCount(),
		})
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{
		"status":          "ok",
		"active_sessions": c.registry.ActiveCount(),
	})
}

// handleMemory reports the instance's working set and memory.max, which keelgate-agents places runs by.
func (c *Controller) handleMemory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	report, err := c.cfg.Memory.ReadMemory()
	if err != nil {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to read instance memory", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, report)
}

// handleListSessions serves GET /sessions, the runs this instance still answers for. keelgate-agents ends an idle run of
// this instance that is not among them.
func (c *Controller) handleListSessions(w http.ResponseWriter, r *http.Request) {
	api.JSON(r.Context(), w, c.logger, http.StatusOK, smclient.SessionList{RunIDs: c.registry.RunIDs()})
}

// handleBound serves GET /health/bound, which keelgate-agents calls on an instance it has just bound to an agent. The
// instance needs nothing of its own for a bind: the enforcement proxy reads the registry and adds the agent's token. The
// answer is still worth waiting for. The route authenticates its caller, so a 200 means the instance fetched the identity
// service's keys through the proxy, the way every request of a run leaves it.
func (c *Controller) handleBound(w http.ResponseWriter, r *http.Request) {
	api.JSON(r.Context(), w, c.logger, http.StatusOK, map[string]string{"status": "bound"})
}

// CreateSessionRequest is the body for POST /session.
//
// Note: there is an independent CreateSessionRequest in
// internal/platform/clients/sessionmanager/client.go. The two structs are kept
// separate because the client package cannot import the server package (the
// dependency direction would be backwards).
type CreateSessionRequest struct {
	RunID       string `json:"run_id"`
	AgentTypeID string `json:"agent_type_id"`
	AgentSlug   string `json:"agent_slug"`
	TenantID    string `json:"tenant_id"`
	Framework   string `json:"framework"`
	Model       string `json:"model"`
	// ReasoningEffort is the agent's effort. Empty leaves the model's default.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	SystemPrompt    string `json:"system_prompt"`
	// MCPServers are the distinct MCP servers the agent has tool grants on; one
	// governed endpoint (/v1/mcp/<server>) is provisioned per entry.
	MCPServers []string `json:"mcp_servers"`
	// Guardrails are the run's thresholds from keelgate-agents; zero fields take
	// this session-manager's defaults.
	Guardrails RunGuardrails `json:"guardrails"`
	// IdleTimeoutSecs is how long the run may stay idle before its session
	// closes, chosen by keelgate-agents from how the run started. Zero takes this
	// session-manager's session.idleTimeoutSecs.
	IdleTimeoutSecs int `json:"idle_timeout_secs"`
	// Triggered marks a run a trigger started. A turn that errors with no
	// output fails such a run, until a person messages it.
	Triggered bool `json:"triggered"`
	// Skills are the bundle skills the run starts with, in bundle order, by
	// manifest. The runner copies them from the store where every harness reads
	// them as a skills root.
	Skills []SessionSkill `json:"skills"`
	// Plugins are the plugins of the run's bundles and repositories, by manifest.
	Plugins []SessionPlugin `json:"plugins"`
	// RepositoryContent is false for a run that must not use what its
	// repositories bring. Nil is true.
	RepositoryContent *bool `json:"repository_content,omitempty"`
	// ModelFacts are what the gateway's catalog says about Model, for a harness
	// that needs to be told. Nil when they are not known.
	ModelFacts *ModelFacts  `json:"model_facts,omitempty"`
	Record     *StartRecord `json:"record,omitempty"`
}

// The nil value is a run of a keelgate-agents that does not send it.
func (r CreateSessionRequest) repositoryContentOff() bool {
	return r.RepositoryContent != nil && !*r.RepositoryContent
}

// SessionSkill and SkillFile are the wire form of a skill and its manifest,
// shared with the client, which owns the rule that checks them.
type (
	StartRecord  = smclient.StartRecord
	SessionSkill = smclient.SessionSkill
	SkillFile    = smclient.SkillFile
)

// RunGuardrails is the wire form of a run's guardrails.
type RunGuardrails struct {
	SandboxProvisionAttempts    int `json:"sandbox_provision_attempts"`
	SandboxProvisionBackoffSecs int `json:"sandbox_provision_backoff_secs"`
	SandboxProvisionBudgetSecs  int `json:"sandbox_provision_budget_secs"`
	RepeatedCallWarn            int `json:"repeated_call_warn"`
	RepeatedCallPause           int `json:"repeated_call_pause"`
	WaitRearmWarn               int `json:"wait_rearm_warn"`
	WaitRearmPause              int `json:"wait_rearm_pause"`
}

// guardrails converts the wire form; zero stays zero, for the registry's fallback.
func (g RunGuardrails) guardrails() Guardrails {
	return Guardrails{
		SandboxProvisionAttempts: g.SandboxProvisionAttempts,
		SandboxProvisionBackoff:  time.Duration(g.SandboxProvisionBackoffSecs) * time.Second,
		SandboxProvisionBudget:   time.Duration(g.SandboxProvisionBudgetSecs) * time.Second,
		RepeatedCallWarn:         g.RepeatedCallWarn,
		RepeatedCallPause:        g.RepeatedCallPause,
		WaitRearmWarn:            g.WaitRearmWarn,
		WaitRearmPause:           g.WaitRearmPause,
	}
}

// idleTimeoutFromSecs converts a wire timeout. Zero and negative values mean
// unset, and stay zero for the registry's fallback.
func idleTimeoutFromSecs(secs int) time.Duration {
	if secs <= 0 {
		return 0
	}
	return time.Duration(secs) * time.Second
}

// validRunID admits the UUIDs keelgate-agents mints and nothing that could leave
// the workspaces directory: the run ID becomes a path segment under
// WorkspacesBasePath, so a separator or a dot-only segment would let a caller
// place a run's files, and its Landlock scope, outside its own workspace.
var validRunID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

func (c *Controller) sessionConflict(ctx context.Context, w http.ResponseWriter, req *CreateSessionRequest, record *StartRecord) {
	details := map[string]any{"run_id": req.RunID}
	if req.Record != nil && record != nil {
		details["record"] = record
	}
	api.ErrorResponse(ctx, w, c.logger, api.ConflictError(api.ErrCodeResourceExists, "session already exists", details), nil)
}

// handleCreateSession starts an agent subprocess for the given run. The
// Framework field selects the ACP profile.
func (c *Controller) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req CreateSessionRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	// The model comes from the agent type in the platform; there is no fallback.
	if req.RunID == "" || req.AgentTypeID == "" || req.TenantID == "" || req.Model == "" {
		apiErr := api.ValidationError(api.ErrCodeMissingField, "run_id, agent_type_id, tenant_id, and model are required", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}
	if !validRunID.MatchString(req.RunID) {
		apiErr := api.ValidationError(api.ErrCodeInvalidField, "run_id must be a single path-safe segment", map[string]any{"field": "run_id"})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	// The value goes into an environment variable or a config file of the harness.
	if req.ReasoningEffort != "" && !effort.Valid(effort.Level(req.ReasoningEffort)) {
		apiErr := api.ValidationError(api.ErrCodeInvalidField, "reasoning_effort is not one of the effort levels", map[string]any{"field": "reasoning_effort"})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	// A retry need not fetch a different skill manifest to discover that
	// the original session already exists.
	if req.Record != nil {
		if record, exists := c.registry.startRecord(req.RunID, req.TenantID, req.AgentTypeID); exists {
			c.sessionConflict(ctx, w, &req, record)
			return
		}
	}
	runToken, ok := c.prepareRun(w, r, req)
	if !ok {
		return
	}

	profile, framework, inferenceURL, ok := c.profileFor(ctx, req, runToken)
	if !ok {
		apiErr := api.ValidationError(api.ErrCodeInvalidField, fmt.Sprintf("unsupported framework %q", req.Framework), nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}
	if !c.prepareSkills(ctx, w, &req) {
		return
	}
	runner := newACPRunner(acpRunnerConfig{
		Profile: profile, Framework: framework, WrapperPath: c.cfg.WrapperPath, RunID: req.RunID, Model: req.Model, Logger: c.logger,
		Skills: req.Skills, Plugins: req.Plugins, GatewayServers: req.MCPServers, SkillStore: c.skills,
		RepositoryContentOff: req.repositoryContentOff(),
	})

	cfg := SessionConfig{
		RunID:        req.RunID,
		Record:       req.Record,
		AgentTypeID:  req.AgentTypeID,
		TenantID:     req.TenantID,
		Runner:       runner,
		Model:        req.Model,
		InferenceURL: inferenceURL,
		MessagesAPI:  framework == "claude-code",
		Guardrails:   req.Guardrails.guardrails(),
		IdleTimeout:  idleTimeoutFromSecs(req.IdleTimeoutSecs),
		Triggered:    req.Triggered,
	}

	if err := c.registry.Create(ctx, cfg); err != nil {
		c.writeCreateError(ctx, w, &req, err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusCreated, map[string]any{"run_id": req.RunID})
}

// writeCreateError answers a session that could not be created.
func (c *Controller) writeCreateError(ctx context.Context, w http.ResponseWriter, req *CreateSessionRequest, err error) {
	switch {
	case errors.Is(err, ErrDraining):
		apiErr := api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, "session-manager is draining", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
	case errors.Is(err, ErrStartAborted):
		// Killed for memory or closed while it started: another instance can take the run.
		apiErr := api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, "the session was closed while it started", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
	case errors.Is(err, errStartTimeout):
		// A busy host starts a harness slowly. A 500 would fail the run at its first attempt.
		apiErr := api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, "the agent was not ready in time", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
	case errors.Is(err, ErrSessionExists):
		record, _ := c.registry.startRecord(req.RunID, req.TenantID, req.AgentTypeID)
		c.sessionConflict(ctx, w, req, record)
	default:
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to create session", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
	}
}

func (c *Controller) prepareSkills(ctx context.Context, w http.ResponseWriter, req *CreateSessionRequest) bool {
	// The files a run's skills need are fetched before the session exists, so
	// a skills-service that fails sends keelgate-agents to retry the start. A
	// bundle the agent may not use fails the start.
	err := c.skills.prepare(ctx, req.RunID, req.Skills, req.Plugins)
	if errors.Is(err, skillsclient.ErrBundleForbidden) {
		apiErr := api.ForbiddenError(api.ErrCodeForbidden, "the agent may not use a skill bundle of the run", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return false
	}
	if err != nil {
		apiErr := api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, "the run's skill files could not be fetched", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return false
	}
	return true
}

// profileFor is the ACP profile for the request's framework, the framework's
// log label and the run's inference URL. ok is false for an unknown framework.
func (c *Controller) profileFor(ctx context.Context, req CreateSessionRequest, runToken string) (profile acpProfile, framework, inferenceURL string, ok bool) {
	framework = req.Framework
	switch req.Framework {
	case "claude-code", "":
		// Empty framework also routes to claude-code: rows that pre-date
		// service.CreateAgentType's empty→claude-code defaulting still carry
		// the migration's NOT NULL DEFAULT '' value.
		framework = "claude-code"
		extraEnv := c.runEnv(req.RunID, runToken)
		// Run identity travels as a base-URL path prefix: point this subprocess at
		// {gateway}/run/{run_id} so the gateway can attribute and enforce per-run
		// budgets. Transparent to the agent runtime; withRunEnv drops the
		// inherited container-level value.
		if base := os.Getenv("ANTHROPIC_BASE_URL"); base != "" {
			inferenceURL = fmt.Sprintf("%s/run/%s", strings.TrimRight(base, "/"), req.RunID)
			extraEnv = append(extraEnv, "ANTHROPIC_BASE_URL="+inferenceURL)
		}
		extraEnv = append(extraEnv, claudeTelemetryEnv(ctx, c.cfg.OTLPEndpoint, c.cfg.OTLPProtocol, req.RunID, req.TenantID, req.AgentTypeID, req.AgentSlug)...)
		profile = &claudeProfile{cfg: ClaudeRunnerConfig{
			Model:                req.Model,
			ReasoningEffort:      req.ReasoningEffort,
			SystemPrompt:         req.SystemPrompt,
			Bare:                 c.cfg.ClaudeBare,
			RepositoryContentOff: req.repositoryContentOff(),
			SessionManagerURL:    fmt.Sprintf("http://localhost:%d", c.cfg.SelfPort),
			ToolGatewayURL:       toolGatewayURLForRun(c.cfg.ToolGatewayURL, req.RunID),
			MCPServers:           req.MCPServers,
			RunID:                req.RunID,
			ExtraEnv:             extraEnv,
		}}
	case "codex":
		inferenceURL = inferenceURLForRun(c.cfg.InferenceGatewayURL, req.RunID)
		profile = &codexProfile{cfg: CodexRunnerConfig{
			Model:               req.Model,
			ReasoningEffort:     req.ReasoningEffort,
			InferenceGatewayURL: c.cfg.InferenceGatewayURL,
			Logger:              c.logger,
			TraceCtx:            context.WithoutCancel(ctx),
			RunID:               req.RunID,
			SystemPrompt:        req.SystemPrompt,
			ExtraEnv:            c.runEnv(req.RunID, runToken),
			SessionManagerURL:   fmt.Sprintf("http://localhost:%d", c.cfg.SelfPort),
			ToolGatewayURL:      toolGatewayURLForRun(c.cfg.ToolGatewayURL, req.RunID),
			MCPServers:          req.MCPServers,
			Brand:               c.cfg.Brand,
		}}
	case "evo":
		inferenceURL = inferenceURLForRun(c.cfg.InferenceGatewayURL, req.RunID)
		profile = &evoProfile{cfg: EvoRunnerConfig{
			ShellPath:            c.cfg.ShellPath,
			Model:                req.Model,
			Facts:                req.ModelFacts,
			ReasoningEffort:      req.ReasoningEffort,
			InferenceGatewayURL:  c.cfg.InferenceGatewayURL,
			RunID:                req.RunID,
			SystemPrompt:         req.SystemPrompt,
			RepositoryContentOff: req.repositoryContentOff(),
			ExtraEnv:             c.runEnv(req.RunID, runToken),
			SessionManagerURL:    fmt.Sprintf("http://localhost:%d", c.cfg.SelfPort),
			ToolGatewayURL:       toolGatewayURLForRun(c.cfg.ToolGatewayURL, req.RunID),
			MCPServers:           req.MCPServers,
			Brand:                c.cfg.Brand,
		}}
	default:
		return nil, "", "", false
	}
	return profile, framework, inferenceURL, true
}

// prepareRun rejects a request no runner can serve and returns the run's token,
// which the runner's environment carries to the agent. Returns false and writes
// the response when the run cannot start.
//
// The framework is checked before the token is written, so a request that
// cannot produce a session leaves nothing behind for the run.
func (c *Controller) prepareRun(w http.ResponseWriter, r *http.Request, req CreateSessionRequest) (string, bool) {
	ctx := r.Context()
	// Empty means claude-code, for rows predating the defaulting in
	// service.CreateAgentType.
	if req.Framework != "" && !harnesses.Valid(req.Framework) {
		apiErr := api.ValidationError(api.ErrCodeInvalidField, fmt.Sprintf("unsupported framework %q", req.Framework), nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return "", false
	}

	runToken, err := mintRunToken(c.cfg.WorkspacesBasePath, req.RunID)
	if err != nil {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to prepare the run", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return "", false
	}
	return runToken, true
}

// runEnv is the per-run environment every agent subprocess needs.
//
// WORKSPACE is where keelgate-shell reads the sandbox descriptor. The URL and run
// ID let it call back here, which it needs to replace a sandbox whose container has
// gone. KEELGATE_RUN_TOKEN is how that call proves which run it is: loopback only
// proves the caller is in this container, which every run here satisfies.
// keelgate-shell is a child of the agent and inherits this environment.
//
// The install environment uses the sandbox's paths under the run's local dir.
// Claude Code and Codex replay the agent's environment in sandbox commands. Claude Code exports its PATH before each
// command, over the one sandbox-exec made, so this one starts with the folders of the sandbox's tools.
func (c *Controller) runEnv(runID, runToken string) []string {
	workspace := filepath.Join(c.cfg.WorkspacesBasePath, runID)
	env := []string{
		"WORKSPACE=" + workspace,
		fmt.Sprintf("KEELGATE_SESSION_MANAGER_URL=http://localhost:%d", c.cfg.SelfPort),
		"KEELGATE_RUN_ID=" + runID,
		"KEELGATE_RUN_TOKEN=" + runToken,
	}
	if c.cfg.Landlock != "" {
		env = append(env, landlockmode.EnvVar+"="+string(c.cfg.Landlock))
	}
	return append(env, runfs.InstallEnv(runfs.LocalDir(workspace), software.Default().ToolPath()+":"+os.Getenv("PATH"))...)
}

// requireRunToken binds the caller to the run in the path. Returns false and
// writes the response when it cannot.
//
// The run ID is validated first because it becomes a path segment when the
// token is read. handleCreateSession validates the one it is given; this is
// the same guard for an ID that arrives from the URL.
func (c *Controller) requireRunToken(w http.ResponseWriter, r *http.Request, runID string) bool {
	ctx := r.Context()
	if !validRunID.MatchString(runID) {
		c.logger.Warn(ctx, "Rejected internal call with an unusable run id",
			logging.Field{Key: "path", Value: r.URL.Path},
		)
		apiErr := api.ValidationError(api.ErrCodeInvalidField, "run_id must be a single path-safe segment", map[string]any{"field": "run_id"})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return false
	}
	if verifyRunToken(c.cfg.WorkspacesBasePath, runID, r.Header.Get(runTokenHeader)) {
		return true
	}
	c.logger.Warn(ctx, "Rejected internal call without this run's token",
		logging.Field{Key: "path", Value: r.URL.Path},
		logging.Field{Key: "run_id", Value: runID},
	)
	apiErr := api.ForbiddenError(api.ErrCodeForbidden, "caller is not this run", map[string]any{"run_id": runID})
	api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
	return false
}

// SendMessageRequest is the body for POST /session/{runID}/messages.
type SendMessageRequest struct {
	Content string `json:"content"`
	// IdleTimeoutSecs, when above zero, replaces the session's idle timeout from
	// this message on: keelgate-agents sets it when a person messages a trigger run.
	IdleTimeoutSecs int `json:"idle_timeout_secs"`
	// FromPerson marks a message a person sent, which moves a trigger run to a person's.
	FromPerson bool `json:"from_person"`
	// From names who sent the message. The session manager turns it into the header line the agent reads.
	// keelgate-agents sets it from the verified token, never from the message body. Nil sends no header.
	From *MessageFrom `json:"from,omitempty"`
	// Tagged is the block keelgate-agents wrote about what the message tags. The agent reads it after the message.
	Tagged string `json:"tagged,omitempty"`
}

// handleSendMessage delivers a user message to an active session.
func (c *Controller) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	runID := r.PathValue("runID")

	var req SendMessageRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	if req.Content == "" {
		apiErr := api.ValidationError(api.ErrCodeMissingField, "content is required", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	// The switch comes before delivery, so a turn that ends while the message
	// is on its way already belongs to a person.
	wasTriggered := req.FromPerson && c.registry.SetTriggered(runID, false)
	if err := c.registry.Send(ctx, runID, req.From.header(c.registry.brand.ProductName()), req.Content, req.Tagged); err != nil {
		if wasTriggered {
			c.registry.SetTriggered(runID, true)
		}
		if c.writeSessionError(ctx, w, runID, err) {
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to send message", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	// Only a delivered message changes the timeout. The turn it starts is far from over.
	if req.IdleTimeoutSecs > 0 {
		if err := c.registry.SetIdleTimeout(runID, idleTimeoutFromSecs(req.IdleTimeoutSecs)); err != nil {
			c.logger.Warn(ctx, "Failed to apply the idle timeout after a message",
				logging.Field{Key: "run_id", Value: runID},
				logging.Field{Key: "error", Value: err.Error()},
			)
		}
	}

	api.NoBody(w, http.StatusAccepted)
}

// writeSessionError answers the ways a call finds no session to take it, and reports whether err was one.
func (c *Controller) writeSessionError(ctx context.Context, w http.ResponseWriter, runID string, err error) bool {
	switch {
	case errors.Is(err, ErrSessionNotFound):
		apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "session not found", map[string]any{"run_id": runID})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
	case errors.Is(err, ErrResuming):
		apiErr := api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, "session is starting or resuming, retry", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
	default:
		return false
	}
	return true
}

// handleInterruptSession stops the subprocess's current in-progress turn. The
// session and subprocess remain alive.
func (c *Controller) handleInterruptSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	runID := r.PathValue("runID")

	if err := c.registry.Interrupt(ctx, runID); err != nil {
		if c.writeSessionError(ctx, w, runID, err) {
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to interrupt session", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.NoBody(w, http.StatusAccepted)
}

// handleCloseSession terminates a session and cleans up the subprocess.
func (c *Controller) handleCloseSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	runID := r.PathValue("runID")

	if err := c.registry.Close(ctx, runID); err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "session not found", map[string]any{"run_id": runID})
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to close session", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
}

// sandboxRequest is what keelgate-runtime-mcp and keelgate-shell send to provision
// or replace a sandbox. Environment is empty for the current or default one.
type sandboxRequest struct {
	Environment string `json:"environment"`
	// Command marks a request of keelgate-shell, whose harness ends a command sooner than a tool call.
	Command bool `json:"command"`
}

// handleProvisionSandbox is called by keelgate-runtime-mcp (running inside the agent)
// to provision a sandbox container. It delegates to keelgate-agents then writes the
// gRPC endpoint to disk so keelgate-shell can route Bash commands to the sandbox.
func (c *Controller) handleProvisionSandbox(w http.ResponseWriter, r *http.Request) {
	c.serveSandbox(w, r, false)
}

// handleReplaceEnvironment replaces the run's sandbox with one in another environment.
// keelgate-agents checks the name and refuses a replacement without one.
func (c *Controller) handleReplaceEnvironment(w http.ResponseWriter, r *http.Request) {
	c.serveSandbox(w, r, true)
}

// serveSandbox provisions the run's sandbox, or replaces it when replace is set.
func (c *Controller) serveSandbox(w http.ResponseWriter, r *http.Request, replace bool) {
	ctx := r.Context()
	runID := r.PathValue("runID")
	if !c.requireRunToken(w, r, runID) {
		return
	}
	var req sandboxRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	endpoint, err := c.registry.awaitSandbox(ctx, runID, req.Environment, replace, req.Command)
	if err != nil {
		c.writeSandboxError(ctx, w, runID, err, "failed to provision sandbox")
		return
	}
	answer := map[string]any{"endpoint": endpoint}
	if guide := c.registry.softwareGuide(runID); guide != "" {
		answer["software"] = guide
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, answer)
}

// handleListEnvironments lists the environments the run's agent may use.
func (c *Controller) handleListEnvironments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	runID := r.PathValue("runID")
	if !c.requireRunToken(w, r, runID) {
		return
	}
	envs, err := c.registry.ListEnvironments(ctx, runID)
	if err != nil {
		c.writeSandboxError(ctx, w, runID, err, "failed to list environments")
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, envs)
}

// memoryActions are what a run may do with its memories.
var memoryActions = []string{"recall", "remember", "feedback"}

// maxMemoryRequest is the bound that keelgate-agents has on these requests.
const maxMemoryRequest = 32 << 10

// handleMemories passes a request of a run's memory tools on to keelgate-agents, which knows the run by this instance's
// identity and the id in the path. The run's token has bound the caller to that id.
func (c *Controller) handleMemories(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	runID, action := r.PathValue("runID"), r.PathValue("action")
	if !c.requireRunToken(w, r, runID) {
		return
	}
	if !slices.Contains(memoryActions, action) {
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "no such action", nil), nil)
		return
	}
	var body json.RawMessage
	r.Body = http.MaxBytesReader(w, r.Body, maxMemoryRequest)
	if !api.DecodeJSON(ctx, r, w, c.logger, &body) {
		return
	}
	answer, err := c.registry.Memories(ctx, runID, action, body)
	var refused *MemoryRefused
	switch {
	case err == nil:
		api.JSON(ctx, w, c.logger, http.StatusOK, answer)
	case errors.As(err, &refused):
		api.ErrorResponse(ctx, w, c.logger, api.ConflictError(api.ErrCodeConflict, refused.Message, nil), nil)
	case errors.Is(err, ErrSessionNotFound):
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "session not found", nil), nil)
	default:
		api.ErrorResponse(ctx, w, c.logger, api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, "memories are not available right now; go on without them", nil), err)
	}
}

// writeSandboxError maps a sandbox failure to a response. failed is the message of an unexpected failure.
// keelgate-runtime-mcp and keelgate-shell relay messages for the model as the tool error.
func (c *Controller) writeSandboxError(ctx context.Context, w http.ResponseWriter, runID string, err error, failed string) {
	switch {
	case errors.Is(err, ErrSessionNotFound):
		// A run this instance does not host is a caller aimed at the wrong session,
		// which a 500 would bury among ordinary runtime failures.
		apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "session not found", map[string]any{"run_id": runID})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
	case errors.Is(err, ErrSandboxLost):
		apiErr := api.ServiceUnavailableError(events.RunErrorSandboxLost, c.registry.sandboxLostMessage(runID), nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
	case errors.Is(err, errSandboxPending):
		apiErr := api.ServiceUnavailableError(smclient.ErrCodeSandboxPreparing, err.Error(), nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
	case errors.Is(err, ErrSandboxPreparing):
		apiErr := api.ServiceUnavailableError(smclient.ErrCodeSandboxPreparing, ErrSandboxPreparing.Error(), nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
	case errors.Is(err, ErrEnvironmentRejected):
		apiErr := api.ConflictError(api.ErrCodeConflict, strings.TrimPrefix(err.Error(), ErrEnvironmentRejected.Error()+": "), nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
	default:
		apiErr := api.InternalError(api.ErrCodeInternalError, failed, nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
	}
}

// handleGetSandbox reports this run's sandbox, or 404 if it has none.
//
// keelgate-shell asks when the workspace descriptor is missing, which the agent can
// arrange by deleting it. On 404 it refuses the command and tells the agent to
// provision a sandbox.
func (c *Controller) handleGetSandbox(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	runID := r.PathValue("runID")
	if !c.requireRunToken(w, r, runID) {
		return
	}

	sandbox, ok, err := c.registry.Sandbox(ctx, runID)
	if err != nil {
		// Not 404: a lookup we could not complete says nothing about whether
		// the run has a sandbox.
		apiErr := api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, "could not determine this run's sandbox", map[string]any{"run_id": runID})
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	if !ok {
		apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "no sandbox for this run", map[string]any{"run_id": runID})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{
		"endpoint":   sandbox.Endpoint,
		"exec_token": sandbox.ExecToken,
	})
}

// inferenceURLForRun builds the per-run inference base URL used for
// summarization and per-run budget attribution.
func inferenceURLForRun(gatewayURL, runID string) string {
	return fmt.Sprintf("%s/run/%s", strings.TrimRight(gatewayURL, "/"), runID)
}

// toolGatewayURLForRun builds the per-run tool-gateway base URL written into
// the per-run MCP config. Run identity travels as the same /run/{run_id} path
// prefix the inference gateway uses, so MCP traffic carries run identity for
// delegation binding and attribution. An empty gateway URL stays empty — no governed MCP entries.
func toolGatewayURLForRun(gatewayURL, runID string) string {
	if gatewayURL == "" {
		return ""
	}
	return fmt.Sprintf("%s/run/%s", strings.TrimRight(gatewayURL, "/"), runID)
}

// claudeTelemetryEnv returns the environment that has Claude Code export its
// traces, metrics and events to the platform collector, with every turn a child
// of the span in ctx. Empty when no endpoint is configured, matching the
// platform services.
func claudeTelemetryEnv(ctx context.Context, endpoint, protocol, runID, tenantID, agentID, agentSlug string) []string {
	if endpoint == "" {
		return nil
	}
	env := []string{
		"CLAUDE_CODE_ENABLE_TELEMETRY=1",
		"CLAUDE_CODE_ENHANCED_TELEMETRY_BETA=1",
		"OTEL_TRACES_EXPORTER=otlp",
		"OTEL_METRICS_EXPORTER=otlp",
		"OTEL_LOGS_EXPORTER=otlp",
		"OTEL_EXPORTER_OTLP_PROTOCOL=" + protocol,
		"OTEL_EXPORTER_OTLP_ENDPOINT=" + endpoint,
		// ANTHROPIC_BASE_URL points at the inference gateway, and Claude Code
		// only sends traceparent to a non-Anthropic base URL when told to.
		"CLAUDE_CODE_PROPAGATE_TRACEPARENT=1",
		"OTEL_RESOURCE_ATTRIBUTES=" + resourceAttributes(runID, tenantID, agentID, agentSlug),
	}
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)
	for _, key := range carrier.Keys() {
		env = append(env, strings.ToUpper(key)+"="+carrier.Get(key))
	}
	return env
}

// resourceAttributes renders the run's identifiers as an OTEL_RESOURCE_ATTRIBUTES
// value. The agent slug is omitted when empty, as from an older keelgate-agents.
func resourceAttributes(runID, tenantID, agentID, agentSlug string) string {
	attrs := []string{
		string(observability.RunIDKey) + "=" + runID,
		string(observability.TenantIDKey) + "=" + tenantID,
		string(observability.AgentIDKey) + "=" + agentID,
	}
	if agentSlug != "" {
		attrs = append(attrs, string(observability.AgentSlugKey)+"="+agentSlug)
	}
	return strings.Join(attrs, ",")
}
