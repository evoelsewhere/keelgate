// Package servicehealth asks the platform's own services whether they are ready to work. GET /health needs no token and
// says nothing but that.
package servicehealth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const tracerName = "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/servicehealth"

// maxBody is as much of an answer as is read, so that the connection can be used again.
const maxBody = 4 << 10

var (
	// ErrNoAnswer is a service that did not answer in time. Whether it runs is not known.
	ErrNoAnswer = errors.New("the service did not answer")
	// ErrNotReady is a service that answered that it is not ready.
	ErrNotReady = errors.New("the service is not ready")
)

// Client asks one service after the other for its health.
type Client struct {
	*httpclient.Base
}

// NewClient returns a client that waits no longer than timeout for an answer.
func NewClient(timeout time.Duration, logger logging.Logger) *Client {
	return &Client{Base: httpclient.New(tracerName, logger, timeout)}
}

// Check asks the service at baseURL for GET /health. It returns nil for a service that is ready, else ErrNotReady or
// ErrNoAnswer.
func (c *Client) Check(ctx context.Context, baseURL string) error {
	_, span, resp, err := c.Do(ctx, httpclient.Request{Method: http.MethodGet, BaseURL: baseURL, Path: "/health"})
	defer span.End()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoAnswer, err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.CopyN(io.Discard, resp.Body, maxBody)
	if resp.StatusCode != http.StatusOK {
		return c.RecordError(span, ErrNotReady)
	}
	return nil
}
