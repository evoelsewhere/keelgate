// Package slack provides a typed HTTP client for the Slack Web API: the OAuth
// v2 code exchange and user reads account linking needs, and the messaging,
// reaction and listing calls of keelgate's Slack MCP server and integration feedback.
package slack

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const (
	tracerName    = "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/slack"
	clientTimeout = 10 * time.Second
	// maxBody bounds an answer from an endpoint an Integration declares.
	maxBody = 1 << 20
)

var (
	// ErrUnexpectedStatus is returned when Slack responds with a status other than 200.
	ErrUnexpectedStatus = errors.New("unexpected status from slack")
	// ErrRefused is returned when Slack answers a call with ok false.
	ErrRefused = errors.New("slack refused the call")
	// ErrUserNotFound is returned by UsersInfo for a user id Slack does not know.
	ErrUserNotFound = errors.New("slack user not found")
	// ErrRateLimited is returned, inside a RateLimitError, when Slack answers
	// 429 or ok false with ratelimited.
	ErrRateLimited = errors.New("slack rate limited the call")
	// ErrUnavailable is returned for a call that got no answer from Slack,
	// and with ErrUnexpectedStatus for a 5xx status.
	ErrUnavailable = errors.New("slack is unavailable")
)

// RefusedError is a call Slack answered with ok false. Code is Slack's error code.
type RefusedError struct {
	Code string
}

func (e *RefusedError) Error() string { return ErrRefused.Error() + ": " + e.Code }

func (e *RefusedError) Unwrap() error { return ErrRefused }

// RateLimitError is a call Slack rate limited. RetryAfter is Slack's
// Retry-After, or 0 when Slack sent none. Its text is written for an agent to read.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter <= 0 {
		return "Slack rate limited this call. Retry later."
	}
	return fmt.Sprintf("Slack rate limited this call. Retry after %d seconds.", int(e.RetryAfter.Seconds()))
}

func (e *RateLimitError) Unwrap() error { return ErrRateLimited }

// rateLimited reads Slack's Retry-After seconds from resp.
func rateLimited(resp *http.Response) *RateLimitError {
	seconds, _ := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After")))
	return &RateLimitError{RetryAfter: time.Duration(max(seconds, 0)) * time.Second}
}

// Client is a typed Slack Web API client. Every call takes its URL: the
// endpoints are declared per integration.
type Client struct {
	*httpclient.Base
}

// NewClient constructs a Slack client for the endpoints an Integration
// declares. Every connection's address is checked. The client holds no connection, so one is built per call.
func NewClient(logger logging.Logger) *Client {
	return &Client{Base: httpclient.NewForDeclaredEndpoint(tracerName, logger, clientTimeout)}
}

// NewWebClient constructs a Slack client for slack.com through the default
// transport. keelgate's Slack MCP server uses it.
func NewWebClient(logger logging.Logger) *Client {
	return &Client{Base: httpclient.New(tracerName, logger, clientTimeout)}
}

// NewGuardedClient constructs a client for the checks of the console's forms.
func NewGuardedClient(logger logging.Logger, guard *httpclient.EndpointGuard) *Client {
	return &Client{Base: httpclient.NewGuarded(tracerName, logger, clientTimeout, guard)}
}

// NewClientWith constructs a Slack client on base. Tests use it to reach a
// local server.
func NewClientWith(base *httpclient.Base) *Client {
	return &Client{Base: base}
}

// result is the envelope every Slack answer carries.
type result struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

// TokenIdentity is what auth.test says about a token.
type TokenIdentity struct {
	TeamID string `json:"team_id"`
	Team   string `json:"team"`
	// BotID is empty for a token that is not a bot's.
	BotID string `json:"bot_id"`
	// Scopes are the token's, from the answer's header.
	Scopes []string `json:"-"`
}

// AuthTest reads who a token belongs to (auth.test) and its scopes. status is
// 0 when Slack gave no answer.
func (c *Client) AuthTest(ctx context.Context, apiURL, token string) (id TokenIdentity, status int, err error) {
	_, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodPost, BaseURL: strings.TrimRight(apiURL, "/"), Path: "/auth.test", Header: httpclient.BearerHeader(token),
	})
	defer span.End()
	if err != nil {
		return id, 0, fmt.Errorf("%w: slack /auth.test call: %w", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return id, resp.StatusCode, fmt.Errorf("%w: status %d", c.RecordError(span, ErrUnexpectedStatus), resp.StatusCode)
	}
	resp.Body = http.MaxBytesReader(nil, resp.Body, maxBody)
	var out struct {
		result
		TokenIdentity
	}
	if err := c.DecodeJSON(span, resp, &out); err != nil {
		return id, resp.StatusCode, err
	}
	if !out.OK {
		c.RecordError(span, ErrRefused)
		return id, resp.StatusCode, &RefusedError{Code: httpclient.ProviderErrorCode(out.Error)}
	}
	for scope := range strings.SplitSeq(resp.Header.Get("X-Oauth-Scopes"), ",") {
		if scope = strings.TrimSpace(scope); scope != "" {
			out.Scopes = append(out.Scopes, scope)
		}
	}
	return out.TokenIdentity, resp.StatusCode, nil
}

// User is one workspace member as users.info and users.list report it.
type User struct {
	ID               string `json:"id"`
	TeamID           string `json:"team_id"`
	Name             string `json:"name"`
	RealName         string `json:"real_name"`
	Deleted          bool   `json:"deleted"`
	IsBot            bool   `json:"is_bot"`
	IsEmailConfirmed bool   `json:"is_email_confirmed"`
	Profile          struct {
		Email       string `json:"email"`
		DisplayName string `json:"display_name"`
		Title       string `json:"title"`
	} `json:"profile"`
}

// UserGrant is the user token oauth.v2.access returns, with the person and
// workspace it was granted for.
type UserGrant struct {
	AccessToken string
	UserID      string
	TeamID      string
}

// OAuthV2Access redeems an OAuth v2 code at tokenURL (oauth.v2.access) and
// returns the user token under authed_user.
func (c *Client) OAuthV2Access(ctx context.Context, tokenURL, clientID, clientSecret, code, redirectURI string) (UserGrant, error) {
	u, err := url.Parse(tokenURL)
	if err != nil || u.Host == "" {
		return UserGrant{}, fmt.Errorf("%w: %q is not an absolute URL", httpclient.ErrBuildRequest, tokenURL)
	}
	form := url.Values{"client_id": {clientID}, "client_secret": {clientSecret}, "code": {code}, "redirect_uri": {redirectURI}}
	var out struct {
		result
		AuthedUser struct {
			ID          string `json:"id"`
			AccessToken string `json:"access_token"`
		} `json:"authed_user"`
		Team struct {
			ID string `json:"id"`
		} `json:"team"`
	}
	if err := c.call(ctx, http.MethodPost, u.Scheme+"://"+u.Host, u.Path, "", form, &out, &out.result); err != nil {
		return UserGrant{}, err
	}
	return UserGrant{AccessToken: out.AuthedUser.AccessToken, UserID: out.AuthedUser.ID, TeamID: out.Team.ID}, nil
}

// UsersInfo reads one user (users.info) with a bot or user token.
func (c *Client) UsersInfo(ctx context.Context, apiURL, token, userID string) (User, error) {
	var out struct {
		result
		User User `json:"user"`
	}
	err := c.call(ctx, http.MethodGet, strings.TrimRight(apiURL, "/"), "/users.info", token, url.Values{"user": {userID}}, &out, &out.result)
	if err != nil && out.Error == "user_not_found" {
		return User{}, fmt.Errorf("%w: %w", ErrUserNotFound, err)
	}
	return out.User, err
}

// call sends one Web API request and decodes the answer into dest. A POST
// sends args as a form, and a GET sends them as the query. res is the envelope
// inside dest, and ok false becomes a RefusedError.
func (c *Client) call(ctx context.Context, method, baseURL, path, bearer string, args url.Values, dest any, res *result) error {
	req := httpclient.Request{Method: method, BaseURL: baseURL, Path: path, Header: http.Header{}}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Body = strings.NewReader(args.Encode())
	} else {
		req.Query = args
	}
	_, span, resp, err := c.Do(ctx, req)
	defer span.End()
	if err != nil {
		return fmt.Errorf("%w: slack %s call: %w", ErrUnavailable, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests {
		c.RecordError(span, ErrRateLimited)
		return rateLimited(resp)
	}
	if resp.StatusCode != http.StatusOK {
		// The body is left unread: an endpoint that echoes the form would put
		// the client secret in the span and the log.
		err := fmt.Errorf("%w: status %d", c.RecordError(span, ErrUnexpectedStatus), resp.StatusCode)
		if resp.StatusCode >= http.StatusInternalServerError {
			err = fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		return err
	}
	resp.Body = http.MaxBytesReader(nil, resp.Body, maxBody)
	if err := c.DecodeJSON(span, resp, dest); err != nil {
		return err
	}
	if !res.OK && res.Error == "ratelimited" {
		c.RecordError(span, ErrRateLimited)
		return rateLimited(resp)
	}
	if !res.OK {
		c.RecordError(span, ErrRefused)
		return &RefusedError{Code: httpclient.ProviderErrorCode(res.Error)}
	}
	return nil
}
