package httpclient

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"

	"go.opentelemetry.io/otel"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// EndpointGuard checks the connections to an endpoint an admin entered, such
// as a model provider made in the console. The check runs on the address the
// socket connects to, so a name that resolves to an internal address, also on
// a later lookup, is refused there.
type EndpointGuard struct {
	// AllowPrivate allows private addresses, for a model server on the
	// operator's network.
	AllowPrivate bool
	// Subnets lists the networks of this process, which are refused. Nil reads
	// the network interfaces.
	Subnets func() ([]netip.Prefix, error)
	// Check replaces the address rule. Nil applies
	// integrations.CheckEndpointAddress. Tests set it to reach a local server.
	Check func(netip.Addr) error
}

// Transport returns the transport of the guarded connections. It uses no
// proxy, which would connect where no check runs.
func (g *EndpointGuard) Transport() *http.Transport {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second, Control: g.control}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
		},
		ForceAttemptHTTP2:   true,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
}

// CheckRedirect follows a redirect only to the host and scheme of the first
// request.
func (g *EndpointGuard) CheckRedirect(req *http.Request, via []*http.Request) error {
	return checkDeclaredRedirect(req, via)
}

func (g *EndpointGuard) control(_, address string, _ syscall.RawConn) error {
	resolved, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: %s", integrations.ErrAddressRefused, address)
	}
	if g.Check != nil {
		return g.Check(resolved.Addr())
	}
	subnets := g.Subnets
	if subnets == nil {
		subnets = interfaceSubnets
	}
	own, err := subnets()
	if err != nil {
		// Without the list, an address of the platform cannot be told apart.
		return fmt.Errorf("%w: read the network interfaces: %w", integrations.ErrAddressRefused, err)
	}
	return integrations.CheckEndpointAddress(resolved.Addr(), g.AllowPrivate, own)
}

// interfaceSubnets lists the subnet of every address of every interface.
func interfaceSubnets() ([]netip.Prefix, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	out := make([]netip.Prefix, 0, len(addrs))
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if !ok {
			continue
		}
		ip = ip.Unmap()
		ones, bits := n.Mask.Size()
		if bits == 128 && ip.Is4() {
			ones -= 96
		}
		p, err := ip.Prefix(ones)
		if err != nil {
			return nil, fmt.Errorf("subnet of %s: %w", a, err)
		}
		out = append(out, p)
	}
	return out, nil
}

// NewWithTransport constructs a Base whose calls go through transport and
// follow redirects as checkRedirect says; nil keeps the default.
func NewWithTransport(tracerName string, logger logging.Logger, timeout time.Duration, transport http.RoundTripper, checkRedirect func(*http.Request, []*http.Request) error) *Base {
	return &Base{
		httpClient: &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: checkRedirect},
		logger:     logger,
		tracer:     otel.Tracer(tracerName),
	}
}
