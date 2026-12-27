package inferencegw

import (
	_ "embed"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// ModelLimits are the limits of a model in tokens. 0 is not known.
type ModelLimits struct {
	// ContextWindow bounds a request and its answer together.
	ContextWindow int64
	// MaxOutputTokens bounds the answer.
	MaxOutputTokens int64
}

// or fills what l does not know from other.
func (l ModelLimits) or(other ModelLimits) ModelLimits {
	if l.ContextWindow == 0 {
		l.ContextWindow = other.ContextWindow
	}
	if l.MaxOutputTokens == 0 {
		l.MaxOutputTokens = other.MaxOutputTokens
	}
	return l
}

// maxModelLimit is the largest limit that is believed or stored.
const maxModelLimit = 100_000_000

// LimitChange is one limit of a ProviderModelChange. The zero value keeps it,
// and Set with no Value clears it, which null does in JSON.
type LimitChange struct {
	Set   bool
	Value *int64
}

// UnmarshalJSON is called for null too, which clears the limit.
func (l *LimitChange) UnmarshalJSON(b []byte) error {
	l.Set = true
	return json.Unmarshal(b, &l.Value)
}

func (l LimitChange) valid() bool {
	return l.Value == nil || (*l.Value > 0 && *l.Value <= maxModelLimit)
}

// ProviderModelChange is what an admin changes of a provider's model. What it
// leaves out stays.
type ProviderModelChange struct {
	Enabled         *bool       `json:"enabled"`
	ContextWindow   LimitChange `json:"context_window"`
	MaxOutputTokens LimitChange `json:"max_output_tokens"`
}

// modelFactsJSON holds what models.dev says of the models of the providers that
// the console lists. scripts/evo_providers.py writes it.
//
//go:embed model_facts.json
var modelFactsJSON []byte

// facts are what models.dev says of a model: context window, most output
// tokens, 1 for a model that sees pictures, and the prices in USD per 1M tokens
// of input, output, cache read and cache write, which many lack. Then for each
// price tier the prompt tokens it starts above and the same four prices.
type facts []float64

const (
	factPrices = 3 // where the prices of facts start
	factTiers  = 7 // where the price tiers start
	factTier   = 5 // how long a tier is
)

// price is the price of a model, nil when it is not known.
func (f facts) price() *ModelPriceEntry {
	if len(f) < factTiers {
		return nil
	}
	p := f[factPrices:]
	out := &ModelPriceEntry{InputCostPer1M: p[0], OutputCostPer1M: p[1], CacheReadCostPer1M: p[2], CacheWriteCostPer1M: p[3]}
	for t := range slices.Chunk(f[factTiers:], factTier) {
		if len(t) == factTier {
			out.PriceTiers = append(out.PriceTiers, PriceTier{
				AbovePromptTokens: int64(t[0]), InputCostPer1M: t[1], OutputCostPer1M: t[2], CacheReadCostPer1M: t[3], CacheWriteCostPer1M: t[4],
			})
		}
	}
	return out
}

// modelFacts are the facts by host and model.
var modelFacts = sync.OnceValue(func() map[string]map[string]facts {
	var file struct {
		Providers []struct {
			Host   string           `json:"host"`
			Models map[string]facts `json:"models"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(modelFactsJSON, &file); err != nil {
		panic("inferencegw: model_facts.json cannot be read")
	}
	out := make(map[string]map[string]facts, len(file.Providers))
	for _, p := range file.Providers {
		out[p.Host] = p.Models
	}
	return out
})

// factsKey is what the facts of a provider are filed under: the host of its
// address, or the type of a cloud.
func factsKey(info ProviderInfo) string {
	if u, err := url.Parse(info.Location); err == nil && u.Host != "" && info.Type == string(ProviderCompatible) {
		return strings.ToLower(u.Hostname())
	}
	if info.Type == string(ProviderVertexAI) {
		return "aiplatform.googleapis.com"
	}
	return info.Type
}

// factsOf finds a model by its id, and then by the id without what a cloud puts
// around it: a region, a publisher or a version.
func factsOf(models map[string]facts, id string) (facts, bool) {
	bare, _, _ := strings.Cut(id, "@")
	_, last, _ := strings.Cut(bare, "/")
	_, unprefixed, _ := strings.Cut(bare, ".")
	for _, candidate := range []string{id, bare, last, unprefixed, bare + "@default"} {
		if f, ok := models[candidate]; ok && candidate != "" && len(f) >= factPrices {
			return f, true
		}
	}
	return nil, false
}

// withFacts completes the models a provider listed with what models.dev says of
// them. What the provider said itself counts first. A provider with a price
// vendor keeps that vendor's prices, which are synced every day.
func withFacts(infos []ProviderInfo, provider ProviderName, models []ProviderModel) []ProviderModel {
	i := slices.IndexFunc(infos, func(info ProviderInfo) bool { return info.Name == provider })
	if i < 0 {
		return models
	}
	known := modelFacts()[factsKey(infos[i])]
	if known == nil {
		return models
	}
	out := slices.Clone(models)
	for j := range out {
		m := &out[j]
		f, ok := factsOf(known, m.ModelID)
		if !ok {
			continue
		}
		limits := ModelLimits{m.ContextWindow, m.MaxOutputTokens}.or(ModelLimits{int64(f[0]), int64(f[1])})
		m.ContextWindow, m.MaxOutputTokens = limits.ContextWindow, limits.MaxOutputTokens
		if m.Price == nil && priceVendorOf(infos[i]) == "" {
			m.Price = f.price()
		}
		if f[2] == 1 && slices.Contains(m.Capabilities, CapabilityChat) && !slices.Contains(m.InputModalities, ModalityImage) {
			m.InputModalities = append(slices.Clone(m.InputModalities), ModalityImage)
		}
	}
	return out
}

// limitsOf are the limits in force: what an admin set, and else what is known.
func (s *virtualCatalogSnapshot) limitsOf(provider ProviderName, modelID string, m *ProviderModel) ModelLimits {
	var set, known ModelLimits
	if s != nil {
		set = s.limits[string(provider)+"/"+modelID]
	}
	if m != nil {
		known = ModelLimits{m.ContextWindow, m.MaxOutputTokens}
	}
	return set.or(known)
}

// vmLimits are the smallest known limits of the routes a call to vm can take.
func vmLimits(vm VirtualModel, snap *virtualCatalogSnapshot, models map[pmKey]*ProviderModel, connectors map[ProviderName]ProviderConnector) ModelLimits {
	var out ModelLimits
	for _, r := range vm.Routes {
		if _, ok := connectors[r.Provider]; !ok || !r.Enabled || snap.isRouteDisabled(r.Provider, r.ModelID) {
			continue
		}
		limits := snap.limitsOf(r.Provider, r.ModelID, models[pmKey{r.Provider, r.ModelID}])
		out.ContextWindow = smallestKnown(out.ContextWindow, limits.ContextWindow)
		out.MaxOutputTokens = smallestKnown(out.MaxOutputTokens, limits.MaxOutputTokens)
	}
	return out
}

func smallestKnown(a, b int64) int64 {
	if a == 0 || b == 0 {
		return max(a, b)
	}
	return min(a, b)
}
