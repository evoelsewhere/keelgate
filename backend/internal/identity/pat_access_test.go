package identity

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	clientpolicy "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

var errDown = errors.New("unavailable")

// grantBook keeps grants as the policy service does, and refuses a canceled call.
type grantBook struct {
	mu                   sync.Mutex
	n                    int
	live                 map[string][]string
	createErr, deleteErr error
}

func (g *grantBook) CreateGrant(ctx context.Context, _, _, _ string, scopes []string, _ *clientpolicy.BudgetAssignment, _ bool) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := errors.Join(ctx.Err(), g.createErr); err != nil {
		return "", err
	}
	g.n++
	id := fmt.Sprintf("grant-%d", g.n)
	g.live[id] = scopes
	return id, nil
}

func (g *grantBook) DeleteGrant(ctx context.Context, id string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := errors.Join(ctx.Err(), g.deleteErr); err != nil {
		return err
	}
	if _, ok := g.live[id]; !ok {
		return clientpolicy.ErrGrantNotFound
	}
	delete(g.live, id)
	return nil
}

// scopes lists the scopes of every live grant.
func (g *grantBook) scopes() [][]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var all [][]string
	for _, s := range g.live {
		all = append(all, s)
	}
	return all
}

// flakyBlocklist fails the writes of the JTIs refuse names, and a canceled one,
// as Redis does.
type flakyBlocklist struct {
	*mockJTIBlocklistRepository
	refuse func(jti string) bool
}

func (b *flakyBlocklist) BlockJTI(ctx context.Context, jti string, ttl time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.refuse != nil && b.refuse(jti) {
		return errDown
	}
	return b.mockJTIBlocklistRepository.BlockJTI(ctx, jti, ttl)
}

// hookedPATs runs a hook after a PAT is read.
type hookedPATs struct {
	PATRepository
	afterGet func()
}

func (p hookedPATs) GetByID(ctx context.Context, tenantID, userID, id string) (*PAT, error) {
	pat, err := p.PATRepository.GetByID(ctx, tenantID, userID, id)
	p.afterGet()
	return pat, err
}

// patFixture is a user's PAT with one grant and one delegation it minted.
type patFixture struct {
	svc         *Service
	grants      *grantBook
	blocklist   *flakyBlocklist
	pats        *mockPATRepository
	delegations *mockDelegationRepository
	id, jti     string
	raw         string
}

const delegationJTI = "delegation-jti"

func newPATFixture(t *testing.T) *patFixture {
	t.Helper()
	f := &patFixture{
		grants:      &grantBook{live: map[string][]string{}},
		blocklist:   &flakyBlocklist{mockJTIBlocklistRepository: newMockBlocklistRepo()},
		pats:        newMockPATRepo(),
		delegations: newMockDelegationRepo(),
	}
	f.svc = newTestService(t, newMockSessionRepo(), newMockRefreshTokenRepo(), f.blocklist, f.pats)
	f.svc.policyClient = f.grants
	f.svc.delegations = f.delegations

	created, err := f.svc.CreatePAT(context.Background(), "t1", "user-1", testClaims(),
		CreatePATRequest{Name: "n", Scopes: []string{"inference:invoke"}})
	if err != nil {
		t.Fatalf("CreatePAT: %v", err)
	}
	f.id, f.jti, f.raw = created.ID, f.pats.pats[created.ID].JTI, created.Token
	f.delegations.byJTI[delegationJTI] = &DelegationIssuance{JTI: delegationJTI, RunID: "run-1", DelegatorPATID: &f.id}
	return f
}

// assertDead fails unless the token, its delegation and its grant are gone.
func (f *patFixture) assertDead(t *testing.T) {
	t.Helper()
	for _, jti := range []string{f.jti, delegationJTI} {
		if !f.blocklist.blocked[jti] {
			t.Errorf("%s is not blocked", jti)
		}
	}
	if left := f.grants.scopes(); len(left) != 0 {
		t.Errorf("the token keeps the grants %v", left)
	}
	if f.pats.pats[f.id].RevokedAt == nil {
		t.Error("the token is not marked as revoked")
	}
}

func TestRevokePAT_FinishesWhenTheClientHasLeft(t *testing.T) {
	f := newPATFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := f.svc.RevokePAT(ctx, "t1", "user-1", f.id); err != nil {
		t.Fatalf("RevokePAT: %v", err)
	}
	f.assertDead(t)
}

func TestRevokePAT_AFailedStepKeepsTheTokenAndCanBeRepeated(t *testing.T) {
	cases := map[string]struct{ fail, heal func(f *patFixture) }{
		"token not blocked": {
			func(f *patFixture) { f.blocklist.refuse = func(jti string) bool { return jti == f.jti } },
			func(f *patFixture) { f.blocklist.refuse = nil },
		},
		"delegations not revoked": {
			func(f *patFixture) { f.delegations.revokeByPATErr = errDown },
			func(f *patFixture) { f.delegations.revokeByPATErr = nil },
		},
		"delegation revoked and not blocked": {
			func(f *patFixture) { f.blocklist.refuse = func(jti string) bool { return jti == delegationJTI } },
			func(f *patFixture) { f.blocklist.refuse = nil },
		},
		"grant not deleted": {
			func(f *patFixture) { f.grants.deleteErr = errDown },
			func(f *patFixture) { f.grants.deleteErr = nil },
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newPATFixture(t)
			c.fail(f)

			err := f.svc.RevokePAT(context.Background(), "t1", "user-1", f.id)

			if !errors.Is(err, ErrPATRevokeFailed) {
				t.Fatalf("RevokePAT = %v, want ErrPATRevokeFailed", err)
			}
			if f.pats.pats[f.id].RevokedAt != nil {
				t.Fatal("the token is marked as revoked, so the revocation cannot be repeated")
			}

			c.heal(f)
			if err := f.svc.RevokePAT(context.Background(), "t1", "user-1", f.id); err != nil {
				t.Fatalf("repeated RevokePAT: %v", err)
			}
			f.assertDead(t)
		})
	}
}

func (f *patFixture) edit(scope string) error {
	return f.svc.UpdatePATScopes(context.Background(), "t1", "user-1", f.id, testClaims(),
		UpdatePATScopesRequest{Scopes: []string{scope}})
}

func TestUpdatePATScopes_KeepsTheOldScopesWhenTheGrantStays(t *testing.T) {
	f := newPATFixture(t)
	f.grants.deleteErr = errDown

	err := f.edit("inference:list")

	if !errors.Is(err, ErrPATUpdateFailed) {
		t.Errorf("UpdatePATScopes = %v, want ErrPATUpdateFailed", err)
	}
	if got := f.grants.scopes(); len(got) != 1 || !slices.Equal(got[0], []string{"inference:invoke"}) {
		t.Errorf("grants = %v, want the earlier one only", got)
	}
	if got := f.pats.pats[f.id].Scopes; !slices.Equal(got, []string{"inference:invoke"}) {
		t.Errorf("listed scopes = %v, want the earlier ones", got)
	}
}

func TestUpdatePATScopes_AFailedCreateLeavesNoScopesUntilRepeated(t *testing.T) {
	f := newPATFixture(t)
	f.grants.createErr = errDown

	if err := f.edit("inference:list"); !errors.Is(err, ErrPATUpdateFailed) {
		t.Errorf("UpdatePATScopes = %v, want ErrPATUpdateFailed", err)
	}
	if got := f.grants.scopes(); len(got) != 0 {
		t.Errorf("grants = %v, want none", got)
	}

	f.grants.createErr = nil
	if err := f.edit("inference:list"); err != nil {
		t.Fatalf("repeated edit: %v", err)
	}
	if got := f.grants.scopes(); len(got) != 1 || !slices.Equal(got[0], []string{"inference:list"}) {
		t.Errorf("grants = %v, want the new one only", got)
	}
}

func TestUpdatePATScopes_TwoEditsAtOnceLeaveOneGrant(t *testing.T) {
	f := newPATFixture(t)
	var bothRead sync.WaitGroup
	bothRead.Add(2)
	f.svc.pats = hookedPATs{PATRepository: f.pats, afterGet: func() { bothRead.Done(); bothRead.Wait() }}

	var edits sync.WaitGroup
	for _, scope := range []string{"inference:list", "inference:invoke"} {
		edits.Go(func() {
			if err := f.edit(scope); err != nil {
				t.Errorf("edit to %s: %v", scope, err)
			}
		})
	}
	edits.Wait()

	got := f.grants.scopes()
	if len(got) != 1 || !slices.Equal(got[0], f.pats.pats[f.id].Scopes) {
		t.Errorf("grants = %v, want one with the listed scopes %v", got, f.pats.pats[f.id].Scopes)
	}
}

func TestPATHandlers_AnswerUnavailableWhenAccessCannotBeChanged(t *testing.T) {
	f := newPATFixture(t)
	f.grants.deleteErr = errDown
	ctrl := &Controller{svc: f.svc, logger: logging.NewLogger()}
	claims := humanClaims("t1", "user-1")

	calls := map[string]struct {
		handler http.HandlerFunc
		body    string
	}{
		"revoke":     {ctrl.handleRevokePAT, ""},
		"scope edit": {ctrl.handleUpdatePATScopes, `{"scopes":["inference:list"]}`},
	}
	for name, call := range calls {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(call.body))
		req.SetPathValue("id", f.id)
		req = req.WithContext(token.WithClaims(req.Context(), claims))
		w := httptest.NewRecorder()

		call.handler(w, req)

		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status = %d, want 503: %s", name, w.Code, w.Body)
		}
	}
}

func TestRevokeTenantPAT_ClosesAnotherPersonsToken(t *testing.T) {
	f := newPATFixture(t)

	err := f.svc.RevokeTenantPAT(context.Background(), "other-tenant", "admin-1", f.id)
	if !errors.Is(err, ErrPATNotFound) {
		t.Fatalf("revocation from another tenant = %v, want ErrPATNotFound", err)
	}
	if err := f.svc.RevokeTenantPAT(context.Background(), "t1", "admin-1", f.id); err != nil {
		t.Fatalf("RevokeTenantPAT: %v", err)
	}
	f.assertDead(t)
}

// RFC 7009 revocation of a personal access token is a revocation of it: its
// delegations end and the owner's list shows it revoked.
func TestRevokeToken_OfAPersonalAccessTokenClosesIt(t *testing.T) {
	f := newPATFixture(t)
	req := RevokeRequest{Token: f.raw, TokenType: "access_token"}

	if err := f.svc.RevokeToken(context.Background(), req); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}
	f.assertDead(t)
	if err := f.svc.RevokeToken(context.Background(), req); err != nil {
		t.Errorf("repeated RevokeToken: %v", err)
	}
}

func TestRevokeToken_OfAPersonalAccessTokenHintedAsARefreshToken(t *testing.T) {
	f := newPATFixture(t)

	if err := f.svc.RevokeToken(context.Background(), RevokeRequest{Token: f.raw, TokenType: "refresh_token"}); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}
	f.assertDead(t)
}
