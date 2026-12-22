package policy

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
)

// TenantBundle is a tenant's compiled policy bundle as the policy service serves it.
type TenantBundle struct {
	// Data is the bundle archive, application/vnd.openpolicyagent.bundle.
	Data []byte
	// ETag is the revision to send back as If-None-Match.
	ETag string
}

// maxBundleBytes bounds a bundle read. A tenant's grants and routes compile to well under it.
const maxBundleBytes = 256 << 20

// FetchTenantBundle downloads a tenant's bundle with the component's own
// token (GET /api/v1/policy/bundles/{tenant}). etag, when set, is sent as
// If-None-Match: a bundle that has not changed returns (nil, nil). A tenant
// with no bundle is ErrBundleNotFound.
func (c *Client) FetchTenantBundle(ctx context.Context, tenantID, etag string) (*TenantBundle, error) {
	tok, err := c.bearerToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("get bearer token for the bundle download: %w", err)
	}
	header := httpclient.BearerHeader(tok)
	if etag != "" {
		header.Set("If-None-Match", etag)
	}

	_, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodGet, BaseURL: c.serviceURL, Path: "/api/v1/policy/bundles/{tenant_id}", Params: []string{tenantID}, Header: header,
	})
	defer span.End()
	if err != nil {
		return nil, fmt.Errorf("fetch bundle for tenant %s: %w", tenantID, err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBundleBytes))
		if readErr != nil {
			return nil, fmt.Errorf("read bundle for tenant %s: %w", tenantID, readErr)
		}
		return &TenantBundle{Data: data, ETag: resp.Header.Get("ETag")}, nil
	case http.StatusNotModified:
		return nil, nil
	case http.StatusNotFound:
		return nil, c.HandleErrorResponse(span, resp, ErrBundleNotFound)
	default:
		return nil, c.HandleErrorResponse(span, resp, ErrBundleUnexpectedStatus)
	}
}
