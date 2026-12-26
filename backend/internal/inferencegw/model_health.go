package inferencegw

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
)

// How the tenant's model calls went: over time, by model, and why those that failed did.

const (
	// healthModels is how many models the health names, those with the most failed calls first.
	healthModels = 20
	// healthModelsSpan is how far back the health of single models looks at most. Older calls say nothing about now.
	healthModelsSpan = 24 * time.Hour
	// failureModels is how many models a kind of failure names, those it hit most first.
	failureModels = 3
)

// CallFigures sums up model calls. A figure without a call to take it from is null, and not zero.
type CallFigures struct {
	Requests int64 `json:"requests"`
	// Failed counts every status but success, as failed_requests of the analytics does.
	Failed       int64    `json:"failed"`
	P95LatencyMS *float64 `json:"p95_latency_ms"`
	// CacheHitRate is the part of the prompt tokens that a provider's cache answered.
	CacheHitRate *float64 `json:"cache_hit_rate"`
}

// HealthBucket is the calls made in [Start, End).
type HealthBucket struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	CallFigures
}

// HealthOfModel is the calls of one model.
type HealthOfModel struct {
	ModelID string `json:"model_id"`
	CallFigures
}

// FailedCallsOfModel is how many calls of one model failed in one way.
type FailedCallsOfModel struct {
	ModelID string `json:"model_id"`
	Count   int64  `json:"count"`
}

// FailedCalls is the calls that ended with one status.
type FailedCalls struct {
	Status UsageStatus `json:"status"`
	Count  int64       `json:"count"`
	// Models are at most failureModels of ModelsTotal, those with the most such calls first.
	Models      []FailedCallsOfModel `json:"models"`
	ModelsTotal int64                `json:"models_total"`
}

// ModelHealth is the body of GET /v1/analytics/model-health.
type ModelHealth struct {
	TimeZone string `json:"time_zone"`
	CallFigures
	Buckets []HealthBucket `json:"buckets"`
	// Previous is the same stretch one period earlier.
	Previous CallFigures `json:"previous"`
	// Models are the models called since ModelsFrom, at most healthModels, those with the most failed calls first.
	ModelsFrom time.Time       `json:"models_from"`
	Models     []HealthOfModel `json:"models"`
	// Failures are the failed calls of the period by status, the most frequent first.
	Failures []FailedCalls `json:"failures"`
}

// healthWindow is the period's window ending at now, with one bucket an hour for the last 24 hours.
func healthWindow(p usagewindow.Period, now time.Time) usagewindow.Window {
	w := usagewindow.For(p, now)
	if p != usagewindow.Period24h {
		return w
	}
	w.Buckets = nil
	for at := w.Start; at.Before(w.End); at = at.Add(time.Hour) {
		w.Buckets = append(w.Buckets, at)
	}
	return w
}

// newModelHealth is a health without calls, with every bucket of w.
func newModelHealth(w usagewindow.Window) ModelHealth {
	out := ModelHealth{
		TimeZone: w.End.Location().String(), Buckets: make([]HealthBucket, len(w.Buckets)),
		Models: []HealthOfModel{}, Failures: []FailedCalls{}, ModelsFrom: w.Start,
	}
	if from := w.End.Add(-healthModelsSpan); from.After(w.Start) {
		out.ModelsFrom = from
	}
	for i, start := range w.Buckets {
		out.Buckets[i] = HealthBucket{Start: start, End: w.BucketEnd(i)}
	}
	return out
}

// addFailed adds one row of a status and a model. The rows of a status follow each other, the most calls first.
func (h *ModelHealth) addFailed(status UsageStatus, count, modelsTotal int64, model FailedCallsOfModel) {
	if n := len(h.Failures); n == 0 || h.Failures[n-1].Status != status {
		h.Failures = append(h.Failures, FailedCalls{Status: status, Count: count, ModelsTotal: modelsTotal})
	}
	last := &h.Failures[len(h.Failures)-1]
	last.Models = append(last.Models, model)
}

// ModelHealth returns how the model calls of the caller's tenant went, for the period's window ending at now. The caller
// is responsible for the platform:analytics:read scope, which the route of /v1/analytics enforces.
func (s *Service) ModelHealth(ctx context.Context, period usagewindow.Period, now time.Time) (ModelHealth, error) {
	p, err := principalFromClaims(ctx)
	if err != nil {
		return ModelHealth{}, fmt.Errorf("%w: %w", ErrTokenParseFailed, err)
	}
	out, err := s.usage.ModelHealth(ctx, p.TenantID, healthWindow(period, now))
	if err != nil {
		return ModelHealth{}, fmt.Errorf("model health: %w", err)
	}
	return out, nil
}

// handleModelHealth handles GET /v1/analytics/model-health?period=24h|7d|30d|90d&time_zone=. It requires platform:analytics:read
// through the "/v1/analytics" route prefix.
func (c *Controller) handleModelHealth(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "inferencegw.Controller.handleModelHealth")
	defer span.End()

	period, err := usagewindow.Parse(r.URL.Query().Get("period"))
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.BadRequestError(api.ErrCodeInvalidField, err.Error(), nil), err)
		return
	}
	loc, err := usagewindow.ParseZone(r.URL.Query().Get("time_zone"))
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.BadRequestError(api.ErrCodeInvalidField, err.Error(), nil), err)
		return
	}
	out, err := c.svc.ModelHealth(ctx, period, time.Now().In(loc))
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, inferenceErrorResponse(err), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}
