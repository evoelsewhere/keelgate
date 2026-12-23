package egressgw

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// ErrTransportUnavailable is returned by TransportCache.For when a connection's
// declared ca_cert cannot be parsed. The proxy treats this as a distinct,
// logged failure mode from a policy deny.
var ErrTransportUnavailable = errors.New("upstream transport unavailable")

// upstreamTracer names the OTel tracer for the forward leg. ReverseProxy owns
// the request lifecycle, so the span comes from the RoundTripper layer.
const upstreamTracer = "github.com/evoelsewhere/keelgate/backend/internal/egressgw"

// TransportCache resolves the http.RoundTripper the proxy should use to
// re-originate a call to a given connection's upstream. Connections with no
// declared ca_cert get the shared base transport unchanged (e.g. github.com's
// behavior, validated against the OS trust store); a connection with a
// ca_cert gets its own cached *http.Transport that additionally trusts that
// CA, scoped to exactly that connection so a leaked or misconfigured CA can
// never affect certificate validation for any other connection.
// The connections made in the console have transports of their own, which check
// the address they connect to and share no pooled connection with the others.
// Every transport it hands out is wrapped in the platform tracing transport, so
// each forwarded call carries an OTel client span. The wrapper sits outside the
// CA-trust clone, keeping the span across the whole round-trip.
type TransportCache struct {
	base   *http.Transport
	shared http.RoundTripper

	console       *http.Transport
	consoleShared http.RoundTripper

	mu     sync.RWMutex
	byConn map[transportKey]http.RoundTripper
}

// transportKey names a transport by its connection and the authority it trusts.
// A request that read a connection before a reload may store its transport
// after it, and that one must not serve the renewed authority.
type transportKey struct {
	connID, caCert string
	console        bool
}

// NewTransportCache constructs a TransportCache. base is cloned per connection
// that declares a ca_cert and used as-is otherwise. It is a concrete
// *http.Transport because CA trust is applied by cloning it, and it is required:
// the owning binary decides the forward leg's timeouts.
func NewTransportCache(base *http.Transport) *TransportCache {
	c := &TransportCache{
		base:   base,
		shared: httpclient.NewTracingTransport(upstreamTracer, "", base),
		byConn: make(map[transportKey]http.RoundTripper),
	}
	c.AllowPrivateConsoleTargets(false)
	return c
}

// AllowPrivateConsoleTargets sets whether a connection made in the console may
// reach a private address. Call it before the first request. It may not by
// default.
func (c *TransportCache) AllowPrivateConsoleTargets(allow bool) {
	console := c.base.Clone()
	// A proxy would connect where no check runs.
	console.Proxy = nil
	console.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: consoleTarget(allow)}).DialContext
	c.console = console
	c.consoleShared = httpclient.NewTracingTransport(upstreamTracer, "", console)
}

// For returns the http.RoundTripper the proxy should use to forward to conn's
// upstream. A nil conn, or one declaring no CA, gets the shared base transport.
func (c *TransportCache) For(conn *credentials.Connection) (http.RoundTripper, error) {
	console := conn != nil && conn.Origin == declarative.OriginConsole
	switch {
	case console && conn.CACert == "":
		return c.consoleShared, nil
	case conn == nil || conn.CACert == "":
		return c.shared, nil
	}

	key := transportKey{connID: conn.ID, caCert: conn.CACert, console: console}
	c.mu.RLock()
	cached, ok := c.byConn[key]
	c.mu.RUnlock()
	if ok {
		return cached, nil
	}

	base := c.base
	if console {
		base = c.console
	}
	clone, err := buildTransport(base, conn.CACert)
	if err != nil {
		return nil, err
	}
	traced := httpclient.NewTracingTransport(upstreamTracer, "", clone)

	c.mu.Lock()
	c.byConn[key] = traced
	c.mu.Unlock()
	return traced, nil
}

// buildTransport clones a base transport with an additional trusted CA
// appended to the system pool. The caller wraps it for tracing.
func buildTransport(base *http.Transport, caCertPEM string) (*http.Transport, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM([]byte(caCertPEM)) {
		return nil, fmt.Errorf("%w: connection ca_cert contains no usable certificate", ErrTransportUnavailable)
	}

	clone := base.Clone()
	tlsConfig := clone.TLSClientConfig
	if tlsConfig == nil {
		tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	} else {
		tlsConfig = tlsConfig.Clone()
	}
	tlsConfig.RootCAs = pool
	clone.TLSClientConfig = tlsConfig

	return clone, nil
}

// Invalidate drops every cached transport. Wired into the connection
// registry's reload hook so a Connection/Secret change (including a rotated
// ca_cert) is picked up without a gateway restart, without needing to know
// which specific connection changed.
func (c *TransportCache) Invalidate() {
	c.mu.Lock()
	c.byConn = make(map[transportKey]http.RoundTripper)
	c.mu.Unlock()
}
