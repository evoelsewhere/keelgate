package agents

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// Moving a queued run to the front of its tenant's line.

// maxTimesPassed is how many moved runs may pass a queued run. After that a moved run goes behind it, so no run waits for
// ever behind those that others move.
const maxTimesPassed = 3

var (
	// ErrRunNotQueued is returned for a run that has left the queue.
	ErrRunNotQueued = errors.New("the run is not queued any more")
	// ErrMoveNeedsPerson is returned to an agent or a service that moves a run.
	ErrMoveNeedsPerson = errors.New("only a person can move a run to the front")
)

// linePlace is a queued run's place in its tenant's line.
type linePlace struct {
	ID string
	// LineAt orders the line, and NotBefore the claims.
	LineAt, NotBefore time.Time
	Passed            int
	// Failing is a run that pauses after a failed start. Its pause stays its own.
	Failing bool
}

// moveToFront returns the places that change when the run id goes to the front of line. It goes behind the last run before
// it that was passed maxTimesPassed times. The runs exchange their times and take no new ones, so runs of other tenants
// keep as many of this tenant's before them. It returns none for a run that has nobody to pass.
func moveToFront(line []linePlace, id string) []linePlace {
	i := slices.IndexFunc(line, func(p linePlace) bool { return p.ID == id })
	front := i
	for front > 0 && line[front-1].Passed < maxTimesPassed {
		front--
	}
	if i < 0 || front == i {
		return nil
	}
	old := line[front : i+1]
	moved := slices.Concat(old[len(old)-1:], old[:len(old)-1])
	var due []time.Time
	for _, p := range old {
		if !p.Failing {
			due = append(due, p.NotBefore)
		}
	}
	slices.SortFunc(due, time.Time.Compare)
	for k := range moved {
		moved[k].LineAt = old[k].LineAt
		// Two runs of one time would stand by their ids.
		if k > 0 && !moved[k].LineAt.After(moved[k-1].LineAt) {
			moved[k].LineAt = moved[k-1].LineAt.Add(time.Microsecond)
		}
		if k > 0 {
			moved[k].Passed++
		}
		if !moved[k].Failing {
			moved[k].NotBefore, due = due[0], due[1:]
		}
	}
	return moved
}

// MoveRunToFront moves a queued run to the front of the tenant's line, for a person who may write every run of the tenant.
// It returns what the run waits for now, and whether it moved.
func (s *RunService) MoveRunToFront(ctx context.Context, id string) (QueuedRun, bool, error) {
	ctx, span := agentsTracer.Start(ctx, "agents.MoveRunToFront")
	defer span.End()
	run, _, err := s.loadRunForAction(ctx, id, "read")
	if err != nil {
		return QueuedRun{}, false, err
	}
	claims := claimsFromContext(ctx)
	if claims == nil || claims.Keelgate.PrincipalType != token.PrincipalTypeHuman && claims.Keelgate.PrincipalType != token.PrincipalTypePAT {
		return QueuedRun{}, false, ErrMoveNeedsPerson
	}
	if err = s.authz.checkTenantRuns(ctx, "write"); err != nil {
		return QueuedRun{}, false, err
	}
	moved, err := s.repo.MoveRunToFront(ctx, run.TenantID, id)
	if err != nil {
		if !errors.Is(err, ErrRunNotQueued) {
			observability.RecordFailure(span, err, errSpanMoveRun)
		}
		return QueuedRun{}, false, err
	}
	queue, err := s.QueuedRuns(ctx, []string{id})
	if err != nil {
		return QueuedRun{}, false, err
	}
	if len(queue) == 0 {
		// It started in between.
		return QueuedRun{}, false, ErrRunNotQueued
	}
	return queue[0], moved, nil
}

// handleMoveRunToFront handles POST /api/v1/runs/{id}/front.
func (c *Controller) handleMoveRunToFront(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	run, moved, err := c.runs.MoveRunToFront(ctx, r.PathValue("id"))
	switch {
	case err == nil:
		api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"run": run, "moved": moved})
	case errors.Is(err, ErrNotFound):
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil), nil)
	case errors.Is(err, ErrMoveNeedsPerson):
		api.ErrorResponse(ctx, w, c.logger, api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil), nil)
	case errors.Is(err, ErrForbidden):
		api.ErrorResponse(ctx, w, c.logger, api.ForbiddenError(api.ErrCodeForbidden,
			"not permitted to move runs: requires the agents:runs:write scope", nil), nil)
	case errors.Is(err, ErrRunNotQueued):
		api.ErrorResponse(ctx, w, c.logger, api.ConflictError(api.ErrCodeConflict, err.Error(), nil), nil)
	default:
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to move the run", nil), err)
	}
}
