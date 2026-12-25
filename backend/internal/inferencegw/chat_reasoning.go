package inferencegw

import (
	"bytes"
	"context"
	"encoding/json"
)

type assistantReasoningKey struct{}

// assistantReasoning reads the reasoning_content of the assistant messages of a
// chat request, by the index of the message. The SDK's type drops the field.
func assistantReasoning(body []byte) map[int]string {
	if !bytes.Contains(body, []byte(`"reasoning_content"`)) {
		return nil
	}
	var req struct {
		Messages []struct {
			Role             string  `json:"role"`
			ReasoningContent *string `json:"reasoning_content"`
		} `json:"messages"`
	}
	if json.Unmarshal(body, &req) != nil {
		return nil
	}
	out := map[int]string{}
	for i, m := range req.Messages {
		if m.Role == "assistant" && m.ReasoningContent != nil {
			out[i] = *m.ReasoningContent
		}
	}
	return out
}

func contextWithAssistantReasoning(ctx context.Context, byMessage map[int]string) context.Context {
	if len(byMessage) == 0 {
		return ctx
	}
	return context.WithValue(ctx, assistantReasoningKey{}, byMessage)
}

// AssistantReasoningFromContext is the reasoning a chat request gave back, by
// the index of its message. A connector sends it only to an endpoint that takes
// it: others refuse a request that has it.
func AssistantReasoningFromContext(ctx context.Context) map[int]string {
	byMessage, _ := ctx.Value(assistantReasoningKey{}).(map[int]string)
	return byMessage
}
