package gemini

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
)

type generateResponse struct {
	ResponseID string `json:"responseId"`
	Candidates []struct {
		Content      content `json:"content"`
		FinishReason string  `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata *struct {
		PromptTokenCount        int64 `json:"promptTokenCount"`
		ToolUsePromptTokenCount int64 `json:"toolUsePromptTokenCount"`
		CandidatesTokenCount    int64 `json:"candidatesTokenCount"`
		ThoughtsTokenCount      int64 `json:"thoughtsTokenCount"`
		CachedContentTokenCount int64 `json:"cachedContentTokenCount"`
	} `json:"usageMetadata"`
	Error *apiError `json:"error"`
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Status  string `json:"status"`
}

type chatResponse struct {
	ID      string       `json:"id"`
	Object  string       `json:"object"`
	Created int64        `json:"created"`
	Model   string       `json:"model"`
	Choices []chatChoice `json:"choices"`
	Usage   *chatUsage   `json:"usage,omitempty"`
}

type chatChoice struct {
	Index        int         `json:"index"`
	Message      *chatAnswer `json:"message,omitempty"`
	Delta        *chatAnswer `json:"delta,omitempty"`
	FinishReason *string     `json:"finish_reason"`
}

type chatAnswer struct {
	Role             string         `json:"role,omitempty"`
	Content          string         `json:"content"`
	ReasoningContent string         `json:"reasoning_content,omitempty"`
	ToolCalls        []chatToolCall `json:"tool_calls,omitempty"`
}

type chatUsage struct {
	PromptTokens        int64 `json:"prompt_tokens"`
	CompletionTokens    int64 `json:"completion_tokens"`
	TotalTokens         int64 `json:"total_tokens"`
	PromptTokensDetails struct {
		CachedTokens int64 `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails struct {
		ReasoningTokens int64 `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

// answer turns the responses of one request into Chat Completions. A stream has
// many, of which the calls are counted on and the last usage counts.
type answer struct {
	id      string
	model   string
	created int64
	calls   int
	finish  string
	usage   *chatUsage
}

func newAnswer(model string) *answer {
	return &answer{id: "chatcmpl-" + uuid.NewString(), model: model, created: time.Now().Unix()}
}

// read takes what one response adds.
func (a *answer) read(r *generateResponse) chatAnswer {
	var out chatAnswer
	if u := r.UsageMetadata; u != nil {
		a.usage = &chatUsage{
			PromptTokens: u.PromptTokenCount + u.ToolUsePromptTokenCount, CompletionTokens: u.CandidatesTokenCount + u.ThoughtsTokenCount,
		}
		a.usage.TotalTokens = a.usage.PromptTokens + a.usage.CompletionTokens
		a.usage.PromptTokensDetails.CachedTokens = u.CachedContentTokenCount
		a.usage.CompletionTokensDetails.ReasoningTokens = u.ThoughtsTokenCount
	}
	if len(r.Candidates) == 0 {
		if r.PromptFeedback.BlockReason != "" {
			a.finish = "content_filter"
		}
		return out
	}
	candidate := r.Candidates[0]
	for _, p := range candidate.Content.Parts {
		switch {
		case p.FunctionCall != nil:
			out.ToolCalls = append(out.ToolCalls, a.call(p))
		case p.Thought:
			out.ReasoningContent += p.Text
		default:
			out.Content += p.Text
		}
	}
	if candidate.FinishReason != "" {
		a.finish = finishReason(candidate.FinishReason)
	}
	return out
}

// call keeps the signature of a call in its id: a client gives back the id, and
// Gemini 3 refuses the call without its signature.
func (a *answer) call(p part) chatToolCall {
	id := p.FunctionCall.ID
	if id == "" {
		id = madeID + uuid.NewString()
	}
	if p.ThoughtSignature != "" {
		id += signatureMark + p.ThoughtSignature
	}
	args := p.FunctionCall.Args
	if args == nil {
		args = map[string]any{}
	}
	text, _ := json.Marshal(args)
	index := a.calls
	a.calls++
	return chatToolCall{Index: &index, ID: id, Type: "function", Function: chatFunctionCall{Name: p.FunctionCall.Name, Arguments: string(text)}}
}

func finishReason(reason string) string {
	switch reason {
	case "STOP":
		return "stop"
	case "MAX_TOKENS":
		return "length"
	case "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "IMAGE_SAFETY":
		return "content_filter"
	}
	return "stop"
}

func (a *answer) finishReason() *string {
	finish := a.finish
	if finish == "" || (finish == "stop" && a.calls > 0) {
		if finish = "stop"; a.calls > 0 {
			finish = "tool_calls"
		}
	}
	return &finish
}

func (a *answer) response(object string, choices []chatChoice, usage *chatUsage) chatResponse {
	return chatResponse{ID: a.id, Object: object, Created: a.created, Model: a.model, Choices: choices, Usage: usage}
}

// whole is the answer to a request that does not stream.
func (a *answer) whole(r *generateResponse) chatResponse {
	message := a.read(r)
	message.Role = "assistant"
	for i := range message.ToolCalls {
		message.ToolCalls[i].Index = nil
	}
	return a.response("chat.completion", []chatChoice{{Message: &message, FinishReason: a.finishReason()}}, a.usage)
}

// errorBody is an error in OpenAI's form, "" for a body that holds none. A
// stream answers its errors in a list.
func errorBody(raw []byte) string {
	var one generateResponse
	if json.Unmarshal(raw, &one) != nil || one.Error == nil {
		var many []generateResponse
		if json.Unmarshal(raw, &many) != nil || len(many) == 0 || many[0].Error == nil {
			return ""
		}
		one = many[0]
	}
	body, _ := json.Marshal(map[string]any{"error": map[string]any{
		"message": one.Error.Message, "type": strings.ToLower(one.Error.Status), "code": strings.ToLower(one.Error.Status),
	}})
	return string(body)
}
