// Package sessionmanager provides an HTTP client for the session-manager API
// that runs inside each agent instance.
//
// Each instance serves the session-manager on port 8090 of its address on the
// tenant network. TargetAt turns that address into the target of a call.
//
// Usage:
//
//	c := sessionmanager.NewClient(logger, identityClient.SelfTokenSource())
//	target := sessionmanager.TargetAt(addr)
//	if err := c.CreateSession(ctx, target, sessionmanager.CreateSessionRequest{...}); err != nil {
//	    return fmt.Errorf("create session: %w", err)
//	}
package sessionmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/gitblob"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// ErrCodeSandboxUnschedulable marks keelgate-agents' 503 for a sandbox container that no node could place.
// The error message is the scheduler's reason.
const ErrCodeSandboxUnschedulable = "sandbox_unschedulable"

// ErrCodeSandboxNotReady marks keelgate-agents' 503 for a sandbox container that was placed but never became Ready.
// The error message is the instance's state: its phase and each container's waiting or terminated reason.
const ErrCodeSandboxNotReady = "sandbox_not_ready"

// ErrCodeSandboxPreparing marks keelgate-agents' 503 for a sandbox whose downloads, services or setup script take longer
// than the request waits. The work goes on, and the next request waits for it.
const ErrCodeSandboxPreparing = "sandbox_preparing"

// ErrCodeSandboxImagePending marks keelgate-agents' 503 for an image that is not validated yet. It is an answer, unlike the
// 503 of a proxy that cannot reach keelgate-agents.
const ErrCodeSandboxImagePending = "sandbox_image_pending"

const (
	tracerName         = "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	clientTimeout      = 30 * time.Second
	sessionManagerPort = 8090

	// SessionStartLimit is how long a session-manager gives a session to start before it gives up and answers.
	SessionStartLimit = 5 * time.Minute
	// CreateSessionTimeout bounds a CreateSession call. It runs past SessionStartLimit, so the session-manager
	// answers first.
	CreateSessionTimeout = SessionStartLimit + 30*time.Second
)

var (
	// ErrSessionConflict is returned when attempting to create a session that already exists.
	ErrSessionConflict = errors.New("session already exists on instance")
	// ErrSessionNotFound is returned when the target session does not exist.
	ErrSessionNotFound = errors.New("session not found on instance")
	// ErrUnexpectedStatus is returned when the instance returns an unexpected HTTP status.
	ErrUnexpectedStatus = errors.New("unexpected status from session-manager")
)

// StatusError carries the HTTP status of a response the instance rejected. It wraps
// the sentinel, so errors.Is keeps working.
type StatusError struct {
	StatusCode int
	Err        error
}

func (e *StatusError) Error() string { return e.Err.Error() }
func (e *StatusError) Unwrap() error { return e.Err }

// TokenFunc returns the caller's own platform token. keelgate-agents supplies
// identity.Client.SelfTokenSource(), which exchanges the component credential for a
// SYSTEM token named "keelgate-agents" and caches it until expiry — the same
// mechanism the policy client uses (internal/platform/clients/policy).
type TokenFunc func(ctx context.Context) (string, error)

// Client sends commands to a session-manager instance.
type Client struct {
	*httpclient.Base
	// create serves CreateSession, which outlasts every other call.
	create    *httpclient.Base
	tokenFunc TokenFunc
}

// NewClient creates a Client. The returned client is safe for concurrent use
// and should be shared across calls — one Client per keelgate-agents process.
//
// tokenFunc authenticates every session-control call and is required. The
// session-manager authenticates unconditionally, so a client without a token
// source could only ever produce 401s.
func NewClient(logger logging.Logger, tokenFunc TokenFunc) *Client {
	return &Client{
		// No keep-alives: instance addresses are reused, and a pooled connection to an
		// instance's old address would reach whichever instance holds it now.
		Base:      httpclient.New(tracerName, logger, clientTimeout, httpclient.WithDisableKeepAlives()),
		create:    httpclient.New(tracerName, logger, CreateSessionTimeout, httpclient.WithDisableKeepAlives()),
		tokenFunc: tokenFunc,
	}
}

// authorize attaches the caller's platform token to the outbound request.
func (c *Client) authorize(ctx context.Context, header http.Header) (http.Header, error) {
	tok, err := c.tokenFunc(ctx)
	if err != nil {
		return nil, fmt.Errorf("obtain platform token for session-manager call: %w", err)
	}
	header.Set("Authorization", "Bearer "+tok)
	return header, nil
}

// Target is the instance a session-manager call goes to.
type Target struct {
	// URL is the base URL of the session-manager.
	URL string
}

// TargetAt returns the target for the session-manager instance at addr, its address on the tenant network.
func TargetAt(addr string) Target {
	return Target{URL: "http://" + net.JoinHostPort(addr, strconv.Itoa(sessionManagerPort))}
}

// StartRecord identifies the configuration the session actually started with.
// Skills contains the compact history without file manifests or file contents.
type StartRecord struct {
	Digest string `json:"digest"`
	Model  string `json:"model,omitempty"`
	// ReasoningEffort is empty for the model's default.
	ReasoningEffort string          `json:"reasoning_effort,omitempty"`
	Skills          json.RawMessage `json:"skills,omitempty"`
}

// SessionConflict carries the earlier session's record after a lost response.
type SessionConflict struct{ Record StartRecord }

func (*SessionConflict) Error() string { return ErrSessionConflict.Error() }
func (*SessionConflict) Unwrap() error { return ErrSessionConflict }

// CreateSessionRequest is the payload for CreateSession.
//
// Note: there is an independent CreateSessionRequest in internal/agents/sessionmanager/server.go.
// The two structs are kept separate because the client package cannot import the server package
// (the dependency direction would be backwards) and a shared type in internal/platform/ would
// pull session-manager domain concepts into the platform layer.
type CreateSessionRequest struct {
	RunID       string `json:"run_id"`
	AgentTypeID string `json:"agent_type_id"`
	AgentSlug   string `json:"agent_slug,omitempty"`
	TenantID    string `json:"tenant_id"`
	Framework   string `json:"framework,omitempty"`
	Model       string `json:"model,omitempty"`
	// ReasoningEffort is how much the model thinks. Empty is its default.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	SystemPrompt    string `json:"system_prompt,omitempty"`
	// MCPServers are the distinct MCP servers the agent has tool grants on; the
	// runner provisions one governed endpoint (/v1/mcp/<server>) per entry.
	MCPServers []string `json:"mcp_servers,omitempty"`
	// Guardrails are the run's thresholds; a zero field takes the
	// session-manager's default.
	Guardrails RunGuardrails `json:"guardrails"`
	// IdleTimeoutSecs is how long the run may stay idle before its session
	// closes. Zero takes the session-manager's default.
	IdleTimeoutSecs int `json:"idle_timeout_secs,omitempty"`
	// Triggered marks a run a trigger started.
	Triggered bool `json:"triggered,omitempty"`
	// Skills are the bundle skills the run starts with, in bundle order, each
	// by its manifest. session-manager fetches the files it lacks.
	Skills []SessionSkill `json:"skills,omitempty"`
	// Plugins are the plugins of the run's bundles and repositories.
	Plugins []SessionPlugin `json:"plugins,omitempty"`
	// RepositoryContent is false for a run that must not use what its
	// repositories hold. Left out, it may.
	RepositoryContent *bool `json:"repository_content,omitempty"`
	// ModelFacts are what the gateway's catalog says about Model, for a harness
	// that needs to be told. Nil when they are not known.
	ModelFacts *ModelFacts  `json:"model_facts,omitempty"`
	Record     *StartRecord `json:"record,omitempty"`
}

// ModelFacts are what the gateway's catalog says about a model. A zero field is not known.
type ModelFacts struct {
	// ContextWindow and MaxOutputTokens are in tokens.
	ContextWindow   int64 `json:"context_window,omitempty"`
	MaxOutputTokens int64 `json:"max_output_tokens,omitempty"`
	// InputModalities are what the model reads, such as text and image.
	InputModalities []string `json:"input_modalities,omitempty"`
	// Dialects are the gateway APIs that serve the model: openai, anthropic and responses.
	Dialects []string `json:"dialects,omitempty"`
	// ReasoningEfforts are the efforts the model takes, lowest first.
	ReasoningEfforts []string `json:"reasoning_efforts,omitempty"`
	// WantsReasoning is set for a model whose provider refuses a tool result
	// without the reasoning that came with the call.
	WantsReasoning bool `json:"wants_reasoning,omitempty"`
}

// SessionSkill is one skill a run starts with: its folder name, where it was
// resolved, the run's bundles that hold it, and its manifest.
type SessionSkill struct {
	Name        string   `json:"name"`
	Marketplace string   `json:"marketplace"`
	Path        string   `json:"path"`
	Commit      string   `json:"commit"`
	Bundles     []string `json:"bundles,omitempty"`
	// Plugin is the plugin the skill came with, empty for a skill alone.
	Plugin string      `json:"plugin,omitempty"`
	Files  []SkillFile `json:"files"`
}

// SkillFile is one file of a skill: its path in the skill folder, size, mode
// and Git blob SHA.
type SkillFile struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	SHA        string `json:"sha"`
	Executable bool   `json:"executable,omitempty"`
}

// Why session-manager does not write a skill. Each message is the reason code
// keelgate-agents records on the run.
var (
	ErrSkillName = errors.New("invalid_name")
	ErrSkillPath = errors.New("invalid_path")
)

// Check is why session-manager would not write s, or nil: its name must be one
// path element, each file path must stay inside the skill folder, and each
// file must name a Git blob SHA.
func (s SessionSkill) Check() error {
	if s.Name == "." || strings.ContainsAny(s.Name, `/\`) || !filepath.IsLocal(s.Name) {
		return fmt.Errorf("%w: name %q is not one path element", ErrSkillName, s.Name)
	}
	for _, f := range s.Files {
		if !filepath.IsLocal(f.Path) || !gitblob.ID.MatchString(f.SHA) {
			return fmt.Errorf("%w: file %q is outside the skill folder or names no blob", ErrSkillPath, f.Path)
		}
	}
	return checkFolders(s.Files)
}

// RunGuardrails carries the install's sandbox settings and the agent type's
// loop thresholds for one run.
type RunGuardrails struct {
	SandboxProvisionAttempts    int `json:"sandbox_provision_attempts,omitempty"`
	SandboxProvisionBackoffSecs int `json:"sandbox_provision_backoff_secs,omitempty"`
	SandboxProvisionBudgetSecs  int `json:"sandbox_provision_budget_secs,omitempty"`
	RepeatedCallWarn            int `json:"repeated_call_warn,omitempty"`
	RepeatedCallPause           int `json:"repeated_call_pause,omitempty"`
	WaitRearmWarn               int `json:"wait_rearm_warn,omitempty"`
	WaitRearmPause              int `json:"wait_rearm_pause,omitempty"`
}

// CreateSession starts a new agent subprocess on the target instance.
// Returns ErrSessionConflict if a session for the same run ID already exists.
func (c *Client) CreateSession(ctx context.Context, target Target, req CreateSessionRequest) error {
	body, err := c.EncodeJSON(req)
	if err != nil {
		return fmt.Errorf("encode create session: %w", err)
	}

	header, err := c.authorize(ctx, http.Header{"Content-Type": {"application/json"}})
	if err != nil {
		return err
	}

	_, span, resp, err := c.create.Do(observability.WithTenant(observability.WithRun(ctx, req.RunID), req.TenantID), httpclient.Request{
		Method: http.MethodPost, BaseURL: target.URL, Path: "/session", Header: header, Body: body,
	})
	defer span.End()
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck

	switch resp.StatusCode {
	case http.StatusCreated:
		return nil
	case http.StatusConflict:
		var conflict struct {
			Details struct {
				RunID  string       `json:"run_id"`
				Record *StartRecord `json:"record"`
			} `json:"details"`
		}
		decodeErr := c.DecodeJSON(span, resp, &conflict)
		conflictErr := c.RecordError(span, ErrSessionConflict)
		record := conflict.Details.Record
		if decodeErr != nil || conflict.Details.RunID != req.RunID || record == nil || record.Digest == "" {
			// An older session-manager returns only the run ID.
			return conflictErr
		}
		return &SessionConflict{Record: *record}
	default:
		return &StatusError{StatusCode: resp.StatusCode, Err: c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)}
	}
}

// From is who sent a message. The session manager turns it into the header line
// the agent reads, so the agent can tell senders apart.
// Kind is "person", "agent" or "trigger". A trigger with no ID or Name is unidentified.
type From struct {
	Kind       string `json:"kind"`
	ID         string `json:"id,omitempty"`
	Name       string `json:"name,omitempty"`
	Email      string `json:"email,omitempty"`
	DeliveryID string `json:"delivery_id,omitempty"`
	// Sender is who caused a trigger's delivery. It never holds an outside user id, a user id or an email.
	Sender *FromSender `json:"sender,omitempty"`
}

// FromSender is the sender of a trigger's delivery as the agent reads it.
// Name is the matched person's display name, Account the outside account's name, and Match is link, email or none.
type FromSender struct {
	Name     string `json:"name,omitempty"`
	Account  string `json:"account,omitempty"`
	Provider string `json:"provider,omitempty"`
	Match    string `json:"match"`
}

// SendMessage delivers a user message to an active session on the target instance.
// A non-zero idleTimeoutSecs replaces the session's idle timeout from this message on.
// fromPerson marks a message a person sent.
// from names the sender for the agent. Nil sends no header.
// Returns ErrSessionNotFound if no session exists for the given run ID.
func (c *Client) SendMessage(ctx context.Context, target Target, runID, content string, idleTimeoutSecs int, fromPerson bool, from *From, opts ...SendOption) error {
	payload := map[string]any{"content": content}
	for _, opt := range opts {
		opt(payload)
	}
	if idleTimeoutSecs > 0 {
		payload["idle_timeout_secs"] = idleTimeoutSecs
	}
	if fromPerson {
		payload["from_person"] = true
	}
	if from != nil {
		payload["from"] = from
	}
	body, err := c.EncodeJSON(payload)
	if err != nil {
		return fmt.Errorf("encode send message: %w", err)
	}

	header, err := c.authorize(ctx, http.Header{"Content-Type": {"application/json"}})
	if err != nil {
		return err
	}

	_, span, resp, err := c.Do(observability.WithRun(ctx, runID), httpclient.Request{
		Method: http.MethodPost, BaseURL: target.URL, Path: "/session/{runID}/messages", Params: []string{runID},
		Header: header, Body: body,
	})
	defer span.End()
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck

	switch resp.StatusCode {
	case http.StatusAccepted:
		return nil
	case http.StatusNotFound:
		return c.HandleErrorResponse(span, resp, ErrSessionNotFound)
	default:
		return c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
}

// InterruptSession stops the agent's current in-progress turn on the target
// instance without killing the session.
// Returns ErrSessionNotFound if no session exists for the given run ID.
func (c *Client) InterruptSession(ctx context.Context, target Target, runID string) error {
	header, err := c.authorize(ctx, http.Header{})
	if err != nil {
		return err
	}

	_, span, resp, err := c.Do(observability.WithRun(ctx, runID), httpclient.Request{
		Method: http.MethodPost, BaseURL: target.URL, Path: "/session/{runID}/interrupt", Params: []string{runID}, Header: header,
	})
	defer span.End()
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck

	switch resp.StatusCode {
	case http.StatusAccepted:
		return nil
	case http.StatusNotFound:
		return c.HandleErrorResponse(span, resp, ErrSessionNotFound)
	default:
		return c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
}

// CloseSession terminates the session and stops the agent subprocess on the target instance.
// Returns ErrSessionNotFound if no session exists for the given run ID.
func (c *Client) CloseSession(ctx context.Context, target Target, runID string) error {
	header, err := c.authorize(ctx, http.Header{})
	if err != nil {
		return err
	}

	_, span, resp, err := c.Do(observability.WithRun(ctx, runID), httpclient.Request{
		Method: http.MethodDelete, BaseURL: target.URL, Path: "/session/{runID}", Params: []string{runID}, Header: header,
	})
	defer span.End()
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck

	switch resp.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusNotFound:
		return c.HandleErrorResponse(span, resp, ErrSessionNotFound)
	default:
		return c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
}

// Memory is an instance's memory report: its working set (memory.current minus
// inactive_file) and memory.max, zero when the container has no limit.
type Memory struct {
	WorkingSetBytes int64 `json:"working_set_bytes"`
	LimitBytes      int64 `json:"limit_bytes"`
}

// Memory reads the target instance's working set and memory limit.
func (c *Client) Memory(ctx context.Context, target Target) (Memory, error) {
	header, err := c.authorize(ctx, http.Header{})
	if err != nil {
		return Memory{}, err
	}

	_, span, resp, err := c.Do(ctx, httpclient.Request{Method: http.MethodGet, BaseURL: target.URL, Path: "/memory", Header: header})
	defer span.End()
	if err != nil {
		return Memory{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return Memory{}, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
	var m Memory
	if err := c.DecodeJSON(span, resp, &m); err != nil {
		return Memory{}, err
	}
	return m, nil
}

// SessionList is the answer of GET /sessions.
type SessionList struct {
	RunIDs []string `json:"run_ids"`
}

// Sessions returns the runs the target instance still answers for: those with a session, and those whose end it has not
// reported yet. An answer without a list is an error, never an empty list.
func (c *Client) Sessions(ctx context.Context, target Target) ([]string, error) {
	header, err := c.authorize(ctx, http.Header{})
	if err != nil {
		return nil, err
	}

	_, span, resp, err := c.Do(ctx, httpclient.Request{Method: http.MethodGet, BaseURL: target.URL, Path: "/sessions", Header: header})
	defer span.End()
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
	var list SessionList
	if err := c.DecodeJSON(span, resp, &list); err != nil {
		return nil, err
	}
	if list.RunIDs == nil {
		return nil, c.RecordError(span, fmt.Errorf("%w: no list of runs", ErrUnexpectedStatus))
	}
	return list.RunIDs, nil
}

// RunFolders is the answer of GET /run-folders.
type RunFolders struct {
	RunIDs []string `json:"run_ids"`
}

// RunFolders returns the runs that left folders on the target instance, which has no session for them.
func (c *Client) RunFolders(ctx context.Context, target Target) ([]string, error) {
	header, err := c.authorize(ctx, http.Header{})
	if err != nil {
		return nil, err
	}

	_, span, resp, err := c.Do(ctx, httpclient.Request{Method: http.MethodGet, BaseURL: target.URL, Path: "/run-folders", Header: header})
	defer span.End()
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
	var list RunFolders
	if err := c.DecodeJSON(span, resp, &list); err != nil {
		return nil, err
	}
	return list.RunIDs, nil
}

// DeleteRunFolders has the target instance delete the folders of a run that ended and that no container mounts. The
// instance refuses while it has a session for the run.
func (c *Client) DeleteRunFolders(ctx context.Context, target Target, runID string) error {
	header, err := c.authorize(ctx, http.Header{})
	if err != nil {
		return err
	}

	_, span, resp, err := c.Do(observability.WithRun(ctx, runID), httpclient.Request{
		Method: http.MethodDelete, BaseURL: target.URL, Path: "/run-folders/{runID}", Params: []string{runID}, Header: header,
	})
	defer span.End()
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode != http.StatusAccepted {
		return c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
	return nil
}

// Bound reports whether the target instance serves its agent: GET /health/bound
// returns 200 once the instance serves its agent, and 503
// before.
func (c *Client) Bound(ctx context.Context, target Target) (bool, error) {
	header, err := c.authorize(ctx, http.Header{})
	if err != nil {
		return false, err
	}

	_, span, resp, err := c.Do(ctx, httpclient.Request{Method: http.MethodGet, BaseURL: target.URL, Path: "/health/bound", Header: header})
	defer span.End()
	if err != nil {
		return false, err
	}
	defer resp.Body.Close() //nolint:errcheck

	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusServiceUnavailable:
		return false, nil
	default:
		return false, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
}
