package integrations

import (
	"fmt"
	"net/netip"
	"slices"
)

var (
	// reservedIPv4 are never an operator's model server: "this network" and the
	// reserved range with the broadcast address.
	reservedIPv4 = prefixes("0.0.0.0/8", "240.0.0.0/4")
	// sharedIPv4 is carrier grade NAT, which mesh VPNs use as a private range.
	sharedIPv4 = netip.MustParsePrefix("100.64.0.0/10")
	// metadataAddresses are cloud metadata services outside the link-local ranges.
	metadataAddresses = []netip.Addr{
		netip.MustParseAddr("100.100.100.200"),
		netip.MustParseAddr("168.63.129.16"),
		netip.MustParseAddr("fd00:ec2::254"),
	}
)

// CheckEndpointAddress decides whether a connection to an endpoint an admin
// entered may go to addr, the resolved address. Only a public address passes,
// and with allowPrivate also a private one. Loopback, link-local, unspecified,
// multicast and metadata addresses, and every address of own, the networks of
// the calling process, never pass. An IPv6 address that carries an IPv4 one is
// judged by the IPv4 one.
func CheckEndpointAddress(addr netip.Addr, allowPrivate bool, own []netip.Prefix) error {
	refused := fmt.Errorf("%w: %s", ErrAddressRefused, addr)
	// A prefix contains no address with a zone.
	addr = addr.WithZone("")
	forms := embeddedIPv4(addr)
	if forms == nil {
		forms = []netip.Addr{addr}
	}
	if within(addr, own) {
		return refused
	}
	for _, a := range forms {
		switch {
		case !a.IsValid(), a.IsLoopback(), a.IsUnspecified(), a.IsMulticast(), a.IsLinkLocalUnicast(),
			within(a, reservedIPv4), slices.Contains(metadataAddresses, a), within(a, own):
			return refused
		case PublicAddress(a):
		case allowPrivate && (a.IsPrivate() || sharedIPv4.Contains(a)):
		default:
			return refused
		}
	}
	return nil
}
