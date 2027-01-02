// Package jwks reads the public keys that an issuer of signed tokens publishes
// as a JSON Web Key Set.
package jwks

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const (
	tracerName    = "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/jwks"
	clientTimeout = 5 * time.Second
	maxSetBytes   = 1 << 20
)

var (
	errStatus = errors.New("the key address did not answer with its keys")
	errNoKeys = errors.New("the key set holds no RSA signing key")
)

// Client reads key sets.
type Client struct {
	*httpclient.Base
}

// NewClient returns a client that reads key sets over HTTPS and follows no redirect.
func NewClient(logger logging.Logger) *Client {
	return NewClientWithTransport(logger, http.DefaultTransport)
}

// NewClientWithTransport is NewClient over another transport.
func NewClientWithTransport(logger logging.Logger, transport http.RoundTripper) *Client {
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{Base: httpclient.NewWithTransport(tracerName, logger, clientTimeout, httpclient.HTTPSOnly(transport), noRedirect)}
}

// Keys returns the RSA signing keys of the set at address, by their key id. A
// set without one is an error, so that a broken answer never empties a cache.
func (c *Client) Keys(ctx context.Context, address string) (map[string]*rsa.PublicKey, error) {
	_, span, resp, err := c.Do(ctx, httpclient.Request{Method: http.MethodGet, BaseURL: address})
	defer span.End()
	if err != nil {
		return nil, fmt.Errorf("read keys: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, c.HandleErrorResponse(span, resp, errStatus)
	}
	var set struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxSetBytes)).Decode(&set); err != nil {
		return nil, fmt.Errorf("%w: %w", c.RecordError(span, httpclient.ErrDecodeBody), err)
	}
	keys := make(map[string]*rsa.PublicKey, len(set.Keys))
	for _, raw := range set.Keys {
		// Key by key: one of a kind that is not known here must not lose the others.
		var key jose.JSONWebKey
		if key.UnmarshalJSON(raw) != nil || key.KeyID == "" || key.Use == "enc" {
			continue
		}
		if public, ok := key.Key.(*rsa.PublicKey); ok {
			keys[key.KeyID] = public
		}
	}
	if len(keys) == 0 {
		return nil, c.RecordError(span, errNoKeys)
	}
	return keys, nil
}
