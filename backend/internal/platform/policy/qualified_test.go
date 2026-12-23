package policy

import (
	"regexp"
	"testing"
)

func TestQualifiedScopePattern(t *testing.T) {
	pattern := QualifiedScopePattern("connection:gh:contents:write")
	if pattern == nil {
		t.Fatal("no pattern for a connection scope")
	}
	re := regexp.MustCompile(*pattern)
	for scope, want := range map[string]bool{
		"connection:gh:contents:payments:write":     true,
		"connection:gh:contents:web.app:write":      true,
		"connection:gh:contents:write":              false,
		"connection:gh:contents:payments:read":      false,
		"connection:gh:issues:payments:write":       false,
		"connection:gh-ent:contents:payments:write": false,
		"connection:ghe:contents:payments:write":    false,
	} {
		if got := re.MatchString(scope); got != want {
			t.Errorf("%s matches = %v, want %v", scope, got, want)
		}
	}
	for _, scope := range []string{"connection:gh:write", "inference:anthropic:claude:use"} {
		if p := QualifiedScopePattern(scope); p != nil {
			t.Errorf("%s has the pattern %q, want none", scope, *p)
		}
	}
}
