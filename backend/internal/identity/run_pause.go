package identity

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// The pause of new runs, for the whole install. keelgate-agents reads the row when it claims queued runs, so a pause
// counts at once, holds over a restart and ends by the clock of the database.

// Bounds of a pause.
const (
	defaultPauseMinutes = 120
	maxPauseMinutes     = 24 * 60
	maxPauseReasonRunes = 200
	maxPauseBodyBytes   = 8 * 1024
)

var (
	// ErrPauseInvalid is wrapped by what is wrong with a pause.
	ErrPauseInvalid = errors.New("invalid pause")
	// ErrPauseNeedsPerson refuses an agent or a service.
	ErrPauseNeedsPerson = errors.New("only a person can pause new runs")
)

// RunPause is a pause of new runs.
type RunPause struct {
	Reason    string
	StartedAt time.Time
	EndsAt    time.Time
}

// RunPauseView is the pause as the API returns it.
type RunPauseView struct {
	Paused    bool       `json:"paused"`
	Reason    string     `json:"reason,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	EndsAt    *time.Time `json:"ends_at,omitempty"`
	// RunsAtWork counts the runs of the whole install that are starting, work a turn or finish one. Only a reader of the
	// platform settings gets it.
	RunsAtWork *int `json:"runs_at_work,omitempty"`
}

func pauseView(p *RunPause) RunPauseView {
	if p == nil {
		return RunPauseView{}
	}
	return RunPauseView{Paused: true, Reason: p.Reason, StartedAt: &p.StartedAt, EndsAt: &p.EndsAt}
}

// runPauseStore holds the pause.
type runPauseStore interface {
	// Current returns the pause that is on, or nil.
	Current(ctx context.Context) (*RunPause, error)
	// Pause turns the pause on, or replaces the one that is on, for minutes from now. record runs in the same transaction.
	Pause(ctx context.Context, reason string, minutes int, record func(ctx context.Context, p RunPause) error) (RunPause, error)
	// End ends the pause that is on, if any. record runs in the same transaction when there was one.
	End(ctx context.Context, record func(ctx context.Context, p RunPause) error) error
	RunsAtWork(ctx context.Context) (int, error)
}

// PostgresRunPauseRepository stores the pause in run_pause, which has at most one row.
type PostgresRunPauseRepository struct {
	pool *storage.Pool
}

// NewPostgresRunPauseRepository returns the repository on pool.
func NewPostgresRunPauseRepository(pool *storage.Pool) *PostgresRunPauseRepository {
	return &PostgresRunPauseRepository{pool: pool}
}

// Current returns the pause that is on, or nil.
func (r *PostgresRunPauseRepository) Current(ctx context.Context) (*RunPause, error) {
	p, err := scanPause(r.pool.QueryRow(ctx, `SELECT reason, started_at, ends_at FROM run_pause WHERE ends_at > now()`))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the pause of new runs: %w", err)
	}
	return &p, nil
}

func scanPause(row pgx.Row) (RunPause, error) {
	var p RunPause
	err := row.Scan(&p.Reason, &p.StartedAt, &p.EndsAt)
	return p, err
}

// Pause turns the pause on. One that is on keeps its start.
func (r *PostgresRunPauseRepository) Pause(ctx context.Context, reason string, minutes int, record func(ctx context.Context, p RunPause) error) (RunPause, error) {
	var out RunPause
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		var err error
		out, err = scanPause(r.pool.QueryRow(ctx, `
			INSERT INTO run_pause (id, reason, started_at, ends_at) VALUES (TRUE, $1, now(), now() + make_interval(mins => $2))
			ON CONFLICT (id) DO UPDATE SET reason = EXCLUDED.reason, ends_at = EXCLUDED.ends_at,
			    started_at = CASE WHEN run_pause.ends_at > now() THEN run_pause.started_at ELSE EXCLUDED.started_at END
			RETURNING reason, started_at, ends_at`, reason, minutes))
		if err != nil {
			return fmt.Errorf("pause new runs: %w", err)
		}
		return record(ctx, out)
	})
	if err != nil {
		return RunPause{}, err
	}
	return out, nil
}

// End ends the pause that is on. The row stays: keelgate-agents counts how long a run may look for a container from its end.
func (r *PostgresRunPauseRepository) End(ctx context.Context, record func(ctx context.Context, p RunPause) error) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		// The clock of this moment and not now(), the start of the transaction: of two ends at once, the second one waits for
		// the first and must see that the pause is over.
		p, err := scanPause(r.pool.QueryRow(ctx, `
			UPDATE run_pause SET ends_at = clock_timestamp() WHERE ends_at > clock_timestamp()
			RETURNING reason, started_at, ends_at`))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("end the pause of new runs: %w", err)
		}
		return record(ctx, p)
	})
}

// RunsAtWork counts the runs of every tenant that a deployment would cut off. A run that waits for a reply is not one, and
// a pending run is one only while a worker starts it.
func (r *PostgresRunPauseRepository) RunsAtWork(ctx context.Context) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM runs WHERE deleted_at IS NULL
		AND (state IN ('starting', 'active', 'completing') OR (state = 'pending' AND claimed_at IS NOT NULL))`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count the runs at work: %w", err)
	}
	return n, nil
}

// RunPauses reads and changes the pause of new runs.
type RunPauses struct {
	store    runPauseStore
	settings *PlatformSettings
}

// NewRunPauses returns the service. settings says which tenant manages the platform and records the events.
func NewRunPauses(store runPauseStore, settings *PlatformSettings) *RunPauses {
	return &RunPauses{store: store, settings: settings}
}

// Status returns the pause, for everybody who is signed in.
func (p *RunPauses) Status(ctx context.Context) (RunPauseView, error) {
	current, err := p.store.Current(ctx)
	return pauseView(current), err
}

// Overview returns the pause with the count of the runs at work, for the tenant that manages the platform.
func (p *RunPauses) Overview(ctx context.Context, tenantID string) (RunPauseView, error) {
	if err := p.settings.authorize(tenantID); err != nil {
		return RunPauseView{}, err
	}
	view, err := p.Status(ctx)
	if err != nil {
		return RunPauseView{}, err
	}
	n, err := p.store.RunsAtWork(ctx)
	if err != nil {
		return RunPauseView{}, err
	}
	view.RunsAtWork = &n
	return view, nil
}

// Pause turns the pause on for a person of the tenant that manages the platform.
func (p *RunPauses) Pause(ctx context.Context, claims *token.PlatformClaims, reason string, minutes int) (RunPauseView, error) {
	if err := p.mayChange(claims); err != nil {
		return RunPauseView{}, err
	}
	reason = strings.TrimSpace(reason)
	switch {
	case reason == "" || utf8.RuneCountInString(reason) > maxPauseReasonRunes || strings.ContainsFunc(reason, unicode.IsControl):
		return RunPauseView{}, fmt.Errorf("%w: reason must be one line of 1 to %d characters", ErrPauseInvalid, maxPauseReasonRunes)
	case minutes < 1 || minutes > maxPauseMinutes:
		return RunPauseView{}, fmt.Errorf("%w: minutes must be from 1 to %d", ErrPauseInvalid, maxPauseMinutes)
	}
	if _, err := p.store.Pause(ctx, reason, minutes, p.record(claims.Keelgate.TenantID, events.RunsPaused)); err != nil {
		return RunPauseView{}, err
	}
	return p.Overview(ctx, claims.Keelgate.TenantID)
}

// End ends the pause. It does nothing when none is on.
func (p *RunPauses) End(ctx context.Context, claims *token.PlatformClaims) (RunPauseView, error) {
	if err := p.mayChange(claims); err != nil {
		return RunPauseView{}, err
	}
	if err := p.store.End(ctx, p.record(claims.Keelgate.TenantID, events.RunsResumed)); err != nil {
		return RunPauseView{}, err
	}
	return p.Overview(ctx, claims.Keelgate.TenantID)
}

// mayChange admits a person of the tenant that manages the platform. The route has checked the scope.
func (p *RunPauses) mayChange(claims *token.PlatformClaims) error {
	if t := claims.Keelgate.PrincipalType; t != token.PrincipalTypeHuman && t != token.PrincipalTypePAT {
		return ErrPauseNeedsPerson
	}
	return p.settings.authorize(claims.Keelgate.TenantID)
}

func (p *RunPauses) record(tenantID string, typ events.Type) func(ctx context.Context, pause RunPause) error {
	return func(ctx context.Context, pause RunPause) error {
		return p.settings.publish(ctx, events.Event{
			Type: typ, Tenant: tenantID, Subject: "run-pause",
			Entity: events.RunPausePayload{Reason: pause.Reason, EndsAt: pause.EndsAt},
		})
	}
}

// putRunPauseRequest is the body of PUT /identity/platform-settings/run-pause.
type putRunPauseRequest struct {
	Reason string `json:"reason"`
	// Minutes is how long it lasts from now, defaultPauseMinutes when absent.
	Minutes *int `json:"minutes"`
}

func (c *PlatformSettingsController) handleRunPause(w http.ResponseWriter, r *http.Request) {
	if _, ok := c.claims(w, r); !ok {
		return
	}
	view, err := c.pauses.Status(r.Context())
	c.writePause(w, r, view, err)
}

func (c *PlatformSettingsController) handleRunPauseOverview(w http.ResponseWriter, r *http.Request) {
	claims, ok := c.claims(w, r)
	if !ok {
		return
	}
	view, err := c.pauses.Overview(r.Context(), claims.Keelgate.TenantID)
	c.writePause(w, r, view, err)
}

func (c *PlatformSettingsController) handlePauseRuns(w http.ResponseWriter, r *http.Request) {
	claims, ok := c.claims(w, r)
	if !ok {
		return
	}
	var req putRunPauseRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxPauseBodyBytes)
	if !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
		return
	}
	minutes := defaultPauseMinutes
	if req.Minutes != nil {
		minutes = *req.Minutes
	}
	view, err := c.pauses.Pause(r.Context(), claims, req.Reason, minutes)
	c.writePause(w, r, view, err)
}

func (c *PlatformSettingsController) handleEndRunPause(w http.ResponseWriter, r *http.Request) {
	claims, ok := c.claims(w, r)
	if !ok {
		return
	}
	view, err := c.pauses.End(r.Context(), claims)
	c.writePause(w, r, view, err)
}

func (c *PlatformSettingsController) writePause(w http.ResponseWriter, r *http.Request, view RunPauseView, err error) {
	ctx := r.Context()
	switch {
	case err == nil:
		api.JSON(ctx, w, c.logger, http.StatusOK, view)
	case errors.Is(err, ErrPauseInvalid):
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil), nil)
	case errors.Is(err, ErrPauseNeedsPerson):
		api.ErrorResponse(ctx, w, c.logger, api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil), nil)
	default:
		c.settingError(w, r, err)
	}
}
