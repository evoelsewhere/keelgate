package main

import (
	"slices"
	"testing"

	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
)

// TestIdentityRoutes_UserDirectory locks that listing users needs
// identity:users:read while one profile stays authenticated-only at the route.
func TestIdentityRoutes_UserDirectory(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"/api/v1/identity/users", "identity:users:read"},
		{"/api/v1/identity/users/user-1", ""},
		{"/api/v1/identity/users/names", ""},
		{"/api/v1/identity/preferences", ""},
		{"/api/v1/identity/platform-settings", "platform:settings:read"},
	}
	for _, tc := range cases {
		got, ok := mw.ResolveRequiredScope(identityRoutes(), "GET", tc.path)
		if !ok || got != tc.want {
			t.Errorf("GET %s resolves to %q (matched %v), want %q", tc.path, got, ok, tc.want)
		}
	}
}

// TestIdentityRoutes_RevokingAnothersTokenNeedsAScope keeps the route that
// ownership does not guard behind the grants write scope.
func TestIdentityRoutes_RevokingAnothersTokenNeedsAScope(t *testing.T) {
	got, ok := mw.ResolveRequiredScope(identityRoutes(), "DELETE", "/api/v1/identity/admin/tokens/pat-1")
	if !ok || got != "platform:grants:write" {
		t.Errorf("resolves to %q (matched %v), want platform:grants:write", got, ok)
	}
}

// TestIdentityRoutes_ThemeUpload keeps uploads behind the scope that changes the theme.
func TestIdentityRoutes_ThemeUpload(t *testing.T) {
	got, ok := mw.ResolveRequiredScope(identityRoutes(), "POST", "/api/v1/identity/platform-settings/theme-assets")
	if !ok || got != "platform:settings:write" {
		t.Errorf("resolves to %q (matched %v), want platform:settings:write", got, ok)
	}
}

// TestIdentityScopes_DeclaresUsersRead locks the scope that gates the user
// directory.
func TestIdentityScopes_DeclaresUsersRead(t *testing.T) {
	scopes := identityScopes()
	names := make([]string, len(scopes))
	for i, s := range scopes {
		names[i] = s.Scope
	}
	if want := []string{"identity:users:read", "platform:settings:read", "platform:settings:write"}; !slices.Equal(names, want) {
		t.Errorf("declared scopes = %v, want %v", names, want)
	}
}
