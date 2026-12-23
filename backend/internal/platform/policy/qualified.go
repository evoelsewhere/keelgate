package policy

import (
	"regexp"
	"strings"
)

// QualifiedScopePattern returns a regular expression, valid in Go and in
// Postgres, matching the resource-qualified forms of a connection scope: for
// connection:<name>:<category>:<verb>, every
// connection:<name>:<category>:<qualifier>:<verb>. It is nil for a scope that
// has none. The vocabulary holds only the unqualified form, so removing that
// has to find these by shape
// (docs/adr/2026-07-22-connection-scope-qualifiers.md).
func QualifiedScopePattern(scope string) *string {
	parts := strings.Split(scope, ":")
	if len(parts) < 4 || parts[0] != "connection" {
		return nil
	}
	base := strings.Join(parts[:len(parts)-1], ":")
	pattern := "^" + regexp.QuoteMeta(base) + ":[^:]+:" + regexp.QuoteMeta(parts[len(parts)-1]) + "$"
	return &pattern
}
