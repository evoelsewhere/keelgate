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

// Chat asks for one chat completion with the bearer's scopes and budget, and
// returns the text of its first choice. Errors are those of SystemOne.
func (c *Client) Chat(ctx context.Context, bearer string, req ChatRequest) (string, error) {
	body, err := c.chat.EncodeJSON(req)
	if err != nil {
		return "", fmt.Errorf("encode chat request: %w", err)
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	header.Set("Authorization", "Bearer "+bearer)
	_, span, resp, err := c.chat.Do(ctx, httpclient.Request{
		Method: http.MethodPost, BaseURL: c.baseURL, Path: "/v1/chat/completions", Header: header, Body: body,
	})
	defer span.End()
	if errors.Is(err, httpclient.ErrBuildRequest) {
		return "", err
	}
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUpstreamUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch code := resp.StatusCode; {
	case code == http.StatusOK:
		var out struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxChatResponse)).Decode(&out); err != nil {
			return "", fmt.Errorf("%w: decode chat response: %w", ErrUnexpectedStatus, err)
		}
		if len(out.Choices) == 0 {
			return "", nil
		}
		return out.Choices[0].Message.Content, nil
	case code == http.StatusBadRequest || code == http.StatusUnprocessableEntity:
		return "", c.chat.HandleErrorResponse(span, resp, ErrInvalidRequest)
	case code == http.StatusNotFound:
		return "", c.chat.HandleErrorResponse(span, resp, ErrModelNotFound)
	case code == http.StatusForbidden:
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxBudgetErrorBody))
		resp.Body = io.NopCloser(bytes.NewReader(raw))
		if errorCode(raw) == codeBudgetExceeded {
			return "", c.chat.HandleErrorResponse(span, resp, ErrBudgetExceeded)
		}
		return "", c.chat.HandleErrorResponse(span, resp, ErrForbidden)
	case code == http.StatusUnauthorized:
		return "", c.chat.HandleErrorResponse(span, resp, ErrForbidden)
	case code == http.StatusTooManyRequests:
		return "", c.chat.HandleErrorResponse(span, resp, ErrRateLimited)
	case code >= http.StatusInternalServerError:
		return "", c.chat.HandleErrorResponse(span, resp, ErrUpstreamUnavailable)
	default:
		return "", c.chat.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
}
