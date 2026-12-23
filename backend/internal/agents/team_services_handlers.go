package agents

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

// The routes of the services of a team's own. No request body is logged: it may carry a registry password.

// TeamServiceView is a service as the console reads it. Credentials are never returned.
type TeamServiceView struct {
	TeamServiceSpec

	Name string `json:"name"`
	// Software is the name an environment uses for the service.
	Software         string     `json:"software"`
	Digest           string     `json:"digest"`
	Version          int64      `json:"version"`
	HasCredentials   bool       `json:"has_credentials,omitempty"`
	RegistryHost     string     `json:"registry_host"`
	DownloadError    string     `json:"download_error,omitempty"`
	DownloadFailedAt *time.Time `json:"download_failed_at,omitempty"`
	// Environments are the names of the environments that use the service.
	Environments []string `json:"environments,omitempty"`
	// ReadProblem says why a check could not read the registry. The pinned digest then stays in use.
	ReadProblem string `json:"read_problem,omitempty"`
}

func teamServiceView(r TeamServiceRecord) TeamServiceView {
	return TeamServiceView{
		TeamServiceSpec: r.Spec, Name: r.Name, Software: software.CustomPrefix + r.Name, Digest: r.Digest, Version: r.Version,
		HasCredentials: r.SealedCredentials != "", RegistryHost: r.RegistryHost, DownloadError: r.DownloadError,
		DownloadFailedAt: r.DownloadFailedAt,
	}
}

// SetTeamServices adds the routes of the services of a team.
func (c *Controller) SetTeamServices(services *TeamServices) { c.services = services }

func (c *Controller) bootTeamServices(mux *api.Mux) {
	if c.services == nil {
		return
	}
	mux.Handle("GET /api/v1/sandbox-services", c.handleListServices)
	mux.Handle("POST /api/v1/sandbox-services", c.handleCreateService)
	mux.Handle("POST /api/v1/sandbox-services/check", c.handleCheckService)
	mux.Handle("PATCH /api/v1/sandbox-services/{name}", c.handleUpdateService)
	mux.Handle("POST /api/v1/sandbox-services/{name}/check", c.handleRecheckService)
	mux.Handle("DELETE /api/v1/sandbox-services/{name}", c.handleDeleteService)
}

// serviceViews are the tenant's services with the environments that use each.
func (s *EnvironmentService) serviceViews(ctx context.Context, services *TeamServices) ([]TeamServiceView, error) {
	tenantID := tenantFromContext(ctx)
	recs, err := services.store.ListTeamServices(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	envs, err := s.repo.ListEnvironments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]TeamServiceView, 0, len(recs))
	for _, r := range recs {
		view := teamServiceView(r)
		for _, env := range envs {
			if slices.ContainsFunc(env.Software, func(sel software.Selection) bool { return sel.Name == view.Software }) {
				view.Environments = append(view.Environments, env.Name)
			}
		}
		slices.SortFunc(view.Environments, strings.Compare)
		out = append(out, view)
	}
	return out, nil
}

func (c *Controller) handleListServices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	views, err := c.environments.serviceViews(ctx, c.services)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to list the services", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{
		"services": views, "api_authoring": c.services.tenants.APIAuthoringEnabled(tenantFromContext(ctx)),
	})
}

func (c *Controller) serviceRequest(w http.ResponseWriter, r *http.Request) (TeamServiceRequest, string, string, bool) {
	var req TeamServiceRequest
	tenantID, principalID, ok := consoleWriter(w, r, c.logger)
	if !ok {
		return req, "", "", false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxImageBody)
	return req, tenantID, principalID, api.DecodeJSON(r.Context(), r, w, c.logger, &req)
}

// serviceRefused answers a failed write of a service.
func (c *Controller) serviceRefused(ctx context.Context, w http.ResponseWriter, err error) {
	if declarative.WriteRefusal(ctx, w, c.logger, err) {
		return
	}
	var apiErr *api.APIError
	var inUse *serviceInUseError
	var logged error
	switch {
	case errors.As(err, &apiErr):
	case errors.As(err, &inUse):
		apiErr = api.ConflictError(errCodeServiceInUse, inUse.Error(), map[string]any{"environments": inUse.Environments})
	case errors.Is(err, errServiceVersion):
		apiErr = api.ConflictError(api.ErrCodeConflict, err.Error(), nil)
	case errors.Is(err, ErrNotFound):
		apiErr = api.NotFoundError(api.ErrCodeResourceNotFound, "service not found", nil)
	default:
		apiErr, logged = api.InternalError(api.ErrCodeInternalError, "failed to write the service", nil), err
	}
	api.ErrorResponse(ctx, w, c.logger, apiErr, logged)
}

func (c *Controller) handleCreateService(w http.ResponseWriter, r *http.Request) {
	req, tenantID, principalID, ok := c.serviceRequest(w, r)
	if !ok {
		return
	}
	rec, err := c.services.Create(r.Context(), tenantID, principalID, req)
	if err != nil {
		c.serviceRefused(r.Context(), w, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusCreated, teamServiceView(rec))
}

func (c *Controller) handleCheckService(w http.ResponseWriter, r *http.Request) {
	req, tenantID, _, ok := c.serviceRequest(w, r)
	if !ok {
		return
	}
	out, err := c.services.Check(r.Context(), tenantID, req)
	if err != nil {
		c.serviceRefused(r.Context(), w, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, out)
}

func (c *Controller) handleUpdateService(w http.ResponseWriter, r *http.Request) {
	req, tenantID, principalID, ok := c.serviceRequest(w, r)
	if !ok {
		return
	}
	rec, err := c.services.Update(r.Context(), tenantID, principalID, r.PathValue("name"), req)
	if err != nil {
		c.serviceRefused(r.Context(), w, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, teamServiceView(rec))
}

func (c *Controller) handleRecheckService(w http.ResponseWriter, r *http.Request) {
	tenantID, principalID, ok := consoleWriter(w, r, c.logger)
	if !ok {
		return
	}
	rec, readProblem, err := c.services.Recheck(r.Context(), tenantID, principalID, r.PathValue("name"))
	if err != nil {
		c.serviceRefused(r.Context(), w, err)
		return
	}
	out := teamServiceView(rec)
	out.ReadProblem = readProblem
	api.JSON(r.Context(), w, c.logger, http.StatusOK, out)
}

func (c *Controller) handleDeleteService(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := consoleWriter(w, r, c.logger)
	if !ok {
		return
	}
	if err := c.services.Delete(r.Context(), tenantID, r.PathValue("name")); err != nil {
		c.serviceRefused(r.Context(), w, err)
		return
	}
	api.NoBody(w, http.StatusNoContent)
}
