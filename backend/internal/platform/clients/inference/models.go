package inference

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
)

// ErrModelsForbidden is a caller who may not list models.
var ErrModelsForbidden = errors.New("not permitted to list models")

// DecisionModel is a model that can answer System One questions.
type DecisionModel struct {
	// ID is family/name.
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}

// The capabilities a router model can have.
const (
	CapabilityDecision = "decision"
	CapabilityChat     = "chat"
)

// DecisionModels lists the decision models the bearer may use. The gateway applies the caller's policy.
func (c *Client) DecisionModels(ctx context.Context, bearer string) ([]DecisionModel, error) {
	return c.ModelsByCapability(ctx, bearer, CapabilityDecision)
}

// ModelsByCapability lists the models with a capability that the bearer may use.
func (c *Client) ModelsByCapability(ctx context.Context, bearer, capability string) ([]DecisionModel, error) {
	return listModels[DecisionModel](ctx, c, bearer, capability)
}

// ModelFacts are what the gateway's catalog says about a chat model. A zero field is not known.
type ModelFacts struct {
	// ID is family/name.
	ID string `json:"id"`
	// ContextWindow and MaxOutputTokens are in tokens.
	ContextWindow    int64    `json:"context_window"`
	MaxOutputTokens  int64    `json:"max_output_tokens"`
	InputModalities  []string `json:"input_modalities"`
	Dialects         []string `json:"dialects"`
	ReasoningEfforts []string `json:"reasoning_efforts"`
	// WantsReasoning is set for a model whose provider refuses a tool result
	// without the reasoning that came with the call.
	WantsReasoning bool `json:"wants_reasoning"`
}

// ModelFacts returns what the catalog says about the chat model id, and
// ErrModelNotFound when it does not list it. The gateway shows every model to
// keelgate-agents' own token.
func (c *Client) ModelFacts(ctx context.Context, bearer, id string) (ModelFacts, error) {
	models, err := listModels[ModelFacts](ctx, c, bearer, CapabilityChat)
	if err != nil {
		return ModelFacts{}, err
	}
	for _, m := range models {
		if m.ID == id {
			return m, nil
		}
	}
	return ModelFacts{}, fmt.Errorf("%w: %q", ErrModelNotFound, id)
}

// listModels lists the models with a capability that the bearer may use, each decoded as a T.
func listModels[T any](ctx context.Context, c *Client, bearer, capability string) ([]T, error) {
	header := http.Header{}
	header.Set("Authorization", "Bearer "+bearer)
	_, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodGet, BaseURL: c.baseURL, Path: "/v1/models", Query: url.Values{"capability": {capability}}, Header: header,
	})
	defer span.End()
	if errors.Is(err, httpclient.ErrBuildRequest) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUpstreamUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		var out struct {
			Data []T `json:"data"`
		}
		if err := c.DecodeJSON(span, resp, &out); err != nil {
			return nil, fmt.Errorf("decode models response: %w", err)
		}
		return out.Data, nil
	case http.StatusForbidden:
		return nil, c.HandleErrorResponse(span, resp, ErrModelsForbidden)
	default:
		return nil, c.HandleErrorResponse(span, resp, ErrUpstreamUnavailable)
	}
}
