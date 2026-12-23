// Package marketplace is the contract between `keelgate apply` and
// skills-service for SkillMarketplaces. `keelgate apply` writes every served
// Marketplace to FileName and each GitHub App private key to its own file,
// named by SecretKey. skills-service reads both.
//
// See docs/adr/2026-08-17-agent-skills.md.
package marketplace

// FileName is the registry file skills-service reads.
const FileName = "marketplaces.json"

// ReservedSlug reports whether a Marketplace or source cannot have this slug:
// the console has a page of its own at /skills/{slug}, which would hide it.
func ReservedSlug(slug string) bool {
	switch slug {
	case "bundles", "drafts", "sources":
		return true
	}
	return false
}

// File is the content of FileName. Tenants are in ID order.
type File struct {
	Tenants []Tenant `json:"tenants"`
}

// Tenant is one tenant's Marketplaces, oldest first. ID is the KeelgateTenant name.
type Tenant struct {
	ID           string        `json:"id"`
	Marketplaces []Marketplace `json:"marketplaces"`
}

// Marketplace is one SkillMarketplace as skills-service needs it.
type Marketplace struct {
	// Slug is the SkillMarketplace metadata.name.
	Slug string `json:"slug"`
	// Origin is "internal" or "external".
	Origin string `json:"origin"`
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	// Ref is a branch or commit SHA. Empty means the default branch.
	Ref            string `json:"ref,omitempty"`
	AppID          string `json:"appID"`
	InstallationID int64  `json:"installationID"`
	// PrivateKeySecretKey is the file name of the App private key.
	PrivateKeySecretKey string `json:"privateKeySecretKey"`
}

// SecretKey is the file name of a Marketplace's private key. Namespaces hold no
// dots, so the first dot separates the two parts.
func SecretKey(namespace, name string) string {
	return namespace + "." + name
}
