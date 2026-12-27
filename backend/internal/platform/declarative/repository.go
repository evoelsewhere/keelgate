package declarative

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

// StateOf is the Exported.State of an item with the spec.
func StateOf(name string, spec json.RawMessage) string {
	sum := sha256.Sum256(append([]byte(name+"\x00"), spec...))
	return hex.EncodeToString(sum[:])
}

// ImportTerms are the terms an import applies an item under. `keelgate apply` sends none: its files are the authority.
type ImportTerms struct {
	// Ceiling are the scopes the person who approved the import held then. The item may confer no other.
	Ceiling []string `json:"ceiling"`
	// TakeOver is the item built through the API whose place this one may take, nil for none. It keeps its id.
	TakeOver *TakeOver `json:"take_over,omitempty"`
	// StartDisabled creates a trigger turned off. A trigger that exists keeps its state.
	StartDisabled bool `json:"start_disabled,omitempty"`
	// Limit is what the factory of the import allows, nil for no limit.
	Limit *policy.FactoryLimit `json:"limit,omitempty"`
}

// TakeOver names the one item that a person agreed to have replaced. Another one that has its name by now stays.
type TakeOver struct {
	// ID is empty when several items had the name, so that nobody knows which one was meant.
	ID string `json:"id"`
	// State is the Exported.State of an item that was written into a repository. It is then taken over only while it is in the
	// factory of the import and unchanged. Without one its state does not matter.
	State string `json:"state,omitempty"`
}

// TakeOverRefused says for people why an item built through the API keeps its place.
type TakeOverRefused string

func (r TakeOverRefused) Error() string { return string(r) }

// Reasons to leave an item where it is.
const (
	TakeOverGone    TakeOverRefused = "This was deleted or renamed here after the pull request was opened, so it was not made again. A sync that you start creates it."
	TakeOverChanged TakeOverRefused = "This was changed here after the pull request was opened, so it stays as it is. Replace it to take what the repository says."
	TakeOverMoved   TakeOverRefused = "This was moved to another factory after the pull request was opened, so it stays there."
	TakeOverOther   TakeOverRefused = "Another item has this name by now, so it stays as it is."
	TakeOverTwins   TakeOverRefused = "More than one item has this name, so none was replaced. Rename the others first."
	TakeOverForeign TakeOverRefused = "An item outside this factory has this name, and the person who approved the import may not change it there."
)

// Refused is the result of an item that may not take the place of another one.
func (r TakeOverRefused) Refused() Result {
	if r == TakeOverGone {
		return Result{Outcome: OutcomeInvalid, Message: r.Error()}
	}
	return Result{Outcome: OutcomeNameConflict, Message: r.Error()}
}

// Holding says who holds a name.
type Holding struct {
	Exists bool `json:"exists"`
	// ID is that of the item, "" when several built through the API have the name.
	ID string `json:"id,omitempty"`
	// Source is SourceAPI or SourceDeclared, and UID the resource's UID of a declared item.
	Source string `json:"source,omitempty"`
	UID    string `json:"uid,omitempty"`
}
