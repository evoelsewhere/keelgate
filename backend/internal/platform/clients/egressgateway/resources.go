package egressgateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
)

// ErrResourcesRefused is returned when the gateway does not list a connection's resources for this caller: the
// caller holds no read scope of the connection, or the connection has no resources to list.
var ErrResourcesRefused = errors.New("the egress gateway lists no resources of this connection for the caller")

// ListConnectionResources returns the upstream's resources of a connection, such as its repository names. It calls
// with callerToken, so the gateway checks the caller and not the component.
func (c *Client) ListConnectionResources(ctx context.Context, callerToken, connection string) ([]string, error) {
	_, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodGet, BaseURL: c.baseURL, Path: "/connections/{name}/resources", Params: []string{connection},
		Header: http.Header{"Authorization": {"Bearer " + callerToken}},
	})
	defer span.End()
	if err != nil {
		return nil, fmt.Errorf("%w: list connection resources: %w", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		var out struct {
			Resources []string `json:"resources"`
		}
		if err := c.DecodeJSON(span, resp, &out); err != nil {
			return nil, err
		}
		return out.Resources, nil
	case http.StatusForbidden, http.StatusNotFound:
		return nil, c.HandleErrorResponse(span, resp, ErrResourcesRefused)
	default:
		return nil, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
}
