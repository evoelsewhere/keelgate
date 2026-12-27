package compatible

import (
	"encoding/json"
	"strconv"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
)

// perMillion converts a per-token price to a per-1M-token price.
const perMillion = 1_000_000

// listedPrice is the pricing block OpenRouter publishes per model: decimal
// strings in USD per token.
type listedPrice struct {
	Pricing *struct {
		Prompt          string `json:"prompt"`
		Completion      string `json:"completion"`
		InputCacheRead  string `json:"input_cache_read"`
		InputCacheWrite string `json:"input_cache_write"`

		Overrides []map[string]json.RawMessage `json:"overrides"`
	} `json:"pricing"`
}

// listedTiers are the overrides that hold for a longer prompt alone. An override
// has its conditions as numbers and lists and its prices as strings. One with
// another condition, such as the hours of a day, is left out: the base price is
// the one of default conditions.
func listedTiers(overrides []map[string]json.RawMessage) []inferencegw.PriceTier {
	var out []inferencegw.PriceTier
	for _, o := range overrides {
		var above int64
		if json.Unmarshal(o["min_prompt_tokens"], &above) != nil || above <= 0 {
			continue
		}
		prices, readable := map[string]float64{}, true
		for key, raw := range o {
			if key == "min_prompt_tokens" {
				continue
			}
			var text string
			price, ok := 0.0, json.Unmarshal(raw, &text) == nil
			if ok {
				price, ok = perToken(text)
			}
			readable = readable && ok
			prices[key] = price * perMillion
		}
		if readable {
			out = append(out, inferencegw.PriceTier{
				AbovePromptTokens: above, InputCostPer1M: prices["prompt"], OutputCostPer1M: prices["completion"],
				CacheReadCostPer1M: prices["input_cache_read"], CacheWriteCostPer1M: prices["input_cache_write"],
			})
		}
	}
	return out
}

// parsePrice reads the price a /models entry publishes, or nil when it has none.
// A negative price marks a variable-priced router and counts as none.
func parsePrice(raw string) *inferencegw.ModelPriceEntry {
	var l listedPrice
	if err := json.Unmarshal([]byte(raw), &l); err != nil || l.Pricing == nil {
		return nil
	}
	input, okIn := perToken(l.Pricing.Prompt)
	output, okOut := perToken(l.Pricing.Completion)
	if !okIn || !okOut {
		return nil
	}
	cacheRead, okRead := perToken(l.Pricing.InputCacheRead)
	cacheWrite, okWrite := perToken(l.Pricing.InputCacheWrite)
	if (l.Pricing.InputCacheRead != "" && !okRead) || (l.Pricing.InputCacheWrite != "" && !okWrite) {
		return nil
	}
	return &inferencegw.ModelPriceEntry{
		InputCostPer1M:      input * perMillion,
		OutputCostPer1M:     output * perMillion,
		CacheReadCostPer1M:  cacheRead * perMillion,
		CacheWriteCostPer1M: cacheWrite * perMillion,
		PriceTiers:          listedTiers(l.Pricing.Overrides),
	}
}

// perToken parses one non-negative decimal string. An empty string is not a price.
func perToken(s string) (float64, bool) {
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}
