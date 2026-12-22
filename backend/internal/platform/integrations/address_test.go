package integrations_test

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

func TestPublicAddress(t *testing.T) {
	public := []string{
		"140.82.112.3", "100.63.255.255", "100.128.0.1", "198.17.255.255", "198.20.0.1", "223.255.255.254",
		"2606:50c0:8000::154",
		// An IPv6 form that carries a public IPv4 address.
		"::ffff:140.82.112.3", "64:ff9b::8c52:7003", "2002:8c52:7003::1",
	}
	refused := []string{
		// Loopback, private, link-local, unspecified and multicast.
		"127.0.0.1", "127.255.255.254", "10.43.0.1", "172.16.0.9", "172.31.255.255", "192.168.1.1", "169.254.169.254",
		"0.0.0.0", "224.0.0.1", "239.255.255.250", "::", "::1", "fe80::1", "fd00::1", "ff02::1",
		// Shared, reserved and documentation ranges.
		"0.1.2.3", "100.64.0.1", "100.127.255.255", "192.0.0.1", "192.0.2.1", "192.88.99.1", "198.18.0.1", "198.19.255.255",
		"198.51.100.7", "203.0.113.7", "240.0.0.1", "255.255.255.255", "2001:db8::1", "3fff::1", "2001:2::1", "2001:20::1",
		// IPv6 outside global unicast.
		"4000::1",
		// IPv6 forms that carry a refused IPv4 address.
		"::ffff:10.0.0.1", "64:ff9b::a00:1", "2002:a00:1::1",
		// Teredo: a private client address (inverted) and a private server address.
		"2001:0:8c52:7003:0:0:f5ff:fffe", "2001:0:a00:1:0:0:73ad:8ffc",
	}
	for _, a := range public {
		if !integrations.PublicAddress(netip.MustParseAddr(a)) {
			t.Errorf("PublicAddress(%s) = false, want true", a)
		}
	}
	for _, a := range refused {
		if integrations.PublicAddress(netip.MustParseAddr(a)) {
			t.Errorf("PublicAddress(%s) = true, want false", a)
		}
	}
	if integrations.PublicAddress(netip.Addr{}) {
		t.Error("the zero address is public")
	}
	// Teredo with a public server and a public client passes.
	if !integrations.PublicAddress(netip.MustParseAddr("2001:0:8c52:7003:0:0:73ad:8ffc")) {
		t.Error("a Teredo address with public server and client addresses is refused")
	}
}

func TestCheckAddress(t *testing.T) {
	if err := integrations.CheckAddress("ghe.example.org", netip.MustParseAddr("140.82.112.3")); err != nil {
		t.Errorf("a public address = %v, want allowed", err)
	}
	for _, addr := range []string{"10.43.0.5", "::ffff:10.43.0.5", "127.0.0.1", "169.254.169.254", "fd00:ec2::254", "100.100.100.200"} {
		if err := integrations.CheckAddress("ghe.example.org", netip.MustParseAddr(addr)); !errors.Is(err, integrations.ErrAddressRefused) {
			t.Errorf("CheckAddress(%s) = %v, want ErrAddressRefused", addr, err)
		}
	}
}
