package agents

import (
	"context"
	"errors"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
)

// maxMessageBody bounds the body of a run start or a message.
const maxMessageBody = 4 << 20

// maxMentionSearch bounds the search text, which may be a pasted address.
const maxMentionSearch = maxMentionIDBytes

// handleMentionables lists what a message to the agent can tag.
func (c *Controller) handleMentionables(w http.ResponseWriter, r *http.Request) {
	ctx := withCallerBearerFrom(r.Context(), r)
	query := r.URL.Query()
	text := query.Get("q")
	if len(text) > maxMentionSearch {
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeInvalidField, "q is too long", nil), nil)
		return
	}
	if c.runs.mentions == nil {
		api.ErrorResponse(ctx, w, c.logger,
			api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, ErrMentionLookup.Error(), nil), nil)
		return
	}
	groups, err := c.runs.mentions.List(ctx, r.PathValue("id"), query.Get("run"), MentionKind(query.Get("kind")), text)
	if err == nil {
		api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"groups": groups})
		return
	}
	var denied *runStartDeniedError
	var apiErr *api.APIError
	switch {
	case c.writeMentionError(ctx, w, err):
		return
	case errors.Is(err, ErrNotFound):
		apiErr = api.NotFoundError(api.ErrCodeResourceNotFound, "agent type or run not found", nil)
	case errors.As(err, &denied):
		apiErr = api.ForbiddenError(api.ErrCodeForbidden, denied.Message(), nil)
	case errors.Is(err, ErrDelegatedRunPrincipal), errors.Is(err, ErrForbidden):
		apiErr = api.ForbiddenError(api.ErrCodeForbidden, "not permitted to start runs for this agent", nil)
	case errors.Is(err, ErrDelegatedRunSteer):
		apiErr = api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil)
	default:
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to list mentionables", nil), err)
		return
	}
	api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
}

// writeMentionError answers the ways mentions are refused, and reports whether err was one.
func (c *Controller) writeMentionError(ctx context.Context, w http.ResponseWriter, err error) bool {
	var refused *MentionError
	switch {
	case errors.As(err, &refused):
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeInvalidField, refused.Error(), map[string]any{
			"kind": refused.Mention.Kind, "id": refused.Mention.ID, "label": refused.Mention.Label, "reason": refused.Reason,
		}), nil)
	case errors.Is(err, ErrMentionsRefused):
		api.ErrorResponse(ctx, w, c.logger, api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil), nil)
	case errors.Is(err, ErrInvalidMentions):
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil), nil)
	case errors.Is(err, ErrMentionLookup):
		api.ErrorResponse(ctx, w, c.logger,
			api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, "A tagged item cannot be checked right now. Try again.", nil), err)
	default:
		return false
	}
	return true
}
