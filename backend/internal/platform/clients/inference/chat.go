package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
)

// chatTimeout bounds one chat completion. A caller's context may end it sooner.
const chatTimeout = 60 * time.Second

// maxChatResponse bounds the answer read from a chat completion.
const maxChatResponse = 1 << 20

// ChatMessage is one message of a chat completion.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatRequest is a chat completion with no tools and no history. Schema,
// ReasoningEffort and MaxTokens are left out when zero, for a model that takes none.
type ChatRequest struct {
	Model    string
	Messages []ChatMessage
	// SchemaName and Schema ask for a JSON answer of that shape.
	SchemaName      string
	Schema          any
	ReasoningEffort string
	MaxTokens       int
}

// MarshalJSON writes the request in the OpenAI chat completions shape.
func (r ChatRequest) MarshalJSON() ([]byte, error) {
	type jsonSchema struct {
		Name   string `json:"name"`
		Strict bool   `json:"strict"`
		Schema any    `json:"schema"`
	}
	type responseFormat struct {
		Type       string     `json:"type"`
		JSONSchema jsonSchema `json:"json_schema"`
	}
	var format *responseFormat
	if r.Schema != nil {
		format = &responseFormat{Type: "json_schema", JSONSchema: jsonSchema{Name: r.SchemaName, Strict: true, Schema: r.Schema}}
	}
	return json.Marshal(struct {
		Model           string          `json:"model"`
		Messages        []ChatMessage   `json:"messages"`
		ResponseFormat  *responseFormat `json:"response_format,omitempty"`
		ReasoningEffort string          `json:"reasoning_effort,omitempty"`
		MaxTokens       int             `json:"max_completion_tokens,omitempty"`
	}{r.Model, r.Messages, format, r.ReasoningEffort, r.MaxTokens})
}

// ChatResponse is the answer to one chat completion and what it used. UsageID and
// CostUSD come from the gateway's response headers, as those of a SystemOneResponse do.
type ChatResponse struct {
	// Content is the text of the first choice.
	Content string
	// FinishReason is why the answer ended; see FinishReasonLength.
	FinishReason string
	// Model is the model that answered, as its provider names it.
	Model   string
	Usage   Usage
	UsageID string
	CostUSD *float64
}

// FinishReasonLength is the finish reason of an answer cut at a token limit.
const FinishReasonLength = "length"

// WithChatTimeout returns a client whose chat completions are bounded by timeout.
func (c *Client) WithChatTimeout(timeout time.Duration) *Client {
	out := *c
	out.chat = httpclient.New(tracerName, c.Logger(), timeout)
	return &out
}

// Chat is ChatCompletion for a caller that needs only the text.
func (c *Client) Chat(ctx context.Context, bearer string, req ChatRequest) (string, error) {
	out, err := c.ChatCompletion(ctx, bearer, req)
	return out.Content, err
}

// ChatCompletion asks for one chat completion with the bearer's scopes and budget.
// An answer without a choice has no content. Errors are those of SystemOne.
func (c *Client) ChatCompletion(ctx context.Context, bearer string, req ChatRequest) (ChatResponse, error) {
	body, err := c.chat.EncodeJSON(req)
	if err != nil {
		return ChatResponse{}, fmt.Errorf("encode chat request: %w", err)
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	header.Set("Authorization", "Bearer "+bearer)
	_, span, resp, err := c.chat.Do(ctx, httpclient.Request{
		Method: http.MethodPost, BaseURL: c.baseURL, Path: "/v1/chat/completions", Header: header, Body: body,
	})
	defer span.End()
	if errors.Is(err, httpclient.ErrBuildRequest) {
		return ChatResponse{}, err
	}
	if err != nil {
		return ChatResponse{}, fmt.Errorf("%w: %w", ErrUpstreamUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch code := resp.StatusCode; {
	case code == http.StatusOK:
		var out struct {
			Model   string `json:"model"`
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage struct {
				PromptTokens     int64 `json:"prompt_tokens"`
				CompletionTokens int64 `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxChatResponse)).Decode(&out); err != nil {
			return ChatResponse{}, fmt.Errorf("%w: decode chat response: %w", ErrUnexpectedStatus, err)
		}
		answer := ChatResponse{Model: out.Model, Usage: Usage{InputTokens: out.Usage.PromptTokens, OutputTokens: out.Usage.CompletionTokens}}
		answer.UsageID, answer.CostUSD = c.usageHeaders(ctx, resp)
		if len(out.Choices) > 0 {
			answer.Content, answer.FinishReason = out.Choices[0].Message.Content, out.Choices[0].FinishReason
		}
		return answer, nil
	case code == http.StatusBadRequest || code == http.StatusUnprocessableEntity:
		return ChatResponse{}, c.chat.HandleErrorResponse(span, resp, ErrInvalidRequest)
	case code == http.StatusNotFound:
		return ChatResponse{}, c.chat.HandleErrorResponse(span, resp, ErrModelNotFound)
	case code == http.StatusForbidden:
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxBudgetErrorBody))
		resp.Body = io.NopCloser(bytes.NewReader(raw))
		if errorCode(raw) == codeBudgetExceeded {
			return ChatResponse{}, c.chat.HandleErrorResponse(span, resp, ErrBudgetExceeded)
		}
		return ChatResponse{}, c.chat.HandleErrorResponse(span, resp, ErrForbidden)
	case code == http.StatusUnauthorized:
		return ChatResponse{}, c.chat.HandleErrorResponse(span, resp, ErrForbidden)
	case code == http.StatusTooManyRequests:
		return ChatResponse{}, c.chat.HandleErrorResponse(span, resp, ErrRateLimited)
	case code >= http.StatusInternalServerError:
		return ChatResponse{}, c.chat.HandleErrorResponse(span, resp, ErrUpstreamUnavailable)
	default:
		return ChatResponse{}, c.chat.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
}
