package inferencegw

import (
	"cmp"
	"context"
	"strings"

	"github.com/openai/openai-go/v3/packages/respjson"
	"github.com/openai/openai-go/v3/responses"
)

// Some providers of Chat Completions refuse a request after a tool call without
// the reasoning_content that came with the call. The Responses API has no field
// for it, but its clients give a reasoning item back as they got it. The bridge
// writes the text into the item's encrypted_content behind this mark.
const bridgedReasoningMark = "chat-reasoning:"

// BridgedReasoning is the encrypted_content of a reasoning item for text.
func BridgedReasoning(text string) string { return bridgedReasoningMark + text }

// ChatReasoning is the reasoning text of a chat message or delta, from the
// fields the SDK does not know.
func ChatReasoning(extra map[string]respjson.Field) string {
	return cmp.Or(chatReasoning(extra))
}

type bridgedReasoningKey struct{}

// takeBridgedReasoning moves the reasoning items of the bridge out of params
// and into the context: a provider with a Responses API of its own refuses them.
func takeBridgedReasoning(ctx context.Context, params responses.ResponseNewParams) (context.Context, responses.ResponseNewParams) {
	kept := make(responses.ResponseInputParam, 0, len(params.Input.OfInputItemList))
	byItem := map[int]string{}
	for _, item := range params.Input.OfInputItemList {
		if item.OfReasoning != nil {
			if text, ok := strings.CutPrefix(item.OfReasoning.EncryptedContent.Value, bridgedReasoningMark); ok {
				byItem[len(kept)] = text
				continue
			}
		}
		kept = append(kept, item)
	}
	if len(byItem) == 0 {
		return ctx, params
	}
	params.Input.OfInputItemList = kept
	return context.WithValue(ctx, bridgedReasoningKey{}, byItem), params
}

// BridgedReasoningFromContext is the reasoning a Responses request gave back, by
// the index of the input item it came before.
func BridgedReasoningFromContext(ctx context.Context) map[int]string {
	byItem, _ := ctx.Value(bridgedReasoningKey{}).(map[int]string)
	return byItem
}

// WithoutBridgedReasoning is ctx for an endpoint that does not take reasoning
// back: others refuse a request that has it.
func WithoutBridgedReasoning(ctx context.Context) context.Context {
	return context.WithValue(ctx, bridgedReasoningKey{}, nil)
}
