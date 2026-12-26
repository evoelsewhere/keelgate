package inferencegw

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
)

// callFiguresSQL are the columns callFigures reads. The rate and the latency are null without a call to take them from.
const callFiguresSQL = `COUNT(*), COUNT(*) FILTER (WHERE status <> 'success'),
	percentile_cont(0.95) WITHIN GROUP (ORDER BY latency_ms),
	SUM(cache_read_input_tokens)::float8 / NULLIF(SUM(prompt_tokens + cache_read_input_tokens + cache_creation_input_tokens), 0)::float8`

// scan returns where the columns of callFiguresSQL go, in order.
func (f *CallFigures) scan() []any {
	return []any{&f.Requests, &f.Failed, &f.P95LatencyMS, &f.CacheHitRate}
}

// calledModelSQL is the model of a row as the analytics name it.
const calledModelSQL = `COALESCE(virtual_model_id, model_id)`

// ModelHealth reads the calls of the tenant in the window: by bucket, in all, one period earlier, by model and by why
// they failed.
func (r *PostgresInferenceUsageRepository) ModelHealth(ctx context.Context, tenantID string, w usagewindow.Window) (ModelHealth, error) {
	if tenantID == "" {
		return ModelHealth{}, fmt.Errorf("%w: tenant_id is required for the model health", ErrInvalidRequest)
	}
	out := newModelHealth(w)
	if err := r.healthBuckets(ctx, tenantID, w, &out); err != nil {
		return ModelHealth{}, err
	}
	for _, span := range []struct {
		from, to time.Time
		into     *CallFigures
	}{{w.Start, w.End, &out.CallFigures}, {w.PreviousStart, w.PreviousEnd, &out.Previous}} {
		if err := r.pool.QueryRow(ctx, `SELECT `+callFiguresSQL+`
			FROM inference_usage WHERE tenant_id = $1 AND created_at >= $2 AND created_at < $3`,
			tenantID, span.from, span.to).Scan(span.into.scan()...); err != nil {
			return ModelHealth{}, fmt.Errorf("model health totals: %w", err)
		}
	}
	if err := r.healthOfModels(ctx, tenantID, w.End, &out); err != nil {
		return ModelHealth{}, err
	}
	return out, r.failedCalls(ctx, tenantID, w, &out)
}

func (r *PostgresInferenceUsageRepository) healthBuckets(ctx context.Context, tenantID string, w usagewindow.Window, out *ModelHealth) error {
	rows, err := r.pool.Query(ctx, `
		SELECT width_bucket(created_at, $4::timestamptz[]) - 1, `+callFiguresSQL+`
		FROM   inference_usage
		WHERE  tenant_id = $1 AND created_at >= $2 AND created_at < $3
		GROUP  BY 1`, tenantID, w.Start, w.End, w.Buckets)
	if err != nil {
		return fmt.Errorf("model health buckets query: %w", err)
	}
	var bucket int
	var figures CallFigures
	_, err = pgx.ForEachRow(rows, append([]any{&bucket}, figures.scan()...), func() error {
		if bucket < 0 || bucket >= len(out.Buckets) {
			return errBucketOutside
		}
		out.Buckets[bucket].CallFigures = figures
		return nil
	})
	if err != nil {
		return fmt.Errorf("model health buckets: %w", err)
	}
	return nil
}

// errBucketOutside reports a row outside the buckets it was selected for.
var errBucketOutside = errors.New("a row is outside every bucket")

func (r *PostgresInferenceUsageRepository) healthOfModels(ctx context.Context, tenantID string, to time.Time, out *ModelHealth) error {
	// A call for a model that does not exist says nothing about a model.
	rows, err := r.pool.Query(ctx, `
		SELECT `+calledModelSQL+`, `+callFiguresSQL+`
		FROM   inference_usage
		WHERE  tenant_id = $1 AND created_at >= $2 AND created_at < $3 AND status <> 'model_not_found'
		GROUP  BY 1
		ORDER  BY 3 DESC, 2 DESC, 1
		LIMIT  $4`, tenantID, out.ModelsFrom, to, healthModels)
	if err != nil {
		return fmt.Errorf("health of models query: %w", err)
	}
	out.Models, err = pgx.AppendRows(out.Models, rows, func(row pgx.CollectableRow) (HealthOfModel, error) {
		var m HealthOfModel
		scanErr := row.Scan(append([]any{&m.ModelID}, m.scan()...)...)
		return m, scanErr
	})
	if err != nil {
		return fmt.Errorf("health of models: %w", err)
	}
	return nil
}

func (r *PostgresInferenceUsageRepository) failedCalls(ctx context.Context, tenantID string, w usagewindow.Window, out *ModelHealth) error {
	rows, err := r.pool.Query(ctx, `
		SELECT status, status_calls, status_models, model, calls
		FROM  (SELECT status, model, calls,
		              (SUM(calls) OVER (PARTITION BY status))::bigint AS status_calls,
		              COUNT(*)   OVER (PARTITION BY status)           AS status_models,
		              ROW_NUMBER() OVER (PARTITION BY status ORDER BY calls DESC, model) AS place
		       FROM  (SELECT status, `+calledModelSQL+` AS model, COUNT(*) AS calls
		              FROM   inference_usage
		              WHERE  tenant_id = $1 AND created_at >= $2 AND created_at < $3 AND status <> 'success'
		              GROUP  BY 1, 2) by_model) ranked
		WHERE place <= $4
		ORDER BY status_calls DESC, status, place`, tenantID, w.Start, w.End, failureModels)
	if err != nil {
		return fmt.Errorf("failed calls query: %w", err)
	}
	var status UsageStatus
	var calls, models int64
	var model FailedCallsOfModel
	if _, err = pgx.ForEachRow(rows, []any{&status, &calls, &models, &model.ModelID, &model.Count}, func() error {
		out.addFailed(status, calls, models, model)
		return nil
	}); err != nil {
		return fmt.Errorf("failed calls: %w", err)
	}
	return nil
}
