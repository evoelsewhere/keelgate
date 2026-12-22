package inferencegw

import (
	"context"
	"strconv"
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
