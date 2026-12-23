package identity

import (
	"context"
	"fmt"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

// PlatformSettings returns the settings saved in the console, as config-sync (bearer) hands them to the services.
func (c *Client) PlatformSettings(ctx context.Context, bearer string) (platformsettings.Values, error) {
	var out platformsettings.Values
	ctx, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodGet, BaseURL: c.baseURL, Path: "/api/v1/identity/internal/platform-settings",
		Header: httpclient.BearerHeader(bearer),
	})
	defer span.End()
	if err != nil {
		return out, fmt.Errorf("platform settings call: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusOK {
		return out, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
	err = c.DecodeJSON(span, resp, &out)
	return out, err
}
