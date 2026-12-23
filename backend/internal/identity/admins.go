package identity

import (
	"context"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The admins a KeelgateTenant names. See docs/adr/2026-12-23-organization-admins.md

// platformAdminRole is the reserved role that the policy service gives every scope of its tenant.
const platformAdminRole = "platform-admin"

// adminsOf returns the admins of tenantID, for a token that the provider of
// requested verified. A tenant that no longer has that issuer has none, so that
// one tenant's list never reads another provider's claims.
func (s *Service) adminsOf(requested *tenantOIDCState, tenantID string) declarative.Admins {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ts, ok := s.oidcTenants[tenantID]
	if !ok || ts.cfg.IssuerURL != requested.cfg.IssuerURL {
		return declarative.Admins{}
	}
	return ts.cfg.Admins
}

// adminMatch says which list of admins names claims, or "".
func adminMatch(admins declarative.Admins, claims idTokenClaims) string {
	inGroup := func(name string) bool { return slices.Contains(admins.Groups, name) }
	switch {
	case slices.ContainsFunc(claims.Roles, inGroup), slices.ContainsFunc(claims.Groups, inGroup):
		return "group"
	case claims.EmailVerified == true && claims.Email != "" && slices.ContainsFunc(admins.Emails, func(e string) bool {
		return lowerASCII(e) == lowerASCII(claims.Email)
	}):
		return "email"
	case slices.Contains(admins.Subjects, claims.Sub):
		return "subject"
	}
	return ""
}

// lowerASCII folds the letters A to Z only. Unicode folding would let another
// character, such as the Kelvin sign, pass for one of them.
func lowerASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, s)
}

// grantAdmin adds the admin role to principal when admins names them. The log
// carries no email.
func (s *Service) grantAdmin(ctx context.Context, principal *Principal, claims idTokenClaims, admins declarative.Admins) {
	matched := adminMatch(admins, claims)
	if matched == "" {
		return
	}
	switch roles := principal.Claims["roles"]; {
	case roles == "":
		principal.Claims["roles"] = platformAdminRole
	case !slices.Contains(strings.Split(roles, ","), platformAdminRole):
		principal.Claims["roles"] = roles + "," + platformAdminRole
	}
	s.logger.Info(ctx, "listed admin signed in",
		logging.Field{Key: "tenant_id", Value: principal.TenantID},
		logging.Field{Key: "principal_id", Value: principal.ID},
		logging.Field{Key: "matched_by", Value: matched},
	)
}
