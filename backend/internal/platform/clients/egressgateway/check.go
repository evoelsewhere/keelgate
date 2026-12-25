package egressgateway

import (
	"context"
	"fmt"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
)

// CheckConnection has the gateway use the tenant's connection once and returns what the upstream answered. An error
// is a fault of the platform and says nothing about the connection.
func (c *Client) CheckConnection(ctx context.Context, tenantID, connection string) (connections.CheckResult, error) {
	self, err := c.token(ctx)
	if err != nil {
		return connections.CheckResult{}, fmt.Errorf("%w: get platform token: %w", ErrUnavailable, err)
	}
	body, err := c.EncodeJSON(map[string]string{"tenant_id": tenantID})
	if err != nil {
		return connections.CheckResult{}, fmt.Errorf("encode check request: %w", err)
	}
	_, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodPost, BaseURL: c.baseURL, Path: "/internal/connections/{name}/check", Params: []string{connection},
		Header: http.Header{"Authorization": {"Bearer " + self}, "Content-Type": {"application/json"}}, Body: body,
	})
	defer span.End()
	if err != nil {
		return connections.CheckResult{}, fmt.Errorf("%w: check connection: %w", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return connections.CheckResult{}, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
	var out connections.CheckResult
	if err := c.DecodeJSON(span, resp, &out); err != nil {
		return connections.CheckResult{}, err
	}
	return out, nil
}
