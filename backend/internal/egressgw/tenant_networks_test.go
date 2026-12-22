package egressgw

import (
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func addr(s string) netip.Addr { return netip.MustParseAddr(s) }

func TestTenantNetworks_TenantFor(t *testing.T) {
	n, err := NewStaticTenantNetworks(map[string]string{"acme": "10.201.0.0/24", "globex": "10.201.1.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name          string
		local, remote string
		wantTenant    string
		wantOK        bool
	}{
		{"acme source on acme's network", "10.201.0.1", "10.201.0.7", "acme", true},
		{"globex source on globex's network", "10.201.1.1", "10.201.1.9", "globex", true},
		// The connection came from acme's subnet but reached the proxy on globex's network: not a route a container has.
		{"source and listener on different tenant networks", "10.201.1.1", "10.201.0.7", "", false},
		{"source on the control network", "10.201.0.1", "172.20.0.5", "", false},
		{"listener on the control network", "172.20.0.2", "10.201.0.7", "", false},
		{"IPv4 in IPv6 form", "::ffff:10.201.0.1", "::ffff:10.201.0.7", "acme", true},
	}
	for _, tc := range tests {
		got, ok := n.TenantFor(addr(tc.local), addr(tc.remote))
		if got != tc.wantTenant || ok != tc.wantOK {
			t.Errorf("%s: TenantFor = %q, %v; want %q, %v", tc.name, got, ok, tc.wantTenant, tc.wantOK)
		}
	}
}

func TestStaticTenantNetworks_RejectsOverlapAndBadSubnets(t *testing.T) {
	if _, err := NewStaticTenantNetworks(map[string]string{"a": "10.0.0.0/16", "b": "10.0.5.0/24"}); err == nil {
		t.Error("overlapping subnets were accepted: one tenant's address could pass as another's")
	}
	if _, err := NewStaticTenantNetworks(map[string]string{"a": "not-a-subnet"}); err == nil {
		t.Error("a bad subnet was accepted")
	}
}

func writeNetworks(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTenantNetworks_LoadAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenant-networks.json")
	writeNetworks(t, path, `{"networks":[{"tenant":"acme","subnet":"10.201.0.0/24"}]}`)
	n, err := LoadTenantNetworks(path, quietLogger())
	if err != nil {
		t.Fatalf("LoadTenantNetworks: %v", err)
	}
	if tenant, ok := n.TenantFor(addr("10.201.0.1"), addr("10.201.0.2")); !ok || tenant != "acme" {
		t.Fatalf("TenantFor = %q, %v", tenant, ok)
	}

	// A new tenant network appears.
	writeNetworks(t, path, `{"networks":[{"tenant":"acme","subnet":"10.201.0.0/24"},{"tenant":"globex","subnet":"10.201.1.0/24"}]}`)
	future := time.Now().Add(time.Minute)
	if err = os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
	if err = n.reload(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if tenant, ok := n.TenantFor(addr("10.201.1.1"), addr("10.201.1.2")); !ok || tenant != "globex" {
		t.Fatalf("TenantFor after the reload = %q, %v", tenant, ok)
	}

	// A broken file keeps the table in force.
	writeNetworks(t, path, `{"networks":[{"tenant":"a","subnet":"10.0.0.0/16"},{"tenant":"b","subnet":"10.0.1.0/24"}]}`)
	if err = n.reload(); err == nil {
		t.Fatal("an overlapping file reloaded")
	}
	if _, ok := n.TenantFor(addr("10.201.1.1"), addr("10.201.1.2")); !ok {
		t.Error("a failed reload dropped the table")
	}
}

func TestLoadTenantNetworks_RejectsABadFile(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"not json":     `nope`,
		"empty tenant": `{"networks":[{"tenant":"","subnet":"10.0.0.0/24"}]}`,
		"bad subnet":   `{"networks":[{"tenant":"a","subnet":"x"}]}`,
	} {
		path := filepath.Join(dir, "f.json")
		writeNetworks(t, path, body)
		if _, err := LoadTenantNetworks(path, quietLogger()); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

// The proxy starts before keelgate-agents has written the table: it denies every
// connection, then serves the tenants once the file appears.
func TestLoadTenantNetworks_StartsEmptyWithoutTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenant-networks.json")
	n, err := LoadTenantNetworks(path, quietLogger())
	if err != nil {
		t.Fatalf("LoadTenantNetworks: %v", err)
	}
	if tenant, ok := n.TenantFor(addr("10.201.0.1"), addr("10.201.0.2")); ok {
		t.Fatalf("an empty table attributed the connection to %q", tenant)
	}
	writeNetworks(t, path, `{"networks":[{"tenant":"acme","subnet":"10.201.0.0/24"}]}`)
	if err = n.reload(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if tenant, ok := n.TenantFor(addr("10.201.0.1"), addr("10.201.0.2")); !ok || tenant != "acme" {
		t.Fatalf("TenantFor after the file appeared = %q, %v", tenant, ok)
	}
}
