package inferencegw

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPostgres_ModelHealth(t *testing.T) {
	repo, pool, tenant := testUsageRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	insert := func(tenant, model, status string, latency, prompt, cached int, age time.Duration) {
		t.Helper()
		if _, err := pool.Exec(ctx, `
			INSERT INTO inference_usage (id, tenant_id, principal_id, principal_type, model_id, status, latency_ms, prompt_tokens, cache_read_input_tokens, created_at)
			VALUES ($1, $2, 'alice', 'HUMAN', $3, $4, $5, $6, $7, $8)`,
			uuid.NewString(), tenant, model, status, latency, prompt, cached, now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	insert(tenant, "calm", "success", 100, 25, 75, 30*time.Minute)
	insert(tenant, "calm", "success", 100, 0, 0, 30*time.Minute)
	insert(tenant, "shaky", "timeout", 300, 0, 0, 90*time.Minute)
	insert(tenant, "shaky", "timeout", 300, 0, 0, 90*time.Minute)
	insert(tenant, "calm", "timeout", 300, 0, 0, 90*time.Minute)
	insert(tenant, "made-up", "model_not_found", 1, 0, 0, 90*time.Minute)
	insert(tenant, "calm", "success", 500, 10, 0, 30*time.Hour)
	insert(tenant+"-other", "calm", "provider_error", 900, 0, 0, 30*time.Minute)
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM inference_usage WHERE tenant_id=$1`, tenant+"-other") })

	got, err := repo.ModelHealth(ctx, tenant, healthWindow("24h", now))
	if err != nil {
		t.Fatal(err)
	}
	if got.Requests != 6 || got.Failed != 4 || got.P95LatencyMS == nil || *got.P95LatencyMS != 300 {
		t.Errorf("totals = %+v", got.CallFigures)
	}
	if got.CacheHitRate == nil || math.Abs(*got.CacheHitRate-0.75) > 1e-9 {
		t.Errorf("cache hit rate = %v, want 0.75", got.CacheHitRate)
	}
	if got.Previous.Requests != 1 || got.Previous.P95LatencyMS == nil || *got.Previous.P95LatencyMS != 500 {
		t.Errorf("previous = %+v", got.Previous)
	}
	last, before, quiet := got.Buckets[23], got.Buckets[22], got.Buckets[0]
	if last.Requests != 2 || before.Requests != 4 || before.Failed != 4 || before.CacheHitRate != nil || quiet.Requests != 0 || quiet.P95LatencyMS != nil {
		t.Errorf("buckets = %+v, %+v, %+v", last, before, quiet)
	}
	if len(got.Models) != 2 || got.Models[0].ModelID != "shaky" || got.Models[0].Failed != 2 || got.Models[1].Requests != 3 {
		t.Errorf("models = %+v, want shaky first and no model that does not exist", got.Models)
	}
	if len(got.Failures) != 2 || got.Failures[0].Status != UsageStatusTimeout || got.Failures[0].Count != 3 ||
		got.Failures[0].Models[0] != (FailedCallsOfModel{"shaky", 2}) || got.Failures[0].ModelsTotal != 2 {
		t.Errorf("failures = %+v", got.Failures)
	}
}
