// Package identityproxy holds the platform tokens the enforcement proxy
// injects into agent calls. The egress gateway in host mode attributes a
// request to a runtime instance and asks this package for that instance's
// platform JWT; the cache exchanges at the identity service when it holds none,
// refreshes ahead of expiry and drops the token of an instance whose binding
// changed (docs/adr/2026-12-15-docker-runtime.md, Decision 2).
//
// The agent never sees any token held here.
package identityproxy

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

const tracerName = "github.com/evoelsewhere/keelgate/backend/internal/identityproxy"

var (
	// ErrInstanceRefused is returned when the identity service refuses to
	// issue a token for the instance. The caller denies the request.
	ErrInstanceRefused = errors.New("identity refused a token for the instance")

	errSpanExchangeFailed = errors.New("instance token exchange failed")
)

// Default tunables; Config fields at zero fall back to them.
const (
	// exchangeTimeout bounds one token exchange, which outlives the request
	// that started it.
	exchangeTimeout = 10 * time.Second

	defaultRefreshThreshold = 60 * time.Second
	defaultPollInterval     = 15 * time.Second
	defaultIdleTTL          = 15 * time.Minute
	defaultBackoffInitial   = 500 * time.Millisecond
	defaultBackoffMax       = 30 * time.Second
	defaultRefusedTTL       = 5 * time.Second
	defaultNegativeTTL      = 5 * time.Minute
)

// Config holds the tunables of the token cache and the delegation cache.
type Config struct {
	// RefreshThreshold is how far before expiry a token is exchanged again.
	RefreshThreshold time.Duration
	// PollInterval is how often idle entries are evicted.
	PollInterval time.Duration
	// IdleTTL evicts the token of an instance that made no request for this long.
	IdleTTL time.Duration
	// BackoffInitial and BackoffMax bound the retry interval after a failed exchange.
	BackoffInitial time.Duration
	BackoffMax     time.Duration
	// RefusedTTL is how long a refusal by identity is remembered, so a
	// refused instance cannot make the proxy hammer identity.
	RefusedTTL time.Duration
	// DelegationNegativeTTL is how long "no delegation for this run"
	// (autonomous) is cached before identity is asked again
	// (docs/adr/2026-07-23-delegated-agent-identity.md, Decision 4).
	DelegationNegativeTTL time.Duration
}

func (c Config) withDefaults() Config {
	setDuration := func(v *time.Duration, def time.Duration) {
		if *v <= 0 {
			*v = def
		}
	}
	setDuration(&c.RefreshThreshold, defaultRefreshThreshold)
	setDuration(&c.PollInterval, defaultPollInterval)
	setDuration(&c.IdleTTL, defaultIdleTTL)
	setDuration(&c.BackoffInitial, defaultBackoffInitial)
	setDuration(&c.BackoffMax, defaultBackoffMax)
	setDuration(&c.RefusedTTL, defaultRefusedTTL)
	setDuration(&c.DelegationNegativeTTL, defaultNegativeTTL)
	return c
}

// instanceExchanger is the identity call the cache makes. *identity.Client satisfies it.
type instanceExchanger interface {
	ExchangeInstance(ctx context.Context, bearer string, ref identityclient.InstanceRef) (token string, expiry time.Time, err error)
}

// bearerSource supplies the proxy's own SYSTEM token, the credential of every identity call.
type bearerSource func(ctx context.Context) (string, error)

type tokenKey struct{ tenant, instance string }

// tokenEntry is the cached token of one instance. Its mutex serializes the
// exchange, so concurrent requests of one instance wait for a single call.
type tokenEntry struct {
	mu         sync.Mutex
	token      string
	expiry     time.Time
	generation int64
	nextRetry  time.Time
	backoff    time.Duration
	failure    error
	lastUsed   atomic.Int64 // unix nanoseconds
}

// InstanceTokens caches the platform token of each runtime instance.
type InstanceTokens struct {
	exchanger instanceExchanger
	bearer    bearerSource
	logger    logging.Logger
	tracer    trace.Tracer
	cfg       Config

	mu      sync.Mutex
	entries map[tokenKey]*tokenEntry

	now func() time.Time // test seam
}

// NewInstanceTokens builds the cache. bearer returns the proxy's SYSTEM token.
func NewInstanceTokens(exchanger instanceExchanger, bearer func(context.Context) (string, error), logger logging.Logger, cfg Config) *InstanceTokens {
	return &InstanceTokens{
		exchanger: exchanger,
		bearer:    bearer,
		logger:    logger,
		tracer:    otel.Tracer(tracerName),
		cfg:       cfg.withDefaults(),
		entries:   make(map[tokenKey]*tokenEntry),
		now:       time.Now,
	}
}

func (t *InstanceTokens) entry(k tokenKey) *tokenEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.entries[k]
	if !ok {
		e = &tokenEntry{}
		t.entries[k] = e
	}
	return e
}

// Token returns the platform token of inst. A token cached for an older
// generation of the instance is never returned: a bind changes the identity,
// so the new generation is exchanged first. Within the refresh threshold of
// expiry the token is exchanged again, and a still-valid token is kept when the
// exchange fails. With no valid token an exchange failure is returned and the
// caller must deny the request.
func (t *InstanceTokens) Token(ctx context.Context, inst agentsclient.Instance) (string, error) {
	e := t.entry(tokenKey{inst.TenantID, inst.ID})
	e.mu.Lock()
	defer e.mu.Unlock()

	now := t.now()
	e.lastUsed.Store(now.UnixNano())
	valid := e.token != "" && e.generation == inst.Generation && now.Before(e.expiry)
	if valid && now.Add(t.cfg.RefreshThreshold).Before(e.expiry) {
		return e.token, nil
	}
	if now.Before(e.nextRetry) {
		if valid {
			return e.token, nil
		}
		return "", e.failure
	}

	// The exchange serves every request of the instance that waits for it, so it
	// does not end with the one that started it.
	exchangeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), exchangeTimeout)
	defer cancel()
	tok, expiry, err := t.exchange(exchangeCtx, inst)
	if err != nil {
		t.recordFailure(ctx, e, now, err)
		if valid {
			t.logger.Warn(ctx, "token refresh failed, serving the cached token until it expires",
				logging.Field{Key: "instance_id", Value: inst.ID},
				logging.Field{Key: "error", Value: err.Error()})
			return e.token, nil
		}
		return "", e.failure
	}
	e.token, e.expiry, e.generation = tok, expiry, inst.Generation
	e.nextRetry, e.backoff, e.failure = time.Time{}, 0, nil
	return tok, nil
}

func (t *InstanceTokens) exchange(ctx context.Context, inst agentsclient.Instance) (string, time.Time, error) {
	ctx, span := t.tracer.Start(ctx, "identityproxy.ExchangeInstance", trace.WithSpanKind(trace.SpanKindInternal))
	defer span.End()

	bearer, err := t.bearer(ctx)
	if err != nil {
		observability.RecordFailure(span, err, errSpanExchangeFailed)
		return "", time.Time{}, fmt.Errorf("component token for the exchange: %w", err)
	}
	tok, expiry, err := t.exchanger.ExchangeInstance(ctx, bearer, identityclient.InstanceRef{
		ID: inst.ID, TenantID: inst.TenantID, Addr: inst.Addr,
	})
	if err != nil {
		observability.RecordFailure(span, err, errSpanExchangeFailed)
		return "", time.Time{}, err
	}
	span.SetStatus(codes.Ok, "")
	return tok, expiry, nil
}

// recordFailure sets the retry gate of a failed exchange. A refusal waits a
// fixed short time. Any other failure backs off exponentially.
func (t *InstanceTokens) recordFailure(ctx context.Context, e *tokenEntry, now time.Time, err error) {
	if errors.Is(err, identityclient.ErrExchangeRefused) {
		e.failure = fmt.Errorf("%w: %w", ErrInstanceRefused, err)
		e.nextRetry = now.Add(t.cfg.RefusedTTL)
		return
	}
	e.failure = fmt.Errorf("exchange instance token: %w", err)
	switch {
	case e.backoff <= 0:
		e.backoff = t.cfg.BackoffInitial
	default:
		e.backoff = min(e.backoff*2, t.cfg.BackoffMax)
	}
	e.nextRetry = now.Add(e.backoff)
	t.logger.Warn(ctx, "instance token exchange failed",
		logging.Field{Key: "error", Value: err.Error()},
		logging.Field{Key: "retry_in_ms", Value: e.backoff.Milliseconds()})
}

// Invalidate drops the token of an instance that was removed or rebound.
func (t *InstanceTokens) Invalidate(tenant, instanceID string) {
	t.mu.Lock()
	delete(t.entries, tokenKey{tenant, instanceID})
	t.mu.Unlock()
}

// Len reports how many instances hold an entry.
func (t *InstanceTokens) Len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.entries)
}

// Run evicts the entries of instances idle for Config.IdleTTL until ctx is canceled.
func (t *InstanceTokens) Run(ctx context.Context) {
	ticker := time.NewTicker(t.cfg.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			t.evictIdle()
		}
	}
}

func (t *InstanceTokens) evictIdle() {
	cutoff := t.now().Add(-t.cfg.IdleTTL).UnixNano()
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, e := range t.entries {
		if e.lastUsed.Load() < cutoff {
			delete(t.entries, k)
		}
	}
}
