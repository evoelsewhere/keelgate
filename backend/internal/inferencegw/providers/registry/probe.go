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
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/gemini"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// A connection test asks for the model list, which costs nothing.
const (
	probeTimeout = 15 * time.Second
	// maxProbeBody bounds one page of the list, and maxProbePages the pages.
	maxProbeBody  = 8 << 20
	maxProbePages = 10
)

// Probe tests a provider that is not saved. A compatible one that names no API
// is also asked which it serves.
func (c *Console) Probe(ctx context.Context, req inferencegw.ProviderProbe) (inferencegw.ProbeResult, error) {
	var none inferencegw.ProbeResult
	if err := knownPreset(req.Preset); err != nil {
		return none, err
	}
	key, err := credentialText(req.Preset, inferencegw.ProviderCredential{
		APIKey: req.APIKey, AWSKey: req.AWSKey, ServiceAccountKey: req.ServiceAccountKey,
	})
	if err != nil {
		return none, err
	}
	if key == "" && req.Preset != inferencegw.PresetCompatible {
		return none, invalid(credentialField(req.Preset) + " is required")
	}
	blocks := presetBlocks{req.Bedrock, req.VertexAI, req.Azure}
	if err = blocks.only(req.Preset); err != nil {
		return none, err
	}
	if isCloud(req.Preset) {
		return c.probeNewCloud(ctx, req, blocks, key)
	}
	baseURL, apis, err := c.probeEndpoint(req.Preset, req.BaseURL, req.APIs)
	if err != nil {
		return none, err
	}
	headers, err := headerSpec(req.Headers)
	if err != nil {
		return none, err
	}
	if err = validate("test", ip.Spec{Type: ip.TypeCompatible, Compatible: &ip.Compatible{
		BaseURL: "http://test/v1", APIs: []ip.API{ip.APIChatCompletions}, Headers: headers,
	}}); err != nil {
		return none, err
	}
	extra := headerMap(headers)
	result := c.probe(ctx, baseURL, apis, key, extra)
	if req.Preset == inferencegw.PresetCompatible && len(req.APIs) == 0 {
		c.detect(ctx, baseURL, key, extra, &result)
	}
	return result, nil
}

// probeNewCloud tests a cloud provider that is not saved.
func (c *Console) probeNewCloud(ctx context.Context, req inferencegw.ProviderProbe, blocks presetBlocks, key string) (inferencegw.ProbeResult, error) {
	var none inferencegw.ProbeResult
	if req.BaseURL != "" || len(req.APIs) > 0 || len(req.Headers) > 0 {
		return none, invalid("base_url, apis and headers cannot be set for this preset")
	}
	if !blocks.has(req.Preset) {
		return none, invalid("the " + req.Preset + " block is required")
	}
	spec := ip.Spec{Type: ip.Type(req.Preset)}
	if err := setBlock(&spec, req.Preset, blocks, keyProject(key)); err != nil {
		return none, err
	}
	return c.probeCloud(ctx, req.Preset, spec, key)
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
func (c *Console) detect(ctx context.Context, baseURL, key string, extra map[string]string, result *inferencegw.ProbeResult) {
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
	addHeaders(header, extra)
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

// addHeaders adds the provider's extra headers. A reserved name never gets
// here, so none replaces the credential.
func addHeaders(h http.Header, extra map[string]string) {
	for name, value := range extra {
		h.Set(name, value)
	}
}

// probeCloud builds the connector for this test alone and lists the models.
func (c *Console) probeCloud(ctx context.Context, preset string, spec ip.Spec, credential string) (inferencegw.ProbeResult, error) {
	var none inferencegw.ProbeResult
	if c.guard == nil {
		return none, invalid("providers made in the console are not configured")
	}
	transport := c.guard.Transport()
	defer transport.CloseIdleConnections()
	net := cloudNet{azure: transport, checkRedirect: c.guard.CheckRedirect, replaced: c.cloudTransport}
	name := inferencegw.ProviderName(preset + ":test")
	conn, err := newCloudConnector(preset, spec, name, credential, net, c.logger)
	switch {
	case errors.Is(err, errCredentialMissing):
		return none, inferencegw.ErrCredentialUnreadable
	case errors.Is(err, inferencegw.ErrProviderInvalid):
		return none, err
	case err != nil:
		return none, invalid("the connector could not be built")
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	_, result := conn.list(ctx)
	return result, nil
}

// ProbeSaved tests a saved provider at its saved address, with cred or, when
// that is empty, with the stored credential.
func (c *Console) ProbeSaved(ctx context.Context, name string, cred inferencegw.ProviderCredential) (inferencegw.ProbeResult, error) {
	var none inferencegw.ProbeResult
	st, err := c.store.Get(ctx, name)
	if err != nil {
		return none, err
	}
	if !st.fromConsole() {
		return none, declarative.ErrManagedByResource
	}
	key, err := credentialText(st.Preset, cred)
	if err != nil {
		return none, err
	}
	if isCloud(st.Preset) {
		if key, err = secretOf(c.box, &st, key); err != nil {
			return none, err
		}
		return c.probeCloud(ctx, st.Preset, st.Provider.Spec, key)
	}
	endpoint := st.Provider.Spec.Compatible
	if endpoint == nil {
		return none, invalid("the provider has no endpoint")
	}
	if key == "" {
		if key, err = openKey(c.box, &st); err != nil {
			return none, inferencegw.ErrCredentialUnreadable
		}
	}
	return c.probe(ctx, endpoint.BaseURL, endpoint.APIs, key, headerMap(endpoint.Headers)), nil
}

// probe asks the endpoint for its models. Nothing of an answer is returned or
// logged beyond the result, the model count and the status code.
func (c *Console) probe(ctx context.Context, baseURL string, apis []ip.API, key string, extra map[string]string) inferencegw.ProbeResult {
	if c.checkScheme(baseURL) != nil {
		return inferencegw.ProbeResult{Result: inferencegw.TestAddressRefused}
	}
	if u, err := url.Parse(baseURL); err == nil && slices.Contains(apis, ip.APIGenerateContent) && !gemini.ListsModels(u.Hostname()) {
		return inferencegw.ProbeResult{Result: inferencegw.TestNoModelList}
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	// The transport lives for this test only.
	client, done := c.probeClient(key)
	defer done()

	header, query, anthropicList := listRequest(apis, key)
	// After the defaults: an extra header replaces one, as in the connector.
	addHeaders(header, extra)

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

// listRequest is what the model list of an endpoint is asked with. It reports
// whether the list has the pages of Anthropic's.
func listRequest(apis []ip.API, key string) (http.Header, url.Values, bool) {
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
	case slices.Contains(apis, ip.APIGenerateContent):
		if key != "" {
			header.Set("X-Goog-Api-Key", key)
		}
		query.Set("pageSize", "1000")
	case key != "":
		header.Set("Authorization", "Bearer "+key)
	}
	return header, query, anthropicList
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
