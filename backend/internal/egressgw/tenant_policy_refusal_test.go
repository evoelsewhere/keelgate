package egressgw

import (
	"context"
	"sync"
	"testing"
	"time"
)

// pastRefusalAge is longer than the age at which a bundle no longer backs a refusal.
const pastRefusalAge = 1100 * time.Millisecond

// A tenant whose agent may invoke inference, and the same tenant once it may
// also connect to a host.
type refusalFixture struct {
	*policyFixture
	src      *bundleServer
	policies *TenantPolicies
	connect  map[string]any
}

func newRefusalFixture(t *testing.T) *refusalFixture {
	t.Helper()
	f := &refusalFixture{policyFixture: newPolicyFixture(t), src: &bundleServer{}}
	f.src.set("acme", f.bundleFor(t, "acme", agentGrant("acme", "agent:acme/coder", "inference:invoke")), `"r1"`)
	f.policies = f.policyFixture.policies(t, f.src)
	f.connect = connectInput("api.github.com", f.token(t, "acme", "agent:acme/coder"))
	if f.allowed(t) {
		t.Fatal("the host is allowed before it is granted")
	}
	return f
}

func (f *refusalFixture) grantHost(t *testing.T) {
	t.Helper()
	f.src.set("acme", f.bundleFor(t, "acme", agentGrant("acme", "agent:acme/coder", "inference:invoke", "egress:api.github.com:connect")), `"r2"`)
}

func (f *refusalFixture) allowed(t *testing.T) bool {
	t.Helper()
	v, err := f.policies.Decide(context.Background(), "acme", f.connect)
	if err != nil {
		t.Errorf("Decide: %v", err)
	}
	return v.Allow
}

func TestTenantPolicies_SeesAGrantWrittenAfterTheCopyWasLoaded(t *testing.T) {
	f := newRefusalFixture(t)
	f.grantHost(t)
	time.Sleep(pastRefusalAge)

	if !f.allowed(t) {
		t.Error("refused on a copy older than a second")
	}
}

func TestTenantPolicies_RefusalsAskOncePerSecond(t *testing.T) {
	f := newRefusalFixture(t)
	f.src.delay = 200 * time.Millisecond
	time.Sleep(pastRefusalAge)

	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			if f.allowed(t) {
				t.Error("an ungranted host was allowed")
			}
		})
	}
	wg.Wait()
	f.allowed(t)

	if got := f.src.fetchCount("acme"); got != 2 {
		t.Errorf("fetches = %d, want the first load and one for the refusals", got)
	}
	if got := f.policies.compiles.Load(); got != 1 {
		t.Errorf("compiles = %d, want an unchanged bundle compiled once", got)
	}
}

func TestTenantPolicies_RefusalStandsWhenThePolicyServiceFails(t *testing.T) {
	f := newRefusalFixture(t)
	f.grantHost(t)
	f.src.mu.Lock()
	f.src.err = context.DeadlineExceeded
	f.src.mu.Unlock()
	time.Sleep(pastRefusalAge)

	if f.allowed(t) || f.allowed(t) {
		t.Error("allowed without a current bundle")
	}
	if got := f.src.fetchCount("acme"); got != 2 {
		t.Errorf("fetches = %d, want the failed try to count", got)
	}
}

// A poll that finds nothing new confirms the copy, so a refusal right after it asks nothing.
func TestTenantPolicies_APollConfirmsTheCopy(t *testing.T) {
	f := newRefusalFixture(t)
	time.Sleep(pastRefusalAge)
	f.policies.Refresh(context.Background())

	f.allowed(t)

	if got := f.src.fetchCount("acme"); got != 2 {
		t.Errorf("fetches = %d, want the first load and the poll", got)
	}
}
