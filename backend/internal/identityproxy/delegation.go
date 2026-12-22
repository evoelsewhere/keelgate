package identityproxy

import (
	"context"
	"errors"
	"regexp"
	"sync"
	"time"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// Per-run delegation token attachment (docs/adr/2026-07-23-delegated-agent-identity.md,
// Decision 4). The proxy, already the platform-token injection point, also
// attaches X-Keelgate-Delegation-Token, selecting the run by:
//
//   - Path mode (a shared agent instance): the /run/{run_id} base-URL path
//     prefix the runners point every subprocess at.
//   - Sandbox mode (a per-run instance): the run the registry bound the
//     instance to, attached on ALL traffic whatever path the subprocess asserts.
//
// Retrieval is once per run and instance (cached), re-fetched as the token
// nears expiry. The identity endpoint re-signs from the live issuance record,
// so the jti stays stable while exp is always fresh. Attachment is NOT
// enforcement: revocation bites at the PEP via the JTI blocklist and live
// evaluation, so caching here is safe. A run with no delegation ("autonomous")
// is negative-cached with a modest TTL. A retrieval error other than not-found
// attaches nothing, which the fail-closed rego marker turns into a denial
// downstream, and retries with backoff on later requests.
//
// The cache is keyed by instance as well as run: identity releases a token only
// to an instance of the agent the delegation names, and a token fetched for one
// instance must never be attached to another instance's request.
//
// A container names its own run paths, so an instance holds a bounded number of
// entries, and an idle one is dropped.

// runPathPattern extracts the run id from a /run/{run_id}/… request path.
// Mirrors middleware.StripRunPrefix's pattern — the two must stay in lockstep
// or path-mode attachment and gateway stripping diverge (spurious fail-closed
// denials for one traffic class; see the ADR's Consequences).
var runPathPattern = regexp.MustCompile(`^/run/([A-Za-z0-9._-]{1,128})(/.*)$`)

// refreshFraction is the remaining-lifetime fraction below which the cached
// token is proactively re-fetched.
const refreshFraction = 0.2

// defaultDelegationFetchTimeout bounds one delegation retrieval.
const defaultDelegationFetchTimeout = 5 * time.Second

// maxRunsPerInstance is how many runs one instance holds an entry for. A shared
// agent instance serves a few runs at a time, and a dropped one costs a fetch.
const maxRunsPerInstance = 64

// delegationFetcher is the identity call that retrieves a run's delegation
// token. *identity.Client satisfies it.
type delegationFetcher interface {
	GetDelegationForRun(ctx context.Context, bearer string, ref identityclient.InstanceRef, runID string) (*identityclient.DelegationToken, error)
}

type delegationKey struct{ instance, run string }

// delegationEntry is the cached delegation state of one run on one instance.
// Its mutex serializes retrieval, so concurrent requests wait for one call.
type delegationEntry struct {
	mu sync.Mutex

	token     string
	fetchedAt time.Time
	exp       time.Time

	none      bool // negative cache: run is autonomous (or issuance revoked)
	noneUntil time.Time

	nextRetry time.Time // backoff gate after a retrieval error
	backoff   time.Duration

	lastUsed time.Time // guarded by DelegationManager.mu, not by mu
}

// DelegationManager owns the per-run delegation token cache. Safe for
// concurrent use from all request handlers.
type DelegationManager struct {
	fetcher delegationFetcher
	bearer  bearerSource
	logger  logging.Logger

	negativeTTL    time.Duration
	backoffInitial time.Duration
	backoffMax     time.Duration
	fetchTimeout   time.Duration
	idleTTL        time.Duration
	pollInterval   time.Duration

	mu      sync.Mutex
	entries map[delegationKey]*delegationEntry

	now func() time.Time // test seam
}

// NewDelegationManager builds the manager. bearer returns the proxy's SYSTEM token.
func NewDelegationManager(fetcher delegationFetcher, bearer func(context.Context) (string, error), logger logging.Logger, cfg Config) *DelegationManager {
	cfg = cfg.withDefaults()
	return &DelegationManager{
		fetcher:        fetcher,
		bearer:         bearer,
		logger:         logger,
		negativeTTL:    cfg.DelegationNegativeTTL,
		backoffInitial: cfg.BackoffInitial,
		backoffMax:     cfg.BackoffMax,
		fetchTimeout:   defaultDelegationFetchTimeout,
		idleTTL:        cfg.IdleTTL,
		pollInterval:   cfg.PollInterval,
		entries:        make(map[delegationKey]*delegationEntry),
		now:            time.Now,
	}
}

// RunID selects the run a request belongs to. A sandbox instance serves
// exactly one run, so the registry's run wins over whatever the subprocess
// puts in the path. A shared agent instance names its run in the /run/{run_id}
// path prefix. "" means the request belongs to no run.
func RunID(inst agentsclient.Instance, path string) string {
	if inst.Kind == agentsclient.InstanceKindSandbox && inst.RunID != "" {
		return inst.RunID
	}
	if matches := runPathPattern.FindStringSubmatch(path); matches != nil {
		return matches[1]
	}
	return ""
}

// TokenFor resolves the delegation token to attach to a request of inst with
// the given path. ok=false means attach nothing: the request belongs to no run,
// the run is autonomous (negative-cached) or retrieval is failing, which
// fails closed downstream.
func (m *DelegationManager) TokenFor(ctx context.Context, inst agentsclient.Instance, path string) (string, bool) {
	runID := RunID(inst, path)
	if runID == "" {
		return "", false
	}
	e := m.entry(delegationKey{inst.ID, runID})
	e.mu.Lock()
	defer e.mu.Unlock()

	now := m.now()

	// A valid cached token is attached. Near expiry it is re-fetched, and the
	// still-valid token keeps being served when that fails.
	if e.token != "" && now.Before(e.exp) {
		lifetime := e.exp.Sub(e.fetchedAt)
		if lifetime > 0 && float64(e.exp.Sub(now)) < float64(lifetime)*refreshFraction {
			m.fetchLocked(ctx, inst, runID, e, now)
		}
		if e.token != "" && now.Before(e.exp) {
			return e.token, true
		}
		return "", false
	}

	// Negative cache: recently confirmed autonomous.
	if e.none && now.Before(e.noneUntil) {
		return "", false
	}

	m.fetchLocked(ctx, inst, runID, e, now)
	if e.token != "" && now.Before(e.exp) {
		return e.token, true
	}
	return "", false
}

func (m *DelegationManager) entry(k delegationKey) *delegationEntry {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[k]
	if !ok {
		m.makeRoomLocked(k.instance)
		e = &delegationEntry{}
		m.entries[k] = e
	}
	e.lastUsed = now
	return e
}

// makeRoomLocked drops the instance's entry used longest ago when the instance
// holds as many as it may. The caller holds m.mu.
func (m *DelegationManager) makeRoomLocked(instance string) {
	var oldest delegationKey
	var usedAt time.Time
	held := 0
	for k, e := range m.entries {
		if k.instance != instance {
			continue
		}
		held++
		if held == 1 || e.lastUsed.Before(usedAt) {
			oldest, usedAt = k, e.lastUsed
		}
	}
	if held >= maxRunsPerInstance {
		delete(m.entries, oldest)
	}
}

// Len reports how many runs hold an entry.
func (m *DelegationManager) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries)
}

// Run evicts the entries of runs idle for Config.IdleTTL until ctx is canceled.
func (m *DelegationManager) Run(ctx context.Context) {
	ticker := time.NewTicker(m.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.evictIdle()
		}
	}
}

func (m *DelegationManager) evictIdle() {
	cutoff := m.now().Add(-m.idleTTL)
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, e := range m.entries {
		if e.lastUsed.Before(cutoff) {
			delete(m.entries, k)
		}
	}
}

// Forget drops everything cached for an instance that was removed or rebound.
func (m *DelegationManager) Forget(instanceID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k := range m.entries {
		if k.instance == instanceID {
			delete(m.entries, k)
		}
	}
}

// fetchLocked retrieves the run's token and records the outcome. The caller
// holds the entry mutex, unless the backoff gate is closed, which it honors.
func (m *DelegationManager) fetchLocked(ctx context.Context, inst agentsclient.Instance, runID string, e *delegationEntry, now time.Time) {
	if now.Before(e.nextRetry) {
		return
	}
	// The retrieval serves every request of the run that waits for it, so it does
	// not end with the one that started it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), m.fetchTimeout)
	defer cancel()

	var tok *identityclient.DelegationToken
	bearer, err := m.bearer(ctx)
	if err == nil {
		tok, err = m.fetcher.GetDelegationForRun(ctx, bearer, identityclient.InstanceRef{ID: inst.ID, TenantID: inst.TenantID, Addr: inst.Addr}, runID)
	}
	m.recordLocked(ctx, runID, e, now, tok, err)
}

// recordLocked applies a retrieval outcome to the entry.
func (m *DelegationManager) recordLocked(ctx context.Context, runID string, e *delegationEntry, now time.Time, tok *identityclient.DelegationToken, err error) {
	switch {
	case err == nil:
		e.token = tok.DelegationToken
		e.fetchedAt = now
		e.exp = now.Add(time.Duration(tok.ExpiresIn) * time.Second)
		e.none, e.noneUntil = false, time.Time{}
		e.nextRetry, e.backoff = time.Time{}, 0

	case errors.Is(err, identityclient.ErrDelegationNotFound):
		// Autonomous run (or revoked issuance): cache the absence so the next
		// requests skip the lookup. A token already cached is dropped: a revoked
		// issuance yields nothing on refresh, fail closed.
		e.token = ""
		e.none, e.noneUntil = true, now.Add(m.negativeTTL)
		e.nextRetry, e.backoff = time.Time{}, 0

	default:
		// Retrieval error: do not attach (fail closed downstream), retry with
		// exponential backoff on later requests.
		if e.backoff <= 0 {
			e.backoff = m.backoffInitial
		} else {
			e.backoff = min(e.backoff*2, m.backoffMax)
		}
		e.nextRetry = now.Add(e.backoff)
		m.logger.Warn(ctx, "delegation token retrieval failed, attaching nothing (fail closed downstream)",
			logging.Field{Key: "run_id", Value: runID},
			logging.Field{Key: "error", Value: err.Error()},
			logging.Field{Key: "retry_in_ms", Value: e.backoff.Milliseconds()},
		)
	}
}
