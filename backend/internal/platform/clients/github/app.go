package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
)

// The calls a GitHub App makes about itself, and the App manifest conversion.
// None of their errors, spans or logs carries an answer body: the conversion
// body holds the private key.

const (
	// appJWTTTL is the lifetime of an App JWT.
	appJWTTTL = 10 * time.Minute
	// appJWTSkew backdates the App JWT's issued-at to tolerate clock skew between keelgate and GitHub.
	appJWTSkew = 60 * time.Second
	// maxAppBytes bounds the body of an App or installation answer.
	maxAppBytes = 1 << 20
	// installationsPageSize is enough: a private App has at most one installation.
	installationsPageSize = 30
)

// ErrManifestCode is returned for a manifest code that is not one, or that GitHub refuses.
var ErrManifestCode = errors.New("github refused the app manifest code")

var manifestCodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)

// ValidManifestCode reports whether code has the shape of an App manifest code.
func ValidManifestCode(code string) bool { return manifestCodePattern.MatchString(code) }

// SignAppJWT signs a GitHub App authentication JWT (RS256) with the App's
// private key.
func SignAppJWT(appID string, privateKeyPEM []byte, now time.Time) (string, error) {
	key, err := jwt.ParseRSAPrivateKeyFromPEM(privateKeyPEM)
	if err != nil {
		return "", fmt.Errorf("parse rsa private key: %w", err)
	}
	claims := jwt.RegisteredClaims{
		Issuer:    appID,
		IssuedAt:  jwt.NewNumericDate(now.Add(-appJWTSkew)),
		ExpiresAt: jwt.NewNumericDate(now.Add(appJWTTTL)),
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(key)
	if err != nil {
		return "", fmt.Errorf("sign github app jwt: %w", err)
	}
	return signed, nil
}

// Account is the user or organization that owns an App or holds an installation.
type Account struct {
	Login string `json:"login"`
	// Type is "User" or "Organization".
	Type string `json:"type"`
}

// AppConversion is GitHub's answer to a manifest conversion: the new App and
// its credentials. Never log or encode it.
type AppConversion struct {
	ID            int64   `json:"id"`
	Slug          string  `json:"slug"`
	Owner         Account `json:"owner"`
	ClientID      string  `json:"client_id"`
	ClientSecret  string  `json:"client_secret"`
	WebhookSecret string  `json:"webhook_secret"`
	PEM           string  `json:"pem"`
}

// Format keeps the credentials out of anything that prints the value.
func (AppConversion) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[redacted]") }

// App is a GitHub App as GET /app answers it.
type App struct {
	ID    int64   `json:"id"`
	Slug  string  `json:"slug"`
	Owner Account `json:"owner"`
}

// AppInstallation is one installation of an App.
type AppInstallation struct {
	ID          int64      `json:"id"`
	AppID       int64      `json:"app_id"`
	Account     Account    `json:"account"`
	SuspendedAt *time.Time `json:"suspended_at"`
}

// ConvertManifest exchanges the one-time code of the App manifest flow for the
// new App's credentials.
//
// The code is part of the address, and whoever holds it can take the private
// key. So the call runs without the caller's trace, a transport error is not
// wrapped (it quotes the address), and the span is written by name only.
func (c *Client) ConvertManifest(ctx context.Context, code string) (AppConversion, error) {
	if !ValidManifestCode(code) {
		return AppConversion{}, ErrManifestCode
	}
	bare, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()

	start := time.Now()
	out, err := c.convert(bare, code)
	var sentinel error
	for _, s := range []error{ErrManifestCode, ErrUnavailable, ErrUnexpectedStatus} {
		if errors.Is(err, s) {
			sentinel = s
			break
		}
	}
	c.SpanSince(ctx, "POST /app-manifests/{code}/conversions", start, sentinel, sentinel)
	return out, err
}

func (c *Client) convert(bare context.Context, code string) (AppConversion, error) {
	header := http.Header{}
	header.Set("Accept", acceptHeader)
	_, span, resp, err := c.Do(bare, httpclient.Request{
		Method: http.MethodPost, BaseURL: c.baseURL, Path: "/app-manifests/{code}/conversions",
		Params: []string{code}, Header: header,
	})
	defer span.End()
	if err != nil {
		return AppConversion{}, fmt.Errorf("%w: app manifest conversion got no answer", ErrUnavailable)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusCreated:
	case resp.StatusCode >= http.StatusInternalServerError || resp.StatusCode == http.StatusTooManyRequests:
		return AppConversion{}, fmt.Errorf("%w: app manifest conversion: status %d", ErrUnavailable, resp.StatusCode)
	default:
		return AppConversion{}, fmt.Errorf("%w: status %d", ErrManifestCode, resp.StatusCode)
	}
	var out AppConversion
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAppBytes)).Decode(&out); err != nil {
		return AppConversion{}, fmt.Errorf("%w: app manifest conversion: unreadable answer", ErrUnexpectedStatus)
	}
	return out, nil
}

// GetApp returns the App that signed appJWT.
func (c *Client) GetApp(ctx context.Context, appJWT string) (App, error) {
	var out App
	return out, c.getAsApp(ctx, appJWT, "/app", nil, &out)
}

// ListAppInstallations returns the first page of the installations of the App
// that signed appJWT.
func (c *Client) ListAppInstallations(ctx context.Context, appJWT string) ([]AppInstallation, error) {
	var out []AppInstallation
	query := url.Values{"per_page": {strconv.Itoa(installationsPageSize)}}
	return out, c.getAsApp(ctx, appJWT, "/app/installations", query, &out)
}

// getAsApp reads path with an App JWT into dest.
func (c *Client) getAsApp(ctx context.Context, appJWT, path string, query url.Values, dest any) error {
	header := http.Header{}
	header.Set("Authorization", "Bearer "+appJWT)
	header.Set("Accept", acceptHeader)
	_, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodGet, BaseURL: c.baseURL, Path: path, Query: query, Header: header,
	})
	defer span.End()
	if err != nil {
		return transportError(ctx, fmt.Errorf("get %s: %w", path, err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_ = c.RecordError(span, ErrUnexpectedStatus)
		return statusError(resp, fmt.Errorf("%w: get %s: status %d", ErrUnexpectedStatus, path, resp.StatusCode))
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAppBytes)).Decode(dest); err != nil {
		_ = c.RecordError(span, httpclient.ErrDecodeBody)
		return fmt.Errorf("get %s: %w", path, httpclient.ErrDecodeBody)
	}
	return nil
}
