package integrations

import (
	"errors"
	"net/netip"
	"testing"
)

func TestCheckEndpointAddress(t *testing.T) {
	own := prefixes("172.18.0.0/16", "203.0.114.0/24", "2001:4860:1::/64")
	const ( // whether the address passes without and with private addresses
		never = iota
		privateOnly
		always
	)
	for addr, want := range map[string]int{
		"8.8.8.8":                     always,
		"2606:4700::1111":             always,
		"::ffff:8.8.8.8":              always,
		"10.1.2.3":                    privateOnly,
		"192.168.1.10":                privateOnly,
		"172.31.0.1":                  privateOnly,
		"100.64.1.1":                  privateOnly,
		"fd12:3456::1":                privateOnly,
		"::ffff:10.0.0.1":             privateOnly,
		"64:ff9b::a00:1":              privateOnly,
		"127.0.0.1":                   never,
		"127.8.8.8":                   never,
		"::1":                         never,
		"0.0.0.0":                     never,
		"0.1.2.3":                     never,
		"::":                          never,
		"169.254.169.254":             never,
		"fe80::1":                     never,
		"fe80::1%eth0":                never,
		"224.0.0.1":                   never,
		"ff02::1":                     never,
		"255.255.255.255":             never,
		"100.100.100.200":             never,
		"168.63.129.16":               never,
		"fd00:ec2::254":               never,
		"192.0.2.1":                   never,
		"::ffff:127.0.0.1":            never,
		"::ffff:169.254.169.254":      never,
		"64:ff9b::7f00:1":             never,
		"2002:7f00:1::1":              never,
		"::127.0.0.1":                 never,
		"2001:0:4137:9e76::80ff:fffe": never,
		// The networks of the process, public or private.
		"172.18.0.5":          never,
		"::ffff:172.18.0.5":   never,
		"64:ff9b::ac12:5":     never,
		"203.0.114.9":         never,
		"2001:4860:1::5":      never,
		"2001:4860:1::5%eth0": never,
	} {
		a := netip.MustParseAddr(addr)
		for _, allowPrivate := range []bool{false, true} {
			err := CheckEndpointAddress(a, allowPrivate, own)
			pass := want == always || (want == privateOnly && allowPrivate)
			if pass != (err == nil) {
				t.Errorf("%s with allowPrivate=%v: err = %v", addr, allowPrivate, err)
			}
			if err != nil && !errors.Is(err, ErrAddressRefused) {
				t.Errorf("%s: err = %v does not wrap ErrAddressRefused", addr, err)
			}
		}
	}
	if err := CheckEndpointAddress(netip.Addr{}, true, nil); err == nil {
		t.Error("an invalid address passed")
	}
}
