package connections

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// TestActionNames locks the grantable action vocabulary. These names are
// published to the policy service and offered in the connector picker, so a
// change here must be a conscious vocabulary change, not an accident.
func TestActionNames(t *testing.T) {
	cases := map[string][]string{
		// Categories of GitHub App permissions since
		// docs/adr/2026-11-15-github-connector-route-coverage.md.
		AdapterGitHubApp: {
			"metadata:read",
			"contents:read", "contents:write",
			"workflows:write",
			"issues:read", "issues:write",
			"pulls:read", "pulls:write",
			"ci:read", "ci:write",
			"deployments:read", "deployments:write",
			"security:read", "security:write",
			"secrets:read", "secrets:write",
			"admin:read", "admin:write",
			"members:read", "members:write",
			"org_projects:read", "org_projects:write",
		},
		AdapterAPIKey:     {"read", "write"},
		"unknown_adapter": {},
	}
	for adapter, want := range cases {
		got := ActionNames(adapter)
		if !slices.Equal(got, want) {
			t.Errorf("ActionNames(%q) = %v, want %v", adapter, got, want)
		}
	}
}

// TestActions_NonNil guards the JSON contract: an unknown adapter yields an
// empty, non-nil slice so it serializes as [] rather than null.
func TestActions_NonNil(t *testing.T) {
	if got := Actions("unknown_adapter"); got == nil {
		t.Fatal("Actions(unknown) returned nil; want non-nil empty slice")
	}
	if got := ActionNames("unknown_adapter"); got == nil {
		t.Fatal("ActionNames(unknown) returned nil; want non-nil empty slice")
	}
}

// TestEgressHosts_GitHub locks the host family a GitHub connector auto-allows.
func TestEgressHosts_GitHub(t *testing.T) {
	saas := []string{"github.com", "api.github.com", "uploads.github.com", "codeload.github.com", "*.githubusercontent.com"}

	if got := EgressHosts(AdapterGitHubApp, "github.com"); !slices.Equal(got, saas) {
		t.Errorf("EgressHosts(github_app, github.com) = %v, want %v", got, saas)
	}
	// An empty base host defaults to the SaaS family.
	if got := EgressHosts(AdapterGitHubApp, ""); !slices.Equal(got, saas) {
		t.Errorf("EgressHosts(github_app, \"\") = %v, want %v", got, saas)
	}
	// GitHub Enterprise: the appliance serves git + API + uploads on one host.
	if got := EgressHosts(AdapterGitHubApp, "github.acme.com"); !slices.Equal(got, []string{"github.acme.com"}) {
		t.Errorf("EgressHosts(github_app, github.acme.com) = %v, want [github.acme.com]", got)
	}
}

// TestEgressHosts_Unknown returns nil for an adapter with no metadata entry.
func TestEgressHosts_Unknown(t *testing.T) {
	if got := EgressHosts("unknown_adapter", "example.com"); got != nil {
		t.Errorf("EgressHosts(unknown, example.com) = %v, want nil", got)
	}
}

// TestEgressHosts_DeclaredHost locks that an apikey connection serves exactly
// its own declared host, with the port stripped and the case lowered. An egress
// scope names a host, never a host:port: the grant path rejects a host segment
// containing ":" (it reserves the colon for IPv6 literals), and the rego matcher
// compares against the CONNECT :authority with the port already removed.
func TestEgressHosts_DeclaredHost(t *testing.T) {
	want := []string{"api.acme.internal"}
	for _, baseHost := range []string{"api.acme.internal:6443", "api.acme.internal", "API.Acme.internal:443"} {
		if got := EgressHosts(AdapterAPIKey, baseHost); !slices.Equal(got, want) {
			t.Errorf("EgressHosts(apikey, %q) = %v, want %v", baseHost, got, want)
		}
	}
}

// TestEgressHosts_PortStrippedIsGrantable locks the invariant that actually
// broke: every host EgressHosts returns must be usable as the host segment of
// an "egress:<host>:connect" scope, i.e. contain no colon. The policy service's
// isStructurallyValidEgressScope enforces this at grant time; this test is the
// same rule applied at the source.
func TestEgressHosts_PortStrippedIsGrantable(t *testing.T) {
	cases := map[string]string{
		AdapterAPIKey:    "api.example.com:6443",
		AdapterGitHubApp: "github.acme.com",
	}
	for adapter, baseHost := range cases {
		for _, h := range EgressHosts(adapter, baseHost) {
			if strings.ContainsAny(h, " \t:/") {
				t.Errorf("EgressHosts(%s, %q) returned %q: not a valid egress scope host segment", adapter, baseHost, h)
			}
		}
	}
}

// TestValidateBaseHost_APIKey locks that apikey rejects a bare IP literal base
// host but accepts any DNS hostname, with or without a port.
func TestValidateBaseHost_APIKey(t *testing.T) {
	rejected := []string{
		"34.147.135.56",
		"34.147.135.56:6443",
		"https://34.147.135.56",
		"2001:db8::1",
		"[2001:db8::1]:6443",
		"[::1]",
	}
	for _, host := range rejected {
		if err := ValidateBaseHost(AdapterAPIKey, host); !errors.Is(err, ErrBaseHostMustBeHostname) {
			t.Errorf("ValidateBaseHost(apikey, %q) = %v, want ErrBaseHostMustBeHostname", host, err)
		}
	}

	accepted := []string{
		"",
		"api.acme.internal",
		"api.acme.internal:6443",
		"npm.pkg.github.com",
	}
	for _, host := range accepted {
		if err := ValidateBaseHost(AdapterAPIKey, host); err != nil {
			t.Errorf("ValidateBaseHost(apikey, %q) = %v, want nil", host, err)
		}
	}
}

// TestValidateBaseHost_NoRequirement locks that adapters with no hostname
// requirement (and unknown adapters) never reject an IP literal.
func TestValidateBaseHost_NoRequirement(t *testing.T) {
	for _, adapter := range []string{AdapterGitHubApp, "unknown_adapter"} {
		if err := ValidateBaseHost(adapter, "34.147.135.56"); err != nil {
			t.Errorf("ValidateBaseHost(%q, IP) = %v, want nil", adapter, err)
		}
	}
}
