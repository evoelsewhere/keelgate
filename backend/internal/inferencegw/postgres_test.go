package inferencegw

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Postgres integration tests for the inference usage repository. They run only
// when KEELGATE_TEST_DB_URL points at a database with inference_usage migrated;
// otherwise they skip. Each test isolates itself under a random tenant.
//
//	KEELGATE_TEST_DB_URL='postgres://keelgate:keelgate@localhost:5432/keelgate_test?sslmode=disable' \
//	  go test ./internal/inferencegw/ -run Postgres
func testUsageRepo(t *testing.T) (*PostgresInferenceUsageRepository, *pgxpool.Pool, string) {
	t.Helper()
	dsn := os.Getenv("KEELGATE_TEST_DB_URL")
	if dsn == "" {
		t.Skip("set KEELGATE_TEST_DB_URL to run inference usage Postgres integration tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Skipf("database unreachable: %v", err)
	}
	tenant := "test-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM inference_usage WHERE tenant_id = $1`, tenant)
		pool.Close()
	})
	return NewPostgresInferenceUsageRepository(pool), pool, tenant
}

type usageRow struct {
	tenant, principalID, principalType string
	prompt, completion, total          int
	cost                               float64
	age                                time.Duration
}

// insertUsage writes rows with no agent_slug, as a human's usage has.
func insertUsage(t *testing.T, pool *pgxpool.Pool, rows ...usageRow) {
	t.Helper()
	for _, r := range rows {
		_, err := pool.Exec(context.Background(), `
			INSERT INTO inference_usage (id, tenant_id, principal_id, principal_type, model_id, status,
			    prompt_tokens, completion_tokens, total_tokens, estimated_cost_usd, created_at)
			VALUES ($1, $2, $3, $4, 'm', 'success', $5, $6, $7, $8, $9)`,
			uuid.NewString(), r.tenant, r.principalID, r.principalType,
			r.prompt, r.completion, r.total, r.cost, time.Now().Add(-r.age))
		if err != nil {
			t.Fatalf("insert usage: %v", err)
		}
	}
}

func slugsByPrincipal(t *testing.T, pool *pgxpool.Pool, tenant string) map[string]*string {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT principal_type || ' ' || principal_id, agent_slug FROM inference_usage WHERE tenant_id = $1`, tenant)
	if err != nil {
		t.Fatalf("query slugs: %v", err)
	}
	defer rows.Close()
	out := map[string]*string{}
	for rows.Next() {
		var key string
		var slug *string
		if err := rows.Scan(&key, &slug); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out[key] = slug
	}
	return out
}

func TestPostgres_WriteUsageRecordsAgentSlug(t *testing.T) {
	repo, pool, tenant := testUsageRepo(t)
	svc := &Service{usage: repo, logger: logging.NewLoggerWithOutput(io.Discard)}

	for _, p := range []struct{ id, typ string }{
		{"agent:example/token-probe", "AGENT"},
		{"CgNkZXYSCmxvY2FsLWxkYXA", "HUMAN"},
	} {
		rec := InferenceUsageRecord{
			ID: uuid.NewString(), TenantID: tenant, PrincipalID: p.id, PrincipalType: p.typ,
			APIDialect: "openai", ModelID: "m", Status: "success", CreatedAt: time.Now(),
		}
		if err := svc.writeUsage(context.Background(), rec); err != nil {
			t.Fatalf("writeUsage: %v", err)
		}
	}

	got := slugsByPrincipal(t, pool, tenant)
	if g := got["AGENT agent:example/token-probe"]; g == nil || *g != "token-probe" {
		t.Errorf("agent row agent_slug = %v, want token-probe", g)
	}
	if g := got["HUMAN CgNkZXYSCmxvY2FsLWxkYXA"]; g != nil {
		t.Errorf("human row agent_slug = %q, want NULL", *g)
	}
}

// The run's principal is the one its latest usage row charged, delegator included.
func TestPostgres_GetRunPrincipal(t *testing.T) {
	repo, pool, tenant := testUsageRepo(t)
	ctx := context.Background()
	runID := uuid.NewString()
	for _, r := range []struct {
		principal, delegator string
		age                  time.Duration
	}{
		{"agent:t/old", "", time.Hour},
		{"agent:t/coder", "user-1", time.Minute},
	} {
		_, err := pool.Exec(ctx, `
			INSERT INTO inference_usage (id, tenant_id, principal_id, principal_type, model_id, status, run_id, delegator_id, created_at)
			VALUES ($1, $2, $3, 'AGENT', 'm', 'budget_exceeded', $4, NULLIF($5, ''), $6)`,
			uuid.NewString(), tenant, r.principal, runID, r.delegator, time.Now().Add(-r.age))
		if err != nil {
			t.Fatalf("insert usage: %v", err)
		}
	}
	got, err := repo.GetRunPrincipal(ctx, tenant, runID)
	want := RunPrincipal{PrincipalID: "agent:t/coder", PrincipalType: "AGENT", DelegatorID: "user-1"}
	if err != nil || got != want {
		t.Errorf("GetRunPrincipal = %+v, %v; want %+v", got, err, want)
	}
	if _, err := repo.GetRunPrincipal(ctx, tenant, uuid.NewString()); !errors.Is(err, ErrUsageRecordNotFound) {
		t.Errorf("GetRunPrincipal(no usage) = %v, want ErrUsageRecordNotFound", err)
	}
	if _, err := repo.GetRunPrincipal(ctx, "other-"+tenant, runID); !errors.Is(err, ErrUsageRecordNotFound) {
		t.Errorf("GetRunPrincipal(other tenant) = %v, want ErrUsageRecordNotFound", err)
	}
}

// A person's name is their display name. Without one it reads empty, never the email.
func TestPostgres_GetPersonName(t *testing.T) {
	repo, pool, tenant := testUsageRepo(t)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM user_profiles WHERE tenant_id = $1`, tenant) })
	if _, err := pool.Exec(ctx, `INSERT INTO user_profiles (id, tenant_id, email, display_name) VALUES ('u-named', $1, 'named@example.com', 'Named Person'), ('u-email', $1, 'email@example.com', '')`, tenant); err != nil {
		t.Fatalf("insert profiles: %v", err)
	}
	for id, want := range map[string]string{"u-named": "Named Person", "u-email": "", "u-none": ""} {
		if got, err := repo.GetPersonName(ctx, tenant, id); err != nil || got != want {
			t.Errorf("GetPersonName(%s) = %q, %v; want %q", id, got, err, want)
		}
	}
}

// The started-by read sums the usage of a person's trigger-started runs and
// names them by display name, an email included but never the subject identity
// fills an unnamed profile with. It leaves out runs with no matched person, runs
// of a delegated agent, usage before the window and every other tenant. The
// person is charged nothing: the usage rows keep the agent as their principal.
func TestPostgres_ListStartedByUsage(t *testing.T) {
	repo, pool, tenant := testUsageRepo(t)
	ctx := context.Background()
	other := "other-" + tenant
	tenants := []string{tenant, other}
	t.Cleanup(func() {
		for _, table := range []string{"inference_usage", "runs", "agent_types", "user_profiles"} {
			_, _ = pool.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id = ANY($1)`, tenants)
		}
	})
	agent := "agent:t/coder"
	auto, delegated := uuid.NewString(), uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO agent_types (id, tenant_id, name, slug, identity_mode) VALUES
		($1, $3, 'Coder', 'coder-' || $1, 'autonomous'), ($2, $3, 'Helper', 'helper-' || $2, 'delegated')`, auto, delegated, tenant); err != nil {
		t.Fatalf("insert agent types: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_profiles (id, tenant_id, email, display_name) VALUES
		('dana', $1, 'dana.lee@example.org', 'Dana Lee'), ('kim', $1, 'kim.wells@example.org', 'kim.wells@example.org'),
		('sam', $1, '', 'sam'), ('dana', $2, 'dana@example.org', 'Dana Elsewhere')`,
		tenant, other); err != nil {
		t.Fatalf("insert profiles: %v", err)
	}
	// run seeds a run started by person's event with requests usage rows of 100 tokens and $0.50 each.
	run := func(runTenant, agentType, person string, requests int, age time.Duration) {
		t.Helper()
		id := uuid.NewString()
		if _, err := pool.Exec(ctx, `INSERT INTO runs (id, tenant_id, agent_type_id, created_by, started_by_user_id)
			VALUES ($1, $2, $3, 'trigger-source:src-1', NULLIF($4, ''))`, id, runTenant, agentType, person); err != nil {
			t.Fatalf("insert run: %v", err)
		}
		for range requests {
			if _, err := pool.Exec(ctx, `
				INSERT INTO inference_usage (id, tenant_id, principal_id, principal_type, model_id, status, run_id, total_tokens, estimated_cost_usd, created_at)
				VALUES ($1, $2, $3, 'AGENT', 'm', 'success', $4, 100, 0.5, $5)`,
				uuid.NewString(), runTenant, agent, id, time.Now().Add(-age)); err != nil {
				t.Fatalf("insert usage: %v", err)
			}
		}
	}
	run(tenant, auto, "dana", 2, time.Hour)
	run(tenant, auto, "dana", 1, 2*time.Hour)
	run(tenant, auto, "kim", 1, time.Hour)
	run(tenant, auto, "sam", 1, time.Hour)
	run(tenant, auto, "", 4, time.Hour)            // an unmatched sender
	run(tenant, delegated, "dana", 8, time.Hour)   // a delegated agent's run
	run(tenant, auto, "dana", 16, 40*24*time.Hour) // before the window
	run(tenant, auto, "dana", 0, time.Hour)        // no usage
	run(other, auto, "dana", 32, time.Hour)        // another tenant's usage

	got, err := repo.ListStartedByUsage(ctx, tenant, time.Now().AddDate(0, 0, -30))
	if err != nil {
		t.Fatalf("ListStartedByUsage: %v", err)
	}
	want := []StartedByUsage{
		{UserID: "dana", DisplayName: "Dana Lee", RunCount: 2, RequestCount: 3, TotalTokens: 300, EstimatedCostUSD: 1.5},
		{UserID: "kim", DisplayName: "kim.wells@example.org", RunCount: 1, RequestCount: 1, TotalTokens: 100, EstimatedCostUSD: 0.5},
		{UserID: "sam", DisplayName: "", RunCount: 1, RequestCount: 1, TotalTokens: 100, EstimatedCostUSD: 0.5},
	}
	if !slices.Equal(got, want) {
		t.Errorf("started-by usage = %+v, want %+v", got, want)
	}
}

// A request an agent makes for a person is in the spend of both, and in the tenant's once.
func TestPostgres_TenantSpendCountsADelegatedRequestOnce(t *testing.T) {
	repo, pool, tenant := testUsageRepo(t)
	ctx, now := context.Background(), time.Now().UTC()
	insertAgentRows(t, pool, tenant, agentRow{slug: "coder", delegator: "alice", cost: 3, at: now})

	spenders, err := repo.GetMonthlySpendByPrincipal(ctx, tenant, now)
	if err != nil || len(spenders) != 2 || spenders[0].SpendUSD != 3 || spenders[1].SpendUSD != 3 {
		t.Errorf("spenders = %+v, %v; want the agent and alice at 3 each", spenders, err)
	}
	if total, err := repo.GetTenantSpendSince(ctx, tenant, periodStart(cadenceMonthly, now)); err != nil || total != 3 {
		t.Errorf("tenant spend = %v, %v; want 3", total, err)
	}
}

func TestPostgres_ListNamesAndFiltersByAgent(t *testing.T) {
	repo, pool, tenant := testUsageRepo(t)
	ctx, now := context.Background(), time.Now()
	insertAgentRows(t, pool, tenant, agentRow{slug: "coder", cost: 1, at: now}, agentRow{slug: "notes", cost: 1, at: now.Add(-time.Minute)})
	insertUsage(t, pool, usageRow{tenant, "alice", "HUMAN", 1, 0, 1, 1, time.Hour})

	slugs := func(f InferenceUsageFilter) []string {
		t.Helper()
		f.TenantID = tenant
		records, _, err := repo.List(ctx, f)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		out := make([]string, len(records))
		for i, r := range records {
			out[i] = r.AgentSlug
		}
		return out
	}
	if got := slugs(InferenceUsageFilter{}); !slices.Equal(got, []string{"coder", "notes", ""}) {
		t.Errorf("agents = %q, want coder, notes and none for alice", got)
	}
	notes := "notes"
	if got := slugs(InferenceUsageFilter{AgentSlug: &notes}); !slices.Equal(got, []string{"notes"}) {
		t.Errorf("filtered = %q, want notes", got)
	}
}

// The failures of a caller are found however many requests that succeeded are newer,
// page by page.
func TestPostgres_ListFiltersByResult(t *testing.T) {
	repo, pool, tenant := testUsageRepo(t)
	statuses := []string{"success", "success", "success", "timeout", "provider_error", "success", "budget_exceeded", "canceled"}
	for i, status := range statuses {
		if _, err := pool.Exec(context.Background(), `
			INSERT INTO inference_usage (id, tenant_id, principal_id, principal_type, model_id, status, created_at)
			VALUES ($1, $2, 'alice', 'HUMAN', 'm', $3, $4)`,
			uuid.NewString(), tenant, status, time.Now().Add(-time.Duration(i)*time.Minute)); err != nil {
			t.Fatalf("insert %s: %v", status, err)
		}
	}
	logger := logging.NewLoggerWithOutput(io.Discard)
	c := &Controller{svc: &Service{usage: repo, policy: fakeBundle{}, logger: logger}, logger: logger}
	list := func(status string) []string {
		t.Helper()
		var got []string
		for cursor := ""; ; {
			w := getUsage(t, c, humanClaimsForHandler(tenant, "alice"), map[string]string{"status": status, "limit": "2", "cursor": cursor})
			if w.Code != http.StatusOK {
				t.Fatalf("status=%s: %d %s", status, w.Code, w.Body)
			}
			page := decodeUsageResponse(t, w)
			for _, r := range page.Data {
				got = append(got, string(r.Status))
			}
			if page.NextCursor == nil {
				return got
			}
			cursor = *page.NextCursor
		}
	}
	for status, want := range map[string][]string{
		"":                 statuses,
		"success":          {"success", "success", "success", "success"},
		"failed":           {"timeout", "provider_error", "budget_exceeded", "canceled"},
		"canceled,timeout": {"timeout", "canceled"},
	} {
		if got := list(status); !slices.Equal(got, want) {
			t.Errorf("status=%q lists %v, want %v", status, got, want)
		}
	}
}

// The buckets are the days of the reader's zone: at UTC+7 a request at 00:16 on
// the 23rd is of the 23rd, and at a clock change a day is as long as it is.
func TestPostgres_AnalyticsBucketsAreCalendarDaysOfTheZone(t *testing.T) {
	repo, pool, tenant := testUsageRepo(t)
	saigon, newYork := mustZone(t, "Asia/Ho_Chi_Minh"), mustZone(t, "America/New_York")
	filter := AnalyticsFilter{TenantID: tenant}
	costs := func(now time.Time, granularity string) map[string]float64 {
		t.Helper()
		span := newAnalyticsSpan(now, 7, granularity)
		buckets, err := repo.getAnalyticsBuckets(context.Background(), filter, span)
		if err != nil {
			t.Fatalf("buckets: %v", err)
		}
		tokens, err := repo.getAnalyticsTokensByModel(context.Background(), filter, span)
		if err != nil || len(tokens) != len(buckets) {
			t.Fatalf("tokens by model = %+v, %v; want one per bucket", tokens, err)
		}
		out := map[string]float64{}
		for i, b := range buckets {
			out[b.Date] = b.EstimatedCostUSD
			if tokens[i].Date != b.Date {
				t.Errorf("tokens of %s beside the spend of %s", tokens[i].Date, b.Date)
			}
		}
		return out
	}
	expect := func(what string, got, want map[string]float64) {
		t.Helper()
		if !maps.EqualFunc(got, want, near) {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}

	insertAgentRows(t, pool, tenant,
		agentRow{slug: "coder", cost: 100, at: time.Date(2026, 12, 17, 23, 59, 0, 0, saigon)}, // the day before the first
		agentRow{slug: "coder", cost: 1, at: time.Date(2026, 12, 18, 0, 0, 0, 0, saigon)},
		agentRow{slug: "coder", cost: 2, at: time.Date(2026, 12, 23, 0, 16, 0, 0, saigon)},
		agentRow{slug: "coder", cost: 4, at: time.Date(2026, 12, 24, 0, 0, 0, 0, saigon)},
	)
	thursday := time.Date(2026, 12, 24, 19, 43, 0, 0, saigon)
	expect("days at UTC+7", costs(thursday, "daily"), map[string]float64{"2026-12-18": 1, "2026-12-23": 2, "2026-12-24": 4})
	expect("weeks from Monday", costs(thursday, "weekly"), map[string]float64{"2026-12-14": 1, "2026-12-21": 6})
	expect("months", costs(thursday, "monthly"), map[string]float64{"2026-12-01": 7})

	if _, err := pool.Exec(context.Background(), `DELETE FROM inference_usage WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	insertAgentRows(t, pool, tenant,
		agentRow{slug: "coder", cost: 1, at: time.Date(2026, 10, 31, 23, 59, 0, 0, newYork)},
		agentRow{slug: "coder", cost: 2, at: time.Date(2026, 11, 1, 0, 0, 0, 0, newYork)},
		agentRow{slug: "coder", cost: 4, at: time.Date(2026, 11, 1, 23, 59, 0, 0, newYork)}, // the 25th hour
		agentRow{slug: "coder", cost: 8, at: time.Date(2026, 11, 2, 0, 0, 0, 0, newYork)},
	)
	expect("days when the clock goes back", costs(time.Date(2026, 11, 3, 9, 0, 0, 0, newYork), "daily"),
		map[string]float64{"2026-10-31": 1, "2026-11-01": 6, "2026-11-02": 8})
}

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := usagewindow.ParseZone(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}
