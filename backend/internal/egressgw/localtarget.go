package egressgw

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"syscall"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// ErrLocalTarget is returned when an egress destination that a sandbox chose is
// a loopback, unspecified or link-local address, or inside a subnet of one of
// the proxy's own interfaces. Without this check a sandbox could reach the
// gateway's loopback services, the metadata endpoint, or, with the gateway's
// place on them, the platform's and the other tenants' networks.
var ErrLocalTarget = errors.New("egress target is a local address or on a network of the proxy")

// RefuseLocalTarget is a net.Dialer Control function for a target that a client
// names: a tunnel or an intercepted request. The proxy's own calls to platform
// services do not use it. It runs after DNS resolution, so it judges the address
// that would be dialed, localhost and an empty host included.
func RefuseLocalTarget(_, address string, _ syscall.RawConn) error {
	return targetGuard{subnets: interfaceSubnets}.check(address)
}

// consoleTarget is the Control function for the host of a connection made in
// the console: a private address also needs the operator's setting.
func consoleTarget(allowPrivate bool) func(string, string, syscall.RawConn) error {
	return func(network, address string, c syscall.RawConn) error {
		if err := RefuseLocalTarget(network, address, c); err != nil {
			return err
		}
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return fmt.Errorf("%w: unparseable address %q", ErrLocalTarget, address)
		}
		// RefuseLocalTarget has refused the proxy's own networks.
		if err := integrations.CheckEndpointAddress(ap.Addr(), allowPrivate, nil); err != nil {
			return fmt.Errorf("%w: %w", ErrLocalTarget, err)
		}
		return nil
	}
}

// targetGuard refuses local addresses and those inside subnets.
type targetGuard struct {
	subnets func() ([]netip.Prefix, error)
}

// check reports whether address, an IP address and a port, may be dialed. The
// subnets are read on every call, so that a network the proxy is attached to
// later is refused at once. When they cannot be read, nothing is dialed.
func (g targetGuard) check(address string) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: unparseable address %q", ErrLocalTarget, address)
	}
	addr := ap.Addr().Unmap().WithZone("")
	if isLocalAddr(addr) {
		return fmt.Errorf("%w: %s", ErrLocalTarget, address)
	}
	subnets, err := g.subnets()
	if err != nil {
		return fmt.Errorf("%w: read the proxy's networks: %w", ErrLocalTarget, err)
	}
	for _, subnet := range subnets {
		if subnet.Contains(addr) {
			return fmt.Errorf("%w: %s is in %s", ErrLocalTarget, address, subnet)
		}
	}
	return nil
}

// interfaceSubnets are the subnets of this host's interfaces.
func interfaceSubnets() ([]netip.Prefix, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, fmt.Errorf("interface addresses: %w", err)
	}
	subnets := make([]netip.Prefix, 0, len(addrs))
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		addr, ok := netip.AddrFromSlice(ipNet.IP)
		if !ok {
			continue
		}
		ones, bits := ipNet.Mask.Size()
		if addr.Is4In6() && bits == 128 {
			ones -= 96
		}
		subnets = append(subnets, netip.PrefixFrom(addr.Unmap(), ones).Masked())
	}
	return subnets, nil
}

func isLocalAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsUnspecified() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsInterfaceLocalMulticast()
}
