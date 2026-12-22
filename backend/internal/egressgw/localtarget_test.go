package egressgw

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/credentials/adapters/passthrough"
	"github.com/evoelsewhere/keelgate/backend/internal/egressgw/tlsca/testtlsca"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func TestRefuseLocalTarget(t *testing.T) {
	cases := []struct {
		address string
		refused bool
	}{
		{"127.0.0.1:6443", true},
		{"127.10.0.1:80", true},
		{"[::1]:443", true},
		{"[::ffff:127.0.0.1]:443", true},
		{"0.0.0.0:8080", true},
		{"[::]:8080", true},
		{"169.254.169.254:80", true},
		{"[fe80::1]:443", true},
		{"not-an-address", true},
		{"10.42.0.20:443", false},
		{"172.21.0.3:6443", false},
		{"140.82.112.3:443", false},
	}
	for _, c := range cases {
		t.Run(c.address, func(t *testing.T) {
			err := guardOf().check(c.address)
			if got := errors.Is(err, ErrLocalTarget); got != c.refused {
				t.Errorf("RefuseLocalTarget(%q) refused = %v, want %v (err %v)", c.address, got, c.refused, err)
			}
		})
	}
}

// guardOf is a guard over the given subnets in place of this machine's.
func guardOf(subnets ...string) targetGuard {
	return targetGuard{subnets: func() ([]netip.Prefix, error) {
		var out []netip.Prefix
		for _, s := range subnets {
			out = append(out, netip.MustParsePrefix(s))
		}
		return out, nil
	}}
}

func TestTargetGuard_RefusesItsSubnetsAndAllowsOtherPrivateAddresses(t *testing.T) {
	subnets := []string{"172.21.0.0/16", "fd00:21::/64"}
	for address, refused := range map[string]bool{
		"172.21.0.3:5432":          true,
		"[::ffff:172.21.0.3]:5432": true,
		"[fd00:21::5]:5432":        true,
		"172.22.0.3:443":           false,
		"10.20.30.40:443":          false,
		"192.168.10.5:443":         false,
		"[fd00:22::5]:443":         false,
		"140.82.112.3:443":         false,
	} {
		if got := errors.Is(guardOf(subnets...).check(address), ErrLocalTarget); got != refused {
			t.Errorf("check(%q) refused = %v, want %v", address, got, refused)
		}
	}
}

// A network the proxy is attached to after it started, such as a new tenant's,
// is refused by the next dial.
func TestTargetGuard_ReadsTheSubnetsOnEveryDial(t *testing.T) {
	var attached []netip.Prefix
	guard := targetGuard{subnets: func() ([]netip.Prefix, error) { return attached, nil }}
	if err := guard.check("172.30.0.4:443"); err != nil {
		t.Fatalf("before the network is attached: %v", err)
	}
	attached = []netip.Prefix{netip.MustParsePrefix("172.30.0.0/16")}
	if err := guard.check("172.30.0.4:443"); !errors.Is(err, ErrLocalTarget) {
		t.Errorf("after the network is attached: %v, want ErrLocalTarget", err)
	}
}

func TestTargetGuard_RefusesWhenTheInterfacesCannotBeRead(t *testing.T) {
	guard := targetGuard{subnets: func() ([]netip.Prefix, error) { return nil, errors.New("netlink: denied") }}
	if err := guard.check("140.82.112.3:443"); !errors.Is(err, ErrLocalTarget) {
		t.Errorf("check = %v, want ErrLocalTarget", err)
	}
}

func TestInterfaceSubnets_HoldTheOwnAddress(t *testing.T) {
	own := netip.MustParseAddr(ownAddress(t))
	subnets, err := interfaceSubnets()
	if err != nil {
		t.Fatalf("interfaceSubnets: %v", err)
	}
	if !slices.ContainsFunc(subnets, func(p netip.Prefix) bool { return p.Contains(own) }) {
		t.Errorf("no subnet of %v holds %s", subnets, own)
	}
}

// acceptCounter listens on loopback and counts accepted connections, so a test
// can prove a refused dial never reached the socket.
func acceptCounter(t *testing.T) (port string, accepted *int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var n int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			atomic.AddInt32(&n, 1)
			_ = c.Close()
		}
	}()
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	return port, &n
}

// An empty host and localhost both resolve to the gateway itself, so the dial
// guard refuses them after resolution, before any connection is made.
func TestRefuseLocalTarget_ResolvedHosts(t *testing.T) {
	port, accepted := acceptCounter(t)
	dialer := &net.Dialer{Timeout: time.Second, Control: RefuseLocalTarget}
	for _, host := range []string{"", "localhost", "127.0.0.1"} {
		conn, err := dialer.DialContext(context.Background(), "tcp", net.JoinHostPort(host, port))
		if err == nil {
			_ = conn.Close()
		}
		if !errors.Is(err, ErrLocalTarget) {
			t.Errorf("dial %q: err = %v, want ErrLocalTarget", host, err)
		}
	}
	if n := atomic.LoadInt32(accepted); n != 0 {
		t.Errorf("listener accepted %d connections, want 0", n)
	}
}

// The relay path refuses a CONNECT to a local target and never dials it. An
// empty host fails authority parsing (400); localhost and loopback fail the
// dial guard (403).
func TestConnect_RelayRefusesLocalTarget(t *testing.T) {
	port, accepted := acceptCounter(t)
	logger := logging.NewLoggerWithOutput(io.Discard)
	ca, _, err := testtlsca.NewCA("acme")
	if err != nil {
		t.Fatalf("NewCA: %v", err)
	}
	claims := claimsFor("acme", "agent:acme/coder", "run-1")
	connect := NewConnectHandler(&fixedCABundle{tenant: "acme", ca: ca},
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
		&memConnRepo{items: map[string]*credentials.Connection{}}, logger)
	gw := httptest.NewServer(authInjector(claims, connect))
	defer gw.Close()

	for host, status := range map[string]string{"": " 400 ", "localhost": " 403 ", "127.0.0.1": " 403 "} {
		target := net.JoinHostPort(host, port)
		conn, err := net.Dial("tcp", gw.Listener.Addr().String())
		if err != nil {
			t.Fatalf("dial gateway: %v", err)
		}
		_, _ = fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
		buf := make([]byte, 64)
		n, _ := conn.Read(buf)
		_ = conn.Close()
		if !strings.Contains(string(buf[:n]), status) {
			t.Errorf("CONNECT %q: response %q, want%s", target, buf[:n], status)
		}
	}
	if n := atomic.LoadInt32(accepted); n != 0 {
		t.Errorf("listener accepted %d connections, want 0", n)
	}
}

// The intercept path's forward leg answers 403 when the guarded transport
// refuses a local target, and the upstream is never reached.
func TestConnect_InterceptRefusesLocalTarget(t *testing.T) {
	var hit int32
	upstream := recordingTLSUpstream(&hit)
	defer upstream.Close()

	logger := logging.NewLoggerWithOutput(io.Discard)
	ca, _, err := testtlsca.NewCA("acme")
	if err != nil {
		t.Fatalf("NewCA: %v", err)
	}
	broker := NewBroker(&stubEvaluator{allow: true}, &memConnRepo{items: map[string]*credentials.Connection{}},
		NewAdapterRegistry(), passthrough.New(), logger)
	forward := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext:     (&net.Dialer{Timeout: time.Second, Control: RefuseLocalTarget}).DialContext,
	}
	claims := claimsFor("acme", "agent:acme/coder", "run-1")
	inner := authInjector(claims, NewProxyHandler(broker, forward, testBrand, nil, logger))
	connect := NewConnectHandler(&fixedCABundle{tenant: "acme", ca: ca}, inner, interceptAllConns{}, logger)
	gw := httptest.NewServer(authInjector(claims, connect))
	defer gw.Close()

	authority := strings.TrimPrefix(upstream.URL, "https://")
	host, _, _ := net.SplitHostPort(authority)
	status, err := rawProxyCONNECT(t, gw.Listener.Addr().String(), authority, host, authority, "/")
	if err != nil {
		t.Fatalf("CONNECT round-trip: %v", err)
	}
	if status != http.StatusForbidden {
		t.Errorf("inner status = %d, want 403", status)
	}
	if atomic.LoadInt32(&hit) != 0 {
		t.Error("local upstream was reached")
	}
}

func TestParseConnectAuthority(t *testing.T) {
	cases := []struct {
		target     string
		host, port string
		ok         bool
	}{
		{"cluster-1:6443", "cluster-1", "6443", true},
		{"api.github.com:443", "api.github.com", "443", true},
		{"172.21.0.3:6443", "172.21.0.3", "6443", true},
		{"[2001:db8::1]:443", "", "", false},
		{"github.com:x@evil.com:6443", "", "", false},
		{"github.com@evil.com:443", "", "", false},
		{"github.com", "", "", false},
		{":443", "", "", false},
		{"github.com:0", "", "", false},
		{"github.com:65536", "", "", false},
		{"github.com:0443", "", "", false},
		{"-bad.example.com:443", "", "", false},
		{"bad_name.example.com:443", "", "", false},
	}
	for _, c := range cases {
		t.Run(c.target, func(t *testing.T) {
			req, err := http.ReadRequest(bufio.NewReader(strings.NewReader(
				"CONNECT " + c.target + " HTTP/1.1\r\nHost: " + c.target + "\r\n\r\n")))
			if err != nil {
				if c.ok {
					t.Fatalf("read request: %v", err)
				}
				return
			}
			host, port, ok := parseConnectAuthority(req)
			if ok != c.ok || host != c.host || port != c.port {
				t.Errorf("parseConnectAuthority(%q) = %q, %q, %v; want %q, %q, %v", c.target, host, port, ok, c.host, c.port, c.ok)
			}
		})
	}
}

// ownAddress is a non-loopback IPv4 address of this machine. A service that
// listens on it stands for one on a platform network the proxy is attached to.
func ownAddress(t *testing.T) string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatalf("interface addresses: %v", err)
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			return n.IP.String()
		}
	}
	t.Skip("this machine has no non-loopback IPv4 address")
	return ""
}

// ownListener listens on an own address and counts the connections it accepts.
func ownListener(t *testing.T) (ln net.Listener, accepted *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", net.JoinHostPort(ownAddress(t), "0"))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	accepted = new(atomic.Int32)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = conn.Close()
		}
	}()
	return ln, accepted
}

// connectStatus sends a CONNECT for target through a gateway with no registered
// connection, so that it is relayed.
func connectStatus(t *testing.T, target string) int {
	t.Helper()
	logger := logging.NewLoggerWithOutput(io.Discard)
	handler := NewConnectHandler(&fixedCABundle{tenant: "acme"}, http.NotFoundHandler(),
		&memConnRepo{items: map[string]*credentials.Connection{}}, logger)
	gw := httptest.NewServer(authInjector(claimsFor("acme", "agent:acme/coder", "run-1"), handler))
	t.Cleanup(gw.Close)

	conn, err := net.Dial("tcp", gw.Listener.Addr().String())
	if err != nil {
		t.Fatalf("dial gateway: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target); err != nil {
		t.Fatalf("write CONNECT: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatalf("read CONNECT response: %v", err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestConnect_RelayRefusesAnOwnNetwork(t *testing.T) {
	ln, accepted := ownListener(t)
	_, port, _ := net.SplitHostPort(ln.Addr().String())

	targets := map[string]string{"an address": ln.Addr().String()}
	// The host name of this machine stands for a name that resolves there.
	if name, err := os.Hostname(); err == nil {
		ips, err := net.DefaultResolver.LookupNetIP(context.Background(), "ip4", name)
		if err == nil && len(ips) > 0 && ips[0].Unmap().String() == ownAddress(t) {
			targets["a host name"] = net.JoinHostPort(name, port)
		}
	}
	for what, target := range targets {
		if status := connectStatus(t, target); status != http.StatusForbidden {
			t.Errorf("CONNECT to %s %s = %d, want 403", what, target, status)
		}
	}
	if n := accepted.Load(); n != 0 {
		t.Errorf("the service on the own network got %d connections", n)
	}
}

func TestConnect_InterceptRefusesAnOwnNetwork(t *testing.T) {
	var hit int32
	upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		atomic.StoreInt32(&hit, 1)
	}))
	ln, err := net.Listen("tcp", net.JoinHostPort(ownAddress(t), "0"))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	_ = upstream.Listener.Close()
	upstream.Listener = ln
	upstream.StartTLS()
	defer upstream.Close()

	logger := logging.NewLoggerWithOutput(io.Discard)
	ca, _, err := testtlsca.NewCA("acme")
	if err != nil {
		t.Fatalf("NewCA: %v", err)
	}
	broker := NewBroker(&stubEvaluator{allow: true}, &memConnRepo{items: map[string]*credentials.Connection{}},
		NewAdapterRegistry(), passthrough.New(), logger)
	forward := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext:     (&net.Dialer{Timeout: time.Second, Control: RefuseLocalTarget}).DialContext,
	}
	claims := claimsFor("acme", "agent:acme/coder", "run-1")
	inner := authInjector(claims, NewProxyHandler(broker, forward, testBrand, nil, logger))
	gw := httptest.NewServer(authInjector(claims,
		NewConnectHandler(&fixedCABundle{tenant: "acme", ca: ca}, inner, interceptAllConns{}, logger)))
	defer gw.Close()

	authority := ln.Addr().String()
	status, err := rawProxyCONNECT(t, gw.Listener.Addr().String(), authority, ownAddress(t), authority, "/")
	if err != nil {
		t.Fatalf("CONNECT round-trip: %v", err)
	}
	if status != http.StatusForbidden || atomic.LoadInt32(&hit) != 0 {
		t.Errorf("inner status = %d, upstream reached = %v; want 403 and no call", status, hit != 0)
	}
}
