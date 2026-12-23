// The test of an MCP server before it is saved, and of a saved one.
// See docs/adr/2026-12-23-console-connections-tools-and-clients.md, section 5.
package toolgateway

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/check"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	platformtoken "github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

const (
	// testServerPath is the route of the test, under the base path "/v1".
	testServerPath = "/v1/mcp/servers/test"
	// testTimeout bounds the whole of one test.
	testTimeout = 10 * time.Second
	// maxTestBodyBytes bounds the request.
	maxTestBodyBytes = 64 << 10
	// maxTestResponseBytes bounds what is read from the server in one test.
	maxTestResponseBytes = 4 << 20
	// maxTestTools and maxTestDescriptionBytes bound the answer.
	maxTestTools            = 200
	maxTestDescriptionBytes = 1024
	// maxTestAddressLength bounds the address of the form.
	maxTestAddressLength = 2048
)

// The reasons a test fails. They are the whole list: nothing the server said
// reaches the answer, since it can hold the credential.
const (
	reasonAddressRefused = "address_refused"
	reasonUnreachable    = "unreachable"
	reasonTLS            = "tls"
	reasonUnauthorized   = "unauthorized"
	reasonNotMCP         = "not_mcp"
	reasonTimeout        = "timeout"
	reasonRedirected     = "redirected"
)

// errCodeCredentialUnavailable answers a test of a saved server whose stored
// credential cannot be read.
const errCodeCredentialUnavailable = "credential_unavailable"

var errResponseTooLarge = errors.New("the server's answer is too large")

// ServerTestConfig is what the test of a server needs.
type ServerTestConfig struct {
	Registry    *Registry
	Credentials UpstreamCredentials
	Console     *ConsoleEndpoints
	Version     string
	Verifier    *platformtoken.Verifier
	Revoked     mw.JTIBlocklist
	Evaluator   policy.Evaluator
	BasePath    string
}

// ServerTestController serves POST /v1/mcp/servers/test. It stores nothing.
type ServerTestController struct {
	cfg     ServerTestConfig
	timeout time.Duration
	logger  logging.Logger
}

// NewServerTestController constructs the controller.
func NewServerTestController(cfg ServerTestConfig, logger logging.Logger) *ServerTestController {
	if cfg.Revoked == nil {
		panic("toolgateway.NewServerTestController requires the list of revoked tokens")
	}
	return &ServerTestController{cfg: cfg, timeout: testTimeout, logger: logger}
}

// GroupedBy returns the route group prefix (none).
func (c *ServerTestController) GroupedBy() string { return "" }

// Middleware enforces the platform token and the scope that writes MCP servers.
func (c *ServerTestController) Middleware() mw.MiddlewareHandler {
	routes := []routescopes.RouteScope{{PathPrefix: testServerPath, Method: http.MethodPost, RequiredScope: writeServersScope}}
	return mw.MiddlewareChain(
		mw.AuthMiddlewareWithRevocation(c.cfg.Verifier, c.cfg.Revoked, c.logger),
		mw.DelegationMiddlewareWithBlocklist(c.logger, c.cfg.Verifier, c.cfg.Revoked),
		mw.ScopeEnforcementMiddleware(c.cfg.Evaluator, routes, c.cfg.BasePath, c.logger),
	)
}

// Boot registers the route.
func (c *ServerTestController) Boot(mux *api.Mux) {
	mux.Handle("POST /mcp/servers/test", c.handleTest)
}

type testAuthHeader struct {
	Name   string           `json:"name"`
	Prefix string           `json:"prefix"`
	Value  secretbox.Secret `json:"value"`
}

// testRequest names a saved server, or carries the fields of the form.
type testRequest struct {
	Server      string               `json:"server"`
	Endpoint    string               `json:"endpoint"`
	AuthHeaders []testAuthHeader     `json:"auth_headers"`
	Headers     []v1.MCPServerHeader `json:"headers"`
}

type testedTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type testResult struct {
	OK        bool         `json:"ok"`
	Reason    string       `json:"reason,omitempty"`
	Tools     []testedTool `json:"tools,omitzero"`
	Truncated bool         `json:"truncated,omitempty"`
}

// testTarget is the server one test calls.
type testTarget struct {
	server  Server
	headers http.Header
	// secrets are removed from what the server answers.
	secrets []string
	// refused is why the server is not called at all.
	refused string
}

func (c *ServerTestController) handleTest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := platformtoken.ClaimsFromContext(ctx)
	if !ok || claims.Keelgate.TenantID == "" {
		api.ErrorResponse(ctx, w, c.logger,
			api.UnauthorizedError(api.ErrCodeUnauthorized, "missing tenant in token", nil), nil)
		return
	}
	var req testRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxTestBodyBytes)
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}

	var target testTarget
	var apiErr *api.APIError
	if req.Server != "" {
		target, apiErr = c.savedTarget(ctx, claims.Keelgate.TenantID, req)
	} else {
		target, apiErr = formTarget(claims.Keelgate.TenantID, req)
	}
	if apiErr != nil {
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	result := c.test(ctx, target)
	c.logger.Info(ctx, "MCP server tested",
		logging.Field{Key: "tenant_id", Value: claims.Keelgate.TenantID},
		logging.Field{Key: "principal", Value: claims.Subject},
		logging.Field{Key: "server", Value: req.Server},
		logging.Field{Key: "host", Value: hostOf(target.server.Endpoint)},
		logging.Field{Key: "ok", Value: result.OK},
		logging.Field{Key: "reason", Value: result.Reason})
	api.JSON(ctx, w, c.logger, http.StatusOK, result)
}

func invalid(message string) *api.APIError {
	return api.ValidationError(api.ErrCodeInvalidField, message, nil)
}

// savedTarget is the tenant's own registry entry, with its saved address. A
// global server is the operator's and is not tested here.
func (c *ServerTestController) savedTarget(ctx context.Context, tenantID string, req testRequest) (testTarget, *api.APIError) {
	if req.Endpoint != "" || len(req.AuthHeaders) > 0 || len(req.Headers) > 0 {
		return testTarget{}, invalid("send server, or endpoint and headers, not both")
	}
	srv, found := c.cfg.Registry.lookup(req.Server, tenantID)
	if !found || srv.TenantID != tenantID {
		return testTarget{}, api.NotFoundError(api.ErrCodeResourceNotFound, "unknown MCP server", nil)
	}
	headers, err := c.cfg.Credentials.Headers(ctx, srv, nil)
	if errors.Is(err, ErrCredentialUnavailable) {
		c.logger.Error(ctx, "MCP server test: stored credential unavailable",
			logging.Field{Key: "server", Value: srv.Name},
			logging.Field{Key: "tenant_id", Value: tenantID},
			logging.Field{Key: "error", Value: err.Error()})
		return testTarget{}, api.ServiceUnavailableError(errCodeCredentialUnavailable, "the stored credential cannot be read", nil)
	}
	// The other errors are of the check of the address an Integration declares.
	if err != nil {
		if errors.Is(err, integrations.ErrAddressRefused) {
			return testTarget{server: srv, refused: reasonAddressRefused}, nil
		}
		return testTarget{server: srv, refused: reasonUnreachable}, nil
	}
	target := testTarget{server: srv, headers: headers}
	for _, a := range srv.AuthHeaders {
		v := headers.Get(a.Name)
		target.secrets = append(target.secrets, v, strings.TrimPrefix(v, a.Prefix))
	}
	if srv.AuthConnection != "" {
		v := headers.Get("Authorization")
		target.secrets = append(target.secrets, v, strings.TrimPrefix(v, "Bearer "))
	}
	return target, nil
}

// formTarget applies the rules of a saved server to the fields of the form.
func formTarget(tenantID string, req testRequest) (testTarget, *api.APIError) {
	var none testTarget
	if !typedAddress(req.Endpoint) {
		return none, invalid("endpoint must be an https URL with no user, password, query or fragment")
	}
	spec := v1.MCPServerSpec{Endpoint: req.Endpoint, Headers: req.Headers}
	if len(req.AuthHeaders) > 0 {
		spec.Auth = &v1.MCPServerAuth{}
		for _, h := range req.AuthHeaders {
			spec.Auth.Headers = append(spec.Auth.Headers, v1.MCPServerAuthHeader{Name: h.Name, Prefix: h.Prefix})
		}
	}
	if problem := check.MCPServer(spec, check.Server{}); problem != "" {
		return none, invalid(problem)
	}

	target := testTarget{
		server:  Server{TenantID: tenantID, Endpoint: req.Endpoint, Origin: declarative.OriginConsole},
		headers: http.Header{},
	}
	for _, h := range req.AuthHeaders {
		if target.headers.Get(h.Name) != "" {
			return none, invalid("a header is listed twice")
		}
		if len(h.Prefix) > platformconns.MaxHeaderPrefixLength || !platformconns.IsHeaderValue([]byte(h.Prefix)) {
			return none, invalid("a header prefix is too long or contains a control character")
		}
		value, problem := check.Credential([]byte(h.Value.Reveal()))
		if problem != "" {
			return none, invalid("the value of " + h.Name + " " + problem)
		}
		target.headers.Set(h.Name, h.Prefix+string(value))
		target.secrets = append(target.secrets, h.Prefix+string(value), string(value))
	}
	for _, h := range req.Headers {
		target.headers.Set(h.Name, h.Value)
	}
	return target, nil
}

// typedAddress reports an address of a form a console server can have. Whether
// http may be used is for the transport to decide.
func typedAddress(endpoint string) bool {
	u, err := url.Parse(endpoint)
	return err == nil && len(endpoint) <= maxTestAddressLength && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") &&
		u.User == nil && u.RawQuery == "" && !u.ForceQuery && !strings.Contains(endpoint, "#")
}

// test runs initialize and tools/list against the target.
func (c *ServerTestController) test(ctx context.Context, target testTarget) testResult {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	if target.refused != "" {
		return testResult{Reason: target.refused}
	}
	httpClient, upstream := upstreamClient(c.timeout, target.headers, target.server, c.cfg.Console)
	record := &testRecorder{base: upstream.base, until: ctx, remaining: maxTestResponseBytes}
	upstream.base = record

	client := sdk.NewClient(&sdk.Implementation{Name: introspectClientName, Version: c.cfg.Version}, nil)
	transport := &sdk.StreamableClientTransport{
		Endpoint: target.server.Endpoint, HTTPClient: httpClient, MaxRetries: -1, DisableStandaloneSSE: true,
	}
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return testResult{Reason: record.reason(ctx)}
	}
	defer func() { _ = session.Close() }()

	var tools []Tool
	truncated := false
	for tool, terr := range session.Tools(ctx, nil) {
		if terr != nil {
			return testResult{Reason: record.reason(ctx)}
		}
		if len(tools) == maxTestTools {
			truncated = true
			break
		}
		// Before cleanTools, which logs the name of a tool it leaves out.
		tools = append(tools, Tool{Name: redact(tool.Name, target.secrets), Description: redact(tool.Description, target.secrets)})
	}

	out := make([]testedTool, 0, len(tools))
	for _, t := range cleanTools(ctx, c.logger, target.server, tools) {
		out = append(out, testedTool{
			Name:        shown(t.Name, maxToolNameBytes),
			Description: shown(t.Description, maxTestDescriptionBytes),
		})
	}
	return testResult{OK: true, Tools: out, Truncated: truncated}
}

// redact removes a credential that the server repeated.
func redact(s string, secrets []string) string {
	for _, secret := range secrets {
		if len(secret) >= 4 {
			s = strings.ReplaceAll(s, secret, "[redacted]")
		}
	}
	return s
}

// shown is the text of a tool as the answer carries it: no control character
// and at most limit bytes.
func shown(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
	if len(s) <= limit {
		return s
	}
	for !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

func hostOf(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return ""
	}
	return u.Host
}

// testRecorder keeps what the reason of a failed test is told from, and bounds
// the calls of one test in time and in bytes read.
type testRecorder struct {
	base  http.RoundTripper
	until context.Context

	mu        sync.Mutex
	err       error
	status    int
	remaining int64
}

// RoundTrip implements http.RoundTripper.
func (t *testRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	// The SDK's own context does not end with the test.
	ctx, cancel := context.WithCancel(req.Context())
	context.AfterFunc(t.until, cancel)
	resp, err := t.base.RoundTrip(req.WithContext(ctx))

	t.mu.Lock()
	defer t.mu.Unlock()
	if err != nil {
		if t.err == nil {
			t.err = err
		}
		return resp, err
	}
	if resp.StatusCode >= 300 && t.status == 0 && req.Method == http.MethodPost {
		t.status = resp.StatusCode
	}
	resp.Body = &boundedBody{ReadCloser: resp.Body, recorder: t}
	return resp, nil
}

// reason names why the test failed, from what the transport saw.
func (t *testRecorder) reason(ctx context.Context) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.status == http.StatusUnauthorized || t.status == http.StatusForbidden:
		return reasonUnauthorized
	case t.status >= 300 && t.status < 400:
		return reasonRedirected
	case errors.Is(t.err, integrations.ErrAddressRefused):
		return reasonAddressRefused
	case isTLSError(t.err):
		return reasonTLS
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || isTimeout(t.err):
		return reasonTimeout
	case t.err != nil:
		return reasonUnreachable
	default:
		return reasonNotMCP
	}
}

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout()
}

func isTLSError(err error) bool {
	var cert *tls.CertificateVerificationError
	var header tls.RecordHeaderError
	var alert tls.AlertError
	var op *net.OpError
	return errors.Is(err, http.ErrSchemeMismatch) || errors.As(err, &cert) || errors.As(err, &header) || errors.As(err, &alert) ||
		// crypto/tls reports an alert of the peer this way.
		errors.As(err, &op) && op.Op == "remote error"
}

type boundedBody struct {
	io.ReadCloser
	recorder *testRecorder
}

// Read fails once the test has read its share.
func (b *boundedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.recorder.mu.Lock()
	defer b.recorder.mu.Unlock()
	b.recorder.remaining -= int64(n)
	if b.recorder.remaining < 0 {
		return 0, errResponseTooLarge
	}
	return n, err
}
