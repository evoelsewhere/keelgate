package convert_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	openai "github.com/openai/openai-go/v3"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/convert"
)

// Codex follows one item at a time, so the reasoning ends before the message
// starts, and each item keeps its place in the output.
func TestChatCompletionsStreaming_ReasoningIsTheFirstItem(t *testing.T) {
	t.Parallel()
	state := convert.NewChatCompletionsStreamState(nil)
	var got []string
	for _, raw := range []string{
		`{"id":"c","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`,
		`{"id":"c","model":"m","choices":[{"index":0,"delta":{"reasoning":"hm"}}]}`,
		`{"id":"c","model":"m","choices":[{"index":0,"delta":{"content":"a"}}]}`,
		`{"id":"c","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"t","function":{"name":"f","arguments":"{}"}}]}}]}`,
		`{"id":"c","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`{"id":"c","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`,
	} {
		var chunk openai.ChatCompletionChunk
		if err := json.Unmarshal([]byte(raw), &chunk); err != nil {
			t.Fatal(err)
		}
		for _, ev := range convert.ChatCompletionChunkToResponsesEvents(chunk, state) {
			got = append(got, fmt.Sprintf("%s %d %s", ev.Type, ev.OutputIndex, ev.Item.Type))
		}
	}
	want := []string{
		"response.created 0 ", "response.in_progress 0 ",
		"response.output_item.added 0 reasoning", "response.reasoning_text.delta 0 ", "response.output_item.done 0 reasoning",
		"response.output_item.added 1 message", "response.content_part.added 1 ", "response.output_text.delta 1 ",
		"response.output_item.added 2 function_call", "response.function_call_arguments.delta 2 ",
		"response.output_text.done 1 ", "response.content_part.done 1 ", "response.output_item.done 1 message",
		"response.function_call_arguments.done 2 ", "response.output_item.done 2 function_call",
	}
	if !slices.Equal(got, want) {
		t.Errorf("events:\n%q\nwant\n%q", got, want)
	}
	done := state.FlushPendingCompletion()
	if done == nil || len(done.Response.Output) != 3 || done.Response.Output[0].Type != "reasoning" {
		t.Errorf("completed = %+v, want the reasoning, the message and the call", done)
	}
}
