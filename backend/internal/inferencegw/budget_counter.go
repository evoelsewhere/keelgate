package inferencegw

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	"github.com/redis/go-redis/v9"
)

const (
	// counterTTL is how long a counter filled from the usage log lives. An
	// increment does not extend it, so a counter that missed one is made good
	// within this time.
	counterTTL = 10 * time.Minute
	// categoryKeyTTL keeps an attribution counter for its whole period: the
	// usage log does not hold categories, so it cannot be filled again.
	categoryKeyTTL = 35 * 24 * time.Hour

	// cadenceWeekly is the canonical string for a weekly reset window, used
	// throughout the budget counter to avoid repeating the literal.
	cadenceWeekly  = "weekly"
	cadenceMonthly = "monthly"
	// cadenceRun is the window of a per-run ceiling, which never resets.
	cadenceRun = "run"
)

// SpendScopes describes which canonical counters apply to one request — the
// product of the caller's configured ceilings (from bundle data + JWT roles)
// and the request's identity context.
type SpendScopes struct {
	TenantID    string
	PrincipalID string
	// AgentCreatedAt is when the present agent of an agent principal was
	// created, and zero for any other principal. A new agent has the principal
	// ID of a deleted one with its slug, and must not go on with its counters.
	AgentCreatedAt time.Time
	// PrincipalWindows are the windows ("weekly"/"monthly") with configured
	// principal ceilings. The monthly counter is always written on increment
	// regardless (it feeds reporting), but only listed windows are read.
	PrincipalWindows []string
	// TenantWindow is the tenant cap's window ("" = no cap configured).
	TenantWindow string
	// PoolWindows maps pooled role name → its window, for the pooled role
	// budgets the caller's JWT asserts.
	PoolWindows map[string]string
	// RunID is the request's run identity ("" = none).
	RunID string
	// PerRunLimited reports a ceiling on each run, the agent's or, under
	// delegation, the delegator's.
	PerRunLimited bool
	// DelegatorID is the person a delegated request acts on behalf of, from
	// the VERIFIED delegation context ("" = not delegated). Their canonical
	// window counters are read and written alongside the agent's
	// (delegated-agent-identity ADR, Decision 5).
	DelegatorID string
	// DelegatorWindows are the windows with configured delegator ceilings.
	// Like PrincipalWindows, only listed windows are read; the delegator's
	// monthly counter is always written on increment (it feeds their
	// reporting and personal budget view).
	DelegatorWindows []string
}

// SpendCounter tracks canonical and attribution spend counters in Redis.
// All methods fail open: errors are returned so callers can log and continue.
type SpendCounter interface {
	// GetSpends reads every canonical counter named by scopes, rehydrating
	// misses from the usage repository (the DB is authoritative).
	GetSpends(ctx context.Context, scopes SpendScopes) (policy.BudgetSpends, error)

	// IncrementSpends adds amount to every applicable canonical counter
	// (principal windows, tenant, pools, run) and to each per-category
	// attribution counter, and returns the canonical counters after it. The
	// usage record of amount must be written first: a missing canonical counter
	// is filled from the log.
	IncrementSpends(ctx context.Context, scopes SpendScopes, categories []policy.BudgetCategory, amount float64) (policy.BudgetSpends, error)

	// GetCategorySpends returns the attributed spend per category, aligned to
	// the input slice. Missing counters read as 0.
	GetCategorySpends(ctx context.Context, tenantID, principalID string, categories []policy.BudgetCategory) ([]float64, error)
}

// redisOps is the narrow set of Redis commands used by RedisBudgetCounter.
type redisOps interface {
	Get(ctx context.Context, key string) *redis.StringCmd
	MGet(ctx context.Context, keys ...string) *redis.SliceCmd
	SetNX(ctx context.Context, key string, value any, expiration time.Duration) *redis.BoolCmd
	Eval(ctx context.Context, script string, keys []string, args ...any) *redis.Cmd
	IncrByFloat(ctx context.Context, key string, value float64) *redis.FloatCmd
	Expire(ctx context.Context, key string, expiration time.Duration) *redis.BoolCmd
}

// incrementIfPresent adds to a counter that exists and answers nil for one that
// does not, so that an increment never creates a counter that starts from one
// call. INCRBYFLOAT keeps the key's time to live.
const incrementIfPresent = `if redis.call('EXISTS', KEYS[1]) == 0 then return false end
return redis.call('INCRBYFLOAT', KEYS[1], ARGV[1])`

// RedisBudgetCounter implements SpendCounter using Redis. A canonical counter is
// a cache of the usage log: it is filled from the log, incremented while it
// lives and filled again after counterTTL.
//
// Key layout:
//
//	budget:principal:{tenant_id}:{principal_id}:{period}   canonical principal, per window
//	budget:principal:{tenant_id}:{principal_id}@{created}:{period}   the same for an agent, with its creation in microseconds
//	budget:tenant:{tenant_id}:{period}                     tenant rollup (all principals)
//	budget:rolepool:{tenant_id}:{role}:{period}            shared role pool
//	budget:run:{tenant_id}:{run_id}                        per-run
//	budget:category:{tenant_id}:{principal_id}:{source}:{id}:{period}   attribution (never enforced)
//
// Period strings are window-specific and collision-free: "2026-06" (monthly),
// "2026-W24" (ISO week, UTC). A person has the same principal ID in every tenant
// they belong to, so each key names its tenant. The second segment names the
// kind, so that no tenant or principal can form the key of another kind.
type RedisBudgetCounter struct {
	rdb redisOps
	// available reports Redis reachability. Nil means always available.
	available func() bool
	usage     InferenceUsageRepository
	logger    logging.Logger
}

// NewRedisBudgetCounter constructs a RedisBudgetCounter.
func NewRedisBudgetCounter(rc *storage.RedisClient, usage InferenceUsageRepository, logger logging.Logger) *RedisBudgetCounter {
	return &RedisBudgetCounter{rdb: rc.Client(), available: rc.Available, usage: usage, logger: logger}
}

// ── periods and keys ─────────────────────────────────────────────────────────

func periodForCadence(cadence string, t time.Time) string {
	u := t.UTC()
	switch cadence {
	case cadenceWeekly:
		y, w := u.ISOWeek()
		return fmt.Sprintf("%d-W%02d", y, w)
	case "quarterly":
		q := (int(u.Month())-1)/3 + 1
		return fmt.Sprintf("%d-Q%d", u.Year(), q)
	case "yearly":
		return fmt.Sprintf("%d", u.Year())
	default: // "monthly" and anything unrecognized
		return u.Format("2006-01")
	}
}

// periodStart returns the UTC start of the window containing t.
func periodStart(window string, t time.Time) time.Time {
	u := t.UTC()
	if window == cadenceWeekly {
		// ISO week starts Monday. Weekday() is 0=Sunday … 6=Saturday.
		offset := (int(u.Weekday()) + 6) % 7
		day := time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
		return day.AddDate(0, 0, -offset)
	}
	return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// periodEnd is when the window containing t resets.
func periodEnd(window string, t time.Time) time.Time {
	start := periodStart(window, t)
	if window == cadenceWeekly {
		return start.AddDate(0, 0, 7)
	}
	return start.AddDate(0, 1, 0)
}

func principalKey(tenantID, principalID, window string, t time.Time) string {
	return fmt.Sprintf("budget:principal:%s:%s:%s", tenantID, principalID, periodForCadence(window, t))
}

// counterOwner is the principal part of the caller's own counter keys.
func (s SpendScopes) counterOwner() string {
	if s.AgentCreatedAt.IsZero() {
		return s.PrincipalID
	}
	return fmt.Sprintf("%s@%d", s.PrincipalID, s.AgentCreatedAt.UnixMicro())
}

func tenantKey(tenantID, window string, t time.Time) string {
	return fmt.Sprintf("budget:tenant:%s:%s", tenantID, periodForCadence(window, t))
}

func poolKey(tenantID, role, window string, t time.Time) string {
	return fmt.Sprintf("budget:rolepool:%s:%s:%s", tenantID, role, periodForCadence(window, t))
}

func runKey(tenantID, runID string) string {
	return fmt.Sprintf("budget:run:%s:%s", tenantID, runID)
}

// categoryKey builds the per-category attribution key for a single budget assignment.
func categoryKey(tenantID, principalID string, cat policy.BudgetCategory, t time.Time) string {
	period := periodForCadence(cat.ResetCadence, t)
	return fmt.Sprintf("budget:category:%s:%s:%s:%s:%s", tenantID, principalID, cat.Source, cat.ID, period)
}

// ── reads ────────────────────────────────────────────────────────────────────

// spendRead pairs a Redis key with the rehydration query for a miss.
type spendRead struct {
	key       string
	rehydrate func(ctx context.Context) (float64, error)
	assign    func(spends *policy.BudgetSpends, v float64)
}

// spendReads assembles the canonical counter reads named by scopes: which
// Redis key, how to rehydrate a miss from the DB, and where the value lands.
func (c *RedisBudgetCounter) spendReads(scopes SpendScopes, now time.Time) []spendRead {
	var reads []spendRead
	for _, w := range scopes.PrincipalWindows {
		window := w
		reads = append(reads, spendRead{
			key: principalKey(scopes.TenantID, scopes.counterOwner(), window, now),
			rehydrate: func(ctx context.Context) (float64, error) {
				return c.usage.GetSpendSince(ctx, scopes.TenantID, scopes.PrincipalID, periodStart(window, now))
			},
			assign: func(s *policy.BudgetSpends, v float64) { s.Principal[window] = v },
		})
	}
	// Delegator windows read exactly like the principal's: same key shape,
	// same DB-authoritative rehydration (GetSpendSince attributes delegated
	// rows to the delegator, so a cold counter primes with own + delegated
	// spend).
	if scopes.DelegatorID != "" {
		for _, w := range scopes.DelegatorWindows {
			window := w
			reads = append(reads, spendRead{
				key: principalKey(scopes.TenantID, scopes.DelegatorID, window, now),
				rehydrate: func(ctx context.Context) (float64, error) {
					return c.usage.GetSpendSince(ctx, scopes.TenantID, scopes.DelegatorID, periodStart(window, now))
				},
				assign: func(s *policy.BudgetSpends, v float64) {
					if s.Delegator == nil {
						s.Delegator = map[string]float64{}
					}
					s.Delegator[window] = v
				},
			})
		}
	}
	if scopes.TenantWindow != "" {
		window := scopes.TenantWindow
		reads = append(reads, spendRead{
			key: tenantKey(scopes.TenantID, window, now),
			rehydrate: func(ctx context.Context) (float64, error) {
				return c.usage.GetTenantSpendSince(ctx, scopes.TenantID, periodStart(window, now))
			},
			assign: func(s *policy.BudgetSpends, v float64) { s.Tenant[window] = v },
		})
	}
	for poolRole, w := range scopes.PoolWindows {
		role, window := poolRole, w
		reads = append(reads, spendRead{
			key: poolKey(scopes.TenantID, role, window, now),
			rehydrate: func(ctx context.Context) (float64, error) {
				return c.usage.GetPoolSpendSince(ctx, scopes.TenantID, role, periodStart(window, now))
			},
			assign: func(s *policy.BudgetSpends, v float64) { s.RolePools[role] = v },
		})
	}
	if scopes.RunID != "" {
		reads = append(reads, spendRead{
			key: runKey(scopes.TenantID, scopes.RunID),
			rehydrate: func(ctx context.Context) (float64, error) {
				return c.usage.GetRunSpend(ctx, scopes.TenantID, scopes.RunID)
			},
			assign: func(s *policy.BudgetSpends, v float64) { s.Run = v },
		})
	}
	return reads
}

// GetSpends reads every canonical counter named by scopes in one MGET,
// rehydrating misses from the usage repository and priming Redis.
//
// While Redis is unreachable it returns storage.ErrRedisUnavailable without a
// network call, and the caller skips the budget check.
func (c *RedisBudgetCounter) GetSpends(ctx context.Context, scopes SpendScopes) (policy.BudgetSpends, error) {
	if c.available != nil && !c.available() {
		return policy.BudgetSpends{}, fmt.Errorf("get spends: %w", storage.ErrRedisUnavailable)
	}
	now := time.Now().UTC()
	spends := policy.BudgetSpends{
		Principal: map[string]float64{},
		RolePools: map[string]float64{},
		Tenant:    map[string]float64{},
	}

	reads := c.spendReads(scopes, now)
	if len(reads) == 0 {
		return spends, nil
	}

	keys := make([]string, len(reads))
	for i, r := range reads {
		keys[i] = r.key
	}
	vals, err := c.rdb.MGet(ctx, keys...).Result()
	if err != nil {
		return spends, fmt.Errorf("budget counter mget: %w", err)
	}

	for i, r := range reads {
		var v float64
		if s, ok := vals[i].(string); ok {
			parsed, parseErr := strconv.ParseFloat(s, 64)
			if parseErr != nil {
				return spends, fmt.Errorf("budget counter parse %q: %w", r.key, parseErr)
			}
			v = parsed
		} else if v, err = c.fill(ctx, r); err != nil {
			return spends, err
		}
		r.assign(&spends, v)
	}

	return spends, nil
}

// fill reads a missing counter's value from the usage log, which is
// authoritative, and stores it. It does not replace a counter another request
// filled in the meantime, which may hold a later increment.
func (c *RedisBudgetCounter) fill(ctx context.Context, r spendRead) (float64, error) {
	v, err := r.rehydrate(ctx)
	if err != nil {
		return 0, fmt.Errorf("budget counter rehydrate %q: %w", r.key, err)
	}
	if setErr := c.rdb.SetNX(ctx, r.key, v, counterTTL).Err(); setErr != nil {
		c.logger.Warn(ctx, "budget counter set failed during rehydration",
			logging.Field{Key: "key", Value: r.key},
			logging.Field{Key: "error", Value: setErr.Error()},
		)
	}
	return v, nil
}

// GetCategorySpends returns the attributed spend for each category, aligned to
// the input order. Missing keys read as 0.
func (c *RedisBudgetCounter) GetCategorySpends(ctx context.Context, tenantID, principalID string, categories []policy.BudgetCategory) ([]float64, error) {
	if len(categories) == 0 {
		return nil, nil
	}
	now := time.Now().UTC()
	keys := make([]string, len(categories))
	for i, cat := range categories {
		keys[i] = categoryKey(tenantID, principalID, cat, now)
	}

	vals, err := c.rdb.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, fmt.Errorf("budget counter mget: %w", err)
	}

	spends := make([]float64, len(categories))
	for i, v := range vals {
		s, ok := v.(string)
		if !ok {
			continue // nil (missing key) or unexpected type → 0
		}
		f, parseErr := strconv.ParseFloat(s, 64)
		if parseErr != nil {
			return nil, fmt.Errorf("budget counter parse %q: %w", keys[i], parseErr)
		}
		spends[i] = f
	}
	return spends, nil
}

// ── writes ───────────────────────────────────────────────────────────────────

// IncrementSpends adds amount to every applicable canonical counter and the
// attribution counters, and returns the canonical counters after the increment.
// The monthly counters of the principal and of a delegator are always among
// them, so that their budget views stay warm. A missing canonical counter is
// filled from the usage log, which holds amount already.
//
// While Redis is unreachable it returns storage.ErrRedisUnavailable without a
// network call. The spend still lands in the usage records, and every counter
// that missed it is filled again within counterTTL.
func (c *RedisBudgetCounter) IncrementSpends(ctx context.Context, scopes SpendScopes, categories []policy.BudgetCategory, amount float64) (policy.BudgetSpends, error) {
	after := policy.BudgetSpends{Principal: map[string]float64{}, RolePools: map[string]float64{}, Tenant: map[string]float64{}}
	if c.available != nil && !c.available() {
		return after, fmt.Errorf("increment spends: %w", storage.ErrRedisUnavailable)
	}
	now := time.Now().UTC()

	written := scopes
	written.PrincipalWindows = withMonthly(scopes.PrincipalWindows)
	written.DelegatorWindows = withMonthly(scopes.DelegatorWindows)
	for _, r := range c.spendReads(written, now) {
		v, err := c.addToCounter(ctx, r, amount)
		if err != nil {
			return after, err
		}
		r.assign(&after, v)
	}

	for _, cat := range categories {
		if _, err := c.incrementKey(ctx, categoryKey(scopes.TenantID, scopes.PrincipalID, cat, now), amount, categoryKeyTTL); err != nil {
			return after, err
		}
	}
	return after, nil
}

// withMonthly is windows with the monthly one among them, once.
func withMonthly(windows []string) []string {
	if slices.Contains(windows, cadenceMonthly) {
		return windows
	}
	return append(slices.Clone(windows), cadenceMonthly)
}

// addToCounter adds amount to a canonical counter and returns it. A missing one
// is filled from the usage log instead.
func (c *RedisBudgetCounter) addToCounter(ctx context.Context, r spendRead, amount float64) (float64, error) {
	v, err := c.rdb.Eval(ctx, incrementIfPresent, []string{r.key}, amount).Float64()
	switch {
	case errors.Is(err, redis.Nil):
		return c.fill(ctx, r)
	case err != nil:
		return 0, fmt.Errorf("budget counter incr %q: %w", r.key, err)
	}
	return v, nil
}

// incrementKey adds amount to key and returns the counter after the increment.
func (c *RedisBudgetCounter) incrementKey(ctx context.Context, key string, amount float64, ttl time.Duration) (float64, error) {
	v, err := c.rdb.IncrByFloat(ctx, key, amount).Result()
	if err != nil {
		return 0, fmt.Errorf("budget counter incr %q: %w", key, err)
	}

	// Refresh TTL on every write (per ADR).
	if expErr := c.rdb.Expire(ctx, key, ttl).Err(); expErr != nil {
		c.logger.Warn(ctx, "budget counter expire failed",
			logging.Field{Key: "key", Value: key},
			logging.Field{Key: "error", Value: expErr.Error()},
		)
	}
	return v, nil
}
