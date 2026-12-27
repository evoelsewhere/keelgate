package declarative

import (
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// RepositoryUIDPrefix starts the UID of every item that an import from a repository created or took over.
const RepositoryUIDPrefix = "repository:"

// RepositoryUIDs is what the UIDs of one import's items start with.
func RepositoryUIDs(importID string) string { return RepositoryUIDPrefix + importID + ":" }

// RepositoryUID is the UID of the item of the kind and name in the import.
func RepositoryUID(importID, kind, name string) string {
	return RepositoryUIDs(importID) + kind + "/" + name
}

// IsRepositoryUID reports whether an item with the UID belongs to an import from a repository.
func IsRepositoryUID(uid string) bool { return strings.HasPrefix(uid, RepositoryUIDPrefix) }

// SameWriter reports whether the items of both UIDs belong to the same import, or neither belongs to one. An import never
// changes or deletes what another import or `keelgate apply` owns, and `keelgate apply` nothing of an import.
func SameWriter(a, b string) bool { return ImportOf(a) == ImportOf(b) }

// ImportOf is the id of the import that owns the item, or "".
func ImportOf(uid string) string {
	rest, ok := strings.CutPrefix(uid, RepositoryUIDPrefix)
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, ":")
	return id
}

// NamesImport reports whether uids is what RepositoryUIDs returns for some import.
func NamesImport(uids string) bool {
	return uids == RepositoryUIDs(ImportOf(uids)) && ImportOf(uids) != ""
}

// ImportTerms are the terms an import applies an item under. `keelgate apply` sends none: its files are the authority.
type ImportTerms struct {
	// Ceiling are the scopes the person who approved the import held then. The item may confer no other.
	Ceiling []string `json:"ceiling"`
	// TakeOver lets the item take the place of one with its name that was built through the API. It keeps its id.
	TakeOver bool `json:"take_over,omitempty"`
	// StartDisabled creates a trigger turned off. A trigger that exists keeps its state.
	StartDisabled bool `json:"start_disabled,omitempty"`
	// Limit is what the factory of the import allows, nil for no limit.
	Limit *policy.FactoryLimit `json:"limit,omitempty"`
}

// Holding says who holds a name.
type Holding struct {
	Exists bool `json:"exists"`
	// Source is SourceAPI or SourceDeclared, and UID the resource's UID of a declared item.
	Source string `json:"source,omitempty"`
	UID    string `json:"uid,omitempty"`
}
