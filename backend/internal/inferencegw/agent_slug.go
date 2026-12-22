package inferencegw

import (
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// agentSlugFromPrincipal returns the agent segment of an AGENT principal's ID,
// agent:{tenant}/{slug} (see token.AgentPrincipalID), and "" for any other
// principal. A sandbox shares its agent's principal, so it needs no suffix handling.
func agentSlugFromPrincipal(principalType, principalID string) string {
	if principalType != string(token.PrincipalTypeAgent) {
		return ""
	}
	_, slug, ok := token.ParseAgentPrincipalID(principalID)
	if !ok {
		return ""
	}
	return slug
}
