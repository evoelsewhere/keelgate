package dockerruntime

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

// tenantCAValidity is how long a tenant's issuing CA lasts. The proxy mints short-lived leaves under it.
const tenantCAValidity = 10 * 365 * 24 * time.Hour

// ErrBadTenantID refuses a tenant ID that cannot name a file.
var ErrBadTenantID = errors.New("tenant ID cannot name a CA file")

// ensureTenantCA creates the tenant's issuing CA in dir when it does not exist: `<tenant>.ca.key` and `<tenant>.ca.crt`,
// the layout the enforcement proxy reads (internal/egressgw/cabundle). The proxy terminates the tenant's TLS with it, and
// a sandbox trusts only the certificate. The key is written first and the certificate last, so a CA the proxy finds
// complete is complete. An existing pair is never replaced.
func ensureTenantCA(dir, tenantID string) error {
	if dir == "" {
		return nil
	}
	if tenantID == "" || filepath.Base(tenantID) != tenantID || tenantID == "." || tenantID == ".." {
		return fmt.Errorf("%w: %q", ErrBadTenantID, tenantID)
	}
	certPath, keyPath := filepath.Join(dir, tenantID+".ca.crt"), filepath.Join(dir, tenantID+".ca.key")
	if fileExists(certPath) && fileExists(keyPath) {
		return nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate tenant CA key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return fmt.Errorf("tenant CA serial: %w", err)
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: tenantID + " egress CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(tenantCAValidity),
		IsCA: true, BasicConstraintsValid: true, MaxPathLen: 0, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return fmt.Errorf("create tenant CA certificate: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return fmt.Errorf("encode tenant CA key: %w", err)
	}
	if err = writeFileAtomicMode(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return fmt.Errorf("write tenant CA key: %w", err)
	}
	if err = writeFileAtomicMode(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return fmt.Errorf("write tenant CA certificate: %w", err)
	}
	return nil
}

// removeTenantCA deletes the tenant's CA pair, certificate first so the proxy never finds a certificate without its key.
func removeTenantCA(dir, tenantID string) error {
	if dir == "" {
		return nil
	}
	if tenantID == "" || filepath.Base(tenantID) != tenantID || tenantID == "." || tenantID == ".." {
		return fmt.Errorf("%w: %q", ErrBadTenantID, tenantID)
	}
	for _, name := range []string{tenantID + ".ca.crt", tenantID + ".ca.key"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove tenant CA: %w", err)
		}
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
