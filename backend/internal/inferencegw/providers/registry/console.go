package registry

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// The fixed endpoints of the presets.
const (
	anthropicBaseURL = "https://api.anthropic.com/v1"
	openAIBaseURL    = "https://api.openai.com/v1"
)

// Limits of a request.
const (
	maxKeyLength     = 4096
	maxURLLength     = 2048
	maxModels        = 1000
	maxModelIDLength = 256
)

// consoleUIDPrefix starts the resource UID of a console row.
const consoleUIDPrefix = "console:"

// consoleAPIs are the APIs a console provider can declare.
var consoleAPIs = []ip.API{ip.APIChatCompletions, ip.APIResponses, ip.APIEmbeddings, ip.APIMessages, ip.APISystemOne, ip.APIGenerateContent}

// consoleStore is what Console needs of the provider rows.
type consoleStore interface {
	List(ctx context.Context) ([]Stored, error)
	Get(ctx context.Context, name string) (Stored, error)
	Create(ctx context.Context, actor Actor, st Stored) (Stored, error)
	Update(ctx context.Context, actor Actor, name string, version int64, decide func(Stored) (Change, error)) (Stored, error)
	Remove(ctx context.Context, actor Actor, name string) error
}

// Console creates, changes, deletes and tests the providers made in the
// console.
type Console struct {
	store    consoleStore
	box      *secretbox.Box
	guard    *httpclient.EndpointGuard
	registry interface{ Changed() }
	logger   logging.Logger
	// cloudTransport replaces the transport of a cloud test. Tests set it.
	cloudTransport http.RoundTripper
}

// NewConsole returns a Console. registry is told of every change.
func NewConsole(store consoleStore, box *secretbox.Box, guard *httpclient.EndpointGuard, registry interface{ Changed() }, logger logging.Logger) *Console {
	return &Console{store: store, box: box, guard: guard, registry: registry, logger: logger}
}

// List returns the console providers in name order.
func (c *Console) List(ctx context.Context) ([]inferencegw.ConsoleProvider, error) {
	stored, err := c.store.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []inferencegw.ConsoleProvider{}
	for i := range stored {
		if stored[i].fromConsole() {
			out = append(out, consoleProvider(&stored[i]))
		}
	}
	return out, nil
}

// Create adds a provider.
func (c *Console) Create(ctx context.Context, req inferencegw.ProviderCreate) (inferencegw.ConsoleProvider, error) {
	var none inferencegw.ConsoleProvider
	if err := knownPreset(req.Preset); err != nil {
		return none, err
	}
	credential, err := credentialText(req.Preset, inferencegw.ProviderCredential{
		APIKey: req.APIKey, AWSKey: req.AWSKey, ServiceAccountKey: req.ServiceAccountKey,
	})
	if err != nil {
		return none, err
	}
	if credential == "" && req.Preset != inferencegw.PresetCompatible {
		return none, invalid(credentialField(req.Preset) + " is required")
	}
	spec, err := c.newSpec(req, credential)
	if err != nil {
		return none, err
	}
	sealed, err := c.seal(req.Name, credential)
	if err != nil {
		return none, err
	}
	created, err := c.store.Create(ctx, actorOf(ctx), Stored{
		Provider: ip.InferenceProvider{ObjectMeta: dv1.ObjectMeta{Name: req.Name, Namespace: dv1.SystemNamespace}, Spec: spec},
		UID:      consoleUIDPrefix + uuid.NewString(),
		Source:   inferencegw.ProviderSourceAPI, Preset: req.Preset, Enabled: true, SealedAPIKey: sealed,
	})
	return c.written(&created, err)
}

// newSpec is the spec of a new provider.
func (c *Console) newSpec(req inferencegw.ProviderCreate, credential string) (ip.Spec, error) {
	var none ip.Spec
	blocks := presetBlocks{req.Bedrock, req.VertexAI, req.Azure}
	if err := blocks.only(req.Preset); err != nil {
		return none, err
	}
	if req.Preset != inferencegw.PresetCompatible && len(req.DecisionModels) > 0 {
		return none, invalid("decision_models cannot be set for this preset")
	}
	if isCloud(req.Preset) {
		return newCloudSpec(req, blocks, credential)
	}
	baseURL, apis, err := c.endpoint(req.Preset, req.BaseURL, req.APIs)
	if err != nil {
		return none, err
	}
	if err = c.checkScheme(baseURL); err != nil {
		return none, err
	}
	spec := consoleSpec(req.DisplayName, req.Models, baseURL, apis)
	spec.Compatible.DecisionModels = cleanIDs(req.DecisionModels)
	if spec.Compatible.Headers, err = headerSpec(req.Headers); err != nil {
		return none, err
	}
	return spec, validate(req.Name, spec)
}

// newCloudSpec is newSpec for a cloud preset.
func newCloudSpec(req inferencegw.ProviderCreate, blocks presetBlocks, credential string) (ip.Spec, error) {
	var none ip.Spec
	if req.BaseURL != "" || len(req.APIs) > 0 || len(req.Headers) > 0 {
		return none, invalid("base_url, apis and headers cannot be set for this preset")
	}
	if !blocks.has(req.Preset) {
		return none, invalid("the " + req.Preset + " block is required")
	}
	spec := ip.Spec{Type: ip.Type(req.Preset), DisplayName: strings.TrimSpace(req.DisplayName), Models: req.Models}
	if err := setBlock(&spec, req.Preset, blocks, keyProject(credential)); err != nil {
		return none, err
	}
	if err := checkCloudSpec(req.Preset, spec); err != nil {
		return none, err
	}
	if key, _ := parseAWSSecret(credential); req.Preset == inferencegw.PresetBedrock && key.APIKey != "" && spec.Bedrock.AssumeRoleARN != "" {
		return none, invalid(roleNeedsAccessKey)
	}
	return spec, validate(req.Name, spec)
}

// keyProject reads the project of a cleaned service account key.
func keyProject(credential string) func() (string, error) {
	return func() (string, error) {
		_, key, err := cleanServiceAccount(credential)
		if err != nil {
			return "", err
		}
		if key.ProjectID == "" {
			return "", invalid("vertexai.project_id is required: the service account key names none")
		}
		return key.ProjectID, nil
	}
}

// Update replaces the editable fields of a provider. A new address needs the
// key again, so that a stored key only ever goes to the address it was saved
// with.
func (c *Console) Update(ctx context.Context, name string, req inferencegw.ProviderUpdate) (inferencegw.ConsoleProvider, error) {
	updated, err := c.store.Update(ctx, actorOf(ctx), name, req.Version, func(before Stored) (Change, error) {
		credential, err := credentialText(before.Preset, inferencegw.ProviderCredential{
			APIKey: req.APIKey, AWSKey: req.AWSKey, ServiceAccountKey: req.ServiceAccountKey,
		})
		if err != nil {
			return Change{}, err
		}
		spec, err := c.updatedSpec(&before, req, credential)
		if err != nil {
			return Change{}, err
		}
		sealed, err := c.seal(name, credential)
		if err != nil {
			return Change{}, err
		}
		return Change{Spec: spec, Enabled: req.Enabled, SealedAPIKey: sealed}, nil
	})
	return c.written(&updated, err)
}

// updatedSpec is the spec of before after req.
func (c *Console) updatedSpec(before *Stored, req inferencegw.ProviderUpdate, credential string) (ip.Spec, error) {
	blocks := presetBlocks{req.Bedrock, req.VertexAI, req.Azure}
	if err := blocks.only(before.Preset); err != nil {
		return ip.Spec{}, err
	}
	if isCloud(before.Preset) {
		return c.updatedCloudSpec(before, req, blocks, credential)
	}
	old := before.Provider.Spec.Compatible
	if old == nil {
		return ip.Spec{}, invalid("the provider has no endpoint")
	}
	baseURL, apis, err := updatedEndpoint(before.Preset, old, req)
	if err != nil {
		return ip.Spec{}, err
	}
	if baseURL != old.BaseURL {
		if before.SealedAPIKey != "" && credential == "" {
			return ip.Spec{}, inferencegw.ErrCredentialRequired
		}
		if err := c.checkScheme(baseURL); err != nil {
			return ip.Spec{}, err
		}
	}
	spec := consoleSpec(req.DisplayName, req.Models, baseURL, apis)
	switch {
	case req.DecisionModels != nil:
		spec.Compatible.DecisionModels = cleanIDs(req.DecisionModels)
	case slices.Contains(apis, ip.APISystemOne):
		spec.Compatible.DecisionModels = old.DecisionModels
	}
	spec.Compatible.Headers = old.Headers
	if req.Headers != nil {
		headers, err := headerSpec(req.Headers)
		if err != nil {
			return ip.Spec{}, err
		}
		spec.Compatible.Headers = headers
	}
	return spec, validate(before.Provider.Name, spec)
}

// updatedEndpoint is the address and the APIs of old after req.
func updatedEndpoint(preset string, old *ip.Compatible, req inferencegw.ProviderUpdate) (string, []ip.API, error) {
	baseURL, apis := old.BaseURL, old.APIs
	if preset != inferencegw.PresetCompatible && (req.BaseURL != "" || len(req.APIs) > 0) {
		return "", nil, invalid("base_url and apis cannot be set for this preset")
	}
	var err error
	if req.BaseURL != "" {
		if baseURL, err = parseBaseURL(req.BaseURL); err != nil {
			return "", nil, err
		}
	}
	if len(req.APIs) > 0 {
		if apis, err = parseAPIs(req.APIs); err != nil {
			return "", nil, err
		}
	}
	return baseURL, apis, nil
}

// updatedCloudSpec is updatedSpec for a cloud preset.
func (c *Console) updatedCloudSpec(before *Stored, req inferencegw.ProviderUpdate, blocks presetBlocks, credential string) (ip.Spec, error) {
	var none ip.Spec
	if req.BaseURL != "" || len(req.APIs) > 0 || len(req.Headers) > 0 || len(req.DecisionModels) > 0 {
		return none, invalid("base_url, apis, headers and decision_models cannot be set for this preset")
	}
	old := before.Provider.Spec
	spec := old
	spec.DisplayName, spec.Models = strings.TrimSpace(req.DisplayName), req.Models
	if !blocks.has(before.Preset) {
		return spec, validate(before.Provider.Name, spec)
	}
	err := setBlock(&spec, before.Preset, blocks, func() (string, error) {
		text, err := secretOf(c.box, before, credential)
		if err != nil {
			return "", err
		}
		return keyProject(text)()
	})
	if err != nil {
		return none, err
	}
	if before.Preset == inferencegw.PresetAzure && credential == "" && movesAzureKey(old.Azure, spec.Azure) {
		return none, inferencegw.ErrCredentialRequired
	}
	if err := checkCloudSpec(before.Preset, spec); err != nil {
		return none, err
	}
	return spec, validate(before.Provider.Name, spec)
}

// cleanIDs trims model ids and drops empty and repeated ones.
func cleanIDs(ids []string) []string {
	var out []string
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// SetCredential replaces the credential of a provider.
func (c *Console) SetCredential(ctx context.Context, name string, cred inferencegw.ProviderCredential) (inferencegw.ConsoleProvider, error) {
	updated, err := c.store.Update(ctx, actorOf(ctx), name, 0, func(before Stored) (Change, error) {
		credential, err := credentialText(before.Preset, cred)
		if err != nil {
			return Change{}, err
		}
		if credential == "" {
			return Change{}, invalid(credentialField(before.Preset) + " is required")
		}
		sealed, err := c.seal(name, credential)
		if err != nil {
			return Change{}, err
		}
		return Change{Spec: before.Provider.Spec, Enabled: before.Enabled, SealedAPIKey: sealed}, nil
	})
	return c.written(&updated, err)
}

// Delete removes a provider no virtual model routes to.
func (c *Console) Delete(ctx context.Context, name string) error {
	if err := c.store.Remove(ctx, actorOf(ctx), name); err != nil {
		return err
	}
	c.registry.Changed()
	return nil
}

func (c *Console) written(st *Stored, err error) (inferencegw.ConsoleProvider, error) {
	if err != nil {
		return inferencegw.ConsoleProvider{}, err
	}
	c.registry.Changed()
	return consoleProvider(st), nil
}

// seal seals a key for the provider name, "" for no key.
func (c *Console) seal(name, key string) (string, error) {
	if key == "" {
		return "", nil
	}
	sealed, err := c.box.Seal(secretbox.ProviderAPIKeyPlace(name), []byte(key))
	if err != nil {
		return "", fmt.Errorf("seal the API key of inference provider %q: %w", name, err)
	}
	return sealed, nil
}

// endpoint is the address and the APIs of a new provider or a test. A preset
// fixes both.
func (c *Console) endpoint(preset, baseURL string, apis []string) (string, []ip.API, error) {
	fixed := baseURL == "" && len(apis) == 0
	switch preset {
	case inferencegw.PresetAnthropic, inferencegw.PresetOpenAI:
		if !fixed {
			return "", nil, invalid("base_url and apis cannot be set for this preset")
		}
		if preset == inferencegw.PresetAnthropic {
			return anthropicBaseURL, []ip.API{ip.APIMessages}, nil
		}
		return openAIBaseURL, []ip.API{ip.APIChatCompletions, ip.APIResponses, ip.APIEmbeddings}, nil
	case inferencegw.PresetCompatible:
		if baseURL == "" || len(apis) == 0 {
			return "", nil, invalid("base_url and apis are required")
		}
		parsedURL, err := parseBaseURL(baseURL)
		if err != nil {
			return "", nil, err
		}
		parsedAPIs, err := parseAPIs(apis)
		return parsedURL, parsedAPIs, err
	}
	return "", nil, invalid("preset must be anthropic, openai or compatible")
}

// checkScheme refuses http unless the operator allows private addresses.
func (c *Console) checkScheme(baseURL string) error {
	if !c.guard.AllowPrivate && !strings.HasPrefix(strings.ToLower(baseURL), "https://") {
		return invalid("base_url must use https")
	}
	return nil
}

// parseBaseURL checks the shape of an address and drops its trailing slashes.
func parseBaseURL(raw string) (string, error) { return parseURL("base_url", raw) }

// parseURL is parseBaseURL for the address in field. No message carries the
// address, which can hold a password.
func parseURL(field, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	switch {
	case err != nil || len(raw) > maxURLLength || u.Host == "" || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https"):
		return "", invalid(field + " must be an http or https URL")
	case u.User != nil:
		return "", invalid(field + " must not carry a user or a password")
	case u.RawQuery != "" || u.ForceQuery:
		return "", invalid(field + " must not carry a query")
	case strings.Contains(raw, "#"):
		return "", invalid(field + " must not carry a fragment")
	}
	return strings.TrimRight(raw, "/"), nil
}

// parseAPIs returns the APIs in the order of consoleAPIs, each once.
func parseAPIs(apis []string) ([]ip.API, error) {
	for _, a := range apis {
		if !slices.Contains(consoleAPIs, ip.API(a)) {
			return nil, invalid("apis holds a value that is not an API")
		}
	}
	var out []ip.API
	for _, a := range consoleAPIs {
		if slices.Contains(apis, string(a)) {
			out = append(out, a)
		}
	}
	return out, nil
}

// cleanKey trims a pasted key. A key is printable ASCII with no space, so that
// it is a valid header value and no transport error can quote it.
func cleanKey(secret secretbox.Secret) (string, error) {
	key := strings.TrimSpace(secret.Reveal())
	if len(key) > maxKeyLength || strings.IndexFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }) >= 0 {
		return "", invalid("api_key must be printable characters with no space")
	}
	return key, nil
}

func consoleSpec(displayName string, models []string, baseURL string, apis []ip.API) ip.Spec {
	return ip.Spec{
		Type: ip.TypeCompatible, DisplayName: strings.TrimSpace(displayName), Models: models,
		Compatible: &ip.Compatible{BaseURL: baseURL, APIs: apis},
	}
}

// validate applies the rules of the resource schema to a console provider.
func validate(name string, spec ip.Spec) error {
	tooLong := func(m string) bool { return len(m) > maxModelIDLength }
	if len(spec.Models) > maxModels || slices.ContainsFunc(spec.Models, tooLong) {
		return invalid("models holds too many or too long ids")
	}
	if c := spec.Compatible; c != nil && (len(c.DecisionModels) > maxModels || slices.ContainsFunc(c.DecisionModels, tooLong)) {
		return invalid("decision_models holds too many or too long ids")
	}
	if a := spec.Azure; a != nil {
		// A console row has its key in the row. The schema wants a Secret.
		withRef := *a
		withRef.APIKeySecretRef = ip.SecretKeyRef{Name: "console", Key: "console"}
		spec.Azure = &withRef
	}
	p := ip.InferenceProvider{ObjectMeta: dv1.ObjectMeta{Name: name, Namespace: dv1.SystemNamespace}, Spec: spec}
	if err := p.Validate(); err != nil {
		return invalid(err.Error())
	}
	return nil
}

func invalid(why string) error { return fmt.Errorf("%w: %s", inferencegw.ErrProviderInvalid, why) }

// actorOf is the person of the request.
func actorOf(ctx context.Context) Actor {
	claims, ok := token.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return Actor{}
	}
	return Actor{ID: claims.Subject, TenantID: claims.Keelgate.TenantID}
}

func consoleProvider(st *Stored) inferencegw.ConsoleProvider {
	entity := providerEntity(*st)
	p := inferencegw.ConsoleProvider{
		Name: st.Provider.Name, Preset: st.Preset, DisplayName: st.Provider.Spec.DisplayName, BaseURL: entity.BaseURL,
		APIs: entity.APIs, Models: st.Provider.Spec.Models, DecisionModels: entity.DecisionModels, Enabled: st.Enabled, Version: st.Generation,
		HasKey: st.SealedAPIKey != "",
	}
	blocks := cloudSettings(st.Provider.Spec)
	p.Bedrock, p.VertexAI, p.Azure = blocks.bedrock, blocks.vertex, blocks.azure
	if compatibleBlock := st.Provider.Spec.Compatible; compatibleBlock != nil {
		p.Headers = headerSettings(compatibleBlock.Headers)
	}
	if p.HasKey {
		p.CredentialUpdatedAt = st.CredentialUpdatedAt
	}
	return p
}
