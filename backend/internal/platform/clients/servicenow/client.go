// Package servicenow provides a typed HTTP client for a ServiceNow instance:
// the sign-in of an OAuth client and the records of the Table API.
package servicenow

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const (
	tracerName    = "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/servicenow"
	clientTimeout = 20 * time.Second
	// tokenMargin is how long before its end an access token is replaced.
	tokenMargin = time.Minute
	// maxTokens bounds the access tokens held at once.
	maxTokens = 1000
	// maxRecord bounds the answer with a record. The work notes of one that is worked on for months take
	// more than the 1 MiB of other answers.
	maxRecord = 8 << 20
)

var (
	// ErrUnexpectedStatus is returned when ServiceNow answers with a status other than 200.
	ErrUnexpectedStatus = errors.New("unexpected status from servicenow")
	// ErrNotFound is returned for a record that is not there, or that the user may not see.
	ErrNotFound = errors.New("servicenow record not found")
	// ErrAnswerUnread is returned when ServiceNow took a change and its answer cannot be read.
	ErrAnswerUnread = errors.New("servicenow took the change, and its answer cannot be read")
	// ErrSignIn is returned when ServiceNow refuses the OAuth client.
	ErrSignIn = errors.New("servicenow refused the oauth client")
)

var providerErrors = httpclient.ProviderErrors{NotFound: ErrNotFound, Unexpected: ErrUnexpectedStatus, Refused: ErrSignIn}

// Login is an OAuth client of one instance. It acts as the user the client is
// bound to in ServiceNow.
type Login struct {
	// Instance is the instance's host, such as example.service-now.com.
	Instance     string
	ClientID     string
	ClientSecret string
}

// Client is a typed ServiceNow client. It keeps the access tokens it got until
// shortly before they end.
type Client struct {
	*httpclient.Base
	// origin is the address of an instance. Tests replace it.
	origin func(instance string) string
	now    func() time.Time

	mu     sync.Mutex
	tokens map[[sha256.Size]byte]accessToken
}

type accessToken struct {
	value string
	until time.Time
}

// NewClient constructs a client for the instance an Integration names. Every
// connection's address is checked.
func NewClient(logger logging.Logger) *Client {
	return NewClientWith(httpclient.NewForDeclaredEndpoint(tracerName, logger, clientTimeout), nil)
}

// NewGuardedClient constructs a client for the check of the console's form.
func NewGuardedClient(logger logging.Logger, guard *httpclient.EndpointGuard) *Client {
	return NewClientWith(httpclient.NewGuarded(tracerName, logger, clientTimeout, guard), nil)
}

// NewClientWith constructs a client on base. Tests use it to reach a local
// server, which origin names.
func NewClientWith(base *httpclient.Base, origin func(instance string) string) *Client {
	if origin == nil {
		origin = func(instance string) string { return "https://" + instance }
	}
	return &Client{Base: base, origin: origin, now: time.Now, tokens: map[[sha256.Size]byte]accessToken{}}
}

func (l Login) key() [sha256.Size]byte {
	return sha256.Sum256([]byte(l.Instance + "\x00" + l.ClientID + "\x00" + l.ClientSecret))
}

// SignIn gets an access token with the client credentials grant. It returns
// the status ServiceNow answered with, or 0 when no answer came.
func (c *Client) SignIn(ctx context.Context, login Login) (token string, status int, err error) {
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {login.ClientID}, "client_secret": {login.ClientSecret}}
	var answer struct {
		AccessToken string      `json:"access_token"`
		ExpiresIn   json.Number `json:"expires_in"`
	}
	status, err = c.CallJSON(ctx, httpclient.Request{
		Method: http.MethodPost, BaseURL: c.origin(login.Instance), Path: "/oauth_token.do",
		Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "Accept": {"application/json"}},
		Body:   strings.NewReader(form.Encode()),
	}, &answer, providerErrors)
	switch {
	case status == http.StatusUnauthorized, status == http.StatusBadRequest:
		return "", status, ErrSignIn
	case err != nil:
		return "", status, fmt.Errorf("sign in to servicenow: %w", err)
	case answer.AccessToken == "":
		return "", status, ErrSignIn
	}
	seconds, _ := answer.ExpiresIn.Int64()
	c.keep(login, accessToken{value: answer.AccessToken, until: c.now().Add(time.Duration(seconds)*time.Second - tokenMargin)})
	return answer.AccessToken, status, nil
}

func (c *Client) keep(login Login, token accessToken) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for key, t := range c.tokens {
		if !now.Before(t.until) {
			delete(c.tokens, key)
		}
	}
	if now.Before(token.until) && len(c.tokens) < maxTokens {
		c.tokens[login.key()] = token
	}
}

func (c *Client) kept(login Login) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t, ok := c.tokens[login.key()]; ok && c.now().Before(t.until) {
		return t.value
	}
	return ""
}

func (c *Client) forget(login Login) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.tokens, login.key())
}

// Record is a record with its fields as people see them.
type Record map[string]string

// ReadCheck reads one record of a table, to see that the user may.
func (c *Client) ReadCheck(ctx context.Context, login Login, table string) (int, error) {
	var out struct{}
	return c.call(ctx, login, httpclient.Request{
		Method: http.MethodGet, Path: "/api/now/table/{table}", Params: []string{table},
		Query: url.Values{"sysparm_limit": {"1"}, "sysparm_fields": {"sys_id"}},
	}, nil, &out)
}

// FindRecord reads the record of table whose field, number or sys_id, has the value.
func (c *Client) FindRecord(ctx context.Context, login Login, table, field, value string, fields []string) (Record, error) {
	query := shown(fields)
	query.Set("sysparm_query", field+"="+value)
	query.Set("sysparm_limit", "1")
	var out struct {
		Result []Record `json:"result"`
	}
	if _, err := c.call(ctx, login, httpclient.Request{
		Method: http.MethodGet, Path: "/api/now/table/{table}", Params: []string{table}, Query: query, MaxAnswer: maxRecord,
	}, nil, &out); err != nil {
		return nil, err
	}
	if len(out.Result) == 0 {
		return nil, ErrNotFound
	}
	return out.Result[0], nil
}

// UpdateRecord sets fields of a record and returns it as it is afterwards. With
// asShown, the values are the ones people see, such as In Progress or the name
// of a group, and not the stored ones.
func (c *Client) UpdateRecord(ctx context.Context, login Login, table, sysID string, set map[string]string, asShown bool, fields []string) (Record, error) {
	query := shown(fields)
	query.Set("sysparm_input_display_value", strconv.FormatBool(asShown))
	body, err := json.Marshal(set)
	if err != nil {
		return nil, fmt.Errorf("encode the change: %w", err)
	}
	var out struct {
		Result Record `json:"result"`
	}
	status, err := c.call(ctx, login, httpclient.Request{
		Method: http.MethodPatch, Path: "/api/now/table/{table}/{id}", Params: []string{table, sysID}, Query: query, MaxAnswer: maxRecord,
	}, body, &out)
	if err != nil && status == http.StatusOK {
		return nil, fmt.Errorf("%w: %w", ErrAnswerUnread, err)
	}
	return out.Result, err
}

// shown asks for fields with the values people see, and references as names.
func shown(fields []string) url.Values {
	return url.Values{
		"sysparm_display_value": {"true"}, "sysparm_exclude_reference_link": {"true"}, "sysparm_fields": {strings.Join(fields, ",")},
	}
}

// call sends one request with an access token. A token that ServiceNow no
// longer takes is replaced once.
func (c *Client) call(ctx context.Context, login Login, req httpclient.Request, body []byte, dest any) (int, error) {
	req.BaseURL = c.origin(login.Instance)
	send := func(token string) (int, error) {
		req.Header = httpclient.BearerHeader(token)
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
			req.Body = bytes.NewReader(body)
		}
		return c.CallJSON(ctx, req, dest, providerErrors)
	}
	if token := c.kept(login); token != "" {
		if status, err := send(token); status != http.StatusUnauthorized {
			return status, err
		}
		c.forget(login)
	}
	token, status, err := c.SignIn(ctx, login)
	if err != nil {
		return status, err
	}
	return send(token)
}
