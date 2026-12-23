package registry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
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

// Probe tests an endpoint that is not saved. A compatible one that names no API
// is also asked which it serves.
func (c *Console) Probe(ctx context.Context, req inferencegw.ProviderProbe) (inferencegw.ProbeResult, error) {
	var none inferencegw.ProbeResult
	baseURL, apis, err := c.probeEndpoint(req.Preset, req.BaseURL, req.APIs)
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
	result := c.probe(ctx, baseURL, apis, key)
	if req.Preset == inferencegw.PresetCompatible && len(req.APIs) == 0 {
		c.detect(ctx, baseURL, key, &result)
	}
	return result, nil
}

// probeEndpoint is endpoint for a test, where a compatible one may name no API.
func (c *Console) probeEndpoint(preset, baseURL string, apis []string) (string, []ip.API, error) {
	if preset == inferencegw.PresetCompatible && len(apis) == 0 && baseURL != "" {
		parsed, err := parseBaseURL(baseURL)
		return parsed, nil, err
	}
	return c.endpoint(preset, baseURL, apis)
}

// probedRoutes are the routes a test posts an empty object to. An endpoint that
// serves one refuses the body with 400 or 422, which costs nothing.
var probedRoutes = []struct {
	api  ip.API
	path string
}{
	{ip.APIChatCompletions, "/chat/completions"},
	{ip.APIResponses, "/responses"},
	{ip.APIEmbeddings, "/embeddings"},
	{ip.APISystemOne, "/systemone"},
}

// maxDetectedModels bounds the decision models a test names.
const maxDetectedModels = 200

// detect adds to result the APIs the endpoint serves and the models it marks as
// decision models. A test that never reached the endpoint is left as it is.
func (c *Console) detect(ctx context.Context, baseURL, key string, result *inferencegw.ProbeResult) {
	switch result.Result {
	case inferencegw.TestKeyRefused, inferencegw.TestUnreachable, inferencegw.TestAddressRefused:
		return
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	client, done := c.probeClient(key)
	defer done()
	header := http.Header{}
	header.Set("Accept", "application/json")
	header.Set("Content-Type", "application/json")
	if key != "" {
		header.Set("Authorization", "Bearer "+key)
	}
	result.DecisionModels = decisionModelsOf(ctx, client, baseURL, header)
	for _, route := range probedRoutes {
		listed := route.api == ip.APISystemOne && len(result.DecisionModels) > 0
		if listed || serves(ctx, client, baseURL, route.path, header) {
			result.APIs = append(result.APIs, string(route.api))
		}
	}
}

func serves(ctx context.Context, client *httpclient.Base, baseURL, path string, header http.Header) bool {
	_, span, resp, err := client.Do(ctx, httpclient.Request{
		Method: http.MethodPost, BaseURL: baseURL, Path: path, Header: header.Clone(), Body: strings.NewReader("{}"),
	})
	defer span.End()
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity
}

// decisionModelsOf lists the models whose entry declares the decisions output
// modality, as OpenRouter publishes it.
func decisionModelsOf(ctx context.Context, client *httpclient.Base, baseURL string, header http.Header) []string {
	page, result := listPage(ctx, client, baseURL, header, url.Values{"output_modalities": {"decisions"}})
	if result.Result != inferencegw.TestOK {
		return nil
	}
	var out []string
	for _, raw := range page.Data {
		var m struct {
			ID           string `json:"id"`
			Architecture struct {
				OutputModalities []string `json:"output_modalities"`
			} `json:"architecture"`
		}
		if json.Unmarshal(raw, &m) == nil && m.ID != "" && len(m.ID) <= maxModelIDLength &&
			slices.Contains(m.Architecture.OutputModalities, "decisions") && len(out) < maxDetectedModels {
			out = append(out, m.ID)
		}
	}
	return out
}

// probeClient is a guarded client for one test, which done closes.
func (c *Console) probeClient(key string) (*httpclient.Base, func()) {
	transport := c.guard.Transport()
	client := httpclient.NewWithTransport("github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/registry",
		c.logger, probeTimeout, compatible.Scrubbed(transport, key), c.guard.CheckRedirect)
	return client, transport.CloseIdleConnections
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
	// The transport lives for this test only.
	client, done := c.probeClient(key)
	defer done()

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
