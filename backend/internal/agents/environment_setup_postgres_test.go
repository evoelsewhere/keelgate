package agents

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPostgres_EnvironmentSetups(t *testing.T) {
	r, tenant := testEnvironmentRepo(t)
	ctx := context.Background()
	env := testEnvironment(t, r, tenant, "setup")
	key, run := uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		_ = r.DeleteSetup(ctx, tenant, key)
		_, _ = r.pool.Exec(ctx, `DELETE FROM run_setups WHERE tenant_id=$1`, tenant)
	})

	if _, ok, err := r.SetupResult(ctx, tenant, key); err != nil || ok {
		t.Fatalf("missing result: %v, %v", ok, err)
	}
	ran := time.Now().UTC().Truncate(time.Millisecond)
	started := SetupResult{
		TenantID: tenant, Key: key, EnvironmentID: env.ID, AgentTypeID: "at", RunID: run, Delegated: true,
		Status: SetupRunning, RanAt: ran, UsedAt: ran,
	}
	for range 2 {
		if err := r.StartSetup(ctx, started); err != nil {
			t.Fatal(err)
		}
	}
	done := started
	done.Status, done.ExitCode, done.Output, done.Duration, done.Size = SetupFailed, 2, "boom", 3*time.Second, 7
	if kept, err := r.FinishSetup(ctx, done); err != nil || !kept {
		t.Fatalf("finish: %v, %v", kept, err)
	}
	// A result that is no longer running is not written over.
	if kept, err := r.FinishSetup(ctx, done); err != nil || kept {
		t.Fatalf("second finish: %v, %v", kept, err)
	}
	got, ok, err := r.SetupResult(ctx, tenant, key)
	if err != nil || !ok || got.Status != SetupFailed || got.ExitCode != 2 || got.Output != "boom" || got.Duration != 3*time.Second ||
		got.Size != 7 || !got.Delegated || !got.RanAt.Equal(ran) {
		t.Fatalf("result = %+v, %v", got, err)
	}
	if err = r.TouchSetup(ctx, tenant, key, ran.Add(-20*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	unused, err := r.UnusedSetups(ctx, ran.Add(-setupKeepUnused))
	if err != nil || !slices.ContainsFunc(unused, func(s SetupResult) bool { return s.Key == key }) {
		t.Fatalf("unused = %v, %v", unused, err)
	}
	if keys, err := r.AllSetupKeys(ctx); err != nil || !slices.Contains(keys, key) {
		t.Fatalf("keys = %v, %v", keys, err)
	}
	if list, err := r.EnvironmentSetups(ctx, tenant, env.ID); err != nil || len(list) != 1 {
		t.Fatalf("list = %v, %v", list, err)
	}
	keys, err := r.ClearEnvironmentSetups(ctx, env)
	if err != nil || !slices.Equal(keys, []string{key}) {
		t.Fatalf("cleared = %v, %v", keys, err)
	}

	record := runSetup{RunID: run, TenantID: tenant, ContainerID: "c1", Running: true}
	if err = r.PutRunSetup(ctx, record); err != nil {
		t.Fatal(err)
	}
	record.ContainerID, record.Running, record.Note = "c2", false, "note"
	if err = r.PutRunSetup(ctx, record); err != nil {
		t.Fatal(err)
	}
	if stored, err := r.RunSetup(ctx, run); err != nil || stored != record {
		t.Fatalf("run setup = %+v, %v", stored, err)
	}
	if stored, err := r.RunSetup(ctx, uuid.NewString()); err != nil || stored.ContainerID != "" {
		t.Fatalf("missing run setup = %+v, %v", stored, err)
	}
}

// What a script kept has no use without its agent and its environment, however recently it was used.
func TestPostgres_SetupsOfWhatIsGone(t *testing.T) {
	r, tenant := testEnvironmentRepo(t)
	ctx := context.Background()
	env := testEnvironment(t, r, tenant, "setup-gone")
	at := testAgentType(tenant)
	if err := r.CreateAgentType(ctx, at); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	start := func(agent, environment string) string {
		key := uuid.NewString()
		if err := r.StartSetup(ctx, SetupResult{
			TenantID: tenant, Key: key, EnvironmentID: environment, AgentTypeID: agent, RunID: "run", Status: SetupReady, RanAt: now, UsedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = r.DeleteSetup(ctx, tenant, key) })
		return key
	}
	unused := func() []string {
		all, err := r.UnusedSetups(ctx, now.Add(-setupKeepUnused))
		if err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, s := range all {
			if s.TenantID == tenant {
				keys = append(keys, s.Key)
			}
		}
		slices.Sort(keys)
		return keys
	}
	kept, noAgent, noEnvironment := start(at.ID, env.ID), start(uuid.NewString(), env.ID), start(at.ID, uuid.NewString())
	want := []string{noAgent, noEnvironment}
	slices.Sort(want)
	if got := unused(); !slices.Equal(got, want) {
		t.Errorf("unused = %v, want %v", got, want)
	}
	if err := r.SoftDeleteAgentType(ctx, at.ID); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(unused(), kept) {
		t.Error("the setup of a deleted agent counts as used")
	}
	keys, err := r.DeleteAgentSetups(ctx, tenant, at.ID)
	want = []string{kept, noEnvironment}
	slices.Sort(keys)
	slices.Sort(want)
	if err != nil || !slices.Equal(keys, want) {
		t.Errorf("deleted = %v, %v, want %v", keys, err, want)
	}

	// Nothing kept, nothing cleared: a deleted environment that never had a script says nothing of one.
	events := func() (n int) {
		if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM event_outbox WHERE tenant_id = $1 AND type LIKE '%setup_cleared%'`, tenant).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, want := range []int{1, 1} {
		if _, err = r.ClearEnvironmentSetups(ctx, env); err != nil {
			t.Fatal(err)
		}
		if got := events(); got != want {
			t.Errorf("events = %d, want %d", got, want)
		}
	}
}

func TestPostgres_SandboxUsage(t *testing.T) {
	r, tenant := testEnvironmentRepo(t)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM sandbox_usage WHERE tenant_id=$1`, tenant) })
	record := UsageRecord{
		TenantID: tenant, EnvironmentID: "env", RunID: "run", ContainerID: uuid.NewString(), PeakBytes: 5, LimitBytes: 9,
		CPU: 2 * time.Second, OOM: true, Ran: time.Minute,
		Services: []ServiceUsage{{Name: "redis", PeakBytes: 1, LimitBytes: 2, OOM: true}},
	}
	for range 2 {
		if err := r.RecordSandboxUsage(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	got, err := r.SandboxUsages(ctx, tenant, []string{"env", "other"}, time.Now().Add(-time.Hour))
	if err != nil || len(got) != 1 {
		t.Fatalf("usages = %+v, %v", got, err)
	}
	if got[0].PeakBytes != 5 || got[0].CPU != 2*time.Second || !got[0].OOM || got[0].Ran != time.Minute || !slices.Equal(got[0].Services, record.Services) {
		t.Errorf("usage = %+v", got[0])
	}
	if err = r.PruneSetupRecords(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, err = r.SandboxUsages(ctx, tenant, []string{"env"}, time.Now().Add(-time.Hour)); err != nil || len(got) != 0 {
		t.Errorf("after prune = %+v, %v", got, err)
	}
}

func TestPostgres_FailedSetups(t *testing.T) {
	r, tenant := testEnvironmentRepo(t)
	ctx := context.Background()
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM environment_setups WHERE tenant_id = ANY($1)`, []string{tenant, tenant + "-other"})
	})
	for i, s := range []struct {
		tenant, env string
		status      SetupStatus
	}{{tenant, "a", SetupFailed}, {tenant, "a", SetupFailed}, {tenant, "a", SetupReady}, {tenant, "b", SetupReady}, {tenant, "c", SetupFailed}, {tenant + "-other", "b", SetupFailed}} {
		if _, err := r.pool.Exec(ctx, `
			INSERT INTO environment_setups (tenant_id, key, environment_id, agent_type_id, run_id, status, ran_at, used_at)
			VALUES ($1, $2, $3, 'agent', 'run', $4, now(), now())`, s.tenant, fmt.Sprint("key-", i), s.env, string(s.status)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := r.FailedSetups(ctx, tenant, []string{"a", "b"})
	if err != nil || !maps.Equal(got, map[string]int{"a": 2}) {
		t.Errorf("failed setups = %v, %v; want two of a", got, err)
	}
}
