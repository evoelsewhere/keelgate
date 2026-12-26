package inferencegw

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func chatModel(id string) ProviderModel {
	return ProviderModel{ModelID: id, Capabilities: []ModelCapability{CapabilityChat}, InputModalities: []Modality{ModalityText}}
}

func TestModelFactsAreFoundByAddressAndByCloud(t *testing.T) {
	infos := []ProviderInfo{
		{Name: "compatible:mine", Type: "compatible", Location: "https://api.openai.com/v1"},
		{Name: "compatible:own", Type: "compatible", Location: "https://models.example.com/v1"},
		{Name: "bedrock:aus", Type: "bedrock", Location: "us-east-1"},
		{Name: "vertexai:v", Type: "vertexai", Location: "p/us-east5"},
	}
	for _, tc := range []struct {
		provider ProviderName
		model    string
		known    bool
	}{
		{"compatible:mine", "gpt-5.2", true},
		{"compatible:mine", "no-such-model", false},
		{"compatible:own", "gpt-5.2", false},
		{"compatible:gone", "gpt-5.2", false},
		{"bedrock:aus", "us.anthropic.claude-sonnet-4-6", true},
		{"vertexai:v", "google/gemini-3.1-pro-preview", true}, {"vertexai:v", "claude-sonnet-4-6", true},
	} {
		got := withFacts(infos, tc.provider, []ProviderModel{chatModel(tc.model)})[0]
		if (got.ContextWindow > 0) != tc.known || (got.MaxOutputTokens > 0) != tc.known || slices.Contains(got.InputModalities, ModalityImage) != tc.known {
			t.Errorf("%s %s = %+v", tc.provider, tc.model, got)
		}
	}
	// What the provider says itself counts first.
	own := chatModel("gpt-5.2")
	own.ContextWindow = 1234
	if got := withFacts(infos, "compatible:mine", []ProviderModel{own})[0]; got.ContextWindow != 1234 || got.MaxOutputTokens == 0 {
		t.Errorf("limits = %d, %d", got.ContextWindow, got.MaxOutputTokens)
	}
}

func TestListedModelsHaveTheirPrices(t *testing.T) {
	at := func(name ProviderName, preset, address string) ProviderInfo {
		return ProviderInfo{Name: name, Type: "compatible", Preset: preset, Location: address}
	}
	infos := []ProviderInfo{
		at("compatible:xiaomi", PresetCompatible, "https://api.xiaomimimo.com/v1"),
		at("compatible:plan", PresetCompatible, "https://token-plan-cn.xiaomimimo.com/v1"),
		at("compatible:openai", PresetOpenAI, "https://api.openai.com/v1"),
		at("compatible:own", PresetCompatible, "https://models.example.com/v1"),
	}
	priced := func(provider ProviderName, m ProviderModel) *ModelPriceEntry {
		return withFacts(infos, provider, []ProviderModel{m})[0].Price
	}
	got := priced("compatible:xiaomi", chatModel("mimo-v2.6-pro"))
	if got == nil || got.InputCostPer1M != 0.435 || got.OutputCostPer1M != 0.87 || got.CacheReadCostPer1M != 0.0036 {
		t.Errorf("mimo-v2.6-pro = %+v, want 0.435, 0.87 and 0.0036", got)
	}
	// Not known, a plan paid by the month, a vendor whose prices are synced, and an endpoint nobody knows.
	for provider, model := range map[ProviderName]string{
		"compatible:xiaomi": "mimo-v2.5-tts", "compatible:plan": "mimo-v2.6-pro", "compatible:openai": "gpt-5.2", "compatible:own": "mimo-v2.6-pro",
	} {
		if got := priced(provider, chatModel(model)); got != nil {
			t.Errorf("%s %s = %+v, want no price", provider, model, got)
		}
	}
	own := chatModel("mimo-v2.6-pro")
	own.Price = &ModelPriceEntry{InputCostPer1M: 9}
	if got := priced("compatible:xiaomi", own); got.InputCostPer1M != 9 {
		t.Errorf("price = %+v, want the one the provider published", got)
	}
}

func TestVirtualModelHasTheSmallestKnownLimits(t *testing.T) {
	models := map[pmKey]*ProviderModel{
		{"a", "big"}:   {ContextWindow: 1000, MaxOutputTokens: 100},
		{"b", "small"}: {ContextWindow: 500, MaxOutputTokens: 200},
		{"c", "blank"}: {},
	}
	connectors := map[ProviderName]ProviderConnector{"a": nil, "b": nil, "c": nil}
	vm := func(routes ...string) VirtualModel {
		var out VirtualModel
		for _, r := range routes {
			provider, model, _ := strings.Cut(r, "/")
			out.Routes = append(out.Routes, VirtualModelRoute{Provider: ProviderName(provider), ModelID: model, Enabled: true})
		}
		return out
	}
	snap := &virtualCatalogSnapshot{disabledRoutes: map[string]bool{"b/off": true}, limits: map[string]ModelLimits{"c/set": {ContextWindow: 700}}}
	for name, tc := range map[string]struct {
		vm   VirtualModel
		want ModelLimits
	}{
		"one route":                       {vm("a/big"), ModelLimits{1000, 100}},
		"the smaller of two":              {vm("a/big", "b/small"), ModelLimits{500, 100}},
		"not known for one route":         {vm("a/big", "c/blank"), ModelLimits{1000, 100}},
		"a route that takes no calls":     {vm("a/big", "b/off", "gone/x"), ModelLimits{1000, 100}},
		"set by an admin":                 {vm("a/big", "c/set"), ModelLimits{700, 100}},
		"no route":                        {vm(), ModelLimits{}},
		"no route and an unknown catalog": {vm("gone/x"), ModelLimits{}},
	} {
		if got := vmLimits(tc.vm, snap, models, connectors); got != tc.want {
			t.Errorf("%s = %+v, want %+v", name, got, tc.want)
		}
	}
	if got := vmLimits(vm("a/big"), nil, models, connectors); got != (ModelLimits{1000, 100}) {
		t.Errorf("without a snapshot = %+v", got)
	}
}

// changeRecorder is a catalog that keeps the last change.
type changeRecorder struct {
	CatalogRepository
	changes []ProviderModelChange
}

func (c *changeRecorder) ChangeProviderModel(_ context.Context, _ ProviderName, _ string, change ProviderModelChange) error {
	c.changes = append(c.changes, change)
	return nil
}

func (c *changeRecorder) LoadSnapshot(context.Context) (*virtualCatalogSnapshot, error) {
	return &virtualCatalogSnapshot{}, nil
}

func TestChangeProviderModelRequest(t *testing.T) {
	repo := &changeRecorder{}
	logger := logging.NewLogger()
	c := &CatalogController{store: NewCatalogStore(repo, NewRoutingEngine(nil, nil, nil), logger), logger: logger}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /provider-models/{provider}/{modelId}", c.handleChangeProviderModel)
	put := func(body string) int {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/provider-models/compatible:a/m", strings.NewReader(body)))
		return rec.Code
	}
	for _, body := range []string{`{}`, `{"context_window":0}`, `{"context_window":-1}`, `{"max_output_tokens":100000001}`, `{"context_window":1.5}`, `{"context_window":"9"}`} {
		if got := put(body); got != http.StatusBadRequest {
			t.Errorf("%s = %d", body, got)
		}
	}
	if len(repo.changes) != 0 {
		t.Fatalf("a refused request was stored: %+v", repo.changes)
	}
	for _, body := range []string{`{"enabled":false}`, `{"context_window":9}`, `{"context_window":null,"max_output_tokens":5}`} {
		if got := put(body); got != http.StatusNoContent {
			t.Fatalf("%s = %d", body, got)
		}
	}
	raw, _ := json.Marshal(repo.changes)
	want := `[{"enabled":false,"context_window":{"Set":false,"Value":null},"max_output_tokens":{"Set":false,"Value":null}},` +
		`{"enabled":null,"context_window":{"Set":true,"Value":9},"max_output_tokens":{"Set":false,"Value":null}},` +
		`{"enabled":null,"context_window":{"Set":true,"Value":null},"max_output_tokens":{"Set":true,"Value":5}}]`
	if string(raw) != want {
		t.Errorf("changes = %s", raw)
	}
}
