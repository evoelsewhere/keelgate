package inferencegw

import "cmp"

// PriceTier is what a model costs once a request's whole prompt, cached tokens
// included, is longer than AbovePromptTokens. It prices every token of that
// request. A price of 0 is the model's base price.
type PriceTier struct {
	AbovePromptTokens   int64   `json:"above_prompt_tokens"`
	InputCostPer1M      float64 `json:"input_cost_per_1m,omitempty"`
	OutputCostPer1M     float64 `json:"output_cost_per_1m,omitempty"`
	CacheReadCostPer1M  float64 `json:"cache_read_cost_per_1m,omitempty"`
	CacheWriteCostPer1M float64 `json:"cache_write_cost_per_1m,omitempty"`
}

// effectiveTiers are the tiers of the row without the prices an admin set: such
// a price is the same for any prompt.
func (e PricingCatalogEntry) effectiveTiers() []PriceTier {
	out := make([]PriceTier, 0, len(e.SyncedPriceTiers))
	for _, t := range e.SyncedPriceTiers {
		for price, override := range map[*float64]*float64{
			&t.InputCostPer1M: e.OverrideInput, &t.OutputCostPer1M: e.OverrideOutput,
			&t.CacheReadCostPer1M: e.OverrideCacheRead, &t.CacheWriteCostPer1M: e.OverrideCacheWrite,
		} {
			if override != nil {
				*price = 0
			}
		}
		out = append(out, t)
	}
	return out
}

// forPrompt is the price of a request whose whole prompt, cached tokens
// included, has promptTokens.
func (rp resolvedPricing) forPrompt(promptTokens int) resolvedPricing {
	var reached PriceTier
	for _, t := range rp.tiers {
		if int64(promptTokens) > t.AbovePromptTokens && t.AbovePromptTokens >= reached.AbovePromptTokens {
			reached = t
		}
	}
	rp.inputCostPer1M = cmp.Or(reached.InputCostPer1M, rp.inputCostPer1M)
	rp.outputCostPer1M = cmp.Or(reached.OutputCostPer1M, rp.outputCostPer1M)
	rp.cacheReadCostPer1M = cmp.Or(reached.CacheReadCostPer1M, rp.cacheReadCostPer1M)
	rp.cacheWriteCostPer1M = cmp.Or(reached.CacheWriteCostPer1M, rp.cacheWriteCostPer1M)
	return rp
}

// forWrites is the price of a call that wrote tokens to the cache, by who
// counted them. Anthropic's writes cost 1.25 times the input price where no
// price is known. Of the providers that speak OpenAI's API and count their own,
// most charge the input price, and the prices of the others are listed.
func (rp resolvedPricing) forWrites(tokens int, anthropic bool) resolvedPricing {
	if tokens > 0 && !anthropic && rp.cacheWriteCostPer1M == 0 {
		rp.cacheWriteCostPer1M = rp.inputCostPer1M
	}
	return rp
}
