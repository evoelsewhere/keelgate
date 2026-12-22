package egressgw

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/bundle"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/grants"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/routes"
)

// ── fixtures: real tenant bundles, a real JWKS, the real authz.rego ───────────

type policyFixture struct {
	key      *rsa.PrivateKey
	jwks     *httptest.Server
	jwksHits atomic.Int32
}

func newPolicyFixture(t testing.TB) *policyFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &policyFixture{key: key}
	jwks, _ := json.Marshal(map[string]any{"keys": []map[string]any{{
		"kty": "RSA", "use": "sig", "alg": "RS256",
		"n": base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
	}}})
	f.jwks = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f.jwksHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(jwks)
	}))
	t.Cleanup(f.jwks.Close)
	return f
}

// bundleFor compiles a tenant's real bundle with the given agent grants. The JWKS
// URL names identity:8080, which only resolves through the proxy's redial.
func (f *policyFixture) bundleFor(t testing.TB, tenant string, grantsFor ...*grants.Grant) []byte {
	t.Helper()
	store := routes.NewStore()
	store.Replace([]*routes.Registration{{Service: "inference-gateway", Routes: []routes.RouteScope{
		{PathPrefix: "/v1/chat/completions", Method: "POST", RequiredScope: "inference:invoke"},
	}}})
	compiler := bundle.NewCompiler(bundle.Config{JWKSURL: "http://identity:8080/jwks", Issuer: "keelgate", Audience: "keelgate-platform"}, store)
	cached, err := compiler.Compile(tenant, grantsFor, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("compile the bundle of %s: %v", tenant, err)
	}
	return cached.Data
}

func agentGrant(tenant, agent string, scopes ...string) *grants.Grant {
	return &grants.Grant{TenantID: tenant, PrincipalType: grants.PrincipalTypeAgent, PrincipalID: agent, Scopes: scopes}
}

// token signs the platform token of an agent principal.
func (f *policyFixture) token(t testing.TB, tenant, agent string) string {
	t.Helper()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"sub": agent, "iss": "keelgate", "aud": jwt.ClaimStrings{"keelgate-platform"},
		"exp":      time.Now().Add(time.Hour).Unix(),
		"keelgate": map[string]any{"tenant_id": tenant, "principal_type": "AGENT"},
	}).SignedString(f.key)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

// platformInput is the decision input of a platform request carrying the token.
func platformInput(method, path, bearer string) map[string]any {
	return map[string]any{"attributes": map[string]any{"request": map[string]any{"http": map[string]any{
		"method": method, "path": path, "host": "inference-gateway:8081",
		"headers": map[string]string{"authorization": "Bearer " + bearer},
	}}}}
}

// connectInput is the decision input of a CONNECT to host:443.
func connectInput(host, bearer string) map[string]any {
	return map[string]any{"attributes": map[string]any{"request": map[string]any{"http": map[string]any{
		"method": "CONNECT", "path": host + ":443", "host": host + ":443",
		"headers": map[string]string{"authorization": "Bearer " + bearer},
	}}}}
}

// bundleServer serves bundles by tenant and counts the downloads.
type bundleServer struct {
	mu      sync.Mutex
	bundles map[string]*policyclient.TenantBundle
	err     error
	fetches map[string]int
	etags   []string
	delay   time.Duration
}

func (b *bundleServer) FetchTenantBundle(_ context.Context, tenant, etag string) (*policyclient.TenantBundle, error) {
	if b.delay > 0 {
		time.Sleep(b.delay)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.fetches == nil {
		b.fetches = map[string]int{}
	}
	b.fetches[tenant]++
	b.etags = append(b.etags, etag)
	if b.err != nil {
		return nil, b.err
	}
	got, ok := b.bundles[tenant]
	if !ok {
		return nil, policyclient.ErrBundleNotFound
	}
	if etag != "" && etag == got.ETag {
		return nil, nil
	}
	return got, nil
}

func (b *bundleServer) set(tenant string, data []byte, etag string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.bundles == nil {
		b.bundles = map[string]*policyclient.TenantBundle{}
	}
	b.bundles[tenant] = &policyclient.TenantBundle{Data: data, ETag: etag}
}

func (b *bundleServer) fetchCount(tenant string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.fetches[tenant]
}

func (f *policyFixture) policies(t *testing.T, src *bundleServer) *TenantPolicies {
	t.Helper()
	// identity:8080 is the proxy itself on a tenant network; the evaluator dials the real service.
	dial := map[string]string{"identity:8080": strings.TrimPrefix(f.jwks.URL, "http://")}
	return NewTenantPolicies(src, dial, 0, 0, quietLogger())
}

// ── decisions ─────────────────────────────────────────────────────────────────

func TestTenantPolicies_AllowsAGrantedRouteAndDeniesTheRest(t *testing.T) {
	f := newPolicyFixture(t)
	src := &bundleServer{}
	src.set("acme", f.bundleFor(t, "acme", agentGrant("acme", "agent:acme/coder", "inference:invoke")), `"r1"`)
	p := f.policies(t, src)
	coder := f.token(t, "acme", "agent:acme/coder")
	other := f.token(t, "acme", "agent:acme/other")

	allow, err := p.Decide(context.Background(), "acme", platformInput("POST", "/v1/chat/completions", coder))
	if err != nil || !allow.Allow {
		t.Fatalf("granted agent: %+v, %v; want allow", allow, err)
	}
	if deny, err := p.Decide(context.Background(), "acme", platformInput("POST", "/v1/chat/completions", other)); err != nil || deny.Allow {
		t.Errorf("agent with no grant: %+v, %v; want deny", deny, err)
	}
	if deny, err := p.Decide(context.Background(), "acme", platformInput("POST", "/v1/unregistered", coder)); err != nil || deny.Allow {
		t.Errorf("unregistered route: %+v, %v; want deny", deny, err)
	}
	if deny, err := p.Decide(context.Background(), "acme", platformInput("POST", "/v1/chat/completions", "not-a-jwt")); err != nil || deny.Allow {
		t.Errorf("garbage token: %+v, %v; want deny", deny, err)
	}
}

// The egress posture of a CONNECT is a rule of the same document, so it needs no second policy.
func TestTenantPolicies_DecidesTheEgressPostureOfAConnect(t *testing.T) {
	f := newPolicyFixture(t)
	src := &bundleServer{}
	src.set("acme", f.bundleFor(t, "acme", agentGrant("acme", "agent:acme/coder", "egress:api.github.com:connect")), `"r1"`)
	p := f.policies(t, src)
	coder := f.token(t, "acme", "agent:acme/coder")

	if v, err := p.Decide(context.Background(), "acme", connectInput("api.github.com", coder)); err != nil || !v.Allow {
		t.Errorf("CONNECT to the granted host: %+v, %v; want allow", v, err)
	}
	if v, err := p.Decide(context.Background(), "acme", connectInput("evil.example.com", coder)); err != nil || v.Allow {
		t.Errorf("CONNECT to another host: %+v, %v; want deny", v, err)
	}
}

// A deny for tenant A cannot be reached through tenant B's bundle: each tenant is
// decided by its own bundle only, whatever token or tenant the request carries.
func TestTenantPolicies_TenantsAreDecidedByTheirOwnBundleOnly(t *testing.T) {
	f := newPolicyFixture(t)
	src := &bundleServer{}
	// Tenant A grants its agent nothing. Tenant B grants the same-named agent everything.
	src.set("a", f.bundleFor(t, "a", agentGrant("a", "agent:a/coder", "inference:other")), `"a1"`)
	src.set("b", f.bundleFor(t, "b",
		agentGrant("b", "agent:b/coder", "inference:invoke", "egress:*:connect"),
		agentGrant("b", "agent:a/coder", "inference:invoke", "egress:*:connect")), `"b1"`)
	p := f.policies(t, src)

	tokenA := f.token(t, "a", "agent:a/coder")
	tokenB := f.token(t, "b", "agent:b/coder")
	chat := func(tok string) map[string]any { return platformInput("POST", "/v1/chat/completions", tok) }

	// Tenant B's agent is allowed in B, and the same decision is not reachable for A's agent through A.
	if v, err := p.Decide(context.Background(), "b", chat(tokenB)); err != nil || !v.Allow {
		t.Fatalf("B's agent in B: %+v, %v; want allow", v, err)
	}
	if v, err := p.Decide(context.Background(), "a", chat(tokenA)); err != nil || v.Allow {
		t.Errorf("A's agent in A: %+v, %v; want deny: A's bundle grants it nothing for this route", v, err)
	}
	// B's agent presented to A's policy is denied: A's bundle holds no grant for it.
	if v, err := p.Decide(context.Background(), "a", chat(tokenB)); err != nil || v.Allow {
		t.Errorf("B's token in A's policy: %+v, %v; want deny", v, err)
	}
	// A's agent, which B's bundle names in a grant, is denied egress in A.
	if v, err := p.Decide(context.Background(), "a", connectInput("github.com", tokenA)); err != nil || v.Allow {
		t.Errorf("A's CONNECT in A: %+v, %v; want deny", v, err)
	}
	// An unknown tenant has no bundle and so no policy to borrow.
	if _, err := p.Decide(context.Background(), "c", chat(tokenB)); !errors.Is(err, ErrNoTenantPolicy) {
		t.Errorf("unknown tenant: err = %v, want ErrNoTenantPolicy", err)
	}
	if p.Loaded() != 2 {
		t.Errorf("%d tenants loaded, want 2", p.Loaded())
	}
}

// ── fail closed ───────────────────────────────────────────────────────────────

func TestTenantPolicies_FailsClosedWithNoBundle(t *testing.T) {
	f := newPolicyFixture(t)
	p := f.policies(t, &bundleServer{})
	tok := f.token(t, "acme", "agent:acme/coder")

	v, err := p.Decide(context.Background(), "acme", platformInput("POST", "/v1/chat/completions", tok))
	if !errors.Is(err, ErrNoTenantPolicy) || v.Allow {
		t.Fatalf("Decide = %+v, %v; want ErrNoTenantPolicy and no allow", v, err)
	}
	if p.Loaded() != 0 {
		t.Errorf("a tenant with no bundle was recorded as loaded")
	}
}

func TestTenantPolicies_FailsClosedWhenTheBundleCannotBeFetchedOrCompiled(t *testing.T) {
	f := newPolicyFixture(t)
	tok := f.token(t, "acme", "agent:acme/coder")

	down := &bundleServer{err: errors.New("policy service down")}
	if v, err := f.policies(t, down).Decide(context.Background(), "acme", platformInput("POST", "/v1/chat/completions", tok)); !errors.Is(err, ErrPolicyUnavailable) || v.Allow {
		t.Errorf("fetch failure: %+v, %v; want ErrPolicyUnavailable", v, err)
	}

	broken := &bundleServer{}
	broken.set("acme", []byte("not a bundle"), `"x"`)
	if v, err := f.policies(t, broken).Decide(context.Background(), "acme", platformInput("POST", "/v1/chat/completions", tok)); !errors.Is(err, ErrPolicyUnavailable) || v.Allow {
		t.Errorf("a bundle that does not compile: %+v, %v; want ErrPolicyUnavailable", v, err)
	}
}

// A failed poll keeps the last good bundle in force, and a removed bundle drops the tenant.
func TestTenantPolicies_RefreshKeepsTheLastGoodBundle(t *testing.T) {
	f := newPolicyFixture(t)
	src := &bundleServer{}
	good := f.bundleFor(t, "acme", agentGrant("acme", "agent:acme/coder", "inference:invoke"))
	src.set("acme", good, `"r1"`)
	p := f.policies(t, src)
	tok := f.token(t, "acme", "agent:acme/coder")
	chat := platformInput("POST", "/v1/chat/completions", tok)
	if v, err := p.Decide(context.Background(), "acme", chat); err != nil || !v.Allow {
		t.Fatalf("initial: %+v, %v", v, err)
	}

	src.mu.Lock()
	src.err = errors.New("policy service down")
	src.mu.Unlock()
	p.Refresh(context.Background())
	if v, err := p.Decide(context.Background(), "acme", chat); err != nil || !v.Allow {
		t.Fatalf("after a failed poll: %+v, %v; want the last good bundle to stay in force", v, err)
	}

	// A new revision with fewer grants replaces it.
	src.mu.Lock()
	src.err = nil
	src.mu.Unlock()
	src.set("acme", f.bundleFor(t, "acme", agentGrant("acme", "agent:acme/coder", "inference:other")), `"r2"`)
	p.Refresh(context.Background())
	if v, err := p.Decide(context.Background(), "acme", chat); err != nil || v.Allow {
		t.Fatalf("after the new revision: %+v, %v; want deny", v, err)
	}

	// The bundle is gone: the tenant is denied from then on.
	src.mu.Lock()
	delete(src.bundles, "acme")
	src.mu.Unlock()
	p.Refresh(context.Background())
	if _, err := p.Decide(context.Background(), "acme", chat); !errors.Is(err, ErrNoTenantPolicy) {
		t.Fatalf("after the bundle was removed: err = %v, want ErrNoTenantPolicy", err)
	}
}

// ── cost: the prepared query is built once per bundle ─────────────────────────

func TestTenantPolicies_ReusesThePreparedQueryPerTenant(t *testing.T) {
	f := newPolicyFixture(t)
	src := &bundleServer{}
	src.set("a", f.bundleFor(t, "a", agentGrant("a", "agent:a/coder", "inference:invoke")), `"a1"`)
	src.set("b", f.bundleFor(t, "b", agentGrant("b", "agent:b/coder", "inference:invoke")), `"b1"`)
	p := f.policies(t, src)
	tokA, tokB := f.token(t, "a", "agent:a/coder"), f.token(t, "b", "agent:b/coder")

	for range 25 {
		if _, err := p.Decide(context.Background(), "a", platformInput("POST", "/v1/chat/completions", tokA)); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Decide(context.Background(), "b", platformInput("POST", "/v1/chat/completions", tokB)); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.compiles.Load(); got != 2 {
		t.Errorf("compiled %d bundles for 50 decisions of 2 tenants, want 2", got)
	}
	if src.fetchCount("a") != 1 || src.fetchCount("b") != 1 {
		t.Errorf("downloads a=%d b=%d, want one each", src.fetchCount("a"), src.fetchCount("b"))
	}
	p.mu.RLock()
	first := p.tenants["a"]
	p.mu.RUnlock()
	if _, err := p.Decide(context.Background(), "a", platformInput("POST", "/v1/chat/completions", tokA)); err != nil {
		t.Fatal(err)
	}
	p.mu.RLock()
	same := p.tenants["a"] == first
	p.mu.RUnlock()
	if !same {
		t.Error("the prepared query of tenant a was replaced by a decision")
	}

	// An unchanged bundle is not compiled again on refresh, and the poll sends its revision.
	p.Refresh(context.Background())
	if got := p.compiles.Load(); got != 2 {
		t.Errorf("compiled %d bundles after an unchanged refresh, want 2", got)
	}
	if last := src.etags[len(src.etags)-1]; last != `"a1"` && last != `"b1"` {
		t.Errorf("the poll sent If-None-Match %q, want the loaded revision", last)
	}
}

// The token check fetches the JWKS once and serves later decisions from the cache,
// through the redial that stands in for the identity alias.
func TestTenantPolicies_TheJWKSIsFetchedOnceAndRedialed(t *testing.T) {
	f := newPolicyFixture(t)
	src := &bundleServer{}
	src.set("acme", f.bundleFor(t, "acme", agentGrant("acme", "agent:acme/coder", "inference:invoke")), `"r1"`)
	p := f.policies(t, src)
	tok := f.token(t, "acme", "agent:acme/coder")

	for range 20 {
		if v, err := p.Decide(context.Background(), "acme", platformInput("POST", "/v1/chat/completions", tok)); err != nil || !v.Allow {
			t.Fatalf("Decide = %+v, %v", v, err)
		}
	}
	if hits := f.jwksHits.Load(); hits != 1 {
		t.Errorf("the JWKS was fetched %d times for 20 decisions, want 1", hits)
	}
}

func TestTenantPolicies_ConcurrentFirstRequestsShareOneDownload(t *testing.T) {
	f := newPolicyFixture(t)
	src := &bundleServer{delay: 50 * time.Millisecond}
	src.set("acme", f.bundleFor(t, "acme", agentGrant("acme", "agent:acme/coder", "inference:invoke")), `"r1"`)
	p := f.policies(t, src)
	tok := f.token(t, "acme", "agent:acme/coder")

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, err := p.Decide(context.Background(), "acme", platformInput("POST", "/v1/chat/completions", tok)); err != nil || !v.Allow {
				t.Errorf("Decide = %+v, %v", v, err)
			}
		}()
	}
	wg.Wait()
	if src.fetchCount("acme") != 1 || p.compiles.Load() != 1 {
		t.Errorf("downloads %d, compiles %d; want one each", src.fetchCount("acme"), p.compiles.Load())
	}
}

func TestTenantPolicies_RunPollsAtARandomDelayAndStops(t *testing.T) {
	f := newPolicyFixture(t)
	src := &bundleServer{}
	src.set("acme", f.bundleFor(t, "acme", agentGrant("acme", "agent:acme/coder", "inference:invoke")), `"r1"`)
	p := f.policies(t, src)
	p.randDelay = func() time.Duration { return 10 * time.Millisecond }
	tok := f.token(t, "acme", "agent:acme/coder")
	if _, err := p.Decide(context.Background(), "acme", platformInput("POST", "/v1/chat/completions", tok)); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for src.fetchCount("acme") < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
	if src.fetchCount("acme") < 3 {
		t.Errorf("polled %d times, want repeated polls", src.fetchCount("acme"))
	}
}

func TestNewTenantPolicies_PollBounds(t *testing.T) {
	p := NewTenantPolicies(&bundleServer{}, nil, 0, 0, quietLogger())
	if p.pollMin != 30*time.Second || p.pollMax != 60*time.Second {
		t.Errorf("poll bounds %v..%v, want 30s..60s", p.pollMin, p.pollMax)
	}
	for range 100 {
		if d := p.randDelay(); d < 30*time.Second || d > 60*time.Second {
			t.Fatalf("delay %v outside 30s..60s", d)
		}
	}
}

// BenchmarkTenantPolicies_Decide measures a decision on a prepared query: the cost the request path pays.
func BenchmarkTenantPolicies_Decide(b *testing.B) {
	f := newPolicyFixture(b)
	src := &bundleServer{}
	src.set("acme", f.bundleFor(b, "acme", agentGrant("acme", "agent:acme/coder", "inference:invoke")), `"r1"`)
	p := NewTenantPolicies(src, map[string]string{"identity:8080": strings.TrimPrefix(f.jwks.URL, "http://")}, 0, 0, quietLogger())
	input := platformInput("POST", "/v1/chat/completions", f.token(b, "acme", "agent:acme/coder"))
	if _, err := p.Decide(context.Background(), "acme", input); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		if _, err := p.Decide(context.Background(), "acme", input); err != nil {
			b.Fatal(err)
		}
	}
}
