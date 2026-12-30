package sessionmanager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	smclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// errNotifierUnexpectedStatus is the stable sentinel recorded on the notifier
// span when keelgate-agents returns a non-2xx response. HandleErrorResponse
// appends the status code and response body to it.
var errNotifierUnexpectedStatus = errors.New("keelgate-agents returned unexpected status")

// ErrEnvironmentRejected means keelgate-agents refused the environment the agent
// chose. Its message tells the agent why. Retrying does not help.
var ErrEnvironmentRejected = errors.New("environment refused")

// errUnanswered means keelgate-agents gave no answer to a sandbox request: it was not reached, went away during the request,
// or the enforcement proxy answered in its place. It says nothing about the sandbox.
var errUnanswered = errors.New("keelgate-agents did not answer")

// errReportNotTaken marks a report given up on because keelgate-agents was away too long. It is safe to make again.
var errReportNotTaken = errors.New("keelgate-agents did not take the report")

// ErrSandboxUnschedulable means the host had no room for the sandbox container. Its message carries the runtime's reason.
var ErrSandboxUnschedulable = errors.New("the host has no room for the sandbox")

// unschedulableError carries the runtime's reason as a field, so callers read it without parsing error text.
type unschedulableError struct{ reason string }

func (e *unschedulableError) Error() string { return ErrSandboxUnschedulable.Error() + ": " + e.reason }

func (e *unschedulableError) Is(target error) bool { return target == ErrSandboxUnschedulable }

// ErrSandboxNotReady means the sandbox container started but never became ready. Its message carries the container's state.
var ErrSandboxNotReady = errors.New("sandbox container did not become ready")

// notReadyError carries the container's state as a field, so callers read it without parsing error text.
type notReadyError struct{ detail string }

func (e *notReadyError) Error() string { return ErrSandboxNotReady.Error() + ": " + e.detail }

func (e *notReadyError) Is(target error) bool { return target == ErrSandboxNotReady }

// ErrSandboxPreparing means the environment's software or setup script outlasts the provision. The work goes on in
// keelgate-agents, so nothing is lost: the next provision waits for it.
var ErrSandboxPreparing = errors.New("the sandbox is still being prepared: the environment's downloads, services or setup script take longer. Call the tool again to wait for it")

// provisionAnswerMargin is how long before the end of a provision request keelgate-agents answers that the sandbox is still
// being prepared.
const provisionAnswerMargin = 5 * time.Second

// provisionPatience is how many seconds keelgate-agents may take for an answer, 0 when the request has no room for one.
func provisionPatience(ctx context.Context) int {
	end, ok := ctx.Deadline()
	if !ok {
		return 0
	}
	return max(0, int((time.Until(end) - provisionAnswerMargin).Seconds()))
}

// Notifier delivers events to keelgate-agents for live SSE fan-out and run
// lifecycle callbacks.
// Implementations are best-effort — errors are logged but never fatal.
type Notifier interface {
	Notify(ctx context.Context, runID string, ev Event) error
	// IdleRun transitions a run from active → idle. Called when the agent
	// completes a turn and is waiting for the next user message.
	IdleRun(ctx context.Context, runID string) error
	// ActivateRun transitions a run from idle → active. Called when a new
	// user message arrives and the agent begins processing.
	ActivateRun(ctx context.Context, runID string) error
	// CompleteRun transitions a run from fromState to completed or failed.
	// fromState is "active" if the subprocess exited mid-turn, "idle" if it
	// exited cleanly after a completed turn (e.g. idle timeout).
	CompleteRun(ctx context.Context, runID string, fromState string, failed bool) error
	// ExhaustRun transitions a run from fromState to the terminal
	// budget_exhausted state — the gateway rejected its LLM calls with
	// BUDGET_EXCEEDED; the run did nothing wrong, its budget ended.
	ExhaustRun(ctx context.Context, runID string, fromState string) error
	// ProvisionSandbox requests keelgate-agents to provision a sandbox container for the
	// given run and returns how to reach and authenticate to it.
	// environment names one of the agent's environments. Empty keeps the
	// current one. replace switches a live sandbox to it.
	ProvisionSandbox(ctx context.Context, runID string, environment string, replace bool) (Sandbox, error)
	// ListEnvironments returns keelgate-agents' list of the run's environments unchanged.
	ListEnvironments(ctx context.Context, runID string) (json.RawMessage, error)
	// Memories passes a request of the run about its memories on to keelgate-agents and returns the answer. action is
	// recall, remember or feedback. A refusal is a *MemoryRefused.
	Memories(ctx context.Context, runID, action string, body json.RawMessage) (json.RawMessage, error)
	GetSandbox(ctx context.Context, runID string) (Sandbox, bool, error)
	// SetSummary reports the run's generated task summary to keelgate-agents, which
	// persists it set-once. Best-effort.
	SetSummary(ctx context.Context, runID, summary string) error
}

// NoopNotifier silently discards all events.
// Used when KEELGATE_AGENTS_URL is not configured (local dev without keelgate-agents).
type NoopNotifier struct{}

func (NoopNotifier) Notify(_ context.Context, _ string, _ Event) error               { return nil }
func (NoopNotifier) IdleRun(_ context.Context, _ string) error                       { return nil }
func (NoopNotifier) ActivateRun(_ context.Context, _ string) error                   { return nil }
func (NoopNotifier) CompleteRun(_ context.Context, _ string, _ string, _ bool) error { return nil }
func (NoopNotifier) ExhaustRun(_ context.Context, _ string, _ string) error          { return nil }
func (NoopNotifier) ProvisionSandbox(_ context.Context, _ string, _ string, _ bool) (Sandbox, error) {
	return Sandbox{}, nil
}
func (NoopNotifier) ListEnvironments(_ context.Context, _ string) (json.RawMessage, error) {
	return json.RawMessage(`{"environments":[]}`), nil
}
func (NoopNotifier) Memories(context.Context, string, string, json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{"memories":[]}`), nil
}
func (NoopNotifier) GetSandbox(_ context.Context, _ string) (Sandbox, bool, error) {
	return Sandbox{}, false, nil
}
func (NoopNotifier) SetSummary(_ context.Context, _ string, _ string) error { return nil }

// HTTPNotifier POSTs events to keelgate-agents via HTTP.
// Each call is fire-and-forget with a short timeout so a slow or absent
// keelgate-agents instance does not block the session-manager drain loop.
// ProvisionSandbox uses a long timeout: the first sandbox of an environment on a
// host pays an image pull. It must exceed the keelgate-agents ready wait
// (dockerruntime.Config.SandboxReadyWait).
//
// Each field is a distinct *httpclient.Base (rather than one shared Base) so
// each call site keeps its own timeout and gets its own named OTel tracer scope.
type HTTPNotifier struct {
	baseURL         string
	client          *httpclient.Base // short timeout: event fan-out (best-effort, fire-and-forget)
	lifecycleClient *httpclient.Base // longer timeout: durable events and run state callbacks (must not be dropped)
	sandboxClient   *httpclient.Base
	// firstWait and maxWait pace the repeats of a report, and outageLimit bounds them. Tests shorten them.
	firstWait, maxWait, outageLimit time.Duration

	mu sync.Mutex
	// outageSince is when keelgate-agents stopped taking reports, zero while it takes them.
	outageSince time.Time
}

// A report that keelgate-agents could not take is repeated after reportFirstWait, then twice as long each time up to
// reportMaxWait, until the outage is reportOutageLimit old, or the report itself is: one that keelgate-agents always
// refuses must end while others get through. The report of a run's state or end is then made again, see reportRunState
// and untilTaken.
const (
	reportFirstWait   = 250 * time.Millisecond
	reportMaxWait     = 5 * time.Second
	reportOutageLimit = 2 * time.Minute
)

// reportKind says which failures of a report are safe to repeat.
type reportKind int

const (
	// reportOnce is a report that is dropped rather than repeated: a streamed piece.
	reportOnce reportKind = iota
	// reportEvent is a recorded event. It is repeated only when keelgate-agents cannot have handled it, since a
	// second row would show twice in the transcript.
	reportEvent
	// reportState is a state report, which keelgate-agents takes twice.
	reportState
)

// report makes one report with attempt, and repeats it in order while keelgate-agents cannot take it. attempt returns
// the response status, zero without a response. A call ends when ctx ends.
func (n *HTTPNotifier) report(ctx context.Context, kind reportKind, attempt func() (int, error)) error {
	wait, first := n.firstWait, time.Now()
	for {
		tried := time.Now()
		status, err := attempt()
		away := status == 0 && err != nil || status == http.StatusInternalServerError || gatewayStatus(status)
		if !away {
			n.answered()
			return err
		}
		// A call the caller gave up says nothing about keelgate-agents.
		if ctx.Err() != nil {
			return err
		}
		if !repeatable(kind, status, err) {
			return err
		}
		if !n.stillWaiting(tried) || time.Since(first) >= n.outageLimit {
			return fmt.Errorf("%w: %w", errReportNotTaken, err)
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
		wait = min(2*wait, n.maxWait)
	}
}

// repeatable reports whether a report that failed this way may be sent again.
func repeatable(kind reportKind, status int, err error) bool {
	switch {
	case kind == reportOnce:
		return false
	case gatewayStatus(status):
		return true
	case status == 0 && neverSent(err):
		return true
	default:
		// A 500, or a connection lost after the request was sent: keelgate-agents may have handled it.
		return kind == reportState
	}
}

// gatewayStatus reports a status that a proxy gives for a service it cannot reach.
func gatewayStatus(status int) bool {
	return status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

// neverSent reports a request that did not leave: the connection was refused or the host not found.
func neverSent(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// timedOut reports a request that got no response in its time.
func timedOut(err error) bool {
	timeout, ok := errors.AsType[net.Error](err)
	return ok && timeout.Timeout()
}

// answered ends an outage.
func (n *HTTPNotifier) answered() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.outageSince = time.Time{}
}

// stillWaiting records an outage and reports whether it is young enough to repeat in. tried is when the attempt that
// failed began: the outage is at least that old, however long the attempt took.
func (n *HTTPNotifier) stillWaiting(tried time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.outageSince.IsZero() {
		n.outageSince = tried
	}
	return time.Since(n.outageSince) < n.outageLimit
}

// NewHTTPNotifier creates a notifier that pushes to the given keelgate-agents base URL.
func NewHTTPNotifier(baseURL string, logger logging.Logger) *HTTPNotifier {
	return &HTTPNotifier{
		baseURL:         baseURL,
		client:          httpclient.New(tracerName, logger, 2*time.Second),
		lifecycleClient: httpclient.New(tracerName, logger, 15*time.Second),
		sandboxClient:   httpclient.New(tracerName, logger, 720*time.Second),
		firstWait:       reportFirstWait,
		maxWait:         reportMaxWait,
		outageLimit:     reportOutageLimit,
	}
}

func (n *HTTPNotifier) Notify(ctx context.Context, runID string, ev Event) error {
	body, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	// Durable events take the longer timeout: they are the only record of what
	// the agent did. Delta events are superseded in milliseconds and are better
	// dropped than left to stall the drain loop.
	client, kind := n.client, reportOnce
	if isDurableEvent(ev.Type) {
		client, kind = n.lifecycleClient, reportEvent
	}
	return n.report(ctx, kind, func() (int, error) {
		return n.post(ctx, client, runID, "/internal/runs/{runID}/events", "post event", header, body)
	})
}

// post makes one POST of body to a run's callback. It returns the response status, zero without a response.
func (n *HTTPNotifier) post(ctx context.Context, client *httpclient.Base, runID, path, what string, header http.Header, body []byte) (int, error) {
	_, span, resp, err := client.Do(observability.WithRun(ctx, runID), httpclient.Request{
		Method: http.MethodPost, BaseURL: n.baseURL, Path: path, Params: []string{runID}, Header: header, Body: bytes.NewReader(body),
	})
	defer span.End()
	if err != nil {
		return 0, fmt.Errorf("%s: %w", what, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, client.HandleErrorResponse(span, resp, errNotifierUnexpectedStatus)
	}
	return resp.StatusCode, nil
}

// GetSandbox asks keelgate-agents what sandbox the run has, without creating one.
// ok is false when the run has none, which keelgate-agents reports as 404 and the
// session-manager must not confuse with a lookup failure.
func (n *HTTPNotifier) GetSandbox(ctx context.Context, runID string) (Sandbox, bool, error) {
	_, span, resp, err := n.sandboxClient.Do(observability.WithRun(ctx, runID), httpclient.Request{
		Method: http.MethodGet, BaseURL: n.baseURL, Path: "/internal/runs/{runID}/sandbox", Params: []string{runID},
	})
	defer span.End()
	if err != nil {
		return Sandbox{}, false, fmt.Errorf("get sandbox: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		// Only the handler's own 404 means "this run has no sandbox". A stale
		// route during a rolling deploy, or a misconfigured base URL, also
		// answers 404, and reading that as no sandbox hands the agent a local
		// shell. Anything without the code is a failure.
		var body struct {
			Code  string `json:"code"`
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		raw, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return Sandbox{}, false, fmt.Errorf("read sandbox 404 body: %w", readErr)
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			return Sandbox{}, false, fmt.Errorf("%w: 404 without a decodable body", errNotifierUnexpectedStatus)
		}
		if body.Code != api.ErrCodeResourceNotFound && body.Error.Code != api.ErrCodeResourceNotFound {
			return Sandbox{}, false, fmt.Errorf("%w: 404 is not %s", errNotifierUnexpectedStatus, api.ErrCodeResourceNotFound)
		}
		return Sandbox{}, false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Sandbox{}, false, n.sandboxClient.HandleErrorResponse(span, resp, errNotifierUnexpectedStatus)
	}
	var result Sandbox
	if err := n.sandboxClient.DecodeJSON(span, resp, &result); err != nil {
		return Sandbox{}, false, fmt.Errorf("decode response: %w", err)
	}
	if result.Endpoint == "" || result.ExecToken == "" {
		return Sandbox{}, false, ErrSandboxIncomplete
	}
	return result, true, nil
}

func (n *HTTPNotifier) ProvisionSandbox(ctx context.Context, runID string, environment string, replace bool) (Sandbox, error) {
	request := map[string]any{"environment": environment, "replace": replace}
	if patience := provisionPatience(ctx); patience > 0 {
		request["patience_seconds"] = patience
	}
	body, _ := json.Marshal(request)
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	_, span, resp, err := n.sandboxClient.Do(observability.WithRun(ctx, runID), httpclient.Request{
		Method: http.MethodPost, BaseURL: n.baseURL, Path: "/internal/runs/{runID}/provision-sandbox", Params: []string{runID}, Header: header, Body: bytes.NewReader(body),
	})
	defer span.End()
	if err != nil {
		err = fmt.Errorf("call keelgate-agents: %w", err)
		// A call that hangs until its time is up is a failed attempt. A call the caller gave up says nothing.
		if neverSent(err) || ctx.Err() == nil && !timedOut(err) {
			err = fmt.Errorf("%w: %w", errUnanswered, err)
		}
		return Sandbox{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body := n.sandboxClient.ReadErrorBody(span, resp)
		err, named := provisionRefusal(resp.StatusCode, body)
		if !named {
			_ = n.sandboxClient.RecordError(span, errNotifierUnexpectedStatus)
		}
		return Sandbox{}, err
	}
	var result Sandbox
	if err := n.sandboxClient.DecodeJSON(span, resp, &result); err != nil {
		return Sandbox{}, fmt.Errorf("decode response: %w", err)
	}
	if result.Endpoint == "" || result.ExecToken == "" {
		return Sandbox{}, ErrSandboxIncomplete
	}
	return result, nil
}

// provisionRefusal is the error of a provision answered with status and body, and whether the answer names a cause the
// caller knows. A 409 is a refused environment choice whose message the agent reads.
func provisionRefusal(status int, body string) (err error, named bool) {
	var apiErr api.APIError
	decoded := json.Unmarshal([]byte(body), &apiErr) == nil
	if decoded && apiErr.Message != "" {
		switch {
		case status == http.StatusConflict:
			return fmt.Errorf("%w: %s", ErrEnvironmentRejected, apiErr.Message), true
		case apiErr.Code == smclient.ErrCodeSandboxUnschedulable:
			return &unschedulableError{reason: apiErr.Message}, true
		case apiErr.Code == smclient.ErrCodeSandboxNotReady:
			return &notReadyError{detail: apiErr.Message}, true
		case apiErr.Code == smclient.ErrCodeSandboxPreparing:
			return ErrSandboxPreparing, true
		}
	}
	err = fmt.Errorf("%w: status %d: %s", errNotifierUnexpectedStatus, status, body)
	// The enforcement proxy answers so for a service it cannot reach.
	if gatewayStatus(status) && (!decoded || apiErr.Code == "" || apiErr.Code == api.ErrCodeServiceUnavailable) {
		err = fmt.Errorf("%w: %w", errUnanswered, err)
	}
	return err, false
}

func (n *HTTPNotifier) ListEnvironments(ctx context.Context, runID string) (json.RawMessage, error) {
	_, span, resp, err := n.lifecycleClient.Do(observability.WithRun(ctx, runID), httpclient.Request{
		Method: http.MethodGet, BaseURL: n.baseURL, Path: "/internal/runs/{runID}/environments", Params: []string{runID},
	})
	defer span.End()
	if err != nil {
		return nil, fmt.Errorf("list environments: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, n.lifecycleClient.HandleErrorResponse(span, resp, errNotifierUnexpectedStatus)
	}
	var raw json.RawMessage
	if err := n.lifecycleClient.DecodeJSON(span, resp, &raw); err != nil {
		return nil, fmt.Errorf("decode environments: %w", err)
	}
	return raw, nil
}

// MemoryRefused is an answer of keelgate-agents that the agent can act on, such as a text that is too long.
type MemoryRefused struct {
	StatusCode int
	Message    string
}

func (e *MemoryRefused) Error() string { return e.Message }

func (n *HTTPNotifier) Memories(ctx context.Context, runID, action string, body json.RawMessage) (json.RawMessage, error) {
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	_, span, resp, err := n.lifecycleClient.Do(observability.WithRun(ctx, runID), httpclient.Request{
		Method: http.MethodPost, BaseURL: n.baseURL, Path: "/internal/runs/{runID}/memories/{action}", Params: []string{runID, action},
		Header: header, Body: bytes.NewReader(body),
	})
	defer span.End()
	if err != nil {
		return nil, fmt.Errorf("memories %s: %w", action, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict:
		var refused struct {
			Message string `json:"message"`
		}
		if n.lifecycleClient.DecodeJSON(span, resp, &refused) == nil && refused.Message != "" {
			return nil, &MemoryRefused{StatusCode: resp.StatusCode, Message: refused.Message}
		}
		return nil, errNotifierUnexpectedStatus
	default:
		return nil, n.lifecycleClient.HandleErrorResponse(span, resp, errNotifierUnexpectedStatus)
	}
	var raw json.RawMessage
	if err := n.lifecycleClient.DecodeJSON(span, resp, &raw); err != nil {
		return nil, fmt.Errorf("decode memories: %w", err)
	}
	return raw, nil
}

func (n *HTTPNotifier) SetSummary(ctx context.Context, runID, summary string) error {
	body, err := json.Marshal(map[string]string{"summary": summary})
	if err != nil {
		return fmt.Errorf("marshal summary: %w", err)
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	_, span, resp, err := n.lifecycleClient.Do(observability.WithRun(ctx, runID), httpclient.Request{
		Method: http.MethodPost, BaseURL: n.baseURL, Path: "/internal/runs/{runID}/summary", Params: []string{runID}, Header: header, Body: bytes.NewReader(body),
	})
	defer span.End()
	if err != nil {
		return fmt.Errorf("post summary: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return n.lifecycleClient.HandleErrorResponse(span, resp, errNotifierUnexpectedStatus)
	}
	return nil
}

func (n *HTTPNotifier) IdleRun(ctx context.Context, runID string) error {
	return n.postRunState(ctx, runID, "active", "idle")
}

func (n *HTTPNotifier) ActivateRun(ctx context.Context, runID string) error {
	return n.postRunState(ctx, runID, "idle", "active")
}

func (n *HTTPNotifier) CompleteRun(ctx context.Context, runID string, fromState string, failed bool) error {
	toState := "completed"
	if failed {
		toState = "failed"
	}
	return n.postRunState(ctx, runID, fromState, toState)
}

func (n *HTTPNotifier) ExhaustRun(ctx context.Context, runID string, fromState string) error {
	return n.postRunState(ctx, runID, fromState, "budget_exhausted")
}

func (n *HTTPNotifier) postRunState(ctx context.Context, runID, from, to string) error {
	body, err := json.Marshal(map[string]string{"from": from, "to": to})
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	return n.report(ctx, reportState, func() (int, error) {
		return n.post(ctx, n.lifecycleClient, runID, "/internal/runs/{runID}/state", "post state", header, body)
	})
}
