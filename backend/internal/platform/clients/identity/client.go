// Package identity provides a typed HTTP client for the keelgate identity service.
//
// This is the platform-layer client that satisfies the docs/adr/2026-03-19-multi-service-backend-deployment-structure.md mandate for
// service-to-service HTTP calls. Any keelgate service that needs to
// call the identity service must use this client rather than constructing a raw
// http.Client inline.
//
// Wire type ownership:
// The types in this package represent the consumer's view of the identity
// service HTTP wire format. They are NOT imported from internal/identity —
// that would couple this client to the identity service's internal domain types.
// If the identity service refactors its internal structs but keeps the JSON
// output identical, this client is unaffected. See docs/adr/2026-03-19-multi-service-backend-deployment-structure.md §Wire type ownership.
package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

const (
	tracerName    = "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	clientTimeout = 10 * time.Second
)

// Sentinel errors for the identity client. Callers may test for these with
// errors.Is to distinguish failure categories without string matching.
var (
	// ErrUnexpectedStatus is returned when the identity service responds with
	// any HTTP status other than 200 OK.
	ErrUnexpectedStatus = errors.New("unexpected status from identity exchange")

	// ErrExchangeRefused is returned when the identity service refuses a token
	// exchange (HTTP 401 or 403): the credential is wrong, or the caller may not
	// exchange for this instance. Retrying with the same input will not help.
	ErrExchangeRefused = errors.New("identity refused the token exchange")

	// ErrMissingToken is returned when the identity exchange response decodes
	// successfully but contains an empty access_token field.
	ErrMissingToken = errors.New("identity exchange response missing access token")

	// ErrDelegationNotFound is returned by GetDelegationForRun when the identity
	// service reports no active delegation issuance for the run (HTTP 404 with
	// code "delegation_not_found") — the run is autonomous, or the issuance was
	// revoked. Callers treat this as "no delegation", never as a failure.
	ErrDelegationNotFound = errors.New("no active delegation issuance for run")

	// ErrDelegationForbidden is returned when the identity service refuses a
	// delegation operation (HTTP 403) — e.g. the caller's principal type may
	// not mint, or the retrieval caller's attested identity does not match the
	// delegation's agent principal.
	ErrDelegationForbidden = errors.New("delegation operation forbidden")
)

// ErrDecodeResponse is an alias for httpclient.ErrDecodeBody scoped to this
// package. Callers can test for decode failures with either sentinel:
//
//	errors.Is(err, identity.ErrDecodeResponse)
//	errors.Is(err, httpclient.ErrDecodeBody)
var ErrDecodeResponse = httpclient.ErrDecodeBody

// exchangeResponse is the client's own representation of the identity service's
// token exchange wire format. Only the fields the client cares about are
// decoded; additional fields in the response are silently ignored.
type exchangeResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"` // seconds
	IssuedAt    int64  `json:"issued_at"`  // Unix seconds
}

// Environment variables that name the control-plane component a binary runs as
// and the file that holds its credential. The Compose bundle sets both
// (docs/adr/2026-12-15-docker-runtime.md, Decision 3). The credential is a
// secret read from a file, never from the environment itself.
const (
	EnvComponentName           = "KEELGATE_COMPONENT_NAME"
	EnvComponentCredentialFile = "KEELGATE_COMPONENT_CREDENTIAL_FILE"
)

// ErrNoComponentCredential is returned when a binary asks for its own token
// but names no component or no credential file.
var ErrNoComponentCredential = errors.New("component name or credential file not configured")

// InstanceRef names the runtime instance the enforcement proxy attributed a
// request to. The identity service checks it against the instance registry.
type InstanceRef struct {
	ID       string
	TenantID string
	Addr     string
}

func (r InstanceRef) header(bearer string) http.Header {
	header := httpclient.BearerHeader(bearer)
	header.Set(token.HeaderInstanceID, r.ID)
	header.Set(token.HeaderInstanceTenant, r.TenantID)
	header.Set(token.HeaderInstanceAddr, r.Addr)
	return header
}

// Client is a typed HTTP client for the keelgate identity service.
//
// A control-plane component authenticates to the identity service with its
// credential file and receives a SYSTEM token (ExchangeComponent); every
// other call it makes to a platform service carries that token as a bearer.
// The enforcement proxy additionally exchanges the token of a runtime
// instance (ExchangeInstance), presenting its own SYSTEM token.
//
// The zero value is not usable — construct with NewClient.
type Client struct {
	*httpclient.Base
	// baseURL is the scheme+host base URL of the identity service,
	// e.g. "http://identity:8080". Do NOT include a path suffix or trailing slash.
	baseURL string

	component      string
	credentialFile string

	selfOnce sync.Once
	selfFunc func(context.Context) (string, error)
}

// NewClient constructs a Client for the keelgate identity service.
//
// baseURL must be the scheme+host only, e.g. "http://identity:8080" (no path,
// no trailing slash). The component name and credential file default to the
// KEELGATE_COMPONENT_NAME and KEELGATE_COMPONENT_CREDENTIAL_FILE environment
// variables; WithComponentCredential overrides them.
func NewClient(baseURL string, logger logging.Logger) *Client {
	return &Client{
		Base:           httpclient.New(tracerName, logger, clientTimeout),
		baseURL:        baseURL,
		component:      os.Getenv(EnvComponentName),
		credentialFile: os.Getenv(EnvComponentCredentialFile),
	}
}

// WithComponentCredential sets the component this client authenticates as and
// the file holding its credential. The file is read on every exchange, so
// replacing it rotates the credential without a restart.
func (c *Client) WithComponentCredential(component, credentialFile string) *Client {
	c.component, c.credentialFile = component, credentialFile
	return c
}

type componentExchangeRequest struct {
	Component  string `json:"component"`
	Credential string `json:"credential"`
}

// ExchangeComponent calls POST {baseURL}/api/v1/identity/exchange/component,
// presenting the component's credential file, and returns the SYSTEM token of
// the component with its absolute expiry.
func (c *Client) ExchangeComponent(ctx context.Context) (tok string, expiry time.Time, err error) {
	if c.component == "" || c.credentialFile == "" {
		return "", time.Time{}, ErrNoComponentCredential
	}
	raw, err := os.ReadFile(c.credentialFile)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("read component credential: %w", err)
	}
	body, err := c.EncodeJSON(componentExchangeRequest{Component: c.component, Credential: strings.TrimSpace(string(raw))})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("build component exchange request: %w", err)
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	return c.exchange(ctx, httpclient.Request{
		Method: http.MethodPost, BaseURL: c.baseURL, Path: "/api/v1/identity/exchange/component", Header: header, Body: body,
	})
}

// ExchangeInstance calls POST {baseURL}/api/v1/identity/exchange/instance as the
// enforcement proxy (bearer is its SYSTEM token) and returns the platform token
// of the runtime instance ref names. Only the egress gateway component may
// call it.
func (c *Client) ExchangeInstance(ctx context.Context, bearer string, ref InstanceRef) (tok string, expiry time.Time, err error) {
	return c.exchange(ctx, httpclient.Request{
		Method: http.MethodPost, BaseURL: c.baseURL, Path: "/api/v1/identity/exchange/instance", Header: ref.header(bearer),
	})
}

// exchange sends a token exchange request and decodes the token and its absolute expiry.
func (c *Client) exchange(ctx context.Context, req httpclient.Request) (tok string, expiry time.Time, err error) {
	ctx, span, resp, err := c.Do(ctx, req)
	defer span.End()
	if err != nil {
		return "", time.Time{}, fmt.Errorf("exchange call: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden, http.StatusUnauthorized:
		return "", time.Time{}, c.HandleErrorResponse(span, resp, ErrExchangeRefused)
	default:
		return "", time.Time{}, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}

	var parsed exchangeResponse
	if err = c.DecodeJSON(span, resp, &parsed); err != nil {
		return "", time.Time{}, err
	}

	if parsed.AccessToken == "" {
		return "", time.Time{}, c.RecordError(span, ErrMissingToken)
	}

	// Derive absolute expiry from issued_at + expires_in.
	// Fall back to now + expires_in if issued_at is absent (e.g. in tests).
	var issuedAt time.Time
	if parsed.IssuedAt > 0 {
		issuedAt = time.Unix(parsed.IssuedAt, 0)
	} else {
		issuedAt = time.Now()
	}
	tokenExpiry := issuedAt.Add(time.Duration(parsed.ExpiresIn) * time.Second)

	span.SetAttributes(
		observability.TokenExpiresInKey.Int(parsed.ExpiresIn),
		observability.TokenExpiryKey.String(tokenExpiry.UTC().Format(time.RFC3339)),
	)

	c.Logger().Info(ctx, "platform token exchanged",
		logging.Field{Key: "expires_in", Value: parsed.ExpiresIn},
		logging.Field{Key: "expiry", Value: tokenExpiry.UTC().Format(time.RFC3339)},
	)

	return parsed.AccessToken, tokenExpiry, nil
}

// SelfTokenSource returns a token func that exchanges this component's
// credential for a SYSTEM token via ExchangeComponent, caching it until
// shortly before expiry.
//
// The exchange is a network call, so caching keeps it off the hot path; the
// early refresh margin avoids handing out a token that expires mid-request.
// Safe for concurrent use — callers such as the policy client invoke it from
// concurrent request handlers. Every call on one Client returns the same
// source, so the client's own authenticated calls share its cache.
func (c *Client) SelfTokenSource() func(context.Context) (string, error) {
	c.selfOnce.Do(func() {
		const refreshMargin = 30 * time.Second

		var (
			mu     sync.Mutex
			cached string
			expiry time.Time
		)
		c.selfFunc = func(ctx context.Context) (string, error) {
			mu.Lock()
			defer mu.Unlock()

			if cached != "" && time.Now().Before(expiry.Add(-refreshMargin)) {
				return cached, nil
			}
			tok, exp, err := c.ExchangeComponent(ctx)
			if err != nil {
				return "", fmt.Errorf("exchange component credential for a platform token: %w", err)
			}
			cached, expiry = tok, exp
			return cached, nil
		}
	})
	return c.selfFunc
}

// ── Delegation issuer endpoints (docs/adr/2026-07-23-delegated-agent-identity.md) ──

// CreateDelegationRequest is the client's view of the POST
// /api/v1/identity/delegation request body.
type CreateDelegationRequest struct {
	// AgentPrincipalID is the principal ID of the agent being delegated to (act.sub), agent:<tenant>/<slug>.
	AgentPrincipalID string `json:"agent_principal_id"`
	// RunID binds the delegation to a single run.
	RunID string `json:"run_id"`
	// SubjectToken is the RFC 8693 subject_token: the DELEGATOR's platform
	// token. The Authorization header carries the calling service's own token.
	SubjectToken string `json:"subject_token,omitempty"`
}

// DelegationIssuance is the client's view of the issuance record the identity
// service returns. It never carries a token — the signed delegation JWT is
// released only to the enforcement proxy via GetDelegationForRun.
type DelegationIssuance struct {
	JTI                    string `json:"jti"`
	RunID                  string `json:"run_id"`
	TenantID               string `json:"tenant_id"`
	DelegatorPrincipalID   string `json:"delegator_principal_id"`
	DelegatorPrincipalType string `json:"delegator_principal_type"`
	AgentPrincipalID       string `json:"agent_principal_id"`
}

// DelegationToken is the client's view of the GET
// /api/v1/identity/delegation/run/{run_id} response: a freshly re-signed
// delegation JWT and its lifetime.
type DelegationToken struct {
	DelegationToken string `json:"delegation_token"`
	ExpiresIn       int    `json:"expires_in"` // seconds
	RunID           string `json:"run_id"`
}

// errorBody is the platform API error wire shape ({"code": …, "message": …}),
// decoded from non-2xx responses to branch on distinct error codes.
type errorBody struct {
	Code string `json:"code"`
}

// CreateDelegation calls POST {baseURL}/api/v1/identity/delegation. The bearer
// is the calling service's own token and authenticates the TRANSPORT; the delegator's identity travels
// as req.SubjectToken, verified server-side, so identity never mints delegated
// authority the runner does not hold (ADR Decision 3).
func (c *Client) CreateDelegation(ctx context.Context, bearer string, req CreateDelegationRequest) (*DelegationIssuance, error) {
	body, err := c.EncodeJSON(req)
	if err != nil {
		return nil, fmt.Errorf("build delegation request: %w", err)
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	header.Set("Authorization", "Bearer "+bearer)

	ctx, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodPost, BaseURL: c.baseURL, Path: "/api/v1/identity/delegation", Header: header, Body: body,
	})
	defer span.End()
	if err != nil {
		return nil, fmt.Errorf("create delegation call: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	switch resp.StatusCode {
	case http.StatusCreated, http.StatusOK:
		// Fall through to decode.
	case http.StatusForbidden:
		return nil, c.HandleErrorResponse(span, resp, ErrDelegationForbidden)
	default:
		return nil, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}

	var issuance DelegationIssuance
	if err = c.DecodeJSON(span, resp, &issuance); err != nil {
		return nil, err
	}

	c.Logger().Info(ctx, "delegation issuance minted",
		logging.Field{Key: "jti", Value: issuance.JTI},
		logging.Field{Key: "run_id", Value: issuance.RunID},
	)
	return &issuance, nil
}

// RevokeDelegation calls DELETE {baseURL}/api/v1/identity/delegation/{jti}
// with the given bearer token. keelgate-agents calls this with its own exchanged
// SERVICE platform token on terminal run state — the endpoint permits the
// delegator or SERVICE/SYSTEM principals. Revoking an already-revoked or
// missing issuance is treated as success (the tombstone is the desired end
// state), so terminal-state cleanup is idempotent.
func (c *Client) RevokeDelegation(ctx context.Context, bearer, jti string) error {
	header := http.Header{}
	header.Set("Authorization", "Bearer "+bearer)

	ctx, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodDelete, BaseURL: c.baseURL, Path: "/api/v1/identity/delegation/{jti}", Params: []string{jti}, Header: header,
	})
	defer span.End()
	if err != nil {
		return fmt.Errorf("revoke delegation call: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusOK, http.StatusNotFound:
		// 404 = already gone; the desired end state holds.
	case http.StatusForbidden:
		return c.HandleErrorResponse(span, resp, ErrDelegationForbidden)
	default:
		return c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}

	c.Logger().Info(ctx, "delegation revoked",
		logging.Field{Key: "jti", Value: jti},
	)
	return nil
}

// GetDelegationForRun calls GET {baseURL}/api/v1/identity/delegation/run/{runID}
// as the enforcement proxy: bearer is its SYSTEM token and ref names the
// instance the run belongs to. The identity service releases the token only
// when the instance's agent principal is the one the delegation names (ADR
// Decision 3).
//
// Returns ErrDelegationNotFound when the run has no active delegation — the
// proxy caches this as "autonomous, none".
func (c *Client) GetDelegationForRun(ctx context.Context, bearer string, ref InstanceRef, runID string) (*DelegationToken, error) {
	_, span, resp, err := c.Do(observability.WithRun(ctx, runID), httpclient.Request{
		Method: http.MethodGet, BaseURL: c.baseURL, Path: "/api/v1/identity/delegation/run/{runID}", Params: []string{runID}, Header: ref.header(bearer),
	})
	defer span.End()
	if err != nil {
		return nil, fmt.Errorf("get delegation for run call: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	switch resp.StatusCode {
	case http.StatusOK:
		// Fall through to decode.
	case http.StatusNotFound:
		// Distinct code check keeps a routing-level 404 (wrong URL, service
		// misdeploy) from being mistaken for "autonomous": only the identity
		// service's explicit delegation_not_found is a negative result.
		var eb errorBody
		if decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 512)).Decode(&eb); decodeErr == nil && eb.Code == "delegation_not_found" {
			span.SetAttributes(observability.DelegationResultKey.String("none"))
			return nil, ErrDelegationNotFound
		}
		return nil, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	case http.StatusForbidden:
		return nil, c.HandleErrorResponse(span, resp, ErrDelegationForbidden)
	default:
		return nil, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}

	var out DelegationToken
	if err = c.DecodeJSON(span, resp, &out); err != nil {
		return nil, err
	}
	if out.DelegationToken == "" {
		return nil, c.RecordError(span, ErrMissingToken)
	}
	return &out, nil
}

// ── Service-token minting (docs/adr/2026-06-20-extended-trigger-types.md) ────

// ErrMintForbidden is returned when identity refuses to mint a service token
// for this caller. It means the caller is not a component on identity's mint
// allowlist, which is a deployment fault (wrong component name or credential)
// rather than a transient error — retrying will not help.
var ErrMintForbidden = errors.New("identity refused to mint a service token for this caller")

type mintServiceTokenRequest struct {
	TenantID    string `json:"tenant_id"`
	PrincipalID string `json:"principal_id"`
	DisplayName string `json:"display_name"`
	TTLSeconds  int    `json:"ttl_seconds"`
}

type mintServiceTokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
}

// MintServiceToken obtains a short-lived platform token for the named SERVICE
// principal by calling identity, the platform's sole token authority.
//
// The caller is authenticated by its SYSTEM token, which this client obtains
// from the component credential file (SelfTokenSource). Identity checks the
// component against its allowlist.
//
// This satisfies the triggers package's TokenMinter interface, which
// keelgate-triggers uses in place of the in-process identity service.
func (c *Client) MintServiceToken(ctx context.Context, tenantID, principalID, displayName string, ttl time.Duration) (string, error) {
	body, err := json.Marshal(mintServiceTokenRequest{
		TenantID:    tenantID,
		PrincipalID: principalID,
		DisplayName: displayName,
		TTLSeconds:  int(ttl.Seconds()),
	})
	if err != nil {
		return "", fmt.Errorf("marshal mint request: %w", err)
	}

	bearer, err := c.SelfTokenSource()(ctx)
	if err != nil {
		return "", fmt.Errorf("component token for the mint call: %w", err)
	}
	header := httpclient.BearerHeader(bearer)
	header.Set("Content-Type", "application/json")

	_, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodPost, BaseURL: c.baseURL, Path: "/api/v1/identity/internal/service-token", Header: header, Body: bytes.NewReader(body),
	})
	defer span.End()
	if err != nil {
		return "", fmt.Errorf("mint call: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden, http.StatusUnauthorized:
		return "", c.HandleErrorResponse(span, resp, ErrMintForbidden)
	default:
		return "", c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}

	var parsed mintServiceTokenResponse
	if err = c.DecodeJSON(span, resp, &parsed); err != nil {
		return "", err
	}
	if parsed.AccessToken == "" {
		return "", c.RecordError(span, ErrMissingToken)
	}

	span.SetAttributes(observability.TokenExpiresInKey.Int(parsed.ExpiresIn))

	return parsed.AccessToken, nil
}

// ── Integration account links (docs/adr/2026-12-01-integration-account-links-and-run-attribution.md) ──

// Sender match methods ResolveIntegrationSender reports.
const (
	SenderMatchLink  = "link"
	SenderMatchEmail = "email"
	SenderMatchNone  = "none"
)

// ResolvedSender is the keelgate user behind an outside account. Method is
// SenderMatchNone, with no user, for a sender with no match. ExternalName is
// the outside account's own name, when identity knows it.
type ResolvedSender struct {
	UserID       string `json:"user_id"`
	DisplayName  string `json:"display_name"`
	Method       string `json:"method"`
	ExternalName string `json:"external_name"`
}

type resolveSenderRequest struct {
	TenantID       string `json:"tenant_id"`
	Integration    string `json:"integration"`
	ExternalUserID string `json:"external_user_id"`
}

// IntegrationRef names one declared integration by name and resource UID.
type IntegrationRef struct {
	Name string `json:"name"`
	UID  string `json:"uid"`
}

type sweepLinksRequest struct {
	TenantID     string           `json:"tenant_id"`
	Origin       string           `json:"origin,omitempty"`
	Integrations []IntegrationRef `json:"integrations"`
}

// ResolveIntegrationSender asks identity for the keelgate user linked to an
// outside account in the tenant's integration. bearer is keelgate-triggers' own
// platform token, and identity admits no other caller.
func (c *Client) ResolveIntegrationSender(ctx context.Context, bearer, tenantID, integration, externalUserID string) (ResolvedSender, error) {
	var out ResolvedSender
	err := c.postInternal(ctx, bearer, "/api/v1/identity/internal/integration-links/resolve",
		resolveSenderRequest{TenantID: tenantID, Integration: integration, ExternalUserID: externalUserID}, &out)
	return out, err
}

// ResolveObjectKey returns the key of an outside object in an integration,
// such as a Plane project's identifier, or "" when identity cannot read it.
func (c *Client) ResolveObjectKey(ctx context.Context, bearer, tenantID, integration, object string) (string, error) {
	var out struct {
		Key string `json:"key"`
	}
	err := c.postInternal(ctx, bearer, "/api/v1/identity/internal/integration-links/object-key",
		map[string]string{"tenant_id": tenantID, "integration": integration, "object": object}, &out)
	return out.Key, err
}

// SweepIntegrationLinks tells identity which integrations of one origin the
// tenant has: declarative.OriginConsole, or "" for the declared ones. Identity
// removes the links of every other one of that origin. bearer is the config
// command's own platform token, and identity admits no other caller.
func (c *Client) SweepIntegrationLinks(ctx context.Context, bearer, tenantID, origin string, keep []IntegrationRef) error {
	if keep == nil {
		keep = []IntegrationRef{}
	}
	return c.postInternal(ctx, bearer, "/api/v1/identity/internal/integration-links/sweep",
		sweepLinksRequest{TenantID: tenantID, Origin: origin, Integrations: keep}, nil)
}

// postInternal posts body to one of identity's internal routes with the
// caller's platform token and decodes a 200 answer into dest when it is set.
func (c *Client) postInternal(ctx context.Context, bearer, path string, body, dest any) error {
	payload, err := c.EncodeJSON(body)
	if err != nil {
		return fmt.Errorf("build %s request: %w", path, err)
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	header.Set("Authorization", "Bearer "+bearer)

	_, span, resp, err := c.Do(ctx, httpclient.Request{Method: http.MethodPost, BaseURL: c.baseURL, Path: path, Header: header, Body: payload})
	defer span.End()
	if err != nil {
		return fmt.Errorf("%s call: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
	if dest == nil {
		return nil
	}
	return c.DecodeJSON(span, resp, dest)
}
