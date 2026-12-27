// Upstream MCP proxy.
//
// The gateway is an MCP server to consumers and an MCP client to upstreams. For
// a tools/call the gateway opens an SDK client session to the upstream server
// and forwards the call, returning the result.
//
// Which credential the upstream sees is decided by UpstreamCredentials.
package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// proxyClientName identifies the gateway to upstreams in the MCP handshake.
const proxyClientName = "keelgate-tool-gateway-proxy"

const (
	// connectTimeout bounds what comes before an upstream tools/call: the
	// connection and the list of tools.
	connectTimeout = 60 * time.Second
	// DefaultCallTimeout bounds a single upstream tools/call.
	DefaultCallTimeout = 10 * time.Minute
	// MaxCallTimeout stays below what the harnesses wait for a tool of the
	// gateway, 13 minutes, so that the gateway is the one that says what happened.
	MaxCallTimeout = 12 * time.Minute
)

// ToolTimeoutError is a tools/call that the upstream did not answer in time.
type ToolTimeoutError struct{ After time.Duration }

func (e *ToolTimeoutError) Error() string {
	return fmt.Sprintf("the tool did not answer within %s. It may still be running, or have done its work: check before you call it again", e.After)
}

// Proxy forwards MCP operations to upstream servers.
type Proxy struct {
	creds   UpstreamCredentials
	version string
	timeout time.Duration
	logger  logging.Logger
	console *ConsoleEndpoints
}

// NewProxy constructs a Proxy.
func NewProxy(creds UpstreamCredentials, version string, logger logging.Logger) *Proxy {
	return &Proxy{creds: creds, version: version, timeout: DefaultCallTimeout, logger: logger, console: NewConsoleEndpoints(&httpclient.EndpointGuard{})}
}

// WithConsoleEndpoints dials the servers made in the console through console.
func (p *Proxy) WithConsoleEndpoints(console *ConsoleEndpoints) *Proxy {
	p.console = console
	return p
}

// WithCallTimeout changes how long a tool may take, up to MaxCallTimeout.
func (p *Proxy) WithCallTimeout(timeout time.Duration) *Proxy {
	p.timeout = min(timeout, MaxCallTimeout)
	return p
}

// CallTool forwards a tools/call to the upstream server and returns the result.
// UpstreamCredentials decides what the upstream sees of the caller.
func (p *Proxy) CallTool(ctx context.Context, srv Server, toolName string, args json.RawMessage, caller *Caller) (*sdk.CallToolResult, error) {
	cctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()

	headers, err := p.creds.Headers(ctx, srv, caller)
	if err != nil {
		return nil, fmt.Errorf("upstream credentials for %q: %w", srv.Name, err)
	}
	httpClient, upstream := upstreamClient(0, headers, srv, p.console)

	client := sdk.NewClient(&sdk.Implementation{Name: proxyClientName, Version: p.version}, nil)
	transport := &sdk.StreamableClientTransport{Endpoint: srv.Endpoint, HTTPClient: httpClient}
	session, err := client.Connect(cctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("connect upstream %q: %w", srv.Name, upstream.upstreamError(err))
	}
	defer func() {
		if cerr := session.Close(); cerr != nil {
			p.logger.Debug(ctx, "closing upstream proxy session",
				logging.Field{Key: "server", Value: srv.Name},
				logging.Field{Key: "error", Value: upstream.upstreamError(cerr).Error()})
		}
	}()

	// The SDK sends a tool's Mcp-Param headers only for a tool listed in the
	// session, and servers such as GitHub's refuse a call without them.
	for _, lerr := range session.Tools(cctx, nil) {
		if lerr != nil {
			return nil, fmt.Errorf("list upstream tools %q: %w", srv.Name, upstream.upstreamError(lerr))
		}
	}

	var arguments any
	if len(args) > 0 {
		if uerr := json.Unmarshal(args, &arguments); uerr != nil {
			return nil, fmt.Errorf("decode tool arguments: %w", uerr)
		}
	}

	callCtx, cancelCall := context.WithTimeout(ctx, p.timeout)
	defer cancelCall()
	res, err := session.CallTool(callCtx, &sdk.CallToolParams{Name: toolName, Arguments: arguments})
	if err != nil {
		if ctx.Err() == nil && errors.Is(callCtx.Err(), context.DeadlineExceeded) {
			return nil, &ToolTimeoutError{After: p.timeout}
		}
		return nil, fmt.Errorf("upstream tools/call %q: %w", toolName, upstream.upstreamError(err))
	}
	return res, nil
}
