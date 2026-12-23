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
			Data []DecisionModel `json:"data"`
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
