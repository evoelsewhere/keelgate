package egressgw

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/open-policy-agent/opa/v1/bundle"
	"github.com/open-policy-agent/opa/v1/rego"
	"github.com/open-policy-agent/opa/v1/topdown"
	"github.com/open-policy-agent/opa/v1/topdown/cache"
	"golang.org/x/sync/singleflight"

	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// The enforcement proxy decides every request itself
// (docs/adr/2026-12-15-docker-runtime.md, Amendment 1). It loads each tenant's
// policy bundle from the policy service and evaluates keelgate.authz in-process
// with the OPA library. The platform request, the MCP and route checks and the
// egress posture of a CONNECT are all rules of that one document, so a tenant is
// decided by its own bundle and by no other.

// decisionQuery is the decision the authz package makes: the allow rule and
// the reason rule that names the grant, egress host or denial behind it.
const decisionQuery = `x := {"allow": data.keelgate.authz.allow, "reason": data.keelgate.authz.reason}`

// PolicyVerdict is the outcome of one policy evaluation.
type PolicyVerdict struct {
	Allow bool
	// Reason names the rule behind the verdict, for example
	// "grant:inference:chat:use" or "deny:no_route_match".
	Reason string
}

var (
	// ErrNoTenantPolicy is returned for a tenant the policy service holds no
	// bundle for. The request is denied: a tenant with no policy is allowed nothing.
	ErrNoTenantPolicy = errors.New("no policy bundle for the tenant")
	// ErrPolicyUnavailable is returned when a tenant's bundle cannot be loaded
	// or evaluated. The request is denied and the proxy answers 503.
	ErrPolicyUnavailable = errors.New("tenant policy unavailable")
)

// Poll cadence of the bundle refresh: a delay drawn between the two for every
// round, so the proxies of many hosts do not poll together.
const (
	defaultPolicyPollMin = 30 * time.Second
	defaultPolicyPollMax = 60 * time.Second
)

// bundleFetcher downloads a tenant's bundle. *policy.Client satisfies it.
type bundleFetcher interface {
	FetchTenantBundle(ctx context.Context, tenantID, etag string) (*policyclient.TenantBundle, error)
}

// tenantPolicy is the compiled decision of one tenant's bundle.
type tenantPolicy struct {
	query    rego.PreparedEvalQuery
	etag     string
	digest   [sha256.Size]byte
	loadedAt time.Time
	// confirmedAt is when the proxy last asked for the bundle and the policy
	// service answered that this is it. Guarded by TenantPolicies.mu.
	confirmedAt time.Time
}

// TenantPolicies evaluates the authz policy of each tenant from its own bundle.
// A tenant's bundle is fetched on first use, polled for change, and compiled
// once into a prepared query that every decision of the tenant reuses. The last
// good bundle stays in force when a poll fails. A tenant with no bundle is denied.
// A denial is not made on a bundle older than policy.RefusalRefresh allows.
type TenantPolicies struct {
	fetcher bundleFetcher
	logger  logging.Logger
	pollMin time.Duration
	pollMax time.Duration

	// httpCache serves the JWKS fetch of the token check across decisions,
	// where the policy asks for it with force_cache.
	httpCache cache.InterQueryCache
	// roundTripper customizes the HTTP client of http.send, to dial services by
	// the names the control network resolves.
	roundTripper topdown.CustomizeRoundTripper

	mu      sync.RWMutex
	tenants map[string]*tenantPolicy
	flights singleflight.Group
	// refusals limits the refreshes asked for before a denial.
	refusals policy.RefusalRefresh

	// compiles counts the bundles compiled, so a test can show a query is reused.
	compiles atomic.Int64

	randDelay func() time.Duration // test seam
}

// NewTenantPolicies builds the evaluator over the policy service client.
// dial maps a host:port the policy data names, such as the identity JWKS URL,
// to the host:port the proxy reaches it at: on a tenant network the plain name
// of a platform service is the proxy itself. A zero pollMin or pollMax selects
// 30 s and 60 s.
func NewTenantPolicies(fetcher bundleFetcher, dial map[string]string, pollMin, pollMax time.Duration, logger logging.Logger) *TenantPolicies {
	if pollMin <= 0 {
		pollMin = defaultPolicyPollMin
	}
	if pollMax < pollMin {
		pollMax = max(pollMin, defaultPolicyPollMax)
	}
	// The default caching config: a size bound and the eviction period the library needs.
	cacheConfig, err := cache.ParseCachingConfig(nil)
	if err != nil {
		panic(fmt.Sprintf("default OPA cache config: %v", err))
	}
	p := &TenantPolicies{
		fetcher:   fetcher,
		logger:    logger,
		pollMin:   pollMin,
		pollMax:   pollMax,
		httpCache: cache.NewInterQueryCache(cacheConfig),
		tenants:   make(map[string]*tenantPolicy),
	}
	base := http.DefaultTransport.(*http.Transport).Clone()
	p.roundTripper = func(next *http.Transport) http.RoundTripper {
		// OPA passes the transport it would have used, or none.
		if next == nil {
			next = base
		}
		return &redialTransport{next: next, dial: dial}
	}
	p.randDelay = func() time.Duration {
		return pollMin + rand.N(pollMax-pollMin+1) // #nosec G404 -- poll jitter is not security-sensitive
	}
	return p
}

// redialTransport sends a request for one of the platform aliases to the address the proxy reaches it at.
type redialTransport struct {
	next http.RoundTripper
	dial map[string]string
}

func (t *redialTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if to, ok := t.dial[req.URL.Host]; ok {
		clone := req.Clone(req.Context())
		clone.URL.Host = to
		return t.next.RoundTrip(clone)
	}
	return t.next.RoundTrip(req)
}

// Decide evaluates the tenant's authz policy on input. Without a usable
// bundle it errors or denies: nothing is allowed by default.
func (p *TenantPolicies) Decide(ctx context.Context, tenant string, input any) (PolicyVerdict, error) {
	tp, err := p.policyFor(ctx, tenant)
	if err != nil {
		return PolicyVerdict{}, err
	}
	verdict, err := p.decide(ctx, tp, input)
	if err != nil || verdict.Allow {
		return verdict, err
	}
	// The grant that allows this may be newer than the copy.
	next := p.current(ctx, tenant, tp)
	switch next {
	case tp:
		return verdict, nil
	case nil:
		return PolicyVerdict{}, ErrNoTenantPolicy
	}
	return p.decide(ctx, next, input)
}

func (p *TenantPolicies) decide(ctx context.Context, tp *tenantPolicy, input any) (PolicyVerdict, error) {
	rs, err := tp.query.Eval(ctx,
		rego.EvalInput(input),
		rego.EvalInterQueryBuiltinCache(p.httpCache),
		rego.EvalHTTPRoundTripper(p.roundTripper),
	)
	if err != nil {
		return PolicyVerdict{}, fmt.Errorf("%w: evaluate: %w", ErrPolicyUnavailable, err)
	}
	return verdictOf(rs), nil
}

// current returns the tenant's policy for a caller that holds seen and is about
// to deny a request, after RefusalRefresh has had the policy service confirm it.
func (p *TenantPolicies) current(ctx context.Context, tenant string, seen *tenantPolicy) *tenantPolicy {
	if held := p.held(tenant); held != seen {
		return held
	}
	confirmedAt := func() time.Time {
		p.mu.RLock()
		defer p.mu.RUnlock()
		if tp := p.tenants[tenant]; tp != nil {
			return tp.confirmedAt
		}
		return time.Time{}
	}
	p.refusals.Run(ctx, tenant, confirmedAt, func(ctx context.Context) error {
		if tp := p.held(tenant); tp != nil {
			return p.refresh(ctx, tenant, tp)
		}
		return nil
	})
	return p.held(tenant)
}

// held returns the tenant's compiled policy, or nil.
func (p *TenantPolicies) held(tenant string) *tenantPolicy {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.tenants[tenant]
}

// install puts tp in force, unless a load that asked later already did.
func (p *TenantPolicies) install(tenant string, tp *tenantPolicy) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if held := p.tenants[tenant]; held == nil || !held.confirmedAt.After(tp.confirmedAt) {
		p.tenants[tenant] = tp
	}
}

// verdictOf reads the decision binding. An undefined or malformed result is a denial.
func verdictOf(rs rego.ResultSet) PolicyVerdict {
	if len(rs) == 0 {
		return PolicyVerdict{Reason: "deny:no_policy_result"}
	}
	decision, ok := rs[0].Bindings["x"].(map[string]any)
	if !ok {
		return PolicyVerdict{Reason: "deny:no_policy_result"}
	}
	allow, _ := decision["allow"].(bool)
	reason, _ := decision["reason"].(string)
	return PolicyVerdict{Allow: allow, Reason: reason}
}

// policyFor returns the tenant's compiled policy, loading it on first use.
// Concurrent first requests of a tenant share one download.
func (p *TenantPolicies) policyFor(ctx context.Context, tenant string) (*tenantPolicy, error) {
	if tp := p.held(tenant); tp != nil {
		return tp, nil
	}
	// The load outlives the request that started it: other requests wait on the flight.
	v, err, _ := p.flights.Do(tenant, func() (any, error) {
		return p.load(context.WithoutCancel(ctx), tenant)
	})
	if err != nil {
		return nil, err
	}
	return v.(*tenantPolicy), nil
}

// load downloads and compiles a tenant's bundle and installs it.
func (p *TenantPolicies) load(ctx context.Context, tenant string) (*tenantPolicy, error) {
	asked := time.Now()
	b, err := p.fetcher.FetchTenantBundle(ctx, tenant, "")
	switch {
	case errors.Is(err, policyclient.ErrBundleNotFound):
		return nil, ErrNoTenantPolicy
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrPolicyUnavailable, err)
	case b == nil:
		return nil, fmt.Errorf("%w: the service answered not modified to a first download", ErrPolicyUnavailable)
	}
	tp, err := p.compile(ctx, tenant, b)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPolicyUnavailable, err)
	}
	tp.confirmedAt = asked
	p.install(tenant, tp)
	return tp, nil
}

// compile prepares the decision query of a bundle. The query is built once and
// reused by every decision of the tenant.
func (p *TenantPolicies) compile(ctx context.Context, tenant string, b *policyclient.TenantBundle) (*tenantPolicy, error) {
	parsed, err := bundle.NewReader(bytes.NewReader(b.Data)).Read()
	if err != nil {
		return nil, fmt.Errorf("parse bundle: %w", err)
	}
	pq, err := rego.New(
		rego.Query(decisionQuery),
		rego.ParsedBundle(tenant, &parsed),
		rego.InterQueryBuiltinCache(p.httpCache),
	).PrepareForEval(ctx)
	if err != nil {
		return nil, fmt.Errorf("prepare the decision query: %w", err)
	}
	p.compiles.Add(1)
	return &tenantPolicy{query: pq, etag: b.ETag, digest: sha256.Sum256(b.Data), loadedAt: time.Now().UTC()}, nil
}

// Refresh polls every loaded tenant's bundle once. An unchanged bundle is not
// compiled again. A failed poll keeps the last good bundle in force and is logged.
// A tenant whose bundle is gone is dropped, so it is denied from then on.
func (p *TenantPolicies) Refresh(ctx context.Context) {
	p.mu.RLock()
	loaded := make(map[string]*tenantPolicy, len(p.tenants))
	maps.Copy(loaded, p.tenants)
	p.mu.RUnlock()

	for tenant, current := range loaded {
		// refresh logs its own failure, and the next round tries again.
		_ = p.refresh(ctx, tenant, current)
	}
}

// refresh polls one tenant's bundle, given the policy held for it.
func (p *TenantPolicies) refresh(ctx context.Context, tenant string, current *tenantPolicy) error {
	asked := time.Now()
	b, err := p.fetcher.FetchTenantBundle(ctx, tenant, current.etag)
	switch {
	case errors.Is(err, policyclient.ErrBundleNotFound):
		p.mu.Lock()
		delete(p.tenants, tenant)
		p.mu.Unlock()
		p.logger.Info(ctx, "tenant policy removed: the policy service holds no bundle",
			logging.Field{Key: "tenant_id", Value: tenant})
	case err != nil:
		p.logger.Warn(ctx, "tenant policy refresh failed, keeping the last good bundle",
			logging.Field{Key: "tenant_id", Value: tenant}, logging.Field{Key: "error", Value: err.Error()})
		return err
	case b == nil || sha256.Sum256(b.Data) == current.digest:
		p.mu.Lock()
		if asked.After(current.confirmedAt) {
			current.confirmedAt = asked
		}
		p.mu.Unlock()
	default:
		tp, err := p.compile(ctx, tenant, b)
		if err != nil {
			p.logger.Warn(ctx, "tenant policy did not compile, keeping the last good bundle",
				logging.Field{Key: "tenant_id", Value: tenant}, logging.Field{Key: "error", Value: err.Error()})
			return err
		}
		tp.confirmedAt = asked
		p.install(tenant, tp)
		p.logger.Info(ctx, "tenant policy reloaded",
			logging.Field{Key: "tenant_id", Value: tenant}, logging.Field{Key: "revision", Value: b.ETag})
	}
	return nil
}

// Run refreshes the loaded bundles at a random delay between the poll bounds, until ctx ends.
func (p *TenantPolicies) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(p.randDelay()):
			p.Refresh(ctx)
		}
	}
}

// Loaded reports how many tenants hold a compiled policy.
func (p *TenantPolicies) Loaded() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.tenants)
}
