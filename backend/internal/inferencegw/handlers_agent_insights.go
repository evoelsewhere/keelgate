package inferencegw

import (
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
)

// handleAgentInsights handles GET /v1/usage/agent-insights?period=24h|7d|30d|90d&time_zone= and
// GET /v1/usage/agent-type/{slug}?period=&time_zone=, which narrows the same rollups to one agent.
func (c *Controller) handleAgentInsights(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := principalFromClaims(ctx)
	if err != nil || p.TenantID == "" {
		api.ErrorResponse(ctx, w, c.logger, api.UnauthorizedError(api.ErrCodeUnauthorized, "invalid or missing platform token", nil), err)
		return
	}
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
	// A slug is an agent name: at most 63 letters, digits, "-", "_" and ".", starting and ending
	// with a letter or digit. Anything else cannot be an agent principal.
	slug := r.PathValue("slug")
	if slug != "" && !validAgentSlug(slug) {
		api.ErrorResponse(ctx, w, c.logger, api.BadRequestError(api.ErrCodeInvalidField, "a valid agent slug is required", nil), nil)
		return
	}
	agents, err := c.svc.ReadableAgents(ctx, slug)
	if errors.Is(err, ErrAgentUsageForbidden) {
		api.ErrorResponse(ctx, w, c.logger, api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil), nil)
		return
	}
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to authorize agent usage", nil), err)
		return
	}
	out, err := c.svc.Insights(ctx, p.TenantID, period, agents, time.Now().In(loc))
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to get agent insights", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}

// agentSlugRE is the shape of an agent slug.
var agentSlugRE = regexp.MustCompile(`^([A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?)?$`)

func validAgentSlug(slug string) bool { return len(slug) <= 63 && agentSlugRE.MatchString(slug) }
