package declarative

import (
	"encoding/json"
	"strings"
)

// ConsoleUIDPrefix starts the UID of every item that was created in the console.
const ConsoleUIDPrefix = "console:"

// ConsoleUID is the UID of the console resource with the id.
func ConsoleUID(id string) string { return ConsoleUIDPrefix + id }

// IsConsoleUID reports whether an item with the UID was created in the console.
func IsConsoleUID(uid string) bool { return strings.HasPrefix(uid, ConsoleUIDPrefix) }

// ConsoleResource is one resource created in the console, as keelgate-agents hands it to config-sync.
type ConsoleResource struct {
	ID       string          `json:"id"`
	TenantID string          `json:"tenant_id"`
	Kind     string          `json:"kind"`
	Name     string          `json:"name"`
	Version  int64           `json:"version"`
	Spec     json.RawMessage `json:"spec"`
	// SealedCredentials maps a field to its value, sealed for secretbox.ConsoleCredentialPlace.
	SealedCredentials map[string]string `json:"sealed_credentials"`
}

// ConsoleResources is the answer of GET /internal/console-resources.
type ConsoleResources struct {
	Version string `json:"version"`
	// Unchanged is set when the caller's version is still current. Resources is then empty.
	Unchanged bool              `json:"unchanged"`
	Resources []ConsoleResource `json:"resources"`
}
