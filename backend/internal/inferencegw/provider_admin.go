package inferencegw

import (
	"errors"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// The contract between the Catalog API and the providers made in the console.
// The registry implements it, because it owns the provider rows.
// See docs/adr/2026-12-23-console-setup.md, sections 2 and 3.

// Where a provider comes from.
const (
	ProviderSourceDeclared = "declared"
	ProviderSourceAPI      = "api"
)

// Presets of a provider made in the console.
const (
	PresetAnthropic  = "anthropic"
	PresetOpenAI     = "openai"
	PresetCompatible = "compatible"
	// The cloud presets are each of the provider type of the same name.
	PresetBedrock  = "bedrock"
	PresetVertexAI = "vertexai"
	PresetAzure    = "azure"
)

// BedrockSettings is the block of a console provider of AWS Bedrock.
type BedrockSettings struct {
	Region        string `json:"region"`
	AssumeRoleARN string `json:"assume_role_arn,omitempty"`
	ExternalID    string `json:"external_id,omitempty"`
}

// VertexAISettings is the block of a console provider of Google Vertex AI.
type VertexAISettings struct {
	// ProjectID, left out in a request, is the one in the service account key.
	ProjectID         string `json:"project_id,omitempty"`
	Location          string `json:"location"`
	AnthropicLocation string `json:"anthropic_location,omitempty"`
}

// AzureSettings is the block of a console provider of Azure.
type AzureSettings struct {
	Endpoint          string `json:"endpoint"`
	APIVersion        string `json:"api_version,omitempty"`
	AnthropicEndpoint string `json:"anthropic_endpoint,omitempty"`
}

// HeaderSetting is an extra request header of a console provider. Everyone who
// can read the catalog sees its value.
type HeaderSetting struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// AWSKey is the credential of a Bedrock provider.
type AWSKey struct {
	AccessKeyID     secretbox.Secret `json:"access_key_id"`
	SecretAccessKey secretbox.Secret `json:"secret_access_key"`
}

// ProviderCredential is the credential of a request. A preset takes one of its
// fields: aws_key for bedrock, service_account_key for vertexai and api_key for
// the others.
type ProviderCredential struct {
	APIKey            secretbox.Secret
	AWSKey            *AWSKey
	ServiceAccountKey secretbox.Secret
}

// Results of a connection test.
const (
	TestOK               = "ok"
	TestKeyRefused       = "key_refused"
	TestUnreachable      = "unreachable"
	TestAddressRefused   = "address_refused"
	TestNoModelList      = "no_model_list"
	TestUnexpectedAnswer = "unexpected_answer"
)

var (
	// ErrProviderExists refuses a name that any provider holds.
	ErrProviderExists = errors.New("a provider with this name already exists")
	// ErrProviderNotFound is returned for a name no provider holds.
	ErrProviderNotFound = errors.New("provider not found")
	// ErrProviderVersion refuses a change made on an older version.
	ErrProviderVersion = errors.New("the provider was changed by someone else; load it again")
	// ErrCredentialRequired refuses to send a stored key to a new address.
	ErrCredentialRequired = errors.New("enter the API key again to change the address")
	// ErrCredentialUnreadable reports a stored key that does not open.
	ErrCredentialUnreadable = errors.New("the credential cannot be read; enter it again")
	// ErrProviderInvalid refuses a request. The wrapping message says why and
	// never carries a submitted value that could hold a credential.
	ErrProviderInvalid = errors.New("invalid provider")
)

// ProviderInUseError refuses to delete a provider that virtual models route to.
type ProviderInUseError struct {
	// VirtualModels are their ids, family/name.
	VirtualModels []string
}

func (e *ProviderInUseError) Error() string {
	return "the provider is used by virtual models; remove its routes first"
}

// ConsoleProvider is a provider made in the console, as it is stored. It
// carries no credential.
type ConsoleProvider struct {
	// Name is the resource name: the provider is <type>:<Name>, where the type
	// is that of the preset.
	Name        string
	Preset      string
	DisplayName string
	BaseURL     string
	APIs        []string
	Models      []string
	// DecisionModels are model ids served on systemone that the endpoint does not mark.
	DecisionModels []string
	// Bedrock, VertexAI and Azure are the block of the preset, nil for another.
	Bedrock  *BedrockSettings
	VertexAI *VertexAISettings
	Azure    *AzureSettings
	// Headers are those of an anthropic, openai or compatible provider.
	Headers []HeaderSetting
	Enabled bool
	HasKey  bool
	// CredentialUpdatedAt is when the key was set, nil without a key.
	CredentialUpdatedAt *time.Time
	Version             int64
}

// Type is the provider type of the preset.
func (p *ConsoleProvider) Type() ProviderName {
	switch p.Preset {
	case PresetBedrock:
		return ProviderBedrock
	case PresetVertexAI:
		return ProviderVertexAI
	case PresetAzure:
		return ProviderAzure
	}
	return ProviderCompatible
}

// ProviderName is the gateway name of the provider.
func (p *ConsoleProvider) ProviderName() ProviderName {
	return p.Type() + ":" + ProviderName(p.Name)
}

// ProviderCreate asks for a new provider.
type ProviderCreate struct {
	Name        string
	Preset      string
	DisplayName string
	APIKey      secretbox.Secret
	// BaseURL, APIs and DecisionModels are for the compatible preset only.
	BaseURL        string
	APIs           []string
	Models         []string
	DecisionModels []string
	// The block of the preset, and none of another.
	Bedrock  *BedrockSettings
	VertexAI *VertexAISettings
	Azure    *AzureSettings
	// Headers are for the anthropic, openai and compatible presets.
	Headers           []HeaderSetting
	AWSKey            *AWSKey
	ServiceAccountKey secretbox.Secret
}

// ProviderUpdate replaces the editable fields of a provider.
type ProviderUpdate struct {
	Version     int64
	DisplayName string
	Enabled     bool
	Models      []string
	// BaseURL and APIs keep their values when empty. They are for the
	// compatible preset only.
	BaseURL string
	APIs    []string
	// DecisionModels keeps the stored list when nil and clears it when empty.
	DecisionModels []string
	// APIKey, AWSKey and ServiceAccountKey keep the stored credential when empty.
	APIKey            secretbox.Secret
	AWSKey            *AWSKey
	ServiceAccountKey secretbox.Secret
	// A block that is nil stays. One that is set replaces the stored block.
	Bedrock  *BedrockSettings
	VertexAI *VertexAISettings
	Azure    *AzureSettings
	// Headers keeps the stored list when nil and clears it when empty.
	Headers []HeaderSetting
}

// ProviderProbe asks to test an endpoint that is not saved.
type ProviderProbe struct {
	Preset  string
	BaseURL string
	APIs    []string
	APIKey  secretbox.Secret

	Bedrock           *BedrockSettings
	VertexAI          *VertexAISettings
	Azure             *AzureSettings
	Headers           []HeaderSetting
	AWSKey            *AWSKey
	ServiceAccountKey secretbox.Secret
}

// ProbeResult is the outcome of a connection test. It carries nothing of the
// upstream answer beyond these.
type ProbeResult struct {
	Result     string `json:"result"`
	ModelCount *int   `json:"model_count,omitempty"`
	StatusCode *int   `json:"status_code,omitempty"`
	// APIs are the APIs the test found an unsaved compatible endpoint to serve.
	APIs []string `json:"apis,omitempty"`
	// DecisionModels are the models the endpoint marks as decision models.
	DecisionModels []string `json:"decision_models,omitempty"`
}
