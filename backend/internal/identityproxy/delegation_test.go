package identityproxy

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
)

// stubFetcher scripts GetDelegationForRun responses and records the calls.
type stubFetcher struct {
	mu        sync.Mutex
	refs      []identityclient.InstanceRef
	runs      []string
	token     string
	expiresIn int
	err       error
}

func (s *stubFetcher) GetDelegationForRun(_ context.Context, _ string, ref identityclient.InstanceRef, runID string) (*identityclient.DelegationToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refs = append(s.refs, ref)
	s.runs = append(s.runs, runID)
	if s.err != nil {
		return nil, s.err
	}
	return &identityclient.DelegationToken{DelegationToken: s.token, ExpiresIn: s.expiresIn, RunID: runID}, nil
}

func (s *stubFetcher) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.runs)
}

func (s *stubFetcher) set(token string, expiresIn int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token, s.expiresIn, s.err = token, expiresIn, err
}

func newTestManager(fetcher delegationFetcher) (*DelegationManager, *time.Time) {
	m := NewDelegationManager(fetcher, systemBearer, discardLogger(), Config{})
	now := time.Now()
	m.now = func() time.Time { return now }
	return m, &now
}

func sandboxInstance(runID string) agentsclient.Instance {
	inst := testInstance(1)
	inst.Kind, inst.RunID = agentsclient.InstanceKindSandbox, runID
	return inst
}

func TestRunID_Selection(t *testing.T) {
	tests := []struct {
		name string
		inst agentsclient.Instance
		path string
		want string
	}{
		{"path mode", testInstance(1), "/run/run-1/v1/chat/completions", "run-1"},
		{"no run prefix", testInstance(1), "/v1/models", ""},
		{"run prefix without a remainder is no run", testInstance(1), "/run/run-1", ""},
		{"sandbox attaches on every path", sandboxInstance("run-9"), "/v1/models", "run-9"},
		// The registry binds a sandbox to one run: a subprocess cannot name another.
		{"sandbox ignores the asserted run", sandboxInstance("run-9"), "/run/run-1/v1/x", "run-9"},
	}
	for _, tc := range tests {
		if got := RunID(tc.inst, tc.path); got != tc.want {
			t.Errorf("%s: RunID = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDelegationManager_FetchAndCache(t *testing.T) {
	f := &stubFetcher{token: "deleg-1", expiresIn: 3600}
	m, _ := newTestManager(f)

	for range 3 {
		tok, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/v1/chat")
		if !ok || tok != "deleg-1" {
			t.Fatalf("TokenFor = %q, %v", tok, ok)
		}
	}
	if f.callCount() != 1 {
		t.Errorf("retrieved %d times, want 1", f.callCount())
	}
	if f.refs[0].ID != "c1" || f.refs[0].TenantID != "acme" {
		t.Errorf("retrieval named %+v", f.refs[0])
	}
}

// The very first request of a delegated run already carries its token: retrieval waits.
func TestDelegationManager_FirstRequestWaitsForTheToken(t *testing.T) {
	f := &stubFetcher{token: "deleg-1", expiresIn: 3600}
	m, _ := newTestManager(f)
	if tok, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x"); !ok || tok != "deleg-1" {
		t.Fatalf("first TokenFor = %q, %v", tok, ok)
	}
}

func TestDelegationManager_NoRunNoToken(t *testing.T) {
	f := &stubFetcher{token: "deleg-1", expiresIn: 3600}
	m, _ := newTestManager(f)
	if _, ok := m.TokenFor(context.Background(), testInstance(1), "/v1/models"); ok {
		t.Fatal("a request with no run got a delegation token")
	}
	if f.callCount() != 0 {
		t.Errorf("retrieved %d times for a request with no run", f.callCount())
	}
}

func TestDelegationManager_NegativeCache(t *testing.T) {
	f := &stubFetcher{err: identityclient.ErrDelegationNotFound}
	m, now := newTestManager(f)

	for range 3 {
		if _, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x"); ok {
			t.Fatal("an autonomous run got a token")
		}
	}
	if f.callCount() != 1 {
		t.Fatalf("retrieved %d times, want 1 (negative cache)", f.callCount())
	}
	*now = now.Add(defaultNegativeTTL + time.Second)
	f.set("deleg-late", 3600, nil)
	if tok, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x"); !ok || tok != "deleg-late" {
		t.Fatalf("TokenFor = %q, %v after the negative TTL", tok, ok)
	}
}

func TestDelegationManager_RefreshNearExpiryKeepsServing(t *testing.T) {
	f := &stubFetcher{token: "deleg-1", expiresIn: 100}
	m, now := newTestManager(f)
	if _, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x"); !ok {
		t.Fatal("no token")
	}

	f.set("deleg-2", 100, nil)
	*now = now.Add(85 * time.Second) // under 20% of the lifetime left
	if tok, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x"); !ok || tok != "deleg-2" {
		t.Fatalf("TokenFor = %q, %v, want the refreshed token", tok, ok)
	}

	// A failed refresh keeps serving the still-valid token.
	f.set("", 0, errors.New("identity down"))
	*now = now.Add(85 * time.Second)
	if tok, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x"); !ok || tok != "deleg-2" {
		t.Fatalf("TokenFor = %q, %v, want the valid token despite the failed refresh", tok, ok)
	}
}

func TestDelegationManager_RevokedIssuanceDropsTheToken(t *testing.T) {
	f := &stubFetcher{token: "deleg-1", expiresIn: 100}
	m, now := newTestManager(f)
	if _, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x"); !ok {
		t.Fatal("no token")
	}
	f.set("", 0, identityclient.ErrDelegationNotFound)
	*now = now.Add(85 * time.Second)
	if tok, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x"); ok {
		t.Fatalf("TokenFor = %q, true; a revoked issuance must yield nothing", tok)
	}
}

func TestDelegationManager_ErrorBackoffAttachesNothing(t *testing.T) {
	f := &stubFetcher{err: errors.New("identity down")}
	m, now := newTestManager(f)

	if _, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x"); ok {
		t.Fatal("token attached on a retrieval error")
	}
	if _, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x"); ok || f.callCount() != 1 {
		t.Fatalf("retried inside the backoff: %d calls", f.callCount())
	}
	*now = now.Add(defaultBackoffInitial + time.Millisecond)
	f.set("deleg-1", 3600, nil)
	if tok, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x"); !ok || tok != "deleg-1" {
		t.Fatalf("TokenFor = %q, %v after the backoff", tok, ok)
	}
}

// A token fetched for one instance is never attached to another instance's request.
func TestDelegationManager_CacheIsPerInstance(t *testing.T) {
	f := &stubFetcher{token: "deleg-1", expiresIn: 3600}
	m, _ := newTestManager(f)
	if _, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x"); !ok {
		t.Fatal("no token")
	}

	other := testInstance(1)
	other.ID, other.Addr = "c2", "10.7.0.5"
	f.set("", 0, identityclient.ErrDelegationForbidden)
	if tok, ok := m.TokenFor(context.Background(), other, "/run/run-1/x"); ok {
		t.Fatalf("instance c2 was served %q from c1's cache", tok)
	}
	if f.callCount() != 2 {
		t.Errorf("retrievals = %d, want one per instance", f.callCount())
	}
}

func TestDelegationManager_Forget(t *testing.T) {
	f := &stubFetcher{token: "deleg-1", expiresIn: 3600}
	m, _ := newTestManager(f)
	if _, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x"); !ok {
		t.Fatal("no token")
	}
	m.Forget("c1")
	m.TokenFor(context.Background(), testInstance(1), "/run/run-1/x")
	if f.callCount() != 2 {
		t.Errorf("retrievals = %d after Forget, want 2", f.callCount())
	}
}

type gatedFetcher struct{ *gate }

func (f gatedFetcher) GetDelegationForRun(ctx context.Context, _ string, _ identityclient.InstanceRef, runID string) (*identityclient.DelegationToken, error) {
	if err := f.pass(ctx); err != nil {
		return nil, err
	}
	return &identityclient.DelegationToken{DelegationToken: "deleg-1", ExpiresIn: 3600, RunID: runID}, nil
}

func TestDelegationManager_AFetchOutlivesTheClientThatStartedIt(t *testing.T) {
	g := newGate()
	m, _ := newTestManager(gatedFetcher{g})

	leaveDuring(g, func(ctx context.Context) { m.TokenFor(ctx, testInstance(1), "/run/run-1/v1/chat") })

	tok, ok := m.TokenFor(context.Background(), testInstance(1), "/run/run-1/v1/chat")
	if !ok || tok != "deleg-1" || g.calls.Load() != 1 {
		t.Errorf("next request = %q, %v after %d fetches; want the token of the first", tok, ok, g.calls.Load())
	}
}

func TestDelegationManager_EvictsIdleEntries(t *testing.T) {
	m, clock := newTestManager(&stubFetcher{token: "deleg-1", expiresIn: 3600})
	m.TokenFor(context.Background(), testInstance(1), "/run/old/v1/x")
	*clock = clock.Add(14 * time.Minute)
	m.TokenFor(context.Background(), testInstance(1), "/run/new/v1/x")
	m.evictIdle()
	if n := m.Len(); n != 2 {
		t.Fatalf("entries before the first is idle = %d, want 2", n)
	}

	*clock = clock.Add(2 * time.Minute)
	m.evictIdle()

	if n := m.Len(); n != 1 {
		t.Errorf("entries = %d, want only the one used two minutes ago", n)
	}
}

// A container names its own run paths, so it must not be able to fill the cache.
func TestDelegationManager_HoldsAtMost64EntriesPerContainer(t *testing.T) {
	f := &stubFetcher{token: "deleg-1", expiresIn: 3600}
	m, clock := newTestManager(f)
	use := func(inst agentsclient.Instance, run int) {
		*clock = clock.Add(time.Millisecond)
		m.TokenFor(context.Background(), inst, fmt.Sprintf("/run/x%d/v1/models", run))
	}
	other := testInstance(1)
	other.ID = "c2"
	use(other, 0)

	for run := range 5000 {
		use(testInstance(1), run)
	}
	if n := m.Len(); n != 65 {
		t.Fatalf("entries = %d, want 64 of the container and 1 of the other", n)
	}

	// The entry used longest ago makes room, not the one used since.
	use(testInstance(1), 4936)
	use(testInstance(1), 9000)
	before := f.callCount()
	use(testInstance(1), 4936)
	use(other, 0)
	if f.callCount() != before {
		t.Error("an entry in recent use, or another container's, was dropped")
	}
	use(testInstance(1), 4937)
	if f.callCount() != before+1 {
		t.Error("the entry used longest ago was kept")
	}
}
