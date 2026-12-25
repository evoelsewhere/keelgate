package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
)

// The calls of a connection check. Their errors carry a status and never a text of GitHub.

const (
	// tokenExpirationHeader is sent for a personal access token that ends, see
	// https://github.blog/changelog/2021-07-26-expiration-options-for-personal-access-tokens/
	tokenExpirationHeader = "GitHub-Authentication-Token-Expiration"
	// maxCheckErrorBytes is how much of a refusal is read, to tell a secondary rate limit from a refusal.
	maxCheckErrorBytes = 512
)

// tokenExpirationLayouts are the forms the header was seen in.
var tokenExpirationLayouts = []string{"2006-01-02 15:04:05 MST", "2006-01-02 15:04:05 -0700"}

// Answer is what a response tells besides its body. It is zero when GitHub did not answer.
type Answer struct {
	Status int
	// Date is GitHub's clock.
	Date time.Time
	// RetryAt is when GitHub takes requests again after a rate limit. Zero when it does not say.
	RetryAt time.Time
	// TokenExpiresAt is when the token of the request ends. Zero when GitHub does not say.
	TokenExpiresAt time.Time
}

// Installation is the state of an App installation.
type Installation struct {
	Permissions map[string]string `json:"permissions"`
	SuspendedAt *time.Time        `json:"suspended_at"`
}

// CheckInstallation reads the installation as the App.
func (c *Client) CheckInstallation(ctx context.Context, appJWT string, installationID int64) (Installation, Answer, error) {
	var out Installation
	answer, err := c.check(ctx, httpclient.Request{
		Method: http.MethodGet, Path: "/app/installations/{installationID}", Params: []string{strconv.FormatInt(installationID, 10)},
	}, appJWT, &out)
	return out, answer, err
}

// CheckMint gets a new token of the installation that may read metadata only.
func (c *Client) CheckMint(ctx context.Context, appJWT string, installationID int64) (string, Answer, error) {
	body, err := c.EncodeJSON(InstallationTokenRequest{Permissions: map[string]string{"metadata": "read"}})
	if err != nil {
		return "", Answer{}, fmt.Errorf("encode installation token request: %w", err)
	}
	var out InstallationToken
	answer, err := c.check(ctx, httpclient.Request{
		Method: http.MethodPost, Path: "/app/installations/{installationID}/access_tokens",
		Params: []string{strconv.FormatInt(installationID, 10)}, Body: body,
	}, appJWT, &out)
	return out.Token, answer, err
}

// CheckRead uses an installation token once, with the smallest read there is for one.
func (c *Client) CheckRead(ctx context.Context, installationToken string) (Answer, error) {
	return c.check(ctx, httpclient.Request{
		Method: http.MethodGet, Path: "/installation/repositories", Query: url.Values{"per_page": {"1"}},
	}, installationToken, nil)
}

// CheckUserToken uses the token of a user account once.
func (c *Client) CheckUserToken(ctx context.Context, token string) (Answer, error) {
	return c.check(ctx, httpclient.Request{Method: http.MethodGet, Path: "/user"}, token, nil)
}

// check sends r with the credential. Its error matches ErrUnavailable for an outage and a rate limit, which also
// matches ErrRateLimited, ErrUnauthorized for a refusal and ErrNotFound for a 404.
func (c *Client) check(ctx context.Context, r httpclient.Request, credential string, dest any) (Answer, error) {
	r.BaseURL = c.baseURL
	r.Header = http.Header{"Authorization": {"Bearer " + credential}, "Accept": {acceptHeader}}
	if r.Body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	_, span, resp, err := c.Do(ctx, r)
	defer span.End()
	if err != nil {
		return Answer{}, fmt.Errorf("%w: %s got no answer: %w", ErrUnavailable, r.Path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	answer := answerOf(resp)
	if resp.StatusCode/100 != 2 {
		text, _ := io.ReadAll(io.LimitReader(resp.Body, maxCheckErrorBytes))
		if isRateLimited(resp, errors.New(string(text))) {
			answer.RetryAt = retryAt(resp.Header, answer.Date)
			return answer, fmt.Errorf("%w: %w: %s: status %d", ErrUnavailable, c.RecordError(span, ErrRateLimited), r.Path, resp.StatusCode)
		}
		return answer, statusError(resp, fmt.Errorf("%w: %s: status %d", c.RecordError(span, ErrUnexpectedStatus), r.Path, resp.StatusCode), http.StatusNotFound)
	}
	if dest == nil {
		return answer, nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAppBytes)).Decode(dest); err != nil {
		// An answer that is no JSON is not GitHub's, such as the page of a proxy.
		return answer, fmt.Errorf("%w: %s: %w", ErrUnavailable, r.Path, c.RecordError(span, httpclient.ErrDecodeBody))
	}
	return answer, nil
}

func answerOf(resp *http.Response) Answer {
	a := Answer{Status: resp.StatusCode}
	if date, err := http.ParseTime(resp.Header.Get("Date")); err == nil {
		a.Date = date
	}
	for _, layout := range tokenExpirationLayouts {
		if at, err := time.Parse(layout, resp.Header.Get(tokenExpirationHeader)); err == nil {
			a.TokenExpiresAt = at
			break
		}
	}
	return a
}

// retryAt is when GitHub takes requests again: after Retry-After, or at X-RateLimit-Reset. Both are read by GitHub's
// clock. See https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api#exceeding-the-rate-limit
func retryAt(h http.Header, date time.Time) time.Time {
	if after, err := strconv.ParseInt(h.Get("Retry-After"), 10, 32); err == nil && after >= 0 && !date.IsZero() {
		return date.Add(time.Duration(after) * time.Second)
	}
	if reset, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil && reset > 0 && h.Get("X-RateLimit-Remaining") == "0" {
		return time.Unix(reset, 0).UTC()
	}
	return time.Time{}
}
