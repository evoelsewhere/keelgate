package agents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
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

// setupOutputReader says which agents' runs the caller may read. What a script wrote is part of its run.
type setupOutputReader interface {
	ReadableRunAgents(ctx context.Context, tenantID string) (map[string]bool, error)
}

// SetSetups installs what the setup results are read from and cleared with, and who may read what a script wrote. Without
// runs nobody may.
func (s *EnvironmentService) SetSetups(store environmentSetupStore, volumes setupRemover, runs setupOutputReader) {
	s.setupRecords, s.setupVolumes, s.setupRuns = store, volumes, runs
}

// ReadableRunAgents are the agents of the tenant whose runs the caller may read, by ID.
func (s *RunService) ReadableRunAgents(ctx context.Context, tenantID string) (map[string]bool, error) {
	ats, err := s.atRepo.ListAgentTypesWithDeleted(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list agent types: %w", err)
	}
	ids, err := s.authz.readableRunAgentTypes(ctx, ats)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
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
	// Output is the end of what a script that did not end well wrote. It is left out for an agent that acts for people,
	// and for one whose runs the caller may not read, which OutputHidden reports.
	Output       string `json:"output,omitempty"`
	OutputHidden bool   `json:"output_hidden,omitempty"`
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
	readable := map[string]bool{}
	if s.setupRuns != nil && slices.ContainsFunc(results, func(r SetupResult) bool { return r.Output != "" }) {
		if readable, err = s.setupRuns.ReadableRunAgents(ctx, env.TenantID); err != nil {
			return nil, err
		}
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
		if !r.Delegated && readable[r.AgentTypeID] {
			view.Output = r.Output
		}
		view.OutputHidden = r.Output != "" && view.Output == ""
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
