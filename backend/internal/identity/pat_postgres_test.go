package identity

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// Two edits that read the same grant must still learn of each other: the row is
// locked, and each is told the grant it replaced.
func TestPostgres_PATUpdateScopes_ReturnsTheGrantTheRowHeld(t *testing.T) {
	raw, _, _, principal := testSwitchRepos(t)
	pats := NewPostgresPATRepository(storage.NewPool(raw))
	ctx := context.Background()
	tenant := "test-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = raw.Exec(context.Background(), `DELETE FROM user_pat_tokens WHERE tenant_id = $1`, tenant)
		_, _ = raw.Exec(context.Background(), `DELETE FROM event_outbox WHERE tenant_id = $1`, tenant)
	})
	now := time.Now().UTC()
	pat := &PAT{
		ID: uuid.NewString(), TenantID: tenant, UserID: principal, Name: "ci", JTI: uuid.NewString(),
		Scopes: []string{"agents:read"}, GrantID: new("grant-1"), ExpiresAt: now.Add(time.Hour), CreatedAt: now,
	}
	if err := pats.CreatePAT(ctx, pat, uuid.NewString()); err != nil {
		t.Fatalf("CreatePAT: %v", err)
	}

	grants := []string{"grant-2", "grant-3"}
	replaced := make([]*string, len(grants))
	var edits sync.WaitGroup
	for i, grant := range grants {
		edits.Go(func() {
			var err error
			replaced[i], err = pats.UpdateScopes(ctx, tenant, principal, pat.ID, []string{"runs:read"}, grant)
			if err != nil {
				t.Errorf("UpdateScopes: %v", err)
			}
		})
	}
	edits.Wait()

	stored, err := pats.GetByID(ctx, tenant, principal, pat.ID)
	if err != nil || replaced[0] == nil || replaced[1] == nil || stored.GrantID == nil {
		t.Fatalf("replaced = %v, stored = %+v, err = %v", replaced, stored, err)
	}
	// Each grant is either the one the row ends with or was handed to one edit.
	got := []string{*replaced[0], *replaced[1], *stored.GrantID}
	slices.Sort(got)
	if want := []string{"grant-1", "grant-2", "grant-3"}; !slices.Equal(got, want) {
		t.Errorf("replaced and stored grants = %v, want %v", got, want)
	}
}

func TestPostgres_RevokeByPAT_ReturnsEarlierRevocationsAgain(t *testing.T) {
	raw, _, _, principal := testSwitchRepos(t)
	delegations := NewPostgresDelegationRepository(storage.NewPool(raw))
	ctx := context.Background()
	patID := uuid.NewString()
	t.Cleanup(func() {
		_, _ = raw.Exec(context.Background(), `DELETE FROM delegation_issuances WHERE delegator_pat_id = $1`, patID)
		_, _ = raw.Exec(context.Background(), `DELETE FROM event_outbox WHERE tenant_id = $1`, principal)
	})
	now := time.Now().UTC().Truncate(time.Microsecond)
	issue := func(revokedAgo time.Duration) string {
		d := &DelegationIssuance{
			JTI: uuid.NewString(), RunID: uuid.NewString(), TenantID: principal, DelegatorPrincipalID: principal,
			DelegatorPrincipalType: PrincipalTypeHuman, DelegatorPATID: &patID, AgentPrincipalID: "agent:t/a", CreatedAt: now,
		}
		if err := delegations.CreateIssuance(ctx, d); err != nil {
			t.Fatalf("CreateIssuance: %v", err)
		}
		if revokedAgo > 0 {
			if err := delegations.Revoke(ctx, d.JTI, now.Add(-revokedAgo)); err != nil {
				t.Fatalf("Revoke: %v", err)
			}
		}
		return d.JTI
	}
	live, recent, expired := issue(0), issue(time.Minute), issue(time.Hour)

	for range 2 {
		got, err := delegations.RevokeByPAT(ctx, patID, now, now.Add(-10*time.Minute))
		if err != nil {
			t.Fatalf("RevokeByPAT: %v", err)
		}
		if len(got) != 2 || !slices.Contains(got, live) || !slices.Contains(got, recent) {
			t.Errorf("RevokeByPAT = %v, want %s and %s without %s", got, live, recent, expired)
		}
	}
}
