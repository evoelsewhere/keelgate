package inferencegw

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// The provider routes of the Catalog API:
//
//	POST   /providers                     create a console provider
//	PUT    /providers/{name}              change it
//	PUT    /providers/{name}/credential   replace its credential
//	DELETE /providers/{name}              delete it
//	POST   /providers/test                test an endpoint that is not saved
//	POST   /providers/{name}/test         test a saved provider
//
// Every one of them is a write: catalog.apiAuthoring false refuses it, the
// tests included, and none returns or logs a credential.

// providerAdmin manages the providers made in the console.
type providerAdmin interface {
	List(ctx context.Context) ([]ConsoleProvider, error)
	Create(ctx context.Context, req ProviderCreate) (ConsoleProvider, error)
	Update(ctx context.Context, name string, req ProviderUpdate) (ConsoleProvider, error)
	SetCredential(ctx context.Context, name string, cred ProviderCredential) (ConsoleProvider, error)
	Delete(ctx context.Context, name string) error
	Probe(ctx context.Context, req ProviderProbe) (ProbeResult, error)
	ProbeSaved(ctx context.Context, name string, cred ProviderCredential) (ProbeResult, error)
}

// Error codes of the provider routes.
const (
	codeResourceExists     = "resource_exists"
	codeVersionConflict    = "version_conflict"
	codeCredentialRequired = "credential_required"
	codeProviderInUse      = "provider_in_use"
)

// maxProviderRequest bounds a request body of the provider routes.
const maxProviderRequest = 64 << 10

type providerCreateRequest struct {
	Name        string           `json:"name"`
	Preset      string           `json:"preset"`
	DisplayName string           `json:"display_name"`
	APIKey      secretbox.Secret `json:"api_key"`
	BaseURL     string           `json:"base_url"`
	APIs        []string         `json:"apis"`
	Models      []string         `json:"models"`
	// DecisionModels names models served on systemone that the endpoint does not mark.
	DecisionModels []string `json:"decision_models"`

	Bedrock           *BedrockSettings  `json:"bedrock"`
	VertexAI          *VertexAISettings `json:"vertexai"`
	Azure             *AzureSettings    `json:"azure"`
	Headers           []HeaderSetting   `json:"headers"`
	AWSKey            *AWSKey           `json:"aws_key"`
	ServiceAccountKey secretbox.Secret  `json:"service_account_key"`
}

type providerUpdateRequest struct {
	Version     int64            `json:"version"`
	DisplayName string           `json:"display_name"`
	Enabled     *bool            `json:"enabled"`
	Models      []string         `json:"models"`
	BaseURL     string           `json:"base_url"`
	APIs        []string         `json:"apis"`
	APIKey      secretbox.Secret `json:"api_key"`
	// DecisionModels is left as stored when absent.
	DecisionModels []string `json:"decision_models"`

	AWSKey            *AWSKey          `json:"aws_key"`
	ServiceAccountKey secretbox.Secret `json:"service_account_key"`
	// The blocks and the headers are left as stored when absent.
	Bedrock  *BedrockSettings  `json:"bedrock"`
	VertexAI *VertexAISettings `json:"vertexai"`
	Azure    *AzureSettings    `json:"azure"`
	Headers  []HeaderSetting   `json:"headers"`
}

type providerKeyRequest struct {
	APIKey            secretbox.Secret `json:"api_key"`
	AWSKey            *AWSKey          `json:"aws_key"`
	ServiceAccountKey secretbox.Secret `json:"service_account_key"`
}

type providerTestRequest struct {
	Preset  string           `json:"preset"`
	BaseURL string           `json:"base_url"`
	APIs    []string         `json:"apis"`
	APIKey  secretbox.Secret `json:"api_key"`

	Bedrock           *BedrockSettings  `json:"bedrock"`
	VertexAI          *VertexAISettings `json:"vertexai"`
	Azure             *AzureSettings    `json:"azure"`
	Headers           []HeaderSetting   `json:"headers"`
	AWSKey            *AWSKey           `json:"aws_key"`
	ServiceAccountKey secretbox.Secret  `json:"service_account_key"`
}

// handleListProviders returns every provider with its credential mode and
// health. It never returns a credential. A console provider is listed from its
// row, so it shows at once, before this replica has built it.
func (c *CatalogController) handleListProviders(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	console, err := c.admin.List(ctx)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to list providers", nil), err)
		return
	}
	out := []ProviderStatus{}
	loaded := map[ProviderName]ProviderStatus{}
	for _, st := range c.providers.ProviderStatuses() {
		if st.Source == ProviderSourceAPI {
			loaded[st.Name] = st
			continue
		}
		out = append(out, st)
	}
	for i := range console {
		out = append(out, consoleStatus(&console[i], loaded))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"data": out, "api_authoring": c.apiAuthoring})
}

// consoleStatus is the row of a console provider with the health this replica
// found for that version of it.
func consoleStatus(p *ConsoleProvider, loaded map[ProviderName]ProviderStatus) ProviderStatus {
	out := ProviderStatus{
		ProviderInfo: ProviderInfo{
			Name: p.ProviderName(), Type: string(p.Type()), DisplayName: p.DisplayName, Resource: p.Name,
			Location: p.location(), CredentialMode: CredentialModeNone, Models: p.Models, DecisionModels: p.DecisionModels,
			Bedrock: p.Bedrock, VertexAI: p.VertexAI, Azure: p.Azure, Headers: p.Headers,
			Source: ProviderSourceAPI, Preset: p.Preset, Enabled: p.Enabled, APIs: p.APIs,
			CredentialUpdatedAt: p.CredentialUpdatedAt, Version: p.Version,
		},
		Status: ProviderStatusPending,
	}
	if p.HasKey {
		out.CredentialMode = CredentialModeSecret
	}
	if !p.Enabled {
		out.Status = ProviderStatusDisabled
		return out
	}
	st, ok := loaded[out.Name]
	if !ok || st.Version != p.Version {
		return out
	}
	out.Error, out.ModelCount, out.LastDiscoveredAt = st.Error, st.ModelCount, st.LastDiscoveredAt
	switch {
	case out.Error != "":
		out.Status = ProviderStatusError
	case out.LastDiscoveredAt != nil:
		out.Status = ProviderStatusReady
	}
	return out
}

// location is what a list shows as the place of the provider.
func (p *ConsoleProvider) location() string {
	switch {
	case p.Bedrock != nil:
		return p.Bedrock.Region
	case p.VertexAI != nil:
		return p.VertexAI.ProjectID + "/" + p.VertexAI.Location
	case p.Azure != nil:
		return p.Azure.Endpoint
	}
	return p.BaseURL
}

// writtenProvider answers a write with the provider as the list shows it.
func (c *CatalogController) writtenProvider(ctx context.Context, w http.ResponseWriter, status int, p *ConsoleProvider) {
	loaded := map[ProviderName]ProviderStatus{}
	for _, st := range c.providers.ProviderStatuses() {
		if st.Source == ProviderSourceAPI {
			loaded[st.Name] = st
		}
	}
	api.JSON(ctx, w, c.logger, status, map[string]any{"data": consoleStatus(p, loaded)})
}

// decodeSecretBody decodes a request that can carry an API key. Unlike
// api.DecodeJSON it keeps the decoder's message, which quotes the body, out of
// the answer and the logs. An empty body passes when optional.
func (c *CatalogController) decodeSecretBody(ctx context.Context, w http.ResponseWriter, r *http.Request, dest any, optional bool) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxProviderRequest)
	err := api.DecodeBody(r, dest)
	if err == nil || (optional && errors.Is(err, io.EOF)) {
		return true
	}
	apiErr := api.ClassifyDecodeError(err)
	apiErr.Details = nil
	api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
	return false
}

// writeProviderError answers what a provider write or test failed with.
func (c *CatalogController) writeProviderError(ctx context.Context, w http.ResponseWriter, err error) {
	if declarative.WriteRefusal(ctx, w, c.logger, err) {
		return
	}
	var inUse *ProviderInUseError
	var apiErr *api.APIError
	switch {
	case errors.As(err, &inUse):
		apiErr = api.ConflictError(codeProviderInUse, inUse.Error(), map[string]any{"virtual_models": inUse.VirtualModels})
	case errors.Is(err, ErrProviderExists):
		apiErr = api.ConflictError(codeResourceExists, ErrProviderExists.Error(), nil)
	case errors.Is(err, ErrProviderVersion):
		apiErr = api.ConflictError(codeVersionConflict, ErrProviderVersion.Error(), nil)
	case errors.Is(err, ErrProviderNotFound):
		apiErr = api.NotFoundError("not_found", ErrProviderNotFound.Error(), nil)
	case errors.Is(err, ErrCredentialRequired):
		apiErr = api.BadRequestError(codeCredentialRequired, ErrCredentialRequired.Error(), nil)
	case errors.Is(err, ErrCredentialUnreadable):
		apiErr = api.BadRequestError(codeCredentialRequired, ErrCredentialUnreadable.Error(), nil)
	case errors.Is(err, ErrProviderInvalid):
		apiErr = api.BadRequestError("invalid_request", refusalText(err), nil)
	default:
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "the provider request failed", nil), err)
		return
	}
	api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
}

// refusalText is what a person reads for a refused provider. The names that sort the error are left out.
func refusalText(err error) string {
	text := strings.TrimPrefix(err.Error(), ErrProviderInvalid.Error()+": ")
	return strings.TrimPrefix(text, dv1.ErrInvalid.Error()+": ")
}

func (c *CatalogController) handleCreateProvider(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req providerCreateRequest
	if c.refuseLocked(ctx, w) || !c.decodeSecretBody(ctx, w, r, &req, false) {
		return
	}
	created, err := c.admin.Create(ctx, ProviderCreate(req))
	if err != nil {
		c.writeProviderError(ctx, w, err)
		return
	}
	c.writtenProvider(ctx, w, http.StatusCreated, &created)
}

func (c *CatalogController) handleUpdateProvider(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req providerUpdateRequest
	if c.refuseLocked(ctx, w) || !c.decodeSecretBody(ctx, w, r, &req, false) {
		return
	}
	if req.Version < 1 || req.Enabled == nil {
		api.ErrorResponse(ctx, w, c.logger, api.BadRequestError("invalid_request", "version and enabled are required", nil), nil)
		return
	}
	updated, err := c.admin.Update(ctx, r.PathValue("name"), ProviderUpdate{
		Version: req.Version, DisplayName: req.DisplayName, Enabled: *req.Enabled, Models: req.Models,
		BaseURL: req.BaseURL, APIs: req.APIs, APIKey: req.APIKey, DecisionModels: req.DecisionModels,
		AWSKey: req.AWSKey, ServiceAccountKey: req.ServiceAccountKey,
		Bedrock: req.Bedrock, VertexAI: req.VertexAI, Azure: req.Azure, Headers: req.Headers,
	})
	if err != nil {
		c.writeProviderError(ctx, w, err)
		return
	}
	c.writtenProvider(ctx, w, http.StatusOK, &updated)
}

func (c *CatalogController) handleSetProviderCredential(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req providerKeyRequest
	if c.refuseLocked(ctx, w) || !c.decodeSecretBody(ctx, w, r, &req, false) {
		return
	}
	updated, err := c.admin.SetCredential(ctx, r.PathValue("name"), ProviderCredential(req))
	if err != nil {
		c.writeProviderError(ctx, w, err)
		return
	}
	c.writtenProvider(ctx, w, http.StatusOK, &updated)
}

func (c *CatalogController) handleDeleteProvider(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if c.refuseLocked(ctx, w) {
		return
	}
	if err := c.admin.Delete(ctx, r.PathValue("name")); err != nil {
		c.writeProviderError(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
}

func (c *CatalogController) handleTestProvider(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req providerTestRequest
	if c.refuseLocked(ctx, w) || !c.decodeSecretBody(ctx, w, r, &req, false) {
		return
	}
	result, err := c.admin.Probe(ctx, ProviderProbe(req))
	if err != nil {
		c.writeProviderError(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"data": result})
}

// handleTestSavedProvider takes no address: a stored key is only ever sent to
// the address it was saved with.
func (c *CatalogController) handleTestSavedProvider(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req providerKeyRequest
	if c.refuseLocked(ctx, w) || !c.decodeSecretBody(ctx, w, r, &req, true) {
		return
	}
	result, err := c.admin.ProbeSaved(ctx, r.PathValue("name"), ProviderCredential(req))
	if err != nil {
		c.writeProviderError(ctx, w, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"data": result})
}
