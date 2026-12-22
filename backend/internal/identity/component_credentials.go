package identity

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// componentCredentialPollInterval is how often the verifier file is checked for a rotation.
const componentCredentialPollInterval = 15 * time.Second

// componentName bounds the names a component credential may carry; the name becomes
// the principal's display name and the system:<component> identity.
var componentName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// ComponentCredentials verifies the credential each control-plane component
// presents to receive its SYSTEM token (docs/adr/2026-12-15-docker-runtime.md,
// Decision 3). The file holds the SHA-256 digest of each component's secret,
// so reading it reveals no credential:
//
//	{"components": {"egress-gateway": "<hex sha256 of the secret>", ...}}
//
// The setup step generates a random secret file per component, mounted into
// that component as a Compose secret, and writes this file for the identity
// service. Rotation replaces both files; the verifier picks the new digests up
// within a poll interval.
type ComponentCredentials struct {
	path   string
	logger logging.Logger

	mu      sync.RWMutex
	digests map[string][sha256.Size]byte
	modTime time.Time
}

type componentCredentialFile struct {
	Components map[string]string `json:"components"`
}

// HashComponentCredential returns the digest a component's secret is recorded
// under in the verifier file.
func HashComponentCredential(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// LoadComponentCredentials reads the verifier file at path. An empty path is
// an error: without a verifier no component can authenticate, so the identity
// service refuses to start without one.
func LoadComponentCredentials(path string, logger logging.Logger) (*ComponentCredentials, error) {
	c := &ComponentCredentials{path: path, logger: logger}
	if err := c.reload(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *ComponentCredentials) reload() error {
	if c.path == "" {
		return fmt.Errorf("component credentials file not configured")
	}
	info, err := os.Stat(c.path)
	if err != nil {
		return fmt.Errorf("stat component credentials: %w", err)
	}
	raw, err := os.ReadFile(c.path)
	if err != nil {
		return fmt.Errorf("read component credentials: %w", err)
	}
	var parsed componentCredentialFile
	if err = json.Unmarshal(raw, &parsed); err != nil {
		return fmt.Errorf("parse component credentials: %w", err)
	}
	digests := make(map[string][sha256.Size]byte, len(parsed.Components))
	for name, digest := range parsed.Components {
		if !componentName.MatchString(name) {
			return fmt.Errorf("component credentials: invalid component name %q", name)
		}
		decoded, decodeErr := hex.DecodeString(digest)
		if decodeErr != nil || len(decoded) != sha256.Size {
			return fmt.Errorf("component credentials: the digest of %q is not a hex SHA-256", name)
		}
		digests[name] = [sha256.Size]byte(decoded)
	}
	c.mu.Lock()
	c.digests, c.modTime = digests, info.ModTime()
	c.mu.Unlock()
	return nil
}

// Verify reports whether credential is the secret of component. An unknown
// component is compared against a zero digest, so the time taken does not tell
// a caller which names exist.
func (c *ComponentCredentials) Verify(component, credential string) bool {
	c.mu.RLock()
	want, known := c.digests[component]
	c.mu.RUnlock()
	got := sha256.Sum256([]byte(credential))
	match := subtle.ConstantTimeCompare(got[:], want[:]) == 1
	return known && match && credential != ""
}

// Watch reloads the file when it changes, until ctx is canceled. A failed
// reload keeps the digests already loaded and logs the reason.
func (c *ComponentCredentials) Watch(ctx context.Context) {
	ticker := time.NewTicker(componentCredentialPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			info, err := os.Stat(c.path)
			if err != nil {
				c.logger.Warn(ctx, "component credentials file unreadable, keeping the loaded digests",
					logging.Field{Key: "error", Value: err.Error()})
				continue
			}
			c.mu.RLock()
			unchanged := info.ModTime().Equal(c.modTime)
			c.mu.RUnlock()
			if unchanged {
				continue
			}
			if err = c.reload(); err != nil {
				c.logger.Warn(ctx, "component credentials reload failed, keeping the loaded digests",
					logging.Field{Key: "error", Value: err.Error()})
				continue
			}
			c.logger.Info(ctx, "component credentials reloaded")
		}
	}
}
