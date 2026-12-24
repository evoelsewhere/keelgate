package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// ErrOAuthRefused is returned by ExchangeOAuthCode when GitHub answers the
// exchange with an error, such as a code that expired or was already used.
var ErrOAuthRefused = errors.New("github refused the oauth code")

// NewSignInClient constructs the client identity links accounts with, for the
// endpoints an Integration declares. Every connection's address is checked. The client holds no connection, so one is
// built per call.
func NewSignInClient(logger logging.Logger) *Client {
	return &Client{Base: httpclient.NewForDeclaredEndpoint(tracerName, logger, clientTimeout), baseURL: DefaultBaseURL}
}

// maxSignInBody bounds an answer from a sign-in endpoint an Integration declares.
const maxSignInBody = 1 << 20

// User is the account behind a user access token.
type User struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

// oauthTokenResponse is GitHub's answer to a code exchange. A refusal arrives
// with status 200 and the error fields set.
type oauthTokenResponse struct {
	AccessToken string `json:"access_token"`
	Error       string `json:"error"`
}

// ExchangeOAuthCode redeems a web-flow sign-in code at tokenURL and returns
// the user access token. The endpoints differ per GitHub host, so the call
// takes its URL and does not use the client's base URL.
func (c *Client) ExchangeOAuthCode(ctx context.Context, tokenURL, clientID, clientSecret, code, redirectURI string) (string, error) {
	base, path, err := splitURL(tokenURL)
	if err != nil {
		return "", err
	}
	form := url.Values{"client_id": {clientID}, "client_secret": {clientSecret}, "code": {code}, "redirect_uri": {redirectURI}}
	header := http.Header{}
	header.Set("Accept", "application/json")
	header.Set("Content-Type", "application/x-www-form-urlencoded")

	_, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodPost, BaseURL: base, Path: path, Header: header, Body: strings.NewReader(form.Encode()),
	})
	defer span.End()
	if err != nil {
		return "", transportError(ctx, fmt.Errorf("oauth code exchange call: %w", err))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		// The body is left unread: an endpoint that echoes the form would put
		// the client secret in the span and the log.
		return "", statusError(resp, fmt.Errorf("%w: status %d", c.RecordError(span, ErrUnexpectedStatus), resp.StatusCode))
	}
	resp.Body = http.MaxBytesReader(nil, resp.Body, maxSignInBody)
	var tok oauthTokenResponse
	if err = c.DecodeJSON(span, resp, &tok); err != nil {
		return "", err
	}
	if tok.Error != "" {
		return "", fmt.Errorf("%w: %s", c.RecordError(span, ErrOAuthRefused), httpclient.ProviderErrorCode(tok.Error))
	}
	if tok.AccessToken == "" {
		return "", c.RecordError(span, ErrMissingToken)
	}
	return tok.AccessToken, nil
}

// GetAuthenticatedUser reads the account behind a user access token from the
// API at apiURL.
func (c *Client) GetAuthenticatedUser(ctx context.Context, apiURL, accessToken string) (User, error) {
	header := http.Header{}
	header.Set("Authorization", "Bearer "+accessToken)
	header.Set("Accept", acceptHeader)

	_, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodGet, BaseURL: strings.TrimRight(apiURL, "/"), Path: "/user", Header: header,
	})
	defer span.End()
	if err != nil {
		return User{}, transportError(ctx, fmt.Errorf("get user call: %w", err))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		// The body is left unread: an endpoint that echoes the request would
		// put the access token in the span and the log.
		return User{}, statusError(resp, fmt.Errorf("%w: status %d", c.RecordError(span, ErrUnexpectedStatus), resp.StatusCode))
	}
	resp.Body = http.MaxBytesReader(nil, resp.Body, maxSignInBody)
	var user User
	if err = c.DecodeJSON(span, resp, &user); err != nil {
		return User{}, err
	}
	return user, nil
}

// GetTokenUser is GetAuthenticatedUser on the client's own API address.
func (c *Client) GetTokenUser(ctx context.Context, token string) (User, error) {
	return c.GetAuthenticatedUser(ctx, c.baseURL, token)
}

// splitURL splits an absolute URL into the base and path that Do takes.
func splitURL(raw string) (base, path string, err error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", "", fmt.Errorf("%w: %q is not an absolute URL", httpclient.ErrBuildRequest, raw)
	}
	return u.Scheme + "://" + u.Host, u.Path, nil
}
