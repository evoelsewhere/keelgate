package convert_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/convert"
)

var requestedEfforts = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

func TestTranslatedEffortToAnthropic(t *testing.T) {
	t.Parallel()
	models := []struct {
		id       string
		adaptive bool
		// sent is the effort upstream for each of requestedEfforts.
		sent []string
	}{
		{"anthropic.claude-opus-4-7-v1:0", true, []string{"", "low", "low", "medium", "high", "xhigh", "max"}},
		{"claude-sonnet-5", false, []string{"", "low", "low", "medium", "high", "xhigh", "max"}},
		{"claude-sonnet-4-6", true, []string{"", "low", "low", "medium", "high", "high", "max"}},
		{"claude-opus-4-5", false, []string{"", "low", "low", "medium", "high", "high", "high"}},
		{"claude-haiku-4-5", false, []string{"", "", "", "", "", "", ""}},
	}
	translate := map[string]func(model, effort string) (anthropic.MessageNewParams, error){
		"chat": func(model, effort string) (anthropic.MessageNewParams, error) {
			return convert.OpenAIParamsToAnthropicParams(context.Background(), openai.ChatCompletionNewParams{
				Model: model, ReasoningEffort: shared.ReasoningEffort(effort), Temperature: openai.Float(0.2),
				Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")},
			}), nil
		},
		"responses": func(model, effort string) (anthropic.MessageNewParams, error) {
			return convert.ResponsesParamsToAnthropicParams(context.Background(), responses.ResponseNewParams{
				Model: model, Reasoning: shared.ReasoningParam{Effort: shared.ReasoningEffort(effort)},
				Temperature: openai.Float(0.2), TopP: openai.Float(0.9),
				Input: responses.ResponseNewParamsInputUnion{OfString: openai.String("hi")},
			})
		},
	}
	for api, to := range translate {
		for _, m := range models {
			for i, requested := range requestedEfforts {
				got, err := to(m.id, requested)
				if err != nil {
					t.Fatalf("%s %s %s: %v", api, m.id, requested, err)
				}
				if string(got.OutputConfig.Effort) != m.sent[i] {
					t.Errorf("%s %s %s: effort %q, want %q", api, m.id, requested, got.OutputConfig.Effort, m.sent[i])
				}
				thinks := m.adaptive && m.sent[i] != ""
				if (got.Thinking.OfAdaptive != nil) != thinks || got.Thinking.OfEnabled != nil {
					t.Errorf("%s %s %s: thinking %+v, want adaptive %v", api, m.id, requested, got.Thinking, thinks)
				}
				if got.Temperature.Valid() == thinks || (thinks && got.TopP.Valid()) {
					t.Errorf("%s %s %s: temperature %v top_p %v with thinking %v", api, m.id, requested, got.Temperature, got.TopP, thinks)
				}
			}
		}
	}
}

func TestTranslatedEffort_ForcedToolChoiceHasNoThinking(t *testing.T) {
	t.Parallel()
	got := convert.OpenAIParamsToAnthropicParams(context.Background(), openai.ChatCompletionNewParams{
		Model: "claude-opus-4-7", ReasoningEffort: "high",
		Messages:   []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")},
		Tools:      []openai.ChatCompletionToolUnionParam{openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{Name: "f"})},
		ToolChoice: openai.ChatCompletionToolChoiceOptionUnionParam{OfAuto: openai.String("required")},
	})
	if got.OutputConfig.Effort != "high" || got.Thinking.OfAdaptive != nil {
		t.Errorf("effort %q thinking %+v", got.OutputConfig.Effort, got.Thinking)
	}
}

// The catalog's answer, which the gateway puts in the context, wins over the
// model's name.
func TestTranslatedEffortToChatCompletions(t *testing.T) {
	t.Parallel()
	highOnly := inferencegw.ContextWithReasoning(context.Background(), "thinker", inferencegw.Reasoning{Efforts: []inferencegw.Effort{"high"}})
	cases := []struct {
		ctx   context.Context
		model string
		sent  []string
	}{
		{context.Background(), "gpt-5", []string{"", "low", "low", "medium", "high", "high", "high"}},
		{highOnly, "thinker", []string{"", "high", "high", "high", "high", "high", "high"}},
		{context.Background(), "gpt-4o", []string{"", "", "", "", "", "", ""}},
	}
	for _, c := range cases {
		for i, requested := range requestedEfforts {
			got, err := convert.ResponsesParamsToChatCompletionParams(c.ctx, responses.ResponseNewParams{
				Model: c.model, Reasoning: shared.ReasoningParam{Effort: shared.ReasoningEffort(requested)},
				Input: responses.ResponseNewParamsInputUnion{OfString: openai.String("hi")},
			})
			if err != nil {
				t.Fatal(err)
			}
			if string(got.ReasoningEffort) != c.sent[i] {
				t.Errorf("%s %s: reasoning_effort %q, want %q", c.model, requested, got.ReasoningEffort, c.sent[i])
			}
		}
	}
}

var thinkingReply = []string{
	`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-4-7","content":[],"usage":{"input_tokens":3,"output_tokens":1}}}`,
	`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"secret"}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig"}}`,
	`{"type":"content_block_stop","index":0}`,
	`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
	`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Hello"}}`,
	`{"type":"content_block_stop","index":1}`,
	`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"t1","name":"f","input":{}}}`,
	`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{}"}}`,
	`{"type":"content_block_stop","index":2}`,
	`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":9}}`,
	`{"type":"message_stop"}`,
}

func TestThinkingBlocksStayOutOfTranslatedReplies(t *testing.T) {
	t.Parallel()
	var msg anthropic.Message
	chatState := convert.NewAnthropicStreamState()
	respState := convert.NewAnthropicResponsesStreamState(nil)
	var streamed []any
	for _, raw := range thinkingReply {
		var ev anthropic.MessageStreamEventUnion
		if err := json.Unmarshal([]byte(raw), &ev); err != nil {
			t.Fatal(err)
		}
		if err := msg.Accumulate(ev); err != nil {
			t.Fatalf("accumulate %s: %v", raw, err)
		}
		if chunk, ok := convert.AnthropicEventToOpenAIChunk(ev, chatState); ok {
			streamed = append(streamed, chunk.Choices)
		}
		for _, out := range convert.AnthropicEventToResponsesEvents(ev, respState) {
			streamed = append(streamed, out.Type, out.Text, out.Arguments, out.OutputIndex)
		}
	}
	chat := convert.AnthropicMessageToOpenAI(&msg, 0).Choices[0]
	if chat.Message.Content != "Hello" || len(chat.Message.ToolCalls) != 1 || chat.FinishReason != "tool_calls" {
		t.Errorf("chat reply = %+v", chat)
	}
	resp := convert.AnthropicMessageToResponsesResponse(&msg, nil)
	if len(resp.Output) != 2 || resp.Output[0].Type != "message" || resp.Output[1].Type != "function_call" {
		t.Errorf("responses output = %+v", resp.Output)
	}
	b, err := json.Marshal(streamed)
	if err != nil {
		t.Fatal(err)
	}
	for _, leaked := range []string{"secret", `"sig"`} {
		if strings.Contains(string(b), leaked) {
			t.Errorf("stream carries %s: %s", leaked, b)
		}
	}
	if !strings.Contains(string(b), "Hello") {
		t.Errorf("stream lost the text: %s", b)
	}
}
