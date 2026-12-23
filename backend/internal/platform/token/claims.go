// Package token provides shared JWT claim types for keelgate platform tokens.
// These types are defined here — rather than in internal/identity — so that
// any service binary can import and parse platform tokens without creating a
// cross-feature dependency that violates docs/adr/2026-02-17-repository-pattern-and-code-organization.md.
package token

import (
	"strings"

	jwt "github.com/golang-jwt/jwt/v5"
)

// ─── Principal ───────────────────────────────────────────────────────────────

// PrincipalType identifies the category of actor.
type PrincipalType string

const (
	PrincipalTypeHuman   PrincipalType = "HUMAN"
	PrincipalTypeAgent   PrincipalType = "AGENT"
	PrincipalTypeService PrincipalType = "SERVICE"
	PrincipalTypeSystem  PrincipalType = "SYSTEM"
	PrincipalTypePAT     PrincipalType = "PAT"
)

// PATPrefix stands before the JWT of every personal access token the identity
// service issues, so that people and secret scanners recognize one.
const PATPrefix = "keelgate_"

// GraderPrincipalID is the id of a tenant's grading SERVICE principal (docs/adr/2026-11-19-graders.md).
func GraderPrincipalID(tenantID string) string {
	return "grader:" + tenantID
}

// IdentitySource records how the principal's identity was established.
type IdentitySource string

const (
	// IdentitySourceFederated — OIDC/SAML via an external provider (Entra, Okta, …).
	IdentitySourceFederated IdentitySource = "FEDERATED"
	// IdentitySourceAttested — attributed by the instance registry from the
	// address a runtime instance holds on its tenant network
	// (docs/adr/2026-12-15-docker-runtime.md, Decision 3).
	IdentitySourceAttested IdentitySource = "ATTESTED"
	// IdentitySourcePlatform — internally issued (SYSTEM principals).
	IdentitySourcePlatform IdentitySource = "PLATFORM"
)

// Principal is the unified identity abstraction for all actors in keelgate.
// It is the subject of every policy decision, audit event, and delegation chain.
// Downstream components only ever see the Principal carried inside a platform
// session token — they never receive raw OIDC tokens.
type Principal struct {
	// ID is a globally unique, stable identifier.
	// For HUMAN principals this is derived from the upstream IdP subject claim.
	// For AGENT principals this is keelgate's own agent registry ID.
	ID string `json:"id"`

	// Type discriminates the category of actor.
	Type PrincipalType `json:"type"`

	// TenantID scopes this principal to a specific tenant.
	TenantID string `json:"tenant_id"`

	// DisplayName is a human-readable label for audit and UI.
	DisplayName string `json:"display_name"`

	// IdentitySource records the authentication mechanism used.
	IdentitySource IdentitySource `json:"identity_source"`

	// Claims carries source-specific verified attributes.
	Claims map[string]string `json:"claims"`
}

// ─── JWT token claims ────────────────────────────────────────────────────────

// PlatformClaims are the JWT claims carried in every platform session token.
type PlatformClaims struct {
	jwt.RegisteredClaims
	Keelgate KeelgateClaims `json:"keelgate"`
}

// KeelgateClaims are the keelgate-specific claims embedded in the platform token's
// "keelgate" namespace so they do not conflict with registered claim names.
type KeelgateClaims struct {
	SessionID      string            `json:"session_id"`
	PrincipalType  PrincipalType     `json:"principal_type"`
	TenantID       string            `json:"tenant_id"`
	IdentitySource IdentitySource    `json:"identity_source"`
	DisplayName    string            `json:"display_name"`
	Claims         map[string]string `json:"claims,omitempty"`
	// PatID carries the PAT UUID when PrincipalType == PrincipalTypePAT.
	// It is used as the grant principal_id in OPA evaluation, since sub holds
	// the issuing user's OIDC subject for attribution purposes.
	PatID string `json:"pat_id,omitempty"`
}

// Claim keys the instance exchange writes into KeelgateClaims.Claims for an
// instance principal (docs/adr/2026-12-15-docker-runtime.md, Decision 3). They
// carry the registry fields of the instance the token was minted for.
const (
	ClaimAgentSlug    = "agent_slug"
	ClaimAgentTypeID  = "agent_type_id"
	ClaimInstanceID   = "instance_id"
	ClaimInstanceKind = "instance_kind"
	ClaimRunID        = "run_id"
)

// ComponentEgressGateway is the SYSTEM component name of the host enforcement
// proxy. It alone may ask the identity service for the token of a runtime
// instance.
const ComponentEgressGateway = "egress-gateway"

const (
	systemPrincipalPrefix = "system:"
	agentPrincipalPrefix  = "agent:"
)

// SystemPrincipalID is the principal ID of a control-plane component.
func SystemPrincipalID(component string) string {
	return systemPrincipalPrefix + component
}

// AgentPrincipalID is the principal ID of an agent type: the subject of every
// token minted for an instance of that agent, and the principal its grants
// name. A sandbox instance shares its agent's principal and is told apart by
// the run_id claim ("authorize as agent, attribute as run").
func AgentPrincipalID(tenantID, slug string) string {
	return agentPrincipalPrefix + tenantID + "/" + slug
}

// ParseAgentPrincipalID splits an agent principal ID into its tenant and agent
// slug. ok is false for any other ID.
func ParseAgentPrincipalID(id string) (tenantID, slug string, ok bool) {
	rest, found := strings.CutPrefix(id, agentPrincipalPrefix)
	if !found {
		return "", "", false
	}
	tenantID, slug, found = strings.Cut(rest, "/")
	if !found || tenantID == "" || slug == "" || strings.Contains(slug, "/") {
		return "", "", false
	}
	return tenantID, slug, true
}

// IsAgentPrincipalID reports whether id names an agent principal.
func IsAgentPrincipalID(id string) bool {
	_, _, ok := ParseAgentPrincipalID(id)
	return ok
}

// AgentSlug is the agent-type slug of an agent principal's signed claims. The
// instance exchange records it as the agent_slug claim from the registry, and
// DisplayName carries the same value. "" means no agent slug, which callers
// treat as a deny.
func AgentSlug(claims *PlatformClaims) string {
	if claims == nil {
		return ""
	}
	if slug := claims.Keelgate.Claims[ClaimAgentSlug]; slug != "" {
		return slug
	}
	return claims.Keelgate.DisplayName
}
