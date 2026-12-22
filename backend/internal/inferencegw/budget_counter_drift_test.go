package inferencegw

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// memRedis is an in-memory Redis with expiry on a clock the test moves.
type memRedis struct {
	now     time.Time
	values  map[string]float64
	expires map[string]time.Time
}

func newMemRedis() *memRedis {
	return &memRedis{now: time.Now(), values: map[string]float64{}, expires: map[string]time.Time{}}
}

func (r *memRedis) live(key string) bool {
	if end, ok := r.expires[key]; ok && !r.now.Before(end) {
		delete(r.values, key)
		delete(r.expires, key)
	}
	_, ok := r.values[key]
	return ok
}

func (r *memRedis) Get(context.Context, string) *redis.StringCmd {
	return redis.NewStringCmd(context.Background())
}

func (r *memRedis) MGet(_ context.Context, keys ...string) *redis.SliceCmd {
	cmd := redis.NewSliceCmd(context.Background())
	vals := make([]any, len(keys))
	for i, k := range keys {
		if r.live(k) {
			vals[i] = strconv.FormatFloat(r.values[k], 'f', -1, 64)
		}
	}
	cmd.SetVal(vals)
	return cmd
}

func (r *memRedis) SetNX(_ context.Context, key string, value any, ttl time.Duration) *redis.BoolCmd {
	cmd := redis.NewBoolCmd(context.Background())
	if !r.live(key) {
		r.values[key], r.expires[key] = value.(float64), r.now.Add(ttl)
		cmd.SetVal(true)
	}
	return cmd
}

// Eval runs incrementIfPresent: add to a key that exists, else answer nil.
func (r *memRedis) Eval(_ context.Context, _ string, keys []string, args ...any) *redis.Cmd {
	cmd := redis.NewCmd(context.Background())
	if !r.live(keys[0]) {
		cmd.SetErr(redis.Nil)
		return cmd
	}
	r.values[keys[0]] += args[0].(float64)
	cmd.SetVal(strconv.FormatFloat(r.values[keys[0]], 'f', -1, 64))
	return cmd
}

func (r *memRedis) IncrByFloat(_ context.Context, key string, amount float64) *redis.FloatCmd {
	r.live(key)
	r.values[key] += amount
	cmd := redis.NewFloatCmd(context.Background())
	cmd.SetVal(r.values[key])
	return cmd
}

func (r *memRedis) Expire(_ context.Context, key string, ttl time.Duration) *redis.BoolCmd {
	r.expires[key] = r.now.Add(ttl)
	return redis.NewBoolCmd(context.Background())
}

// loggedSpend is the usage log: every counter is filled from it.
type loggedSpend struct {
	stubUsageRepo
	total float64
}

func (l *loggedSpend) GetSpendSince(context.Context, string, string, time.Time) (float64, error) {
	return l.total, nil
}

func (l *loggedSpend) GetTenantSpendSince(context.Context, string, time.Time) (float64, error) {
	return l.total, nil
}

func (l *loggedSpend) GetRunSpend(context.Context, string, string) (float64, error) {
	return l.total, nil
}

type driftFixture struct {
	redis   *memRedis
	log     *loggedSpend
	counter *RedisBudgetCounter
}

func newDriftFixture(spent float64) driftFixture {
	f := driftFixture{redis: newMemRedis(), log: &loggedSpend{total: spent}}
	f.counter = newBudgetCounter(f.redis, f.log)
	return f
}

// spend records amount in the log and then counts it, as the service does.
func (f driftFixture) spend(t *testing.T, scopes SpendScopes, amount float64) policy.BudgetSpends {
	t.Helper()
	f.log.total += amount
	after, err := f.counter.IncrementSpends(context.Background(), scopes, nil, amount)
	if err != nil && f.counter.available == nil {
		t.Fatalf("IncrementSpends: %v", err)
	}
	return after
}

func (f driftFixture) monthly(t *testing.T) float64 {
	t.Helper()
	got, err := f.counter.GetSpends(context.Background(), SpendScopes{TenantID: "t", PrincipalID: "p", PrincipalWindows: []string{cadenceMonthly}})
	if err != nil {
		t.Fatalf("GetSpends: %v", err)
	}
	return got.Principal[cadenceMonthly]
}

var noBudget = SpendScopes{TenantID: "t", PrincipalID: "p"}

// The first increment after Redis lost its data must not start the counter from
// that call alone, also when no budget reads it yet.
func TestBudgetCounter_ALostCounterIsFilledFromTheLog(t *testing.T) {
	f := newDriftFixture(500)

	f.spend(t, noBudget, 1)

	if got := f.monthly(t); got != 501 {
		t.Errorf("the check sees %v, want the 501 the log holds", got)
	}
}

func TestBudgetCounter_SpendDuringAnOutageIsCountedWithinTenMinutes(t *testing.T) {
	f := newDriftFixture(500)
	if got := f.monthly(t); got != 500 {
		t.Fatalf("the check sees %v, want 500", got)
	}
	up := false
	f.counter.available = func() bool { return up }
	f.spend(t, noBudget, 100)
	up = true

	f.redis.now = f.redis.now.Add(10 * time.Minute)
	if got := f.monthly(t); got != 600 {
		t.Errorf("the check sees %v ten minutes later, want the 600 the log holds", got)
	}
}

func TestBudgetCounter_AnIncrementDoesNotExtendAKey(t *testing.T) {
	f := newDriftFixture(500)
	f.monthly(t)
	f.redis.now = f.redis.now.Add(6 * time.Minute)
	f.spend(t, noBudget, 1)
	f.log.total += 40 // an increment that never reached Redis
	if got := f.monthly(t); got != 501 {
		t.Fatalf("the check sees %v within the key's life, want 501", got)
	}

	f.redis.now = f.redis.now.Add(5 * time.Minute)

	if got := f.monthly(t); got != 541 {
		t.Errorf("the check sees %v after ten minutes, want the 541 the log holds", got)
	}
}

// The thresholds are judged on the value after the increment, which for a
// missing counter is the filled one.
func TestBudgetCounter_IncrementReturnsTheFilledValue(t *testing.T) {
	f := newDriftFixture(500)
	scopes := SpendScopes{TenantID: "t", PrincipalID: "p", TenantWindow: cadenceMonthly, RunID: "r"}

	after := f.spend(t, scopes, 1)

	if after.Principal[cadenceMonthly] != 501 || after.Tenant[cadenceMonthly] != 501 || after.Run != 501 {
		t.Errorf("after = %+v, want every counter at 501", after)
	}
	after = f.spend(t, scopes, 1)
	if after.Principal[cadenceMonthly] != 502 || after.Tenant[cadenceMonthly] != 502 || after.Run != 502 {
		t.Errorf("after = %+v, want every counter at 502", after)
	}
}

// perTenantSpend is a usage log that holds each tenant's spend apart, as the
// real one does.
type perTenantSpend struct {
	stubUsageRepo
	spent map[string]float64
}

func (l *perTenantSpend) GetSpendSince(_ context.Context, tenantID, _ string, _ time.Time) (float64, error) {
	return l.spent[tenantID], nil
}

// A person has one id in every tenant they belong to, and a budget in each.
func TestBudgetCounter_APersonsSpendIsHeldToItsTenant(t *testing.T) {
	log := &perTenantSpend{spent: map[string]float64{"acme": 500}}
	counter := newBudgetCounter(newMemRedis(), log)
	read := func(tenant string) float64 {
		got, err := counter.GetSpends(context.Background(), SpendScopes{TenantID: tenant, PrincipalID: "user-1", PrincipalWindows: []string{cadenceMonthly}})
		if err != nil {
			t.Fatalf("GetSpends: %v", err)
		}
		return got.Principal[cadenceMonthly]
	}

	if got := read("acme"); got != 500 {
		t.Fatalf("spend in acme = %v, want 500", got)
	}
	if got := read("globex"); got != 0 {
		t.Errorf("spend in globex = %v, want 0: that was spent in acme", got)
	}
}

func TestBudgetCounter_ADelegatorsCostCountsInTheTenantOfTheCall(t *testing.T) {
	log := &perTenantSpend{spent: map[string]float64{}}
	counter := newBudgetCounter(newMemRedis(), log)
	scopes := func(tenant string) SpendScopes {
		return SpendScopes{
			TenantID: tenant, PrincipalID: "agent-1", DelegatorID: "user-1",
			DelegatorWindows: []string{cadenceMonthly},
		}
	}
	delegated := func(tenant string) float64 {
		got, err := counter.GetSpends(context.Background(), scopes(tenant))
		if err != nil {
			t.Fatalf("GetSpends: %v", err)
		}
		return got.Delegator[cadenceMonthly]
	}
	delegated("acme")
	delegated("globex")

	log.spent["globex"] = 7
	if _, err := counter.IncrementSpends(context.Background(), scopes("globex"), nil, 7); err != nil {
		t.Fatalf("IncrementSpends: %v", err)
	}

	if acme, globex := delegated("acme"), delegated("globex"); acme != 0 || globex != 7 {
		t.Errorf("the person's spend: acme = %v, globex = %v; want 0 and 7", acme, globex)
	}
}

func TestBudgetCounter_SpendPerRoleAndGrantIsHeldToItsTenant(t *testing.T) {
	counter := newBudgetCounter(newMemRedis(), &perTenantSpend{spent: map[string]float64{}})
	categories := []policy.BudgetCategory{{Source: "role", ID: "engineer"}, {Source: "grant", ID: "g1"}}
	if _, err := counter.IncrementSpends(context.Background(), SpendScopes{TenantID: "acme", PrincipalID: "user-1"}, categories, 3); err != nil {
		t.Fatalf("IncrementSpends: %v", err)
	}

	for tenant, want := range map[string][]float64{"acme": {3, 3}, "globex": {0, 0}} {
		got, err := counter.GetCategorySpends(context.Background(), tenant, "user-1", categories)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("spend per category in %s = %v, %v; want %v", tenant, got, err, want)
		}
	}
}

// A tenant's name is free text to the key layout, so it must not be able to
// make the key of another kind of counter.
func TestBudgetCounter_ATenantNameCannotFormAnotherKindOfKey(t *testing.T) {
	at := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	category := policy.BudgetCategory{Source: "role", ID: "engineer"}
	for _, tenant := range []string{"tenant", "rolepool", "run", "category", "principal"} {
		for _, key := range []string{
			principalKey(tenant, "p", cadenceMonthly, at),
			categoryKey(tenant, "p", category, at),
		} {
			for _, other := range []string{"budget:tenant:", "budget:rolepool:", "budget:run:"} {
				if strings.HasPrefix(key, other) {
					t.Errorf("tenant %q: key %q reads as a %s counter", tenant, key, other)
				}
			}
		}
		if principalKey(tenant, "p", cadenceMonthly, at) == categoryKey(tenant, "p", category, at) {
			t.Errorf("tenant %q: one key for two kinds", tenant)
		}
	}
}
