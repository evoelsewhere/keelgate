package agents

import (
	"errors"
	"net/http"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// The write routes of the integrations, contract of docs/adr/2026-12-23-console-setup.md, section 5.
// No request body here is logged: several carry a credential, a code or a state.

// maxIntegrationBody bounds a request body; a private key is under 4 KiB.
const maxIntegrationBody = 64 << 10

const errCodeGitHubUnreachable = "github_unreachable"

// WithAuthoring adds the routes that connect, change and disconnect integrations.
func (c *IntegrationController) WithAuthoring(authoring *IntegrationAuthoring) *IntegrationController {
	c.authoring = authoring
	return c
}

func (c *IntegrationController) bootWrites(mux *api.Mux) {
	mux.Handle("POST /api/v1/integrations/github/setups", c.handleStartSetup)
	mux.Handle("GET /api/v1/integrations/setups", c.handleListSetups)
	mux.Handle("POST /api/v1/integrations/github/setups/exchange", c.handleExchange)
	mux.Handle("POST /api/v1/integrations/github/setups/{id}/finish", c.handleFinish)
	// The providers with a form. GitHub's routes are the more specific ones.
	mux.Handle("POST /api/v1/integrations/{provider}/setups", c.handleStartProviderSetup)
	mux.Handle("POST /api/v1/integrations/{provider}/setups/{id}/finish", c.handleFinishProviderSetup)
	mux.Handle("DELETE /api/v1/integrations/setups/{id}", c.handleCancelSetup)
	mux.Handle("PUT /api/v1/integrations/{name}", c.handleUpdate)
	mux.Handle("PUT /api/v1/integrations/{name}/credentials", c.handleSetCredentials)
	mux.Handle("DELETE /api/v1/integrations/{name}", c.handleDelete)
}

// caller returns the tenant and principal of the request, or answers 401.
func (c *IntegrationController) caller(w http.ResponseWriter, r *http.Request) (tenantID, principalID string, ok bool) {
	ctx := r.Context()
	claims, ok := token.ClaimsFromContext(ctx)
	if !ok || claims.Keelgate.TenantID == "" || claims.Subject == "" {
		api.ErrorResponse(ctx, w, c.logger, api.UnauthorizedError(api.ErrCodeUnauthorized, "missing tenant in token", nil), nil)
		return "", "", false
	}
	return claims.Keelgate.TenantID, claims.Subject, true
}

// decode reads the caller and the body of a write.
func (c *IntegrationController) decode(w http.ResponseWriter, r *http.Request, dest any) (tenantID, principalID string, ok bool) {
	tenantID, principalID, ok = c.caller(w, r)
	if !ok {
		return "", "", false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxIntegrationBody)
	return tenantID, principalID, api.DecodeJSON(r.Context(), r, w, c.logger, dest)
}

// refused answers a failed write.
func (c *IntegrationController) refused(w http.ResponseWriter, r *http.Request, err error) {
	ctx := r.Context()
	if declarative.WriteRefusal(ctx, w, c.logger, err) {
		return
	}
	var refusal *IntegrationRefusal
	var checked *integrations.CheckError
	var apiErr *api.APIError
	var logged error
	switch {
	case errors.As(err, &checked):
		apiErr = checkRefusal(checked)
	case errors.As(err, &refusal) && refusal.Conflict:
		apiErr = api.ConflictError(api.ErrCodeConflict, refusal.Message, nil)
	case errors.As(err, &refusal):
		apiErr = api.ValidationError(api.ErrCodeValidationFailed, refusal.Message, nil)
	case errors.Is(err, ErrIntegrationDeclared):
		apiErr = api.ConflictError(api.ErrCodeManagedByResource, ErrIntegrationDeclared.Error(), nil)
	case errors.Is(err, ErrIntegrationVersion):
		apiErr = api.ConflictError(api.ErrCodeConflict, ErrIntegrationVersion.Error(), nil)
	case errors.Is(err, ErrSetupNotFound):
		apiErr = api.NotFoundError(api.ErrCodeResourceNotFound, ErrSetupNotFound.Error(), nil)
	case errors.Is(err, ErrIntegrationNotFound):
		apiErr = api.NotFoundError(api.ErrCodeResourceNotFound, "integration not found", nil)
	case errors.Is(err, ErrGitHubUnreachable):
		apiErr = &api.APIError{Code: errCodeGitHubUnreachable, Message: ErrGitHubUnreachable.Error(), StatusCode: http.StatusBadGateway}
	default:
		apiErr, logged = api.InternalError(api.ErrCodeInternalError, "failed to write the integration", nil), err
	}
	api.ErrorResponse(ctx, w, c.logger, apiErr, logged)
}

// errCodeCheckFailed is a value of a form that was refused. The details name
// the field, the reason and, for missing_scope, the scopes.
const errCodeCheckFailed = "integration_check_failed"

// checkMessages word each reason. No text of a provider is in them.
var checkMessages = map[string]string{
	integrations.ReasonInvalidCredential: "the provider refused this value",
	integrations.ReasonMissingScope:      "the token lacks a scope",
	integrations.ReasonNotFound:          "the provider found nothing by this value",
	integrations.ReasonWrongKind:         "this is not the kind of value the field takes",
	integrations.ReasonExpired:           "this credential has expired",
	integrations.ReasonAddressRefused:    "this address is not one that may be called",
	integrations.ReasonUnreachable:       "the provider did not answer as expected",
	integrations.ReasonTimeout:           "the provider did not answer in time",
	integrations.ReasonRateLimited:       "the provider limits the calls; try again later",
	integrations.ReasonMalformed:         "this value is missing or does not have the expected form",
	integrations.ReasonDifferentAccount:  "this credential belongs to another account",
}

func checkRefusal(e *integrations.CheckError) *api.APIError {
	status := http.StatusBadRequest
	switch e.Reason {
	case integrations.ReasonUnreachable, integrations.ReasonTimeout:
		status = http.StatusBadGateway
	case integrations.ReasonRateLimited:
		status = http.StatusTooManyRequests
	}
	message := e.Field + ": " + checkMessages[e.Reason]
	details := map[string]any{"field": e.Field, "reason": e.Reason}
	if len(e.Scopes) > 0 {
		message += " (" + strings.Join(e.Scopes, ", ") + ")"
		details["scopes"] = e.Scopes
	}
	return &api.APIError{Code: errCodeCheckFailed, Message: message, Details: details, StatusCode: status}
}

func (c *IntegrationController) handleStartSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name         string `json:"name"`
		Organization string `json:"organization"`
	}
	tenantID, principalID, ok := c.decode(w, r, &req)
	if !ok {
		return
	}
	out, err := c.authoring.StartSetup(r.Context(), tenantID, principalID, req.Name, req.Organization)
	if err != nil {
		c.refused(w, r, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusCreated, out)
}

func (c *IntegrationController) handleStartProviderSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	tenantID, principalID, ok := c.decode(w, r, &req)
	if !ok {
		return
	}
	out, err := c.authoring.StartProviderSetup(r.Context(), tenantID, principalID, r.PathValue("provider"), req.Name)
	if err != nil {
		c.refused(w, r, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusCreated, out)
}

func (c *IntegrationController) handleFinishProviderSetup(w http.ResponseWriter, r *http.Request) {
	var req ProviderForm
	tenantID, principalID, ok := c.decode(w, r, &req)
	if !ok {
		return
	}
	out, err := c.authoring.FinishProviderSetup(r.Context(), tenantID, principalID, r.PathValue("provider"), r.PathValue("id"), req)
	if err != nil {
		c.refused(w, r, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, out)
}

func (c *IntegrationController) handleListSetups(w http.ResponseWriter, r *http.Request) {
	tenantID, principalID, ok := c.caller(w, r)
	if !ok {
		return
	}
	out, err := c.authoring.ListSetups(r.Context(), tenantID, principalID)
	if err != nil {
		c.refused(w, r, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, map[string]any{"setups": out})
}

func (c *IntegrationController) handleExchange(w http.ResponseWriter, r *http.Request) {
	var req struct {
		State secretbox.Secret `json:"state"`
		Code  secretbox.Secret `json:"code"`
	}
	tenantID, principalID, ok := c.decode(w, r, &req)
	if !ok {
		return
	}
	out, err := c.authoring.Exchange(r.Context(), tenantID, principalID, req.State, req.Code)
	if err != nil {
		c.refused(w, r, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, out)
}

func (c *IntegrationController) handleFinish(w http.ResponseWriter, r *http.Request) {
	tenantID, principalID, ok := c.caller(w, r)
	if !ok {
		return
	}
	out, err := c.authoring.Finish(r.Context(), tenantID, principalID, r.PathValue("id"))
	if err != nil {
		c.refused(w, r, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, out)
}

func (c *IntegrationController) handleCancelSetup(w http.ResponseWriter, r *http.Request) {
	tenantID, principalID, ok := c.caller(w, r)
	if !ok {
		return
	}
	if err := c.authoring.CancelSetup(r.Context(), tenantID, principalID, r.PathValue("id")); err != nil {
		c.refused(w, r, err)
		return
	}
	api.NoBody(w, http.StatusNoContent)
}

func (c *IntegrationController) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var req IntegrationUpdate
	tenantID, principalID, ok := c.decode(w, r, &req)
	if !ok {
		return
	}
	out, err := c.authoring.Update(r.Context(), tenantID, principalID, r.PathValue("name"), req)
	if err != nil {
		c.refused(w, r, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, out)
}

func (c *IntegrationController) handleSetCredentials(w http.ResponseWriter, r *http.Request) {
	var req CredentialUpdate
	tenantID, principalID, ok := c.decode(w, r, &req)
	if !ok {
		return
	}
	out, err := c.authoring.SetCredentials(r.Context(), tenantID, principalID, r.PathValue("name"), req)
	if err != nil {
		c.refused(w, r, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, out)
}

func (c *IntegrationController) handleDelete(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := c.caller(w, r)
	if !ok {
		return
	}
	if err := c.authoring.Delete(r.Context(), tenantID, r.PathValue("name")); err != nil {
		c.refused(w, r, err)
		return
	}
	api.NoBody(w, http.StatusNoContent)
}
