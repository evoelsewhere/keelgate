// Upstream credentials: the one place that decides which headers a request to
// an MCP server carries, for both introspection and tools/call.
package toolgateway

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/egressgateway"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

var (
	// ErrCredentialUnavailable is returned when a server's declared credential
	// is not in the secrets directory. The call fails closed.
	ErrCredentialUnavailable = errors.New("credential_unavailable")
	// ErrUpstreamAuthFailed replaces an upstream 401 or 403 from a server that
	// was sent credentials. The response body may echo them.
	ErrUpstreamAuthFailed = errors.New("auth_failed")
	// ErrUpstreamStatus replaces any other non-2xx error from an upstream that
	// was sent credentials, for the same reason.
	ErrUpstreamStatus = errors.New("upstream_status")
	// ErrUpstreamFailed replaces any other error from an upstream that was
	// sent credentials, for the same reason.
	ErrUpstreamFailed = errors.New("upstream_error")
)

// Caller is the principal behind a tools/call: its platform bearer, for a
// delegated run the run's delegation token, and the run it acts for.
type Caller struct {
	Bearer     string
	Delegation string
	RunID      string
}

// UpstreamCredentials returns the headers a request to srv carries.
// Introspection passes a nil caller.
type UpstreamCredentials interface {
	Headers(ctx context.Context, srv Server, caller *Caller) (http.Header, error)
}

// ConnectionMinter asks the egress gateway for a token minted from a
// connection. The connection's secret never reaches this process.
type ConnectionMinter interface {
	MintConnectionToken(ctx context.Context, tenantID, connection string) (egressgateway.Token, error)
}

// mcpSecretsDir names the directory in the place of a sealed file. It is the
// writer's name for the directory and not the path it is mounted at.
const mcpSecretsDir = "mcp-server-secrets"

// upstreamCredentials reads static credentials from their files on each request,
// so a rotated one is used at once. It asks minter for a token on each request
// too: the egress gateway caches it until shortly before it expires, and nothing
// here outlives the request.
type upstreamCredentials struct {
	secretsDir string
	minter     ConnectionMinter
	// box opens the sealed files. Nil is an install without the key.
	box *secretbox.Box
}

// CredentialOption configures the credential lookup.
type CredentialOption func(*upstreamCredentials)

// WithSecretsBox opens the sealed files with box, which may be nil.
func WithSecretsBox(box *secretbox.Box) CredentialOption {
	return func(u *upstreamCredentials) { u.box = box }
}

// NewUpstreamCredentials returns the gateway's credential lookup over the
// secrets directory and the egress gateway's mint.
func NewUpstreamCredentials(secretsDir string, minter ConnectionMinter, opts ...CredentialOption) UpstreamCredentials {
	u := upstreamCredentials{secretsDir: secretsDir, minter: minter}
	for _, o := range opts {
		o(&u)
	}
	return u
}

// Headers sends a server's declared credential whatever the caller. Otherwise
// it forwards the caller only to a global server flagged callerIdentity:
// forward. A tenant admin could harvest callers' platform tokens through a
// server they control. Every server gets the caller's run.
func (u upstreamCredentials) Headers(ctx context.Context, srv Server, caller *Caller) (http.Header, error) {
	// Checked before any credential is read or minted for the endpoint.
	if err := srv.checkEndpoint(ctx); err != nil {
		return nil, err
	}
	h, err := u.credentialHeaders(ctx, srv, caller)
	if err != nil {
		return nil, err
	}
	// `keelgate apply` refuses a static header a credential sets. A credential still wins.
	for _, s := range srv.Headers {
		if h.Get(s.Name) == "" {
			h.Set(s.Name, s.Value)
		}
	}
	if caller != nil && caller.RunID != "" {
		h.Set(mw.RunIDHeader, caller.RunID)
	}
	return h, nil
}

// checkEndpoint refuses an endpoint an Integration declares when its host
// resolves to an address keelgate must not call. It runs before a credential is
// fetched. The dial checks the connected address again.
func (s Server) checkEndpoint(ctx context.Context) error {
	if !s.declaredEndpoint() {
		return nil
	}
	u, err := url.Parse(s.Endpoint)
	if err != nil {
		return ErrUpstreamFailed
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil {
		return fmt.Errorf("%w: resolve endpoint host: %w", ErrUpstreamFailed, err)
	}
	for _, addr := range addrs {
		if err := integrations.CheckAddress(u.Hostname(), addr); err != nil {
			return fmt.Errorf("%w: %w", ErrUpstreamFailed, err)
		}
	}
	return nil
}

func (u upstreamCredentials) credentialHeaders(ctx context.Context, srv Server, caller *Caller) (http.Header, error) {
	h := http.Header{}
	if srv.AuthConnection != "" {
		// Only a server an Integration projects is minted for, and its
		// endpoint is then held to the addresses that Integration may call.
		if u.minter == nil || srv.TenantID == "" || srv.IntegrationNamespace == "" {
			return nil, fmt.Errorf("%w: connection %q", ErrCredentialUnavailable, srv.AuthConnection)
		}
		tok, err := u.minter.MintConnectionToken(ctx, srv.TenantID, srv.AuthConnection)
		if err != nil {
			return nil, fmt.Errorf("%w: connection %q: %w", ErrCredentialUnavailable, srv.AuthConnection, err)
		}
		h.Set("Authorization", "Bearer "+tok.Token)
		return h, nil
	}
	if len(srv.AuthHeaders) > 0 {
		for _, a := range srv.AuthHeaders {
			v, err := u.read(a.SecretKey)
			if err != nil {
				return nil, fmt.Errorf("%w: header %q: %w", ErrCredentialUnavailable, a.Name, err)
			}
			h.Set(a.Name, a.Prefix+v)
		}
		return h, nil
	}
	if srv.CallerIdentity != callerIdentityForward || srv.TenantID != "" || caller == nil || caller.Bearer == "" {
		return h, nil
	}
	h.Set("Authorization", "Bearer "+caller.Bearer)
	if caller.Delegation != "" {
		h.Set(mw.DelegationTokenHeader, caller.Delegation)
	}
	return h, nil
}

// read returns one value from the secrets directory, opened when the file is
// sealed. Keys are flat file names. No error carries the content.
func (u upstreamCredentials) read(key string) (string, error) {
	if key == "" || strings.HasPrefix(key, ".") || strings.ContainsAny(key, `/\`) {
		return "", errors.New("invalid secret key")
	}
	b, err := os.ReadFile(filepath.Join(u.secretsDir, key))
	if err != nil {
		return "", errors.New("the secret file cannot be read")
	}
	if secretbox.Sealed(b) {
		if u.box == nil {
			return "", fmt.Errorf("the secret file is sealed and %s is not set", secretbox.EnvKey)
		}
		if b, err = u.box.Open(secretbox.RegistryFilePlace(mcpSecretsDir, key), string(b)); err != nil {
			return "", fmt.Errorf("open the secret file: %w", err)
		}
	}
	if len(b) == 0 {
		return "", errors.New("the secret file is empty")
	}
	return string(b), nil
}

// upstreamClient adds headers to every request and does not follow redirects.
// A followed redirect would carry the headers to another host.
// A server made in the console is dialed through console alone, so that a
// pooled connection of another server never serves it.
func upstreamClient(timeout time.Duration, headers http.Header, srv Server, console *ConsoleEndpoints) (*http.Client, *headerTransport) {
	t := &headerTransport{headers: headers, base: http.DefaultTransport}
	switch {
	case srv.guarded():
		t.base = console
	case srv.declaredEndpoint():
		// An Integration declared the endpoint. Each connection is checked on
		// the address it resolves to, and none is kept for a later call.
		t.base = &http.Transport{
			DialContext:         httpclient.DeclaredEndpointDialContext(),
			DisableKeepAlives:   true,
			TLSHandshakeTimeout: 10 * time.Second,
		}
	}
	c := httpclient.NewHTTPClient(timeout, httpclient.NewTracingTransport("github.com/evoelsewhere/keelgate/backend/internal/toolgateway", "", t))
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return c, t
}

// headerTransport sets fixed headers on each request of one session and
// records its first auth failure and first other error status.
type headerTransport struct {
	headers    http.Header
	base       http.RoundTripper
	authFailed atomic.Int64
	errStatus  atomic.Int64
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	maps.Copy(r.Header, t.headers)
	resp, err := t.base.RoundTrip(r)
	if resp == nil {
		return resp, err
	}
	code := int64(resp.StatusCode)
	switch {
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		t.authFailed.CompareAndSwap(0, code)
	case code == http.StatusMethodNotAllowed && req.Method == http.MethodGet:
		// The SDK's optional GET stream; servers without one answer 405.
	case code >= 300:
		t.errStatus.CompareAndSwap(0, code)
	}
	return resp, err
}

// upstreamError keeps upstream text out of the error once credentials were
// sent. The MCP client folds response bodies into its errors, and a body can
// echo the request headers. Without credentials, err is returned unchanged.
func (t *headerTransport) upstreamError(err error) error {
	if err == nil || len(t.headers) == 0 {
		return err
	}
	if code := t.authFailed.Load(); code != 0 {
		return fmt.Errorf("%w: HTTP %d", ErrUpstreamAuthFailed, code)
	}
	if code := t.errStatus.Load(); code != 0 {
		return fmt.Errorf("%w: HTTP %d", ErrUpstreamStatus, code)
	}
	if cause := transportCause(err); cause != nil {
		return fmt.Errorf("%w: %w", ErrUpstreamFailed, cause)
	}
	return ErrUpstreamFailed
}

// transportCause returns the network, TLS or deadline cause of err. Their text
// comes from the client side, never from a response body.
func transportCause(err error) error {
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	var opErr *net.OpError
	switch {
	case errors.As(err, &dnsErr):
		return dnsErr
	case errors.As(err, &certErr):
		return certErr
	case errors.As(err, &opErr):
		return opErr
	case errors.Is(err, integrations.ErrAddressRefused):
		// Refused before a socket was opened.
		return integrations.ErrAddressRefused
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, context.Canceled):
		return context.Canceled
	}
	return nil
}

// failureReason classifies an upstream error for logs.
func failureReason(err error) string {
	if _, ok := errors.AsType[*ToolTimeoutError](err); ok {
		return "timeout"
	}
	switch {
	case errors.Is(err, ErrUpstreamAuthFailed):
		return "auth_failed"
	case errors.Is(err, ErrCredentialUnavailable):
		return "credential_unavailable"
	case errors.Is(err, ErrUpstreamStatus):
		return "upstream_status"
	case errors.Is(err, ErrUpstreamFailed):
		return "upstream_error"
	default:
		return "error"
	}
}
