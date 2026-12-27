package inferencegw

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// longPromptEntry is gpt-5.6-sol in the file that pricing.sourceURL names, cut to
// some of its prices: https://developers.openai.com/api/docs/pricing has the same.
const longPromptEntry = `{"m1":{"litellm_provider":"bedrock",
	"input_cost_per_token":5e-06,"input_cost_per_token_above_272k_tokens":1e-05,"input_cost_per_token_above_272k_tokens_flex":5e-06,
	"output_cost_per_token":3e-05,"output_cost_per_token_above_272k_tokens":4.5e-05,"output_cost_per_token_above_272k_tokens_priority":9e-05,
	"cache_read_input_token_cost":5e-07,"cache_read_input_token_cost_above_272k_tokens":1e-06,
	"cache_creation_input_token_cost":6.25e-06,"cache_creation_input_token_cost_above_272k_tokens":1.25e-05,
	"cache_creation_input_token_cost_above_12hr":1.25e-05,"cache_creation_input_token_cost_above_12hr_above_272k_tokens":2.5e-05}}`

// heldRows is a price table held in memory.
type heldRows []PricingCatalogEntry

func (r heldRows) LoadAll(context.Context) ([]PricingCatalogEntry, error) { return r, nil }
func (r heldRows) Version(context.Context) (string, error)                { return "1", nil }

// syncedPrices are the prices of longPromptEntry as the gateway holds them after
// a sync, with what an admin changed of the row.
func syncedPrices(t *testing.T, change func(*PricingCatalogEntry)) PricingCache {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, longPromptEntry) }))
	defer srv.Close()
	entries, err := NewLiteLLMPricingSource(srv.URL).Fetch(t.Context())
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	e := entries[0]
	row := PricingCatalogEntry{
		Provider: e.Provider, ModelID: e.ModelID, SyncedInput: e.InputCostPer1M, SyncedOutput: e.OutputCostPer1M,
		SyncedCacheRead: e.CacheReadCostPer1M, SyncedCacheWrite: e.CacheWriteCostPer1M, SyncedPriceTiers: e.PriceTiers,
	}
	change(&row)
	cache := NewDatabasePricingCache(heldRows{row}, 0, logging.NewLoggerWithOutput(io.Discard))
	if err := cache.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	return cache
}

func TestAccounting_ALongPromptIsPricedByItsTier(t *testing.T) {
	// Each prompt has 200000 tokens read from the cache and 50000 written to it.
	openAIUsage := func(prompt string) string {
		return `{"prompt_tokens":` + prompt + `,"completion_tokens":1000,"prompt_tokens_details":{"cached_tokens":200000,"cache_write_tokens":50000}}`
	}
	response := func(prompt string) string {
		return `{"id":"r","output":[],"usage":{"input_tokens":` + prompt + `,"output_tokens":1000,"input_tokens_details":{"cached_tokens":200000,"cache_write_tokens":50000}}}`
	}
	messages := func(input string) []AnthropicStreamEvent {
		return []AnthropicStreamEvent{
			messageEvent(t, `{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[],"usage":{"input_tokens":`+input+`,"cache_read_input_tokens":200000,"cache_creation_input_tokens":50000,"output_tokens":1}}}`),
			messageEvent(t, `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1000}}`),
		}
	}
	for name, tc := range map[string]struct {
		api         string
		short, long *scriptedConnector
	}{
		"chat": {
			"chat",
			&scriptedConnector{chat: []OpenAIStreamResult{chatChunk(t, `{"id":"1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":`+openAIUsage("272000")+`}`)}},
			&scriptedConnector{chat: []OpenAIStreamResult{chatChunk(t, `{"id":"1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":`+openAIUsage("300000")+`}`)}},
		},
		"responses": {
			"responses",
			&scriptedConnector{responses: []ResponsesStreamResult{responseEvent(t, `{"type":"response.completed","response":`+response("272000")+`}`)}},
			&scriptedConnector{responses: []ResponsesStreamResult{responseEvent(t, `{"type":"response.completed","response":`+response("300000")+`}`)}},
		},
		"a failed response": {
			"responses",
			&scriptedConnector{responses: []ResponsesStreamResult{responseEvent(t, `{"type":"response.failed","response":`+response("272000")+`}`)}},
			&scriptedConnector{responses: []ResponsesStreamResult{responseEvent(t, `{"type":"response.failed","response":`+response("300000")+`}`)}},
		},
		"messages": {"messages", &scriptedConnector{messages: messages("22000")}, &scriptedConnector{messages: messages("50000")}},
	} {
		for _, prompt := range []struct {
			name         string
			connector    *scriptedConnector
			change       func(*PricingCatalogEntry)
			cost, per1M  float64
			outputPer1M  float64
			writtenPer1M float64
		}{
			// 22000 x 5 + 200000 x 0.5 + 50000 x 6.25 + 1000 x 30
			{"at the limit", tc.short, func(*PricingCatalogEntry) {}, 0.5525, 5, 30, 6.25},
			// 50000 x 10 + 200000 x 1 + 50000 x 12.5 + 1000 x 45
			{"above it", tc.long, func(*PricingCatalogEntry) {}, 1.37, 10, 45, 12.5},
			// 50000 x 3 + 200000 x 1 + 50000 x 12.5 + 1000 x 45
			{"above it, with an input price set by hand", tc.long, func(e *PricingCatalogEntry) { e.OverrideInput = new(3.0) }, 1.02, 3, 45, 12.5},
		} {
			t.Run(name+" "+prompt.name, func(t *testing.T) {
				f := newAccountingFixture(prompt.connector)
				f.svc.pricing = syncedPrices(t, prompt.change)
				if _, err := streamOpeners()[tc.api](ctxWithClaims(t), f.svc); err != nil {
					t.Fatal(err)
				}
				rec := f.only(t)
				if math.Abs(rec.EstimatedCostUSD-prompt.cost) > 1e-6 {
					t.Errorf("cost = %v, want %v", rec.EstimatedCostUSD, prompt.cost)
				}
				if near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }; !near(rec.EffectiveInputCostPer1M, prompt.per1M) ||
					!near(rec.EffectiveOutputCostPer1M, prompt.outputPer1M) || !near(rec.EffectiveCacheWriteCostPer1M, prompt.writtenPer1M) {
					t.Errorf("recorded the prices %v in, %v out and %v written, want %v, %v and %v", rec.EffectiveInputCostPer1M,
						rec.EffectiveOutputCostPer1M, rec.EffectiveCacheWriteCostPer1M, prompt.per1M, prompt.outputPer1M, prompt.writtenPer1M)
				}
			})
		}
	}
}

func TestAccounting_ALongPromptWithoutAStream(t *testing.T) {
	c := &answers{}
	if err := json.Unmarshal([]byte(`{"id":"1","choices":[],"usage":{"prompt_tokens":300000,"completion_tokens":1000}}`), &c.completion); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"id":"r","output":[],"usage":{"input_tokens":300000,"output_tokens":1000}}`), &c.response); err != nil {
		t.Fatal(err)
	}
	c.message.Usage = anthropic.Usage{InputTokens: 300000, OutputTokens: 1000}
	for name, call := range map[string]func(*Service) error{
		"chat": func(s *Service) error {
			_, err := s.ChatCompletion(ctxWithClaims(t), openai.ChatCompletionNewParams{Model: "a/m"})
			return err
		},
		"responses": func(s *Service) error {
			_, err := s.Responses(ctxWithClaims(t), responses.ResponseNewParams{Model: "a/m"})
			return err
		},
		"messages": func(s *Service) error {
			_, err := s.AnthropicMessages(ctxWithClaims(t), anthropic.MessageNewParams{Model: "a/m"})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newAccountingFixture(c)
			f.svc.pricing = syncedPrices(t, func(*PricingCatalogEntry) {})
			if err := call(f.svc); err != nil {
				t.Fatal(err)
			}
			// 300000 x 10 + 1000 x 45
			if rec := f.only(t); math.Abs(rec.EstimatedCostUSD-3.045) > 1e-6 {
				t.Errorf("cost = %v, want 3.045", rec.EstimatedCostUSD)
			}
		})
	}
}

func TestForPrompt_TakesTheHighestTierReached(t *testing.T) {
	rp := resolvedPricing{inputCostPer1M: 1, outputCostPer1M: 2, cacheReadCostPer1M: 0.5, tiers: []PriceTier{
		{AbovePromptTokens: 256000, InputCostPer1M: 9, OutputCostPer1M: 10},
		{AbovePromptTokens: 32000, InputCostPer1M: 3, OutputCostPer1M: 4, CacheReadCostPer1M: 0.7},
	}}
	for prompt, want := range map[int][3]float64{0: {1, 2, 0.5}, 32000: {1, 2, 0.5}, 32001: {3, 4, 0.7}, 256001: {9, 10, 0.5}} {
		got := rp.forPrompt(prompt)
		if got := [3]float64{got.inputCostPer1M, got.outputCostPer1M, got.cacheReadCostPer1M}; got != want {
			t.Errorf("prices of %d tokens = %v, want %v", prompt, got, want)
		}
	}
}

// models.dev and https://ai.google.dev/gemini-api/docs/pricing agree on these.
func TestModelFactsHaveThePricesOfLongPrompts(t *testing.T) {
	f, ok := factsOf(modelFacts()["generativelanguage.googleapis.com"], "gemini-3.1-pro-preview")
	if !ok {
		t.Fatal("the model has no facts")
	}
	want := []PriceTier{{AbovePromptTokens: 200000, InputCostPer1M: 4, OutputCostPer1M: 18, CacheReadCostPer1M: 0.4}}
	if p := f.price(); p == nil || p.InputCostPer1M != 2 || !slices.Equal(p.PriceTiers, want) {
		t.Errorf("price = %+v, want 2 for the input and the tier %+v", p, want)
	}
}
