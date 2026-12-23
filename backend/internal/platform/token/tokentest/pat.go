package tokentest

import (
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// PAT signs a personal access token of person-1 in the tenant, as the identity service issues it.
func (s *Signer) PAT(t *testing.T, patID, tenantID string) string {
	t.Helper()
	return token.PATPrefix + s.Sign(t, jwt.MapClaims{"sub": "person-1", "jti": "jti-" + patID, "keelgate": map[string]any{"tenant_id": tenantID, "principal_type": "PAT", "pat_id": patID}})
}
