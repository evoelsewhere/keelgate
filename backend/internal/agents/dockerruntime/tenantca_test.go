package dockerruntime

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEnsureTenantCAWritesAUsableCAOnce(t *testing.T) {
	dir := t.TempDir()
	if err := ensureTenantCA(dir, "acme"); err != nil {
		t.Fatal(err)
	}
	certPEM, err := os.ReadFile(filepath.Join(dir, "acme.ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	keyPEM, err := os.ReadFile(filepath.Join(dir, "acme.ca.key"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tls.X509KeyPair(certPEM, keyPEM); err != nil {
		t.Fatalf("certificate and key are not a pair: %v", err)
	}
	block, _ := pem.Decode(certPEM)
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if !cert.IsCA || cert.KeyUsage&x509.KeyUsageCertSign == 0 || time.Until(cert.NotAfter) < 9*365*24*time.Hour {
		t.Errorf("CA = IsCA %v usage %v until %v", cert.IsCA, cert.KeyUsage, cert.NotAfter)
	}
	if info, statErr := os.Stat(filepath.Join(dir, "acme.ca.key")); statErr == nil && info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("key mode = %v, want owner only", info.Mode())
	}

	// A second call leaves the pair alone, and another tenant gets its own.
	if err = ensureTenantCA(dir, "acme"); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(filepath.Join(dir, "acme.ca.crt"))
	if string(again) != string(certPEM) {
		t.Error("an existing CA was replaced")
	}
	if err = ensureTenantCA(dir, "beta"); err != nil {
		t.Fatal(err)
	}
	other, _ := os.ReadFile(filepath.Join(dir, "beta.ca.crt"))
	if string(other) == string(certPEM) {
		t.Error("two tenants share a CA")
	}
}

func TestEnsureTenantCARefusesATenantThatCannotNameAFile(t *testing.T) {
	dir := t.TempDir()
	for _, id := range []string{"", "..", "a/b", `a\b`[:1] + "/../x"} {
		if err := ensureTenantCA(dir, id); !errors.Is(err, ErrBadTenantID) {
			t.Errorf("ensureTenantCA(%q) = %v, want ErrBadTenantID", id, err)
		}
	}
	if err := ensureTenantCA("", "acme"); err != nil {
		t.Errorf("no directory configured: %v", err)
	}
}

func TestTenantNetworkCreatesTheTenantsCA(t *testing.T) {
	dir := t.TempDir()
	d, _, _ := newTestDriver(t, func(c *Config) { c.TenantCADir = dir })
	if _, err := d.tenantNetwork(context.Background(), "acme"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"acme.ca.crt", "acme.ca.key"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}
