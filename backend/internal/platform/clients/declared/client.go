// Package declared is the config command's client for the declared-item
// endpoints every owning service serves through platform/declarative. The
// config command holds one Client per service base URL.
//
// See docs/adr/2026-10-24-declarative-resources.md.
package declared

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const (
	tracerName    = "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/declared"
	clientTimeout = 30 * time.Second
)

// ErrUnexpectedStatus is returned when a service answers with a status the
// endpoint does not define.
var ErrUnexpectedStatus = errors.New("unexpected status from declared-item endpoint")

// TokenSource returns the bearer token each call carries.
type TokenSource func(context.Context) (string, error)

// Client calls one service's declared-item endpoints.
type Client struct {
	*httpclient.Base
	baseURL string
	token   TokenSource
}

// NewClient returns a Client for the service at baseURL, including the
// service's base path, e.g. "http://triggers:8097/api/v1".
func NewClient(baseURL string, token TokenSource, logger logging.Logger) *Client {
	return &Client{Base: httpclient.New(tracerName, logger, clientTimeout), baseURL: baseURL, token: token}
}

// Apply asks the service to apply item as a resource of kind.
func (c *Client) Apply(ctx context.Context, kind string, item declarative.Item) (declarative.Result, error) {
	body, err := c.EncodeJSON(item)
	if err != nil {
		return declarative.Result{}, fmt.Errorf("encode declared item: %w", err)
	}
	var res declarative.Result
	err = c.call(ctx, http.MethodPost, "/internal/declared/{kind}", []string{kind}, body, http.StatusOK, &res)
	return res, err
}

// Delete asks the service to delete the declared item name in tenantID.
func (c *Client) Delete(ctx context.Context, kind, tenantID, name string) error {
	return c.call(ctx, http.MethodDelete, "/internal/declared/{kind}/{tenantID}/{name}", []string{kind, tenantID, name}, nil, http.StatusNoContent, nil)
}

// List returns the declared items of kind the service holds for tenantID.
func (c *Client) List(ctx context.Context, kind, tenantID string) ([]declarative.Declared, error) {
	var out struct {
		Items []declarative.Declared `json:"items"`
	}
	err := c.call(ctx, http.MethodGet, "/internal/declared/{kind}/{tenantID}", []string{kind, tenantID}, nil, http.StatusOK, &out)
	return out.Items, err
}

// ConsoleResources returns the resources created in the console, which
// keelgate-agents holds. version is the one of the last answer, or "": the
// answer is Unchanged, without resources, while it is current.
func (c *Client) ConsoleResources(ctx context.Context, version string) (declarative.ConsoleResources, error) {
	var out declarative.ConsoleResources
	var query url.Values
	if version != "" {
		query = url.Values{"version": {version}}
	}
	err := c.send(ctx, httpclient.Request{Method: http.MethodGet, Path: "/internal/console-resources", Query: query}, http.StatusOK, &out)
	return out, err
}

// call sends one request to the path template filled with params and decodes
// a want-status response into dest.
func (c *Client) call(ctx context.Context, method, path string, params []string, body io.Reader, want int, dest any) error {
	return c.send(ctx, httpclient.Request{Method: method, Path: path, Params: params, Body: body}, want, dest)
}

// send sends r to the service with the platform token.
func (c *Client) send(ctx context.Context, r httpclient.Request, want int, dest any) error {
	tok, err := c.token(ctx)
	if err != nil {
		return fmt.Errorf("get platform token: %w", err)
	}
	header := http.Header{"Authorization": {"Bearer " + tok}}
	if r.Body != nil {
		header.Set("Content-Type", "application/json")
	}
	r.BaseURL, r.Header = c.baseURL, header

	_, span, resp, err := c.Do(ctx, r)
	defer span.End()
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != want {
		return c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
	if dest == nil {
		return nil
	}
	return c.DecodeJSON(span, resp, dest)
}
