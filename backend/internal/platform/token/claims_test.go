package token

import "testing"

func TestAgentPrincipalIDRoundTrip(t *testing.T) {
	id := AgentPrincipalID("acme", "ci-bot")
	tenant, slug, ok := ParseAgentPrincipalID(id)
	if !ok || tenant != "acme" || slug != "ci-bot" {
		t.Fatalf("ParseAgentPrincipalID(%q) = %q, %q, %v", id, tenant, slug, ok)
	}
	if !IsAgentPrincipalID(id) {
		t.Errorf("IsAgentPrincipalID(%q) = false", id)
	}
}

func TestParseAgentPrincipalIDRejects(t *testing.T) {
	for _, id := range []string{"", "agent:", "agent:acme", "agent:acme/", "agent:/slug", "agent:acme/a/b", "system:egress-gateway", "user-1", "https://idp.test/acme/x"} {
		if _, _, ok := ParseAgentPrincipalID(id); ok {
			t.Errorf("ParseAgentPrincipalID(%q) accepted", id)
		}
	}
}

func TestSystemPrincipalID(t *testing.T) {
	if got := SystemPrincipalID("keelgate-agents"); got != "system:keelgate-agents" {
		t.Errorf("SystemPrincipalID = %q", got)
	}
}

func TestAgentSlug(t *testing.T) {
	if AgentSlug(nil) != "" {
		t.Error("nil claims must yield no slug")
	}
	claims := &PlatformClaims{Keelgate: KeelgateClaims{DisplayName: "display", Claims: map[string]string{ClaimAgentSlug: "from-claim"}}}
	if got := AgentSlug(claims); got != "from-claim" {
		t.Errorf("AgentSlug = %q, want the agent_slug claim", got)
	}
	claims.Keelgate.Claims = nil
	if got := AgentSlug(claims); got != "display" {
		t.Errorf("AgentSlug = %q, want the display name", got)
	}
}
