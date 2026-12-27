package compatible

import (
	"math"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestParsePrice(t *testing.T) {
	cases := []struct {
		name            string
		raw             string
		ok              bool
		in, out, cr, cw float64
	}{
		{"decimal strings", `{"id":"m","pricing":{"prompt":"0.000003","completion":"0.000015","input_cache_read":"0.0000003","input_cache_write":"0.00000375"}}`, true, 3, 15, 0.3, 3.75},
		{"no cache prices", `{"id":"m","pricing":{"prompt":"0.00000018","completion":"0.0000009"}}`, true, 0.18, 0.9, 0, 0},
		{"free model", `{"id":"m:free","pricing":{"prompt":"0","completion":"0"}}`, true, 0, 0, 0, 0},
		{"no pricing block", `{"id":"llama3","object":"model"}`, false, 0, 0, 0, 0},
		{"missing completion", `{"id":"m","pricing":{"prompt":"0.000001"}}`, false, 0, 0, 0, 0},
		{"not a number", `{"id":"m","pricing":{"prompt":"n/a","completion":"0.000001"}}`, false, 0, 0, 0, 0},
		{"variable price router", `{"id":"openrouter/auto","pricing":{"prompt":"-1","completion":"-1"}}`, false, 0, 0, 0, 0},
		{"bad cache price", `{"id":"m","pricing":{"prompt":"0.000001","completion":"0.000002","input_cache_read":"x"}}`, false, 0, 0, 0, 0},
		{"not json", `not json`, false, 0, 0, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := parsePrice(tc.raw)
			if (p != nil) != tc.ok {
				t.Fatalf("parsePrice = %+v, want ok=%v", p, tc.ok)
			}
			if p == nil {
				return
			}
			if !near(p.InputCostPer1M, tc.in) || !near(p.OutputCostPer1M, tc.out) || !near(p.CacheReadCostPer1M, tc.cr) || !near(p.CacheWriteCostPer1M, tc.cw) {
				t.Errorf("price = %+v", p)
			}
		})
	}
}

// The overrides of OpenRouter's model list that hold for a longer prompt alone
// are read. Those of the hours of a day are not the price of every request.
func TestParsePrice_LongerPrompts(t *testing.T) {
	const base = `"prompt":"0.000001","completion":"0.000004","input_cache_read":"0.0000001"`
	for name, tc := range map[string]struct {
		overrides string
		want      []inferencegw.PriceTier
	}{
		"one tier, with a price that is not metered": {
			`[{"min_prompt_tokens":272000,"prompt":"0.000002","completion":"0.000006","input_cache_read":"0.0000002","input_cache_write":"0.000003","audio":"0.000009"}]`,
			[]inferencegw.PriceTier{{AbovePromptTokens: 272000, InputCostPer1M: 2, OutputCostPer1M: 6, CacheReadCostPer1M: 0.2, CacheWriteCostPer1M: 3}},
		},
		"two tiers, one without a cache price": {
			`[{"min_prompt_tokens":32000,"prompt":"0.000002","completion":"0.000006"},{"min_prompt_tokens":128000,"prompt":"0.000003","completion":"0.000009"}]`,
			[]inferencegw.PriceTier{{AbovePromptTokens: 32000, InputCostPer1M: 2, OutputCostPer1M: 6}, {AbovePromptTokens: 128000, InputCostPer1M: 3, OutputCostPer1M: 9}},
		},
		"hours of a day":                {`[{"utc_start":100,"utc_end":1500,"prompt":"0.000002","completion":"0.000006"}]`, nil},
		"a long prompt on some days":    {`[{"min_prompt_tokens":32000,"utc_days":["monday"],"prompt":"0.000002"}]`, nil},
		"a condition of a kind unknown": {`[{"min_prompt_tokens":32000,"region":"eu","prompt":"0.000002"}]`, nil},
		"a part of the prompt":          {`[{"min_unit_index":200000,"prompt":"0.000002"}]`, nil},
		"none":                          {`[]`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := parsePrice(`{"pricing":{` + base + `,"overrides":` + tc.overrides + `}}`)
			if got == nil || got.InputCostPer1M != 1 || len(got.PriceTiers) != len(tc.want) {
				t.Fatalf("price = %+v, want the base price and %d tiers", got, len(tc.want))
			}
			for i, want := range tc.want {
				tier := got.PriceTiers[i]
				if tier.AbovePromptTokens != want.AbovePromptTokens || !near(tier.InputCostPer1M, want.InputCostPer1M) || !near(tier.OutputCostPer1M, want.OutputCostPer1M) ||
					!near(tier.CacheReadCostPer1M, want.CacheReadCostPer1M) || !near(tier.CacheWriteCostPer1M, want.CacheWriteCostPer1M) {
					t.Errorf("tier %d = %+v, want %+v", i, tier, want)
				}
			}
		})
	}
}
