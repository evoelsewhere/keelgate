package agents

import (
	"context"
	"errors"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/suggest"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
)

const maxSuggestionBody = 3 << 20

// SetSuggestions adds the route of the suggestions.
func (c *Controller) SetSuggestions(s *SuggestionService) { c.suggestions = s }

// GET lists what the caller may read through one connection, for the picker.
func (c *Controller) handleSuggestionRepositories(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	names, err := c.suggestions.Repositories(withCallerBearerFrom(ctx, r), tenantFromContext(ctx), r.URL.Query().Get("connection"))
	if err != nil {
		c.suggestionRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"repositories": names})
}

// No request body is logged: it holds the files of a project.
func (c *Controller) handleSuggestEnvironment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID, _, ok := consoleWriter(w, r, c.logger)
	if !ok {
		return
	}
	var req SuggestionRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxSuggestionBody)
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	result, err := c.suggestions.Suggest(withCallerBearerFrom(ctx, r), tenantID, req)
	if err != nil {
		c.suggestionRefused(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, result)
}

// suggestionAnswers are the refusals a person can act on, by their error.
var suggestionAnswers = []struct {
	err         error
	code, field string
}{
	{errRepositoryNotFound, "repository_not_found", "repository"},
	{errNoBranch, "branch_not_found", "branch"},
	{suggest.ErrNoFolder, "folder_not_found", "folder"},
	{suggest.ErrTooLarge, "repository_too_large", "repository"},
	{errSuggestionsBusy, "repository_busy", ""},
	{ghclient.ErrRateLimited, "repository_unreachable", ""},
	{ghclient.ErrUnavailable, "repository_unreachable", ""},
	{context.DeadlineExceeded, "repository_unreachable", ""},
}

func suggestionAnswer(err error) error {
	if errors.Is(err, errRepositoryForbidden) {
		return api.ForbiddenError(api.ErrCodeForbidden, errRepositoryForbidden.Error(), nil)
	}
	for _, a := range suggestionAnswers {
		if !errors.Is(err, a.err) {
			continue
		}
		message := a.err.Error()
		if a.code == "repository_unreachable" {
			message = "GitHub cannot be read now. Try again, or drop the files."
		}
		var details map[string]any
		if a.field != "" {
			details = map[string]any{"field": a.field}
		}
		return unprocessable(a.code, message, details)
	}
	return err
}

func (c *Controller) suggestionRefused(ctx context.Context, w http.ResponseWriter, err error) {
	var apiErr *api.APIError
	var logged error
	if !errors.As(suggestionAnswer(err), &apiErr) {
		apiErr, logged = api.InternalError(api.ErrCodeInternalError, "failed to read the repository", nil), err
	}
	api.ErrorResponse(ctx, w, c.logger, apiErr, logged)
}
