package inferencegw

import (
	"testing"

	openai "github.com/openai/openai-go/v3"
)

// The counts of one stream are those of the call, however the provider spreads
// them over its chunks.
func TestAccounting_CountsOfAStreamAreNotAddedUp(t *testing.T) {
	text := `"choices":[{"index":0,"delta":{"content":"a"}}]`
	end := `"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]`
	for name, chunks := range map[string][]string{
		"once at the end, as OpenAI": {
			`{"id":"1",` + text + `,"usage":null}`, `{"id":"1",` + end + `,"usage":null}`,
			`{"id":"1","choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":3,"total_tokens":1003,"prompt_tokens_details":{"cached_tokens":400}}}`,
		},
		"so far with every chunk, as xAI": {
			`{"id":"1",` + text + `,"usage":{"prompt_tokens":1000,"completion_tokens":1,"total_tokens":1001,"prompt_tokens_details":{"cached_tokens":400}}}`,
			`{"id":"1",` + text + `,"usage":{"prompt_tokens":1000,"completion_tokens":2,"total_tokens":1002,"prompt_tokens_details":{"cached_tokens":400}}}`,
			`{"id":"1",` + end + `,"usage":{"prompt_tokens":1000,"completion_tokens":3,"total_tokens":1003,"prompt_tokens_details":{"cached_tokens":400}}}`,
		},
		"the prompt first and the answer last": {
			`{"id":"1",` + text + `,"usage":{"prompt_tokens":1000,"completion_tokens":0,"total_tokens":1000,"prompt_tokens_details":{"cached_tokens":400}}}`,
			`{"id":"1",` + end + `,"usage":{"prompt_tokens":0,"completion_tokens":3,"total_tokens":1003}}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			var stream []OpenAIStreamResult
			for _, c := range chunks {
				stream = append(stream, chatChunk(t, c))
			}
			f := newAccountingFixture(&scriptedConnector{chat: stream})
			ch, err := f.svc.ChatCompletionStream(ctxWithClaims(t), openai.ChatCompletionNewParams{Model: "a/m"})
			if err != nil {
				t.Fatal(err)
			}
			for range ch {
			}
			rec := f.only(t)
			if rec.PromptTokens != 600 || rec.CacheReadInputTokens != 400 || rec.CompletionTokens != 3 || rec.TotalTokens != 1003 {
				t.Errorf("recorded %d in, %d cached, %d out, %d in all, want 600, 400, 3 and 1003",
					rec.PromptTokens, rec.CacheReadInputTokens, rec.CompletionTokens, rec.TotalTokens)
			}
		})
	}
}
