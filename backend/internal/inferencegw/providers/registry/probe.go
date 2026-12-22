package registry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/compatible"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// A connection test asks for the model list, which costs nothing.
const (
	probeTimeout = 15 * time.Second
	// maxProbeBody bounds one page of the list, and maxProbePages the pages.
	maxProbeBody  = 8 << 20
	maxProbePages = 10
)

// Probe tests an endpoint that is not saved.
func (c *Console) Probe(ctx context.Context, req inferencegw.ProviderProbe) (inferencegw.ProbeResult, error) {
	var none inferencegw.ProbeResult
	baseURL, apis, err := c.endpoint(req.Preset, req.BaseURL, req.APIs)
	if err != nil {
		return none, err
	}
	key, err := cleanKey(req.APIKey)
	if err != nil {
		return none, err
	}
	if key == "" && req.Preset != inferencegw.PresetCompatible {
		return none, invalid("api_key is required")
	}
	return c.probe(ctx, baseURL, apis, key), nil
}

// ProbeSaved tests a saved provider at its saved address, with apiKey or, when
// that is empty, with the stored key.
func (c *Console) ProbeSaved(ctx context.Context, name string, apiKey secretbox.Secret) (inferencegw.ProbeResult, error) {
	var none inferencegw.ProbeResult
	st, err := c.store.Get(ctx, name)
	if err != nil {
		return none, err
	}
	if !st.fromConsole() {
		return none, declarative.ErrManagedByResource
	}
	endpoint := st.Provider.Spec.Compatible
	if endpoint == nil {
		return none, invalid("the provider has no endpoint")
	}
	key, err := cleanKey(apiKey)
	if err != nil {
		return none, err
	}
	if key == "" {
		if key, err = openKey(c.box, &st); err != nil {
			return none, inferencegw.ErrCredentialUnreadable
		}
	}
	return c.probe(ctx, endpoint.BaseURL, endpoint.APIs, key), nil
}

// probe asks the endpoint for its models. Nothing of an answer is returned or
// logged beyond the result, the model count and the status code.
func (c *Console) probe(ctx context.Context, baseURL string, apis []ip.API, key string) inferencegw.ProbeResult {
	if c.checkScheme(baseURL) != nil {
		return inferencegw.ProbeResult{Result: inferencegw.TestAddressRefused}
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	transport := c.guard.Transport()
	// The transport lives for this test only.
	defer transport.CloseIdleConnections()
	client := httpclient.NewWithTransport("github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/registry",
		c.logger, probeTimeout, compatible.Scrubbed(transport, key), c.guard.CheckRedirect)

	// The endpoint is read the way its connector lists it: with the Anthropic
	// headers only when it serves messages and no OpenAI API.
	anthropicList := slices.Contains(apis, ip.APIMessages) && !slices.ContainsFunc(apis, func(a ip.API) bool {
		return a == ip.APIChatCompletions || a == ip.APIResponses || a == ip.APIEmbeddings
	})
	header := http.Header{}
	header.Set("Accept", "application/json")
	query := url.Values{}
	switch {
	case anthropicList:
		header.Set("Anthropic-Version", "2023-06-01")
		if key != "" {
			header.Set("X-Api-Key", key)
		}
		query.Set("limit", "1000")
	case key != "":
		header.Set("Authorization", "Bearer "+key)
	}

	count := 0
	for range maxProbePages {
		page, result := listPage(ctx, client, baseURL, header, query)
		if result.Result != inferencegw.TestOK {
			return result
		}
		count += len(page.Data) + len(page.Models)
		if !anthropicList || !page.HasMore || page.LastID == "" {
			break
		}
		query.Set("after_id", page.LastID)
	}
	return inferencegw.ProbeResult{Result: inferencegw.TestOK, ModelCount: &count}
}

// probePage is one page of a model list, of either shape seen in the wild.
type probePage struct {
	Data    []json.RawMessage `json:"data"`
	Models  []json.RawMessage `json:"models"`
	HasMore bool              `json:"has_more"`
	LastID  string            `json:"last_id"`
}

func listPage(ctx context.Context, client *httpclient.Base, baseURL string, header http.Header, query url.Values) (probePage, inferencegw.ProbeResult) {
	var page probePage
	_, span, resp, err := client.Do(ctx, httpclient.Request{
		Method: http.MethodGet, BaseURL: baseURL, Path: "/models", Query: query, Header: header.Clone(),
	})
	defer span.End()
	if errors.Is(err, integrations.ErrAddressRefused) || errors.Is(err, httpclient.ErrRedirectRefused) {
		return page, inferencegw.ProbeResult{Result: inferencegw.TestAddressRefused}
	}
	if err != nil {
		return page, inferencegw.ProbeResult{Result: inferencegw.TestUnreachable}
	}
	defer func() { _ = resp.Body.Close() }()
	status := resp.StatusCode
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return page, inferencegw.ProbeResult{Result: inferencegw.TestKeyRefused}
	case status == http.StatusNotFound || status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented:
		return page, inferencegw.ProbeResult{Result: inferencegw.TestNoModelList}
	case status >= 200 && status <= 299:
		err := json.NewDecoder(io.LimitReader(resp.Body, maxProbeBody)).Decode(&page)
		if err == nil && (page.Data != nil || page.Models != nil) {
			return page, inferencegw.ProbeResult{Result: inferencegw.TestOK}
		}
	}
	return page, inferencegw.ProbeResult{Result: inferencegw.TestUnexpectedAnswer, StatusCode: &status}
}
