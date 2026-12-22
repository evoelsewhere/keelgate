package egressgw

import (
	"context"
	"net/http"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// lateGrantPolicy holds no connection scope until it is asked for current scopes.
type lateGrantPolicy struct {
	*selectionPolicy
	current      []string
	currentReads int
}

func (p *lateGrantPolicy) Scopes(_ context.Context, in policy.ScopesInput) ([]string, error) {
	if !in.Current {
		return p.scopes, nil
	}
	p.currentReads++
	return p.current, nil
}

// With two connections on a host, a caller who holds neither is refused before
// any policy check, so the scopes behind that refusal have to be current.
func TestResolveConnection_ReadsCurrentScopesBeforeRefusing(t *testing.T) {
	both := candidateConns{githubConn(t, "contoso-github", "contoso"), githubConn(t, "fabrikam-github", "fabrikam")}
	granted := []string{"connection:fabrikam-github:contents:read"}

	tests := []struct {
		name             string
		scopes           []string
		wantCurrentReads int
	}{
		{name: "grant newer than the copy", wantCurrentReads: 1},
		{name: "scopes that already hold one are enough", scopes: granted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pol := &lateGrantPolicy{selectionPolicy: &selectionPolicy{scopes: tt.scopes}, current: granted}
			b := selectionBroker(pol.selectionPolicy, both)
			b.policy = pol

			conn, _, err := b.resolveConnection(context.Background(), acmeClaims, egressRequest(http.MethodPost, "https://api.github.com/graphql"))

			if err != nil || conn.Name != "fabrikam-github" {
				t.Fatalf("resolved %v, %v, want fabrikam-github", conn, err)
			}
			if pol.currentReads != tt.wantCurrentReads {
				t.Errorf("current reads = %d, want %d", pol.currentReads, tt.wantCurrentReads)
			}
		})
	}
}
