package identity

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/servicehealth"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// Whether the platform's own services and what they stand on work, for the people who run the install. It says how each
// answered and never where it is, what it runs or why it did not answer.

const (
	// HealthCheckTimeout is how long one part of the platform has to answer.
	HealthCheckTimeout = 2 * time.Second
	// healthSlowAfter is the time from which an answer counts as slow.
	healthSlowAfter = 500 * time.Millisecond
	// healthKeptFor is how long an answer is given again, so many open pages cause no more checks than one.
	healthKeptFor = 10 * time.Second
	// healthCountUpTo bounds the counts of events that wait or were set aside.
	healthCountUpTo = 1000
)

// HealthStatus is how a part of the platform answered.
type HealthStatus string

// The answers of a part. There is no "down": a part that does not answer may be down, or only out of reach from here.
const (
	HealthUp       HealthStatus = "up"
	HealthSlow     HealthStatus = "slow"
	HealthNotReady HealthStatus = "not_ready"
	HealthNoAnswer HealthStatus = "no_answer"
)

// The parts that are no service of the platform.
const (
	healthDatabase = "database"
	healthCache    = "cache"
)

// PartHealth is one part of the platform.
type PartHealth struct {
	ID     string       `json:"id"`
	Status HealthStatus `json:"status"`
	// LatencyMS is how long the answer took. It is left out without one, and for the service that answers this.
	LatencyMS *int64 `json:"latency_ms,omitempty"`
}

// EventRelayHealth is the events on their way into the event log.
type EventRelayHealth struct {
	// Waiting events are not in the log yet, and OldestWaitingSeconds is how long the first of them has waited.
	Waiting              int   `json:"waiting"`
	OldestWaitingSeconds int64 `json:"oldest_waiting_seconds"`
	// Dead events could not be recorded and were set aside.
	Dead int `json:"dead"`
	// CountedUpTo is where both counts stop.
	CountedUpTo int `json:"counted_up_to"`
}

// PlatformHealthView is the body of GET /identity/platform-settings/service-health.
type PlatformHealthView struct {
	CheckedAt    time.Time    `json:"checked_at"`
	Services     []PartHealth `json:"services"`
	Dependencies []PartHealth `json:"dependencies"`
	// EventRelay is null when it could not be read.
	EventRelay *EventRelayHealth `json:"event_relay"`
}

// HealthTarget is a service to ask: the id it is reported under, and where it listens.
type HealthTarget struct {
	ID  string `yaml:"id"`
	URL string `yaml:"url"`
}

// serviceChecker asks one service.
type serviceChecker interface {
	Check(ctx context.Context, baseURL string) error
}

// healthStore reads what the database says.
type healthStore interface {
	Ping(ctx context.Context) error
	EventRelay(ctx context.Context) (EventRelayHealth, error)
}

// cachePinger is the cache.
type cachePinger interface {
	Health(ctx context.Context) error
}

// platformAuthorizer says whether a tenant manages the platform.
type platformAuthorizer interface {
	authorize(tenantID string) error
}

// PlatformHealth checks the parts of the platform.
type PlatformHealth struct {
	targets  []HealthTarget
	services serviceChecker
	store    healthStore
	cache    cachePinger
	tenants  platformAuthorizer
	logger   logging.Logger

	// mu lets one caller check while the others wait for its answer.
	mu   sync.Mutex
	last *PlatformHealthView
}

// NewPlatformHealth returns the checks of targets, the database and the cache.
func NewPlatformHealth(targets []HealthTarget, services serviceChecker, store healthStore, cache cachePinger, settings *PlatformSettings, logger logging.Logger) *PlatformHealth {
	return &PlatformHealth{targets: targets, services: services, store: store, cache: cache, tenants: settings, logger: logger}
}

// View returns the health of the platform, at most healthKeptFor old, to a tenant that manages it.
func (h *PlatformHealth) View(ctx context.Context, tenantID string) (PlatformHealthView, error) {
	if err := h.tenants.authorize(tenantID); err != nil {
		return PlatformHealthView{}, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.last == nil || time.Since(h.last.CheckedAt) >= healthKeptFor {
		// The answer is for everybody who waits, so it does not end with the request of the first.
		view := h.check(context.WithoutCancel(ctx))
		h.last = &view
	}
	return *h.last, nil
}

// check asks every part at once.
func (h *PlatformHealth) check(ctx context.Context) PlatformHealthView {
	ctx, cancel := context.WithTimeout(ctx, HealthCheckTimeout)
	defer cancel()
	out := PlatformHealthView{
		Services:     make([]PartHealth, len(h.targets)+1),
		Dependencies: make([]PartHealth, 2),
	}
	// This service answers the question.
	out.Services[0] = PartHealth{ID: ServiceName, Status: HealthUp}
	var wg sync.WaitGroup
	for i, target := range h.targets {
		wg.Go(func() {
			out.Services[i+1] = h.part(ctx, target.ID, func(ctx context.Context) error { return h.services.Check(ctx, target.URL) })
		})
	}
	wg.Go(func() { out.Dependencies[0] = h.part(ctx, healthDatabase, h.store.Ping) })
	wg.Go(func() { out.Dependencies[1] = h.part(ctx, healthCache, h.cache.Health) })
	wg.Go(func() {
		relay, err := h.store.EventRelay(ctx)
		if err != nil {
			h.logger.Warn(ctx, "cannot read the events that wait for the event log", logging.Field{Key: "error", Value: err.Error()})
			return
		}
		out.EventRelay = &relay
	})
	wg.Wait()
	out.CheckedAt = time.Now().UTC()
	return out
}

// part runs one check and words its answer.
func (h *PlatformHealth) part(ctx context.Context, id string, check func(context.Context) error) PartHealth {
	start := time.Now()
	err := check(ctx)
	took := time.Since(start)
	p := PartHealth{ID: id, Status: HealthUp}
	switch {
	case errors.Is(err, servicehealth.ErrNotReady):
		p.Status = HealthNotReady
	case err != nil:
		h.logger.Warn(ctx, "a part of the platform did not answer",
			logging.Field{Key: "part", Value: id}, logging.Field{Key: "error", Value: err.Error()})
		p.Status = HealthNoAnswer
		return p
	case took >= healthSlowAfter:
		p.Status = HealthSlow
	}
	ms := took.Milliseconds()
	p.LatencyMS = &ms
	return p
}

// PostgresHealthStore reads the health from the database.
type PostgresHealthStore struct {
	pool *storage.Pool
}

// NewPostgresHealthStore returns the store on pool.
func NewPostgresHealthStore(pool *storage.Pool) *PostgresHealthStore {
	return &PostgresHealthStore{pool: pool}
}

// Ping runs the smallest query there is.
func (s *PostgresHealthStore) Ping(ctx context.Context) error {
	var one int
	if err := s.pool.QueryRow(ctx, `SELECT 1`).Scan(&one); err != nil {
		return fmt.Errorf("ping the database: %w", err)
	}
	return nil
}

// EventRelay counts the events that wait for the event log and those that were set aside, each up to healthCountUpTo. The
// tables belong to keelgate-events, and every service writes the first.
func (s *PostgresHealthStore) EventRelay(ctx context.Context) (EventRelayHealth, error) {
	out := EventRelayHealth{CountedUpTo: healthCountUpTo}
	if err := s.pool.QueryRow(ctx, `
		SELECT (SELECT COUNT(*) FROM (SELECT 1 FROM event_outbox LIMIT $1) o),
		       (SELECT COUNT(*) FROM (SELECT 1 FROM event_outbox_dead LIMIT $1) d)`, healthCountUpTo).Scan(&out.Waiting, &out.Dead); err != nil {
		return EventRelayHealth{}, fmt.Errorf("count the events on their way: %w", err)
	}
	err := s.pool.QueryRow(ctx, `
		SELECT GREATEST(EXTRACT(EPOCH FROM now() - created_at), 0)::bigint FROM event_outbox ORDER BY position LIMIT 1`).Scan(&out.OldestWaitingSeconds)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return EventRelayHealth{}, fmt.Errorf("read the oldest event on its way: %w", err)
	}
	return out, nil
}

// WithHealth makes the controller answer for the health of the platform.
func (c *PlatformSettingsController) WithHealth(h *PlatformHealth) *PlatformSettingsController {
	c.health = h
	return c
}

func (c *PlatformSettingsController) handleHealthOverview(w http.ResponseWriter, r *http.Request) {
	claims, ok := c.claims(w, r)
	if !ok {
		return
	}
	if c.health == nil {
		api.ErrorResponse(r.Context(), w, c.logger, api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, "the platform is not checked here", nil), nil)
		return
	}
	view, err := c.health.View(r.Context(), claims.Keelgate.TenantID)
	if err != nil {
		c.settingError(w, r, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, view)
}
