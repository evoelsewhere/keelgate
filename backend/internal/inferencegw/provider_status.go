package inferencegw

import (
	"sort"
	"time"
)

// Provider credential modes shown to admins. None of them carries a value.
const (
	CredentialModeSecret           = "secret"
	CredentialModeWorkloadIdentity = "workload identity"
	CredentialModeNone             = "none"
)

// Provider statuses.
const (
	ProviderStatusReady = "ready"
	ProviderStatusError = "error"
	// ProviderStatusDisabled and ProviderStatusPending are of a provider made
	// in the console. Pending is one this replica has not built or discovered.
	ProviderStatusDisabled = "disabled"
	ProviderStatusPending  = "pending"
)

// ProviderInfo describes one InferenceProvider. BuildError is set when its
// connector could not be built; the provider then serves no traffic.
type ProviderInfo struct {
	Name           ProviderName `json:"name"`
	Type           string       `json:"type"`
	DisplayName    string       `json:"display_name,omitempty"`
	Resource       string       `json:"resource,omitempty"`
	Location       string       `json:"location,omitempty"`
	CredentialMode string       `json:"credential_mode"`
	AssumeRoleARN  string       `json:"assume_role_arn,omitempty"`
	Models         []string     `json:"models,omitempty"`
	BuildError     string       `json:"-"`
	// DecisionModels are model ids served on systemone that the endpoint does not mark.
	DecisionModels []string `json:"decision_models,omitempty"`
	// The block and the headers of a console provider, for its form.
	Bedrock  *BedrockSettings  `json:"bedrock,omitempty"`
	VertexAI *VertexAISettings `json:"vertexai,omitempty"`
	Azure    *AzureSettings    `json:"azure,omitempty"`
	Headers  []HeaderSetting   `json:"headers,omitempty"`

	// Source is ProviderSourceDeclared or ProviderSourceAPI.
	Source string `json:"source"`
	// Preset is the kind chosen in the console, "" for a declared provider.
	Preset  string `json:"preset"`
	Enabled bool   `json:"enabled"`
	// APIs are what a compatible endpoint serves.
	APIs                []string   `json:"apis,omitempty"`
	CredentialUpdatedAt *time.Time `json:"credential_updated_at,omitempty"`
	// Version is that of a console provider, 0 for a declared one.
	Version int64 `json:"version,omitempty"`
}

// discoveryResult is the outcome of one provider's last ListModels call.
type discoveryResult struct {
	at     time.Time
	models int
	err    string
}

// ProviderStatus is a provider with its runtime health.
type ProviderStatus struct {
	ProviderInfo
	Status           string     `json:"status"`
	Error            string     `json:"error,omitempty"`
	ModelCount       int        `json:"model_count"`
	LastDiscoveredAt *time.Time `json:"last_discovered_at,omitempty"`
}

// openAIHost is where OpenAI itself serves its models.
const openAIHost = "api.openai.com"

// PriceVendor names the vendor whose price rows price provider: that of a
// console provider of the anthropic or openai preset, or of a compatible one at
// OpenAI's own address, "" for every other.
func (r *RoutingEngine) PriceVendor(provider ProviderName) ProviderName {
	for _, info := range r.providers.Load().infos {
		if info.Name == provider {
			return priceVendorOf(info)
		}
	}
	return ""
}

func priceVendorOf(info ProviderInfo) ProviderName {
	switch info.Preset {
	case PresetAnthropic:
		return priceVendorAnthropic
	case PresetOpenAI:
		return priceVendorOpenAI
	case PresetCompatible:
		if factsKey(info) == openAIHost {
			return priceVendorOpenAI
		}
	}
	return ""
}

// ProviderStatuses returns every configured provider with its health, sorted by
// name. A build error or a failed discovery marks it as an error.
func (r *RoutingEngine) ProviderStatuses() []ProviderStatus {
	infos := r.providers.Load().infos
	var discovered map[ProviderName]discoveryResult
	if d := r.discovery.Load(); d != nil {
		discovered = *d
	}
	out := make([]ProviderStatus, 0, len(infos))
	for _, info := range infos {
		st := ProviderStatus{ProviderInfo: info, Status: ProviderStatusReady}
		if d, ok := discovered[info.Name]; ok {
			at := d.at
			st.LastDiscoveredAt = &at
			st.ModelCount = d.models
			st.Error = d.err
		}
		if info.BuildError != "" {
			st.Error = info.BuildError
		}
		if st.Error != "" {
			st.Status = ProviderStatusError
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
