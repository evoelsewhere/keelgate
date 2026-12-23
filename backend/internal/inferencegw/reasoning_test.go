package inferencegw

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestReasoningFor(t *testing.T) {
	t.Parallel()
	const (
		none   = ""
		upTo   = "low medium high"
		noX    = "low medium high max"
		all    = "low medium high xhigh max"
		asks   = true
		silent = false
	)
	catalog := func(levels ...Effort) []Effort { return append([]Effort{}, levels...) }
	tests := []struct {
		model   string
		catalog []Effort
		want    string
		asks    bool
	}{
		{"claude-opus-4-5-20251101", nil, upTo, silent},
		{"us.anthropic.claude-opus-4-6-v1", nil, noX, asks},
		{"anthropic.claude-opus-4-7-v1:0", nil, all, asks},
		{"claude-opus-4-8@20260101", nil, all, asks},
		{"anthropic/claude-opus-4.7", nil, all, asks},
		{"claude-opus-4-9", nil, all, asks},
		{"global.anthropic.claude-opus-5", nil, all, silent},
		{"claude-opus-5-5", nil, all, silent},
		{"claude-sonnet-4-6", nil, noX, asks},
		{"claude-sonnet-5", nil, all, silent},
		{"claude-sonnet-4-5", nil, none, silent},
		{"claude-sonnet-4-20250514", catalog("low", "medium", "high"), none, silent},
		{"claude-haiku-4-5-20251001", catalog("low"), none, silent},
		{"claude-haiku-5-5", nil, all, silent},
		{"claude-haiku-5", nil, none, silent},
		{"claude-fable-5", nil, all, silent},
		{"claude-mythos-5", nil, all, silent},
		{"claude-mythos-preview", nil, noX, silent},
		{"claude-opus-4-1", nil, none, silent},
		{"anthropic.claude-3-7-sonnet-20250219-v1:0", catalog("low"), none, silent},
		{"claude-3-5-haiku", nil, none, silent},
		{"claude-nova-6", catalog("low"), "low", silent},
		{"gpt-5", nil, upTo, silent},
		{"openai.gpt-5.4", nil, upTo, silent},
		{"openai/o3-mini", nil, upTo, silent},
		{"o4-mini", nil, upTo, silent},
		{"gpt-4o", nil, none, silent},
		{"qwen3-coder", nil, none, silent},
		{"gpt-5.4", catalog("low", "medium", "high", "xhigh"), "low medium high xhigh", silent},
		{"gpt-5-chat", catalog(), none, silent},
		// A Bedrock application inference profile names no model.
		{"arn:aws:bedrock:us-east-1:1:application-inference-profile/abc123", nil, none, silent},
	}
	for _, tt := range tests {
		got := ReasoningFor(tt.model, tt.catalog)
		if joinEfforts(got.Efforts) != tt.want || got.AskAdaptiveThinking != tt.asks {
			t.Errorf("%s: efforts %q asks %v, want %q %v", tt.model, joinEfforts(got.Efforts), got.AskAdaptiveThinking, tt.want, tt.asks)
		}
	}
}

func joinEfforts(e []Effort) string {
	out := make([]string, len(e))
	for i, l := range e {
		out[i] = string(l)
	}
	return strings.Join(out, " ")
}

func TestReasoningFit(t *testing.T) {
	t.Parallel()
	r := Reasoning{Efforts: []Effort{"low", "medium", "high"}}
	for requested, want := range map[string]string{
		"minimal": "low", "low": "low", "medium": "medium", "high": "high", "xhigh": "high", "max": "high",
		"none": "", "": "", "extreme": "",
	} {
		if got, ok := r.Fit(requested); string(got) != want || ok != (want != "") {
			t.Errorf("Fit(%q) = %q %v, want %q", requested, got, ok, want)
		}
	}
	if got, _ := (Reasoning{Efforts: []Effort{"high"}}).Fit("low"); got != "high" {
		t.Errorf("a level below the lowest = %q, want high", got)
	}
	if _, ok := (Reasoning{}).Fit("high"); ok {
		t.Error("a model without efforts got one")
	}
}

func TestReasoningFromContext_OnlyForItsModel(t *testing.T) {
	t.Parallel()
	ctx := ContextWithReasoning(context.Background(), "m", Reasoning{Efforts: []Effort{"low"}})
	if got := ReasoningFromContext(ctx, "m").Efforts; !slices.Equal(got, []Effort{"low"}) {
		t.Errorf("efforts = %v", got)
	}
	if got := ReasoningFromContext(ctx, "claude-opus-5").Efforts; len(got) != 5 {
		t.Errorf("another model = %v, want the rule's", got)
	}
}

func TestLiteLLMReasoningEfforts(t *testing.T) {
	t.Parallel()
	const file = `{
		"gpt-plain": {"litellm_provider": "openai", "supports_reasoning": true},
		"gpt-xhigh": {"litellm_provider": "openai", "supports_reasoning": true, "supports_xhigh_reasoning_effort": true, "supports_max_reasoning_effort": true},
		"gpt-pro": {"litellm_provider": "openai", "supports_reasoning": true, "supports_low_reasoning_effort": false},
		"gpt-levels": {"litellm_provider": "openai", "supports_reasoning": true, "reasoning_effort_levels": ["minimal", "high"]},
		"gpt-none": {"litellm_provider": "openai"}
	}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(file)) }))
	defer srv.Close()

	entries, err := NewLiteLLMPricingSource(srv.URL).Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	want := map[string]string{
		"gpt-plain": "low medium high", "gpt-xhigh": "low medium high xhigh max",
		"gpt-pro": "medium high", "gpt-levels": "high", "gpt-none": "",
	}
	for _, e := range entries {
		if e.ReasoningEfforts == nil || joinEfforts(e.ReasoningEfforts) != want[e.ModelID] {
			t.Errorf("%s = %#v, want %q", e.ModelID, e.ReasoningEfforts, want[e.ModelID])
		}
	}
	if len(entries) != len(want) {
		t.Errorf("%d entries, want %d", len(entries), len(want))
	}
}

// A row only an endpoint or an admin priced says nothing about efforts, so the
// vendor's row answers for a console provider.
func TestPricingCacheReasoningEfforts(t *testing.T) {
	t.Parallel()
	cache := NewStaticPricingCache([]ModelPricing{
		{Provider: "compatible:router", ModelID: "m", InputCostPerMillion: 1},
		{Provider: "bedrock", ModelID: "openai.gpt-oss-120b", ReasoningEfforts: []Effort{"low"}},
	})
	if got := cache.ReasoningEfforts("compatible:router", "m"); got != nil {
		t.Errorf("unknown model = %#v, want nil", got)
	}
	if got := cache.ReasoningEfforts("bedrock:eu", "openai.gpt-oss-120b-1:0"); !slices.Equal(got, []Effort{"low"}) {
		t.Errorf("bedrock model = %#v", got)
	}
}

func TestCommonEfforts(t *testing.T) {
	t.Parallel()
	got := commonEfforts([][]Effort{{"low", "medium", "high", "xhigh"}, {"medium", "high"}})
	if !slices.Equal(got, []Effort{"medium", "high"}) {
		t.Errorf("common = %v", got)
	}
	if got := commonEfforts([][]Effort{{"low"}, nil}); len(got) != 0 {
		t.Errorf("with a route that takes none = %v", got)
	}
}

// A request that stays in its own API keeps its effort through the decode into
// the SDK type and the encode back.
func TestEnvelopesKeepTheEffort(t *testing.T) {
	t.Parallel()
	for _, effort := range []string{"low", "xhigh", "max"} {
		tests := []struct {
			name, body string
			env        json.Unmarshaler
			params     func(json.Unmarshaler) any
			want       []string
		}{
			{"messages", `{"model":"m","max_tokens":10,"output_config":{"effort":"` + effort + `"},"thinking":{"type":"adaptive","display":"summarized"},"messages":[{"role":"user","content":"hi"}]}`,
				&messagesEnvelope{}, func(e json.Unmarshaler) any { return e.(*messagesEnvelope).Params },
				[]string{`"output_config":{"effort":"` + effort + `"}`, `"thinking":{"display":"summarized","type":"adaptive"}`}},
			{"chat", `{"model":"m","reasoning_effort":"` + effort + `","messages":[{"role":"user","content":"hi"}]}`,
				&chatCompletionEnvelope{}, func(e json.Unmarshaler) any { return e.(*chatCompletionEnvelope).Params },
				[]string{`"reasoning_effort":"` + effort + `"`}},
			{"responses", `{"model":"m","reasoning":{"effort":"` + effort + `","summary":"auto"},"input":"hi"}`,
				&responsesEnvelope{}, func(e json.Unmarshaler) any { return e.(*responsesEnvelope).Params },
				[]string{`"reasoning":{"effort":"` + effort + `","summary":"auto"}`}},
		}
		for _, tt := range tests {
			if err := json.Unmarshal([]byte(tt.body), tt.env); err != nil {
				t.Fatalf("%s: %v", tt.name, err)
			}
			got, err := json.Marshal(tt.params(tt.env))
			if err != nil {
				t.Fatalf("%s: %v", tt.name, err)
			}
			for _, want := range tt.want {
				if !strings.Contains(string(got), want) {
					t.Errorf("%s: %s lost %s", tt.name, got, want)
				}
			}
		}
	}
}
