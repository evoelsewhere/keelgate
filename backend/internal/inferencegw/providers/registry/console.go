package registry

import (
	"context"
	"fmt"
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
var consoleAPIs = []ip.API{ip.APIChatCompletions, ip.APIResponses, ip.APIEmbeddings, ip.APIMessages, ip.APISystemOne}

// consoleStore is what Console needs of the provider rows.
type consoleStore interface {
	List(ctx context.Context) ([]Stored, error)
	Get(ctx context.Context, name string) (Stored, error)
	Create(ctx context.Context, actor Actor, st Stored) (Stored, error)
	Update(ctx context.Context, actor Actor, name string, version int64, decide func(Stored) (Change, error)) (Stored, error)
	Remove(ctx context.Context, actor Actor, name string) error
}

// Console creates, changes, deletes and tests the providers made in the
// console. See docs/adr/2026-12-23-console-setup.md, section 3.
type Console struct {
	store    consoleStore
	box      *secretbox.Box
	guard    *httpclient.EndpointGuard
	registry interface{ Changed() }
	logger   logging.Logger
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
	if err = c.checkScheme(baseURL); err != nil {
		return none, err
	}
	if req.Preset != inferencegw.PresetCompatible && len(req.DecisionModels) > 0 {
		return none, invalid("decision_models cannot be set for this preset")
	}
	spec := consoleSpec(req.DisplayName, req.Models, baseURL, apis)
	spec.Compatible.DecisionModels = cleanIDs(req.DecisionModels)
	if err = validate(req.Name, spec); err != nil {
		return none, err
	}
	sealed, err := c.seal(req.Name, key)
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

// Update replaces the editable fields of a provider. A new address needs the
// key again, so that a stored key only ever goes to the address it was saved
// with.
func (c *Console) Update(ctx context.Context, name string, req inferencegw.ProviderUpdate) (inferencegw.ConsoleProvider, error) {
	var none inferencegw.ConsoleProvider
	key, err := cleanKey(req.APIKey)
	if err != nil {
		return none, err
	}
	sealed, err := c.seal(name, key)
	if err != nil {
		return none, err
	}
	updated, err := c.store.Update(ctx, actorOf(ctx), name, req.Version, func(before Stored) (Change, error) {
		spec, specErr := c.updatedSpec(&before, req, key != "")
		if specErr != nil {
			return Change{}, specErr
		}
		return Change{Spec: spec, Enabled: req.Enabled, SealedAPIKey: sealed}, nil
	})
	return c.written(&updated, err)
}

// updatedSpec is the spec of before after req.
func (c *Console) updatedSpec(before *Stored, req inferencegw.ProviderUpdate, newKey bool) (ip.Spec, error) {
	old := before.Provider.Spec.Compatible
	if old == nil {
		return ip.Spec{}, invalid("the provider has no endpoint")
	}
	baseURL, apis := old.BaseURL, old.APIs
	if before.Preset != inferencegw.PresetCompatible && (req.BaseURL != "" || len(req.APIs) > 0) {
		return ip.Spec{}, invalid("base_url and apis cannot be set for this preset")
	}
	if req.BaseURL != "" {
		parsed, err := parseBaseURL(req.BaseURL)
		if err != nil {
			return ip.Spec{}, err
		}
		baseURL = parsed
	}
	if len(req.APIs) > 0 {
		parsed, err := parseAPIs(req.APIs)
		if err != nil {
			return ip.Spec{}, err
		}
		apis = parsed
	}
	if baseURL != old.BaseURL {
		if before.SealedAPIKey != "" && !newKey {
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

// SetCredential replaces the API key of a provider.
func (c *Console) SetCredential(ctx context.Context, name string, apiKey secretbox.Secret) (inferencegw.ConsoleProvider, error) {
	var none inferencegw.ConsoleProvider
	key, err := cleanKey(apiKey)
	if err != nil {
		return none, err
	}
	if key == "" {
		return none, invalid("api_key is required")
	}
	sealed, err := c.seal(name, key)
	if err != nil {
		return none, err
	}
	updated, err := c.store.Update(ctx, actorOf(ctx), name, 0, func(before Stored) (Change, error) {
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
// No message carries the address, which can hold a password.
func parseBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	switch {
	case err != nil || len(raw) > maxURLLength || u.Host == "" || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https"):
		return "", invalid("base_url must be an http or https URL")
	case u.User != nil:
		return "", invalid("base_url must not carry a user or a password")
	case u.RawQuery != "" || u.ForceQuery:
		return "", invalid("base_url must not carry a query")
	case strings.Contains(raw, "#"):
		return "", invalid("base_url must not carry a fragment")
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
	if p.HasKey {
		p.CredentialUpdatedAt = st.CredentialUpdatedAt
	}
	return p
}
