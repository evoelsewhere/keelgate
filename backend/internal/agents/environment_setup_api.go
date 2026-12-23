package agents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
)

// A person sees what the setup script of an environment last did, and can clear what is kept.

// environmentSetupStore reads and clears the results of one environment.
type environmentSetupStore interface {
	EnvironmentSetups(ctx context.Context, tenantID, environmentID string) ([]SetupResult, error)
	ClearEnvironmentSetups(ctx context.Context, env Environment) ([]string, error)
}

// setupRemover removes a kept home folder.
type setupRemover interface {
	RemoveSetup(ctx context.Context, key string) error
}

// SetSetups installs what the setup results are read from and cleared with.
func (s *EnvironmentService) SetSetups(store environmentSetupStore, volumes setupRemover) {
	s.setupRecords, s.setupVolumes = store, volumes
}

// SetupView is one result of an environment's setup script: one for each agent, and for each person of an agent that
// acts for people.
type SetupView struct {
	AgentTypeID string      `json:"agent_type_id"`
	RunID       string      `json:"run_id"`
	Status      SetupStatus `json:"status"`
	RanAt       time.Time   `json:"ran_at"`
	UsedAt      time.Time   `json:"used_at"`
	// ExpiresAt is when a ready result stops being used.
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	DurationSeconds int        `json:"duration_seconds"`
	ExitCode        int        `json:"exit_code"`
	SizeBytes       int64      `json:"size_bytes"`
	// Output is the end of what a script that did not end well wrote. It is left out for an agent that acts for people.
	Output string `json:"output,omitempty"`
}

// SetupResults lists what the setup script of an environment of the caller's tenant did.
func (s *EnvironmentService) SetupResults(ctx context.Context, id string) ([]SetupView, error) {
	env, err := s.repo.GetEnvironment(ctx, tenantFromContext(ctx), id)
	if err != nil {
		return nil, err
	}
	out := []SetupView{}
	if s.setupRecords == nil {
		return out, nil
	}
	results, err := s.setupRecords.EnvironmentSetups(ctx, env.TenantID, env.ID)
	if err != nil {
		return nil, fmt.Errorf("list setup results: %w", err)
	}
	for _, r := range results {
		view := SetupView{
			AgentTypeID: r.AgentTypeID, RunID: r.RunID, Status: r.Status, RanAt: r.RanAt, UsedAt: r.UsedAt,
			DurationSeconds: int(r.Duration.Seconds()), ExitCode: r.ExitCode, SizeBytes: r.Size,
		}
		if r.Status == SetupReady {
			expires := r.RanAt.Add(setupUseFor)
			view.ExpiresAt = &expires
		}
		if !r.Delegated {
			view.Output = r.Output
		}
		out = append(out, view)
	}
	return out, nil
}

// ClearSetupResults forgets what the setup script of an environment kept, so that the next run runs it again.
func (s *EnvironmentService) ClearSetupResults(ctx context.Context, id string) error {
	env, err := s.repo.GetEnvironment(ctx, tenantFromContext(ctx), id)
	if err != nil {
		return err
	}
	return s.clearSetups(ctx, *env)
}

func (s *EnvironmentService) clearSetups(ctx context.Context, env Environment) error {
	if s.setupRecords == nil {
		return nil
	}
	keys, err := s.setupRecords.ClearEnvironmentSetups(ctx, env)
	if err != nil {
		return err
	}
	var errs []error
	for _, key := range keys {
		errs = append(errs, s.setupVolumes.RemoveSetup(ctx, key))
	}
	return errors.Join(errs...)
}

func (c *Controller) handleEnvironmentSetup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	results, err := c.environments.SetupResults(ctx, r.PathValue("id"))
	if err != nil {
		c.writeEnvironmentError(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"results": results})
}

func (c *Controller) handleClearEnvironmentSetup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := c.environments.ClearSetupResults(ctx, r.PathValue("id")); err != nil {
		c.writeEnvironmentError(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
}
