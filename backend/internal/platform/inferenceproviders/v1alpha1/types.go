// Package v1alpha1 holds the InferenceProvider API types. The inference
// gateway keeps the providers a manifest declares in its database and builds
// its connectors from them.
package v1alpha1

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// Type is a provider type. It is the prefix of every provider name.
type Type string

// Provider types.
const (
	TypeBedrock    Type = "bedrock"
	TypeVertexAI   Type = "vertexai"
	TypeAzure      Type = "azure"
	TypeCompatible Type = "compatible"
)

// API is an inference API a compatible endpoint serves.
type API string

// APIs a compatible endpoint can declare.
const (
	APIChatCompletions API = "chatCompletions"
	APIEmbeddings      API = "embeddings"
	APIResponses       API = "responses"
	APIMessages        API = "messages"
	// APISystemOne is TypeSafe's System One decision API, served at
	// <baseURL>/systemone.
	APISystemOne API = "systemone"
	// APIGenerateContent is Google's API of the Gemini models, served at
	// <baseURL>/models/<model>:generateContent.
	APIGenerateContent API = "generateContent"
)

// Phases on InferenceProvider status.
const (
	PhaseReady   = "Ready"
	PhaseInvalid = "Invalid"
)

// InferenceProvider registers one model provider with the inference gateway.
// Declare it in the keelgate system namespace. The provider
// registers as <type>:<metadata.name>. Credentials are Secrets in the same
// namespace, named here, never inlined.
type InferenceProvider struct {
	dv1.TypeMeta   `json:",inline"`
	dv1.ObjectMeta `json:"metadata"`

	Spec   Spec   `json:"spec"`
	Status Status `json:"status"`
}

// ProviderName is the gateway provider name this resource registers.
func (p *InferenceProvider) ProviderName() string {
	return string(p.Spec.Type) + ":" + p.Name
}

// Spec is a union: Type names the one block that is set.
type Spec struct {
	// Type is the provider type. It selects the one config block that must be set.
	Type Type `json:"type"`
	// DisplayName is the human-readable name shown in the dashboard.
	DisplayName string `json:"displayName,omitempty"`
	// Models are the upstream model ids to offer. Empty offers every discovered
	// model. When the upstream has no model list, this is the list.
	Models []string `json:"models,omitempty"`

	// Bedrock is AWS Bedrock. Without credentials the AWS default credential
	// chain applies.
	Bedrock *Bedrock `json:"bedrock,omitempty"`
	// VertexAI is Google Vertex AI. Without credentialsSecretRef, Application
	// Default Credentials apply.
	VertexAI *VertexAI `json:"vertexai,omitempty"`
	// Azure is Azure AI.
	Azure *Azure `json:"azure,omitempty"`
	// Compatible is an endpoint that speaks the OpenAI or Anthropic APIs, such
	// as OpenAI, Anthropic, OpenRouter or vLLM. apis lists what it serves; those
	// pass through natively.
	Compatible *Compatible `json:"compatible,omitempty"`
}

// SecretKeyRef names one key of a Secret in the resource's namespace.
type SecretKeyRef struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

// SecretNameRef names a Secret in the resource's namespace.
type SecretNameRef struct {
	Name string `json:"name"`
}

// Bedrock configures AWS Bedrock. Without Credentials the AWS default
// credential chain applies.
type Bedrock struct {
	Region      string              `json:"region"`
	Credentials *BedrockCredentials `json:"credentials,omitempty"`
	// AssumeRoleARN is a role the gateway assumes on top of its base credentials.
	AssumeRoleARN string `json:"assumeRoleARN,omitempty"`
	ExternalID    string `json:"externalID,omitempty"`
	// RoleSessionName names the assumed sessions in CloudTrail. Defaults to
	// keelgate-inference-gateway.
	RoleSessionName string `json:"roleSessionName,omitempty"`
}

// BedrockCredentials names a Secret with keys accessKeyID, secretAccessKey
// and optionally sessionToken.
type BedrockCredentials struct {
	SecretRef SecretNameRef `json:"secretRef"`
}

// VertexAI configures Google Vertex AI. Without CredentialsSecretRef,
// Application Default Credentials apply.
type VertexAI struct {
	ProjectID string `json:"projectID"`
	Location  string `json:"location"`
	// AnthropicLocation is the region for Claude models when it differs from location.
	AnthropicLocation string `json:"anthropicLocation,omitempty"`
	// CredentialsSecretRef is a Secret key holding a service account JSON key.
	CredentialsSecretRef *SecretKeyRef `json:"credentialsSecretRef,omitempty"`
}

// Azure configures Azure AI.
type Azure struct {
	Endpoint          string       `json:"endpoint"`
	APIVersion        string       `json:"apiVersion"`
	AnthropicEndpoint string       `json:"anthropicEndpoint,omitempty"`
	APIKeySecretRef   SecretKeyRef `json:"apiKeySecretRef"`
}

// Compatible configures an endpoint that speaks the OpenAI or Anthropic APIs,
// such as OpenAI, Anthropic, OpenRouter or vLLM. APIs lists what it serves.
type Compatible struct {
	// BaseURL is the prefix of /chat/completions and /messages, e.g.
	// https://openrouter.ai/api/v1. http and https are allowed.
	BaseURL         string        `json:"baseURL"`
	APIs            []API         `json:"apis"`
	APIKeySecretRef *SecretKeyRef `json:"apiKeySecretRef,omitempty"`

	// DecisionModels names models served on POST /systemone when the endpoint
	// publishes no metadata that says so. Requires systemone in APIs.
	DecisionModels []string `json:"decisionModels,omitempty"`

	// Headers are extra HTTP headers the gateway sends on every upstream
	// request to the endpoint, including the model list. A header cannot
	// replace the credential or a header the HTTP client owns.
	Headers []Header `json:"headers,omitempty"`
}

// Header is one extra request header: an inline value or a key of a Secret.
type Header struct {
	// Name is the header name, an HTTP token.
	Name string `json:"name"`
	// Value is an inline value. Use valueFrom for a sensitive one.
	Value *string `json:"value,omitempty"`
	// ValueFrom reads the value from a key of a Secret.
	ValueFrom *SecretKeyRef `json:"valueFrom,omitempty"`
}

// ReservedHeaders are lowercase header names a compatible endpoint's headers
// cannot set.
var ReservedHeaders = []string{"authorization", "x-api-key", "proxy-authorization", "host", "content-length", "content-type", "accept", "transfer-encoding", "connection"}

// Status is written by the inference gateway.
type Status struct {
	Phase              string          `json:"phase,omitempty"`
	ProviderName       string          `json:"providerName,omitempty"`
	ObservedGeneration int64           `json:"observedGeneration,omitempty"`
	Conditions         []dv1.Condition `json:"conditions,omitempty"`
}

var (
	dnsLabelRE    = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	roleARNRE     = regexp.MustCompile(`^arn:aws[a-z-]*:iam::[0-9]{12}:role/.+$`)
	sessionNameRE = regexp.MustCompile(`^[\w+=,.@-]{2,64}$`)
	httpURLRE     = regexp.MustCompile(`^https?://.+`)
	headerNameRE  = regexp.MustCompile(`^[!#$%&'*+.^_|~0-9A-Za-z-]+$`)
)

// Validate checks the resource against the InferenceProvider schema.
func (p *InferenceProvider) Validate() error {
	var problems []string
	add := func(path, format string, args ...any) {
		problems = append(problems, path+": "+fmt.Sprintf(format, args...))
	}
	if !dnsLabelRE.MatchString(p.Name) || len(p.Name) > 63 {
		add("metadata.name", "must be a DNS label of at most 63 characters; it becomes the provider name suffix")
	}
	s := p.Spec
	if !slices.Contains([]Type{TypeBedrock, TypeVertexAI, TypeAzure, TypeCompatible}, s.Type) {
		add("spec.type", "must be one of bedrock, vertexai, azure, compatible")
	}
	if len(s.DisplayName) > 128 {
		add("spec.displayName", "must be at most 128 characters")
	}
	for i, m := range s.Models {
		if m == "" {
			add(fmt.Sprintf("spec.models[%d]", i), "must not be empty")
		}
	}
	for _, c := range []struct {
		typ Type
		set bool
	}{{TypeBedrock, s.Bedrock != nil}, {TypeVertexAI, s.VertexAI != nil}, {TypeAzure, s.Azure != nil}, {TypeCompatible, s.Compatible != nil}} {
		if (s.Type == c.typ) != c.set {
			add("spec."+string(c.typ), "set the %s block if and only if type is %s", c.typ, c.typ)
		}
	}
	validateBlocks(s, add)
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", dv1.ErrInvalid, strings.Join(problems, "; "))
	}
	return nil
}

// problemFunc records what is wrong at a path.
type problemFunc func(path, format string, args ...any)

// validateBlocks checks the block of each provider type the spec sets.
func validateBlocks(s Spec, add problemFunc) {
	ref := func(path string, r *SecretKeyRef) {
		if r != nil && (r.Name == "" || r.Key == "") {
			add(path, "needs a name and a key")
		}
	}
	if s.Bedrock != nil {
		validateBedrock(s.Bedrock, add)
	}
	if v := s.VertexAI; v != nil {
		if v.ProjectID == "" || v.Location == "" {
			add("spec.vertexai", "projectID and location must not be empty")
		}
		ref("spec.vertexai.credentialsSecretRef", v.CredentialsSecretRef)
	}
	if s.Azure != nil {
		validateAzure(s.Azure, add, ref)
	}
	if c := s.Compatible; c != nil {
		validateCompatible(c, add, ref)
	}
}

func validateBedrock(b *Bedrock, add problemFunc) {
	if b.Region == "" {
		add("spec.bedrock.region", "must not be empty")
	}
	if b.AssumeRoleARN != "" && !roleARNRE.MatchString(b.AssumeRoleARN) {
		add("spec.bedrock.assumeRoleARN", "must be an IAM role ARN")
	}
	if b.RoleSessionName != "" && !sessionNameRE.MatchString(b.RoleSessionName) {
		add("spec.bedrock.roleSessionName", "must match %s", sessionNameRE)
	}
	if b.Credentials != nil && b.Credentials.SecretRef.Name == "" {
		add("spec.bedrock.credentials.secretRef.name", "must not be empty")
	}
}

func validateAzure(a *Azure, add problemFunc, ref func(string, *SecretKeyRef)) {
	if !httpURLRE.MatchString(a.Endpoint) {
		add("spec.azure.endpoint", "must be an http or https URL")
	}
	if a.AnthropicEndpoint != "" && !httpURLRE.MatchString(a.AnthropicEndpoint) {
		add("spec.azure.anthropicEndpoint", "must be an http or https URL")
	}
	if a.APIVersion == "" {
		add("spec.azure.apiVersion", "must not be empty")
	}
	ref("spec.azure.apiKeySecretRef", &a.APIKeySecretRef)
}

func validateCompatible(c *Compatible, add problemFunc, ref func(string, *SecretKeyRef)) {
	if !httpURLRE.MatchString(c.BaseURL) {
		add("spec.compatible.baseURL", "must be an http or https URL")
	}
	if len(c.APIs) == 0 {
		add("spec.compatible.apis", "needs at least one API")
	}
	seen := map[API]bool{}
	for _, a := range c.APIs {
		if !slices.Contains([]API{APIChatCompletions, APIEmbeddings, APIResponses, APIMessages, APISystemOne, APIGenerateContent}, a) {
			add("spec.compatible.apis", "%q is not an API", a)
		}
		if seen[a] {
			add("spec.compatible.apis", "%q is listed twice", a)
		}
		seen[a] = true
	}
	if seen[APIMessages] && !strings.HasSuffix(c.BaseURL, "/v1") && !strings.HasSuffix(c.BaseURL, "/v1/") {
		add("spec.compatible", "an endpoint serving messages needs a baseURL ending in /v1")
	}
	if seen[APIGenerateContent] && len(seen) > 1 {
		add("spec.compatible.apis", "generateContent cannot be served beside another API")
	}
	if len(c.DecisionModels) > 0 && !seen[APISystemOne] {
		add("spec.compatible.decisionModels", "needs systemone in apis")
	}
	ref("spec.compatible.apiKeySecretRef", c.APIKeySecretRef)
	validateHeaders(c, add, ref)
}

func validateHeaders(c *Compatible, add problemFunc, ref func(string, *SecretKeyRef)) {
	if len(c.Headers) > 20 {
		add("spec.compatible.headers", "holds at most 20 headers")
	}
	names := map[string]bool{}
	for i, h := range c.Headers {
		p := fmt.Sprintf("spec.compatible.headers[%d]", i)
		lower := strings.ToLower(h.Name)
		switch {
		case !headerNameRE.MatchString(h.Name):
			add(p+".name", "must be an HTTP token")
		case slices.Contains(ReservedHeaders, lower):
			add(p+".name", "%q is a header the platform or the HTTP client owns", h.Name)
		case names[lower]:
			add(p+".name", "%q is set twice", h.Name)
		}
		names[lower] = true
		if (h.Value != nil) == (h.ValueFrom != nil) {
			add(p, "set exactly one of value and valueFrom")
		}
		ref(p+".valueFrom", h.ValueFrom)
	}
}
