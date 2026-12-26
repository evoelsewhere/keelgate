package inferencegw

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// vendorFixture is in the shape of LiteLLM's price file: the key is the model
// id, at times after a provider prefix, and litellm_provider names the vendor.
const vendorFixture = `{
	"sample_spec": {"input_cost_per_token": 0, "litellm_provider": "one of https://docs.litellm.ai/docs/providers"},
	"claude-sonnet-4-6": {"litellm_provider": "anthropic", "input_cost_per_token": 3e-6, "output_cost_per_token": 15e-6, "cache_read_input_token_cost": 3e-7},
	"anthropic/claude-sonnet-4-6": {"litellm_provider": "anthropic", "input_cost_per_token": 99e-6, "output_cost_per_token": 99e-6},
	"anthropic/claude-only-prefixed": {"litellm_provider": "anthropic", "input_cost_per_token": 1e-6, "output_cost_per_token": 2e-6},
	"gpt-5.4": {"litellm_provider": "openai", "input_cost_per_token": 25e-7, "output_cost_per_token": 15e-6},
	"openai/gpt-only-prefixed": {"litellm_provider": "openai", "input_cost_per_token": 1e-6, "output_cost_per_token": 1e-6},
	"openrouter/anthropic/claude-sonnet-4-6": {"litellm_provider": "openrouter", "input_cost_per_token": 1e-6, "output_cost_per_token": 1e-6},
	"azure/gpt-5.4": {"litellm_provider": "azure", "input_cost_per_token": 26e-7, "output_cost_per_token": 16e-6}
}`

func TestFetchKeepsVendorRows(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(vendorFixture))
	}))
	defer server.Close()
	entries, err := NewLiteLLMPricingSource(server.URL).Fetch(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, e := range entries {
		key := string(e.Provider) + " " + e.ModelID
		if _, dup := got[key]; dup {
			t.Errorf("%s twice", key)
		}
		got[key] = e.InputCostPer1M
	}
	want := map[string]float64{
		"anthropic claude-sonnet-4-6": 3, "anthropic claude-only-prefixed": 1,
		"openai gpt-5.4": 2.5, "openai gpt-only-prefixed": 1, "azure gpt-5.4": 2.6,
	}
	if len(got) != len(want) {
		t.Errorf("entries = %v", got)
	}
	for key, price := range want {
		if diff := got[key] - price; diff > 1e-9 || diff < -1e-9 {
			t.Errorf("%s = %v, want %v", key, got[key], price)
		}
	}
}

func vendorOfTest(p ProviderName) ProviderName {
	switch p {
	case "compatible:anthropic":
		return priceVendorAnthropic
	case "compatible:openai":
		return priceVendorOpenAI
	}
	return ""
}

func price(p ProviderName, model string, input float64) ModelPricing {
	return ModelPricing{Provider: p, ModelID: model, InputCostPerMillion: input, OutputCostPerMillion: input}
}

func TestPresetProvidersResolveFromTheirVendor(t *testing.T) {
	index := newModelPricingIndex([]ModelPricing{
		price("anthropic", "claude-sonnet-4-6", 3),
		price("openai", "gpt-5.4", 2.5),
		price("azure", "gpt-5.4", 2.6),
		price("azure", "gpt-azure-only", 7),
		price("compatible:openai", "gpt-5.5", 9),
		{Provider: "compatible:openai", ModelID: "gpt-5.4-empty"},
		price("openai", "gpt-5.4-empty", 4),
	})
	index.vendorOf = vendorOfTest
	for _, tc := range []struct {
		provider ProviderName
		model    string
		want     float64
		match    priceMatch
	}{
		{"compatible:anthropic", "claude-sonnet-4-6", 3, matchVendor},
		// Before the cross-provider fallback, which would borrow Azure's.
		{"compatible:openai", "gpt-5.4", 2.5, matchVendor},
		{"compatible:openai", "gpt-5.5", 9, matchExact},
		// An own row with no price hides no vendor price.
		{"compatible:openai", "gpt-5.4-empty", 4, matchVendor},
		{"compatible:openai", "gpt-azure-only", 7, matchBare},
		// Another vendor's rows price nothing here.
		{"compatible:anthropic", "gpt-5.4", 2.6, matchBare},
		{"compatible:other", "gpt-5.4", 2.6, matchBare},
	} {
		got, match, ok := index.Resolve(tc.provider, tc.model)
		if !ok || got.InputCostPerMillion != tc.want || match != tc.match {
			t.Errorf("%s %s = %v by %v (%v), want %v by %v", tc.provider, tc.model, got.InputCostPerMillion, match, ok, tc.want, tc.match)
		}
	}
	if _, _, ok := index.Resolve("compatible:other", "claude-sonnet-4-6"); ok {
		t.Error("a vendor row priced a provider without that vendor")
	}
}

// Adding the vendor rows to a price table changes no resolution of another
// provider.
func TestVendorRowsLeaveOtherResolutionsAlone(t *testing.T) {
	rows := []ModelPricing{
		price("bedrock", "anthropic.claude-sonnet-4-6", 3.3),
		price("bedrock", "us.anthropic.claude-haiku-4-5", 1.1),
		price("vertexai", "claude-sonnet-4-6", 3.1),
		price("azure", "gpt-5.4", 2.6),
		price("compatible:router", "claude-haiku-4-5", 0.9),
	}
	before := newModelPricingIndex(rows)
	after := newModelPricingIndex(append([]ModelPricing{
		price("anthropic", "claude-sonnet-4-6", 3),
		price("anthropic", "claude-only-vendor", 5),
		price("openai", "gpt-5.4", 2.5),
		price("openai", "gpt-5.4-mini", 1),
	}, rows...))
	after.vendorOf = vendorOfTest
	providers := []ProviderName{"bedrock", "bedrock:eu", "vertexai", "vertexai:x", "azure", "azure:x", "compatible:router", "compatible:vllm"}
	models := []string{
		"anthropic.claude-sonnet-4-6", "us.anthropic.claude-sonnet-4-6", "global.anthropic.claude-haiku-4-5-v1:0",
		"claude-sonnet-4-6", "claude-haiku-4-5", "claude-only-vendor", "gpt-5.4", "gpt-5.4-mini",
		"openai.gpt-5.4", "openai.gpt-5.4-mini", "anthropic.claude-only-vendor",
	}
	for _, p := range providers {
		for _, m := range models {
			was, wasMatch, wasOK := before.Resolve(p, m)
			is, isMatch, isOK := after.Resolve(p, m)
			if !reflect.DeepEqual(was, is) || wasMatch != isMatch || wasOK != isOK {
				t.Errorf("%s %s: was %+v by %v, is %+v by %v", p, m, was, wasMatch, is, isMatch)
			}
		}
	}
}

func TestPriceVendorComesFromThePreset(t *testing.T) {
	router := NewRoutingEngine(nil, []ProviderInfo{
		{Name: "compatible:a", Preset: PresetAnthropic},
		{Name: "compatible:o", Preset: PresetOpenAI},
		{Name: "compatible:c", Preset: PresetCompatible},
		{Name: "compatible:declared"},
		{Name: "compatible:listed", Type: string(ProviderCompatible), Preset: PresetCompatible, Location: "https://API.openai.com/v1"},
		{Name: "compatible:lookalike", Type: string(ProviderCompatible), Preset: PresetCompatible, Location: "https://api.openai.com.example.com/v1"},
		{Name: "compatible:declared-openai", Type: string(ProviderCompatible), Location: "https://api.openai.com/v1"},
	}, nil)
	for name, want := range map[ProviderName]ProviderName{
		"compatible:a": priceVendorAnthropic, "compatible:o": priceVendorOpenAI,
		"compatible:c": "", "compatible:declared": "", "bedrock": "",
		"compatible:listed": priceVendorOpenAI, "compatible:lookalike": "", "compatible:declared-openai": "",
	} {
		if got := router.PriceVendor(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}
