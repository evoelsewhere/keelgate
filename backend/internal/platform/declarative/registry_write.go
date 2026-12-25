package declarative

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"sigs.k8s.io/yaml"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/claimbinding"
)

// RegistryVersion is the version field of the registry file.
const RegistryVersion = "v1"

// RegistryFile is the tenants registry file the config command writes and the
// services read: identity for sign-in, every other service through Registry.
type RegistryFile struct {
	Version string          `json:"version"`
	Tenants []RegistryEntry `json:"tenants"`
}

// RegistryEntry is one tenant of the registry file.
type RegistryEntry struct {
	ID           string       `json:"id"`
	Namespace    string       `json:"namespace"`
	DisplayName  string       `json:"displayName"`
	State        string       `json:"state"`
	OIDC         RegistryOIDC `json:"oidc"`
	APIAuthoring string       `json:"apiAuthoring"`
	Budget       *Budget      `json:"budget,omitempty"`
	TicketLimit  float64      `json:"ticketLimitUSD,omitempty"`
	Events       *Events      `json:"events,omitempty"`
	// StageLabelPrefix is spec.stageLabelPrefix of the tenant. keelgate-agents reads it.
	StageLabelPrefix string `json:"stageLabelPrefix,omitempty"`
	// ManagesPlatform marks the tenant whose admins change the settings of the install.
	ManagesPlatform bool `json:"managesPlatform,omitempty"`
	// Admins is spec.admins of the tenant. Identity reads it.
	Admins *Admins `json:"admins,omitempty"`
}

// Admins names the people who get the platform-admin role of a tenant.
type Admins struct {
	Groups   []string `json:"groups,omitempty"`
	Emails   []string `json:"emails,omitempty"`
	Subjects []string `json:"subjects,omitempty"`
}

// RegistryOIDC is the identity provider of a registry entry. The client secret
// is not part of the file.
type RegistryOIDC struct {
	IssuerURL    string   `json:"issuerURL"`
	ClientID     string   `json:"clientID"`
	Scopes       []string `json:"scopes"`
	EmailDomains []string `json:"emailDomains,omitempty"`
	// ClaimBinding is omitted for tenants that route by issuer alone.
	ClaimBinding *claimbinding.Binding `json:"claimBinding,omitempty"`
}

// MarshalRegistry renders the registry file with its tenants in id order, so an
// unchanged declaration renders the same bytes.
func MarshalRegistry(entries []RegistryEntry) ([]byte, error) {
	sorted := slices.Clone(entries)
	slices.SortFunc(sorted, func(a, b RegistryEntry) int { return cmp.Compare(a.ID, b.ID) })
	if sorted == nil {
		sorted = []RegistryEntry{}
	}
	out, err := yaml.Marshal(RegistryFile{Version: RegistryVersion, Tenants: sorted})
	if err != nil {
		return nil, fmt.Errorf("marshal tenant registry: %w", err)
	}
	return out, nil
}

// WriteFileAtomic replaces path with data unless it already holds data, so a
// reader never sees half a file. It reports whether the contents changed.
func WriteFileAtomic(path string, data []byte, mode os.FileMode) (bool, error) {
	if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
		return false, nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil { // #nosec G301 -- the services read the directory as other users
		return false, fmt.Errorf("create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".tmp-"+filepath.Base(path)+"-*")
	if err != nil {
		return false, fmt.Errorf("create temporary file for %s: %w", path, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return false, fmt.Errorf("chmod %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return false, fmt.Errorf("close %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return false, fmt.Errorf("replace %s: %w", path, err)
	}
	return true, nil
}
