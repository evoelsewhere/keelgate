package inferencegw

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
)

// answers gives fixed answers to the calls that do not stream.
type answers struct {
	scriptedConnector
	completion openai.ChatCompletion
	response   responses.Response
	message    anthropic.Message
}

func (a *answers) ChatCompletion(context.Context, openai.ChatCompletionNewParams) (*OpenAIResult, error) {
	return &OpenAIResult{Completion: &a.completion}, nil
}

func (a *answers) Responses(context.Context, responses.ResponseNewParams) (*ResponsesResult, error) {
	return &ResponsesResult{Response: &a.response}, nil
}

func (a *answers) AnthropicMessages(context.Context, anthropic.MessageNewParams) (*anthropic.Message, error) {
	return &a.message, nil
}

// The counts of the example in OpenAI's guide to prompt caching: 12000 tokens
// in, of which 4000 were read from the cache and 7000 written to it.
//
// The price of a write is the listed one. Kimi reports its writes the same way
// and charges the input price for them, so that is the price of a write where
// none is listed.
func TestAccounting_CacheWritesOfOpenAI(t *testing.T) {
	const chatUsage = `"usage":{"prompt_tokens":12000,"completion_tokens":10,"total_tokens":12010,"prompt_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7000}}`
	const response = `{"id":"r","status":"completed","output":[],"usage":{"input_tokens":12000,"output_tokens":10,"total_tokens":12010,
		"input_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7000},"output_tokens_details":{"reasoning_tokens":0}}}`
	c := &answers{}
	if err := json.Unmarshal([]byte(`{"id":"1","choices":[],`+chatUsage+`}`), &c.completion); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(response), &c.response); err != nil {
		t.Fatal(err)
	}
	c.chat = []OpenAIStreamResult{chatChunk(t, `{"id":"1","choices":[{"index":0,"delta":{"content":"a"},"finish_reason":"stop"}]}`), chatChunk(t, `{"id":"1","choices":[],`+chatUsage+`}`)}

	for name, call := range map[string]func(*Service) error{
		"chat": func(s *Service) error {
			_, err := s.ChatCompletion(ctxWithClaims(t), openai.ChatCompletionNewParams{Model: "a/m"})
			return err
		},
		"chat stream": func(s *Service) error {
			_, err := streamOpeners()["chat"](ctxWithClaims(t), s)
			return err
		},
		"responses": func(s *Service) error {
			_, err := s.Responses(ctxWithClaims(t), responses.ResponseNewParams{Model: "a/m"})
			return err
		},
		"responses stream": func(s *Service) error {
			c.responses = []ResponsesStreamResult{responseEvent(t, `{"type":"response.completed","response":`+response+`}`)}
			_, err := streamOpeners()["responses"](ctxWithClaims(t), s)
			return err
		},
		"failed responses stream": func(s *Service) error {
			c.responses = []ResponsesStreamResult{responseEvent(t, `{"type":"response.failed","response":`+response+`}`)}
			_, err := streamOpeners()["responses"](ctxWithClaims(t), s)
			return err
		},
	} {
		// A dollar a token in and out, a tenth for a read, and a write at its price.
		for price, want := range map[float64]float64{1.25e6: 1000 + 400 + 8750 + 10, 0: 1000 + 400 + 7000 + 10} {
			t.Run(fmt.Sprintf("%s, writes at %v", name, price), func(t *testing.T) {
				f := newAccountingFixture(c)
				f.svc.pricing = NewStaticPricingCache([]ModelPricing{{Provider: "bedrock", ModelID: "m1", InputCostPerMillion: 1e6, OutputCostPerMillion: 1e6, CacheWriteCostPerMillion: price}})
				if err := call(f.svc); err != nil {
					t.Fatal(err)
				}
				rec := f.only(t)
				if rec.PromptTokens != 1000 || rec.CacheReadInputTokens != 4000 || rec.CacheCreationInputTokens != 7000 {
					t.Errorf("recorded %d plain, %d read and %d written, want 1000, 4000 and 7000",
						rec.PromptTokens, rec.CacheReadInputTokens, rec.CacheCreationInputTokens)
				}
				if math.Abs(rec.EstimatedCostUSD-want) > 0.01 {
					t.Errorf("cost = %v, want %v", rec.EstimatedCostUSD, want)
				}
			})
		}
	}
}

// Writes that a bridge to Anthropic's API counted cost 1.25 times the input
// price where no price of a write is listed, whatever API the client speaks.
func TestAccounting_CacheWritesOfAnthropicWithoutAPrice(t *testing.T) {
	const usage = `{"prompt_tokens":1000,"completion_tokens":10,"total_tokens":1010}`
	chat := chatChunk(t, `{"id":"1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":`+usage+`}`)
	chat.CacheCreationTokens = 800
	response := responseEvent(t, `{"type":"response.completed","response":{"id":"r","output":[],"usage":{"input_tokens":1000,"output_tokens":10}}}`)
	response.CacheCreationTokens = 800
	c := &scriptedConnector{chat: []OpenAIStreamResult{chat}, responses: []ResponsesStreamResult{response}, messages: []AnthropicStreamEvent{
		messageEvent(t, `{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[],"usage":{"input_tokens":200,"cache_creation_input_tokens":800,"output_tokens":1}}}`),
		messageEvent(t, `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":10}}`),
	}}
	for name, open := range streamOpeners() {
		t.Run(name, func(t *testing.T) {
			f := newAccountingFixture(c)
			if _, err := open(ctxWithClaims(t), f.svc); err != nil {
				t.Fatal(err)
			}
			if rec := f.only(t); rec.CacheCreationInputTokens != 800 || math.Abs(rec.EstimatedCostUSD-(200+1000+10)) > 0.01 {
				t.Errorf("%d tokens written at a cost of %v in all, want 800 and 1210", rec.CacheCreationInputTokens, rec.EstimatedCostUSD)
			}
		})
	}
}
