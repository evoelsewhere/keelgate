package identity

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// Controller wires the identity service to HTTP routes.
type Controller struct {
	svc      *Service
	eval     policy.Evaluator
	routes   []routescopes.RouteScope
	basePath string
	// consoleURL is the console's origin, empty when the install names none.
	consoleURL string
	logger     logging.Logger
}

// NewController creates a ready-to-boot identity Controller.
//
// eval and routes are passed to ScopeEnforcementMiddleware (docs/adr/2026-06-04-platform-scope-enforcement-middleware.md). Identity
// has unauthenticated routes (device, session, exchange, jwks, etc.) that the
// middleware never sees because they are registered with mux.Handle directly
// rather than mux.HandleWithMiddleware. Only the PAT and user routes — which
// use the per-route auth chain — go through the scope middleware. basePath
// must match the server's BasePath so the middleware can reconstruct absolute
// paths after http.StripPrefix.
func NewController(svc *Service, eval policy.Evaluator, routes []routescopes.RouteScope, basePath string, logger logging.Logger) *Controller {
	return &Controller{svc: svc, eval: eval, routes: routes, basePath: basePath, logger: logger}
}

// WithConsoleURL sets the console's origin for the OAuth metadata. See api.AppBaseURL.
func (c *Controller) WithConsoleURL(consoleURL string) *Controller {
	c.consoleURL = consoleURL
	return c
}

// GroupedBy returns the route prefix shared by all identity endpoints.
func (c *Controller) GroupedBy() string { return "/identity" }

// Middleware returns nil — Boot sets authentication and scope checks per route.
func (c *Controller) Middleware() mw.MiddlewareHandler { return nil }

// Boot registers all identity routes with the Mux.
//
// Route map:
//
//	POST   /identity/device                 Initiate a Device Authorization Grant flow.
//	POST   /identity/session                Complete device flow poll, present id_token, or refresh token.
//	POST   /identity/exchange/component     Exchange a component credential for its SYSTEM token.
//	POST   /identity/exchange/instance      Exchange a runtime instance for its platform token (egress gateway only).
//	GET    /identity/health                 Liveness check.
//	POST   /identity/revoke                 Revoke an access token or refresh token (RFC 7009).
//	GET    /identity/.well-known/jwks.json  Public key set for downstream token verification.
//	GET    /identity/tenants/discover       Home Realm Discovery — resolve tenant by email domain.
//
//	POST   /identity/tokens                    Create a Personal Access Token (requires auth).
//	GET    /identity/tokens                    List the caller's active PATs (requires auth).
//	GET    /identity/tokens/attribution        Resolve PAT UUIDs → owning user profiles (requires auth).
//	PATCH  /identity/tokens/{id}/scopes        Update PAT scopes (requires auth).
//	DELETE /identity/tokens/{id}               Revoke a PAT by ID (requires auth).
//
//	GET    /identity/users                     List users in the caller's tenant (requires auth).
//	GET    /identity/users/{id}                Get a single user profile (requires auth).
//	GET    /identity/users/names?ids=a,b       Display names for specific user ids (requires auth).
//
//	GET    /identity/preferences               Get the caller's preferences document (requires auth).
//	PUT    /identity/preferences               Replace the caller's preferences document (requires auth).
//	DELETE /identity/preferences               Delete the caller's preferences document (requires auth).
//
//	POST   /identity/delegation                Mint a delegation issuance for a run (requires auth; HUMAN or PAT only).
//	GET    /identity/delegation                List the caller's active delegation issuances (requires auth).
//	DELETE /identity/delegation/{jti}          Revoke a delegation (requires auth; delegator or SERVICE/SYSTEM).
//	GET    /identity/delegation/run/{run_id}   Release a run's delegation token (egress gateway only).
func (c *Controller) Boot(mux *api.Mux) {
	mux.Handle("GET /health", c.handleHealth)
	mux.Handle("POST /device", c.handleInitiateDeviceAuth)
	mux.Handle("POST /session", c.handleSession)
	// A control-plane component presents its credential and receives its SYSTEM
	// token. The credential is the authentication, so there is no bearer.
	mux.Handle("POST /exchange/component", c.handleExchangeComponent)
	// Calls from a control-plane component carry its SYSTEM token as a bearer.
	componentAuth := mw.MiddlewareChain(c.svc.AuthMiddleware(c.logger))
	// The enforcement proxy asks for the token of a runtime instance. Bearer
	// authentication puts the proxy's SYSTEM claims on the context, which the
	// extractor requires. The ingress refuses /exchange.
	mux.HandleWithMiddleware("POST /exchange/instance", componentAuth, c.handleExchangeInstance)
	// Internal: mints a SERVICE token for a platform component that starts work
	// on behalf of a tenant principal (keelgate-triggers, keelgate-agents). The
	// caller presents its SYSTEM token, and the handler checks the component
	// against its allowlist. The ingress refuses the /api/v1/identity/internal/
	// prefix, so the route is reachable only from the control network.
	mux.HandleWithMiddleware("POST /internal/service-token", componentAuth, c.handleMintServiceToken)
	mux.Handle("POST /revoke", c.handleRevoke)
	mux.Handle("GET /.well-known/jwks.json", c.handleJWKS)
	mux.Handle("GET /.well-known/oauth-authorization-server", c.handleAuthorizationServerMetadata)
	mux.Handle("GET /tenants/discover", c.handleDiscoverTenant)
	// OAuth token endpoint (MCP profile) is public: the MCP client authenticates
	// with the authorization code + PKCE verifier, not a session.
	mux.Handle("POST /oauth/token", c.handleOAuthToken)
	mux.Handle("POST /oauth/register", c.handleRegisterClient)
	// CORS preflight for the public OAuth back-channel endpoints. Remote MCP
	// clients (e.g. Claude Desktop) call /oauth/register and /oauth/token
	// cross-origin from their HTTP stack; these OPTIONS handlers satisfy the
	// browser/fetch preflight so the actual request is not blocked.
	mux.Handle("OPTIONS /oauth/token", c.handleOAuthCORSPreflight)
	mux.Handle("OPTIONS /oauth/register", c.handleOAuthCORSPreflight)

	// Routes on the caller's own account: tokens and preferences. No scope
	// limits them, so rejectPATMiddleware refuses a PAT. ScopeEnforcementMiddleware
	// (docs/adr/2026-06-04-platform-scope-enforcement-middleware.md) then checks
	// the tenant and any scope the route requires.
	auth := c.authChain()
	// OAuth authorization code creation: called by the BFF /authorize with the
	// human's session token. Any authenticated human may start their own MCP OAuth
	// flow, so it requires no specific scope. The handler refuses non-human callers.
	authNoScope := mw.MiddlewareChain(
		c.svc.AuthMiddleware(c.logger),
		rejectPATMiddleware(c.logger),
	)
	mux.HandleWithMiddleware("POST /oauth/code", authNoScope, c.handleCreateOAuthCode)
	mux.HandleWithMiddleware("GET /oauth/clients/{id}", authNoScope, c.handleGetClient)

	mux.HandleWithMiddleware("POST /tokens", auth, c.handleCreatePAT)
	mux.HandleWithMiddleware("GET /tokens", auth, c.handleListPATs)
	// /tokens/attribution must be registered before /tokens/{id} so the literal
	// path segment "attribution" is not captured as the {id} wildcard.
	mux.HandleWithMiddleware("GET /tokens/attribution", auth, c.handleGetPATAttribution)
	mux.HandleWithMiddleware("PATCH /tokens/{id}/scopes", auth, c.handleUpdatePATScopes)
	mux.HandleWithMiddleware("DELETE /tokens/{id}", auth, c.handleRevokePAT)
	// Another person's token. The route's scope, not ownership, admits it.
	mux.HandleWithMiddleware("DELETE /admin/tokens/{id}", auth, c.handleRevokeTenantPAT)

	// The tenant directory: any principal, a PAT included, within its scopes.
	directory := c.directoryChain()
	mux.HandleWithMiddleware("GET /users", directory, c.handleListUsers)
	mux.HandleWithMiddleware("GET /users/{id}", directory, c.handleGetUser)
	mux.HandleWithMiddleware("GET /users/names", directory, c.handleResolveUserNames)

	// User preferences: requires a human session token.
	mux.HandleWithMiddleware("GET /preferences", auth, c.handleGetPreferences)
	mux.HandleWithMiddleware("PUT /preferences", auth, c.handlePutPreferences)
	mux.HandleWithMiddleware("DELETE /preferences", auth, c.handleDeletePreferences)

	// Delegation issuer (docs/adr/2026-07-23-delegated-agent-identity.md,
	// Decision 3). Minting is not behind rejectPATMiddleware: a PAT counts as
	// the person for delegation. Listing and revoking the person's delegations
	// manage their account, so a PAT is refused there
	// (openspec/specs/identity-access-tokens). The service layer refuses
	// AGENT/SERVICE/SYSTEM minting and enforces revoke authorization.
	delegationAuth := mw.MiddlewareChain(
		c.svc.AuthMiddleware(c.logger),
		mw.ScopeEnforcementMiddleware(c.eval, c.routes, c.basePath, c.logger),
	)
	delegationAccount := mw.MiddlewareChain(
		c.svc.AuthMiddleware(c.logger),
		rejectPATMiddleware(c.logger),
		mw.ScopeEnforcementMiddleware(c.eval, c.routes, c.basePath, c.logger),
	)
	mux.HandleWithMiddleware("POST /delegation", delegationAuth, c.handleCreateDelegation)
	mux.HandleWithMiddleware("GET /delegation", delegationAccount, c.handleListDelegations)
	mux.HandleWithMiddleware("DELETE /delegation/{jti}", delegationAccount, c.handleRevokeDelegation)

	// Run-token retrieval is the enforcement proxy's call: its SYSTEM token
	// authenticates it and the instance headers name the agent the run belongs
	// to. It skips the scope chain (a SYSTEM caller holds no grants). The ingress
	// refuses the path.
	mux.HandleWithMiddleware("GET /delegation/run/{run_id}", componentAuth, c.handleGetDelegationForRun)
}

// authChain authenticates the bearer, verifies a delegated run's delegation
// against identity's own key and the revoked-JTI blocklist, refuses PAT bearers,
// then checks the route scope. With a delegation the scope check evaluates agent
// grant intersected with the person's access. The delegation records the person
// even when a PAT started the run (delegated-agent-identity ADR, Decision 3).
func (c *Controller) authChain() mw.MiddlewareHandler {
	return mw.MiddlewareChain(
		c.svc.AuthMiddleware(c.logger),
		mw.DelegationMiddlewareWithBlocklist(c.logger, c.svc.delegationVerifier(), c.svc.blocklist),
		rejectPATMiddleware(c.logger),
		mw.ScopeEnforcementMiddleware(c.eval, c.routes, c.basePath, c.logger),
	)
}

// directoryChain is authChain for the routes of the tenant directory, which a
// PAT may use within its scopes.
func (c *Controller) directoryChain() mw.MiddlewareHandler {
	return mw.MiddlewareChain(
		c.svc.AuthMiddleware(c.logger),
		mw.DelegationMiddlewareWithBlocklist(c.logger, c.svc.delegationVerifier(), c.svc.blocklist),
		mw.ScopeEnforcementMiddleware(c.eval, c.routes, c.basePath, c.logger),
	)
}

// rejectPATMiddleware refuses a PAT with 403 on the routes that manage its
// owner's account. No scope limits those routes, and a leaked PAT must not be
// able to mint its successor (docs/adr/2026-04-02-personal-access-tokens.md,
// Amendment 3).
//
// This middleware is a no-op when no claims are present in the context (i.e.
// on unauthenticated routes where AuthMiddleware has not run).
func rejectPATMiddleware(logger logging.Logger) mw.Middleware {
	return mw.NewMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if claims, ok := token.ClaimsFromContext(r.Context()); ok && claims != nil {
				if claims.Keelgate.PrincipalType == token.PrincipalTypePAT {
					api.ErrorResponse(r.Context(), w, logger,
						api.ForbiddenError(api.ErrCodeForbidden,
							"personal access tokens are not permitted on this endpoint", nil), nil)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	})
}

// ─── Handlers ─────────────────────────────────────────────────────────────────

// handleInitiateDeviceAuth starts a Device Authorization Grant flow.
// The caller receives a user_code and verification_uri to present to the user,
// then polls POST /identity/session with grant_type=device_code.
func (c *Controller) handleInitiateDeviceAuth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req DeviceAuthRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}

	if req.TenantID == "" {
		apiErr := api.ValidationError(api.ErrCodeMissingField, "tenant_id is required", map[string]any{
			"field": "tenant_id",
		})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	resp, err := c.svc.InitiateDeviceAuth(ctx, req)
	if err != nil {
		if errors.Is(err, ErrOIDCProviderUnavailable) {
			api.ErrorResponse(ctx, w, c.logger, providerUnavailableError(), err)
			return
		}
		if errors.Is(err, ErrOIDCNotConfigured) {
			apiErr := api.BadRequestError("oidc_not_configured",
				"federated authentication is not configured for this environment", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrDeviceFlowNotSupported) {
			apiErr := api.BadRequestError("device_flow_not_supported",
				"this tenant's OIDC provider does not support the Device Authorization Grant", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to initiate device auth", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	c.logger.Info(ctx, "device auth flow initiated",
		logging.Field{Key: "tenant_id", Value: req.TenantID},
	)

	api.JSON(ctx, w, c.logger, http.StatusOK, resp)
}

// handleSession handles Device Authorization Grant polling, OIDC id_token
// handoff, and refresh token rotation.
//
// Supported grant_type values:
//   - "urn:ietf:params:oauth:grant-type:device_code" — poll the upstream OIDC provider
//   - "oidc_id_token"                                — browser presents a verified id_token; backend issues a keelgate session
//   - "refresh_token"                                — rotate a human session refresh token
func (c *Controller) handleSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req SessionRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}

	var (
		resp *SessionResponse
		err  error
	)

	switch req.GrantType {
	case "urn:ietf:params:oauth:grant-type:device_code":
		if req.TenantID == "" {
			apiErr := api.ValidationError(api.ErrCodeMissingField, "tenant_id is required for device_code grant", map[string]any{
				"field": "tenant_id",
			})
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if req.DeviceCode == "" {
			apiErr := api.ValidationError(api.ErrCodeMissingField, "device_code is required for device_code grant", map[string]any{
				"field": "device_code",
			})
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		resp, err = c.svc.PollDeviceAuth(ctx, req)

	case "oidc_id_token":
		if req.IDToken == "" {
			apiErr := api.ValidationError(api.ErrCodeMissingField, "id_token is required for oidc_id_token grant", map[string]any{
				"field": "id_token",
			})
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if req.TenantID == "" {
			apiErr := api.ValidationError(api.ErrCodeMissingField, "tenant_id is required for oidc_id_token grant", map[string]any{
				"field": "tenant_id",
			})
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		resp, err = c.svc.ExchangeIDToken(ctx, req)

	case "refresh_token":
		if req.RefreshToken == "" {
			apiErr := api.ValidationError(api.ErrCodeMissingField, "refresh_token is required for refresh_token grant", map[string]any{
				"field": "refresh_token",
			})
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		resp, err = c.svc.RefreshSession(ctx, req)

	case "":
		apiErr := api.ValidationError(api.ErrCodeMissingField, "grant_type is required", map[string]any{
			"field":           "grant_type",
			"supported_types": []string{"urn:ietf:params:oauth:grant-type:device_code", "oidc_id_token", "refresh_token"},
		})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return

	default:
		apiErr := api.ValidationError(api.ErrCodeInvalidField, "unsupported grant_type", map[string]any{
			"grant_type":      req.GrantType,
			"supported_types": []string{"urn:ietf:params:oauth:grant-type:device_code", "oidc_id_token", "refresh_token"},
		})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	if err != nil {
		c.handleSessionError(w, r, err)
		return
	}

	c.logger.Info(ctx, "session issued",
		logging.Field{Key: "grant_type", Value: req.GrantType},
		logging.Field{Key: "tenant_id", Value: req.TenantID},
	)

	api.JSON(ctx, w, c.logger, http.StatusOK, resp)
}

// componentExchangeRequest is the body of POST /identity/exchange/component.
type componentExchangeRequest struct {
	Component  string `json:"component"`
	Credential string `json:"credential"`
}

// handleExchangeComponent issues the SYSTEM token of the control-plane
// component whose credential the body carries
// (docs/adr/2026-12-15-docker-runtime.md, Decision 3). Every refusal answers
// the same 401, so a caller learns nothing about which components exist.
func (c *Controller) handleExchangeComponent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req componentExchangeRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}

	resp, err := c.svc.ExchangeComponent(ctx, req.Component, req.Credential)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger,
			api.UnauthorizedError(api.ErrCodeUnauthorized, "component credential refused", nil), err)
		return
	}

	c.logger.Info(ctx, "component credential exchanged for a SYSTEM token",
		logging.Field{Key: "component", Value: req.Component})

	api.JSON(ctx, w, c.logger, http.StatusOK, resp)
}

// handleExchangeInstance issues a platform session token for the runtime
// instance the egress gateway names in the X-Keelgate-Instance-* headers. The
// agent workload is completely identity-unaware: it makes a plain HTTP call
// and the proxy supplies its identity
// (docs/adr/2026-12-15-docker-runtime.md, Decision 3).
//
// No request body is needed: tenant, agent and run come from the registry.
func (c *Controller) handleExchangeInstance(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	resp, err := c.svc.ExchangeInstance(ctx, r)
	if err != nil {
		c.instanceExchangeError(w, r, err)
		return
	}

	c.logger.Info(ctx, "runtime instance exchanged for a platform token")

	api.JSON(ctx, w, c.logger, http.StatusOK, resp)
}

// instanceExchangeError maps the refusal of an instance question to a status:
// 403 for a caller that may not ask or an instance that holds no identity, 400
// for a malformed reference, and 503 or 500 when the registry or the database
// cannot answer, so the proxy fails closed without treating it as a refusal.
func (c *Controller) instanceExchangeError(w http.ResponseWriter, r *http.Request, err error) {
	ctx := r.Context()
	var apiErr *api.APIError
	switch {
	case errors.Is(err, ErrNotEgressGateway):
		apiErr = api.ForbiddenError(api.ErrCodeForbidden, "only the egress gateway may exchange for an instance", nil)
	case errors.Is(err, ErrInstanceReference):
		apiErr = api.BadRequestError(api.ErrCodeValidationFailed, "request names no valid runtime instance", nil)
	case errors.Is(err, ErrInstanceMismatch), errors.Is(err, ErrInstanceNotLive),
		errors.Is(err, ErrInstanceNotBound), errors.Is(err, ErrAgentNotFound):
		apiErr = api.ForbiddenError(api.ErrCodeForbidden, "runtime instance holds no agent identity", nil)
	case errors.Is(err, ErrRegistryUnavailable):
		apiErr = api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, "instance registry unavailable", nil)
	default:
		apiErr = api.InternalError(api.ErrCodeInternalError, "instance exchange failed", nil)
	}
	api.ErrorResponse(ctx, w, c.logger, apiErr, err)
}

// maxRevokeBodyBytes caps the request body read during RFC 7009 token revocation
// to prevent memory exhaustion from oversized form payloads.
const maxRevokeBodyBytes = 1 << 20 // 1 MiB

// handleRevoke revokes an access token or refresh token.
// Accepts application/x-www-form-urlencoded per RFC 7009 §2.1.
// Fields: token (required), token_type_hint (required).
func (c *Controller) handleRevoke(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	r.Body = http.MaxBytesReader(w, r.Body, maxRevokeBodyBytes)
	if err := r.ParseForm(); err != nil {
		apiErr := api.ValidationError(api.ErrCodeInvalidJSON, "could not parse form body", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	req := RevokeRequest{
		Token:     r.FormValue("token"),
		TokenType: r.FormValue("token_type_hint"),
	}

	if req.Token == "" {
		apiErr := api.ValidationError(api.ErrCodeMissingField, "token is required", map[string]any{
			"field": "token",
		})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}
	if req.TokenType == "" {
		apiErr := api.ValidationError(api.ErrCodeMissingField, "token_type_hint is required", map[string]any{
			"field":           "token_type_hint",
			"supported_types": []string{"access_token", "refresh_token"},
		})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	if err := c.svc.RevokeToken(ctx, req); err != nil {
		switch {
		case errors.Is(err, ErrUnsupportedTokenType):
			apiErr := api.ValidationError(api.ErrCodeInvalidField, "unsupported token_type_hint: expected access_token or refresh_token", map[string]any{
				"field":           "token_type_hint",
				"supported_types": []string{"access_token", "refresh_token"},
			})
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		case errors.Is(err, ErrInvalidToken):
			// RFC 7009 §2.1: token revocation endpoints MUST return 200/204 even for
			// invalid tokens. The client cannot distinguish "never existed" from
			// "already revoked" — both are success states.
			c.logger.Info(ctx, "revoke called on invalid/unknown token (treated as success per RFC 7009)")
			api.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
		default:
			apiErr := api.InternalError(api.ErrCodeInternalError, "failed to revoke token", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		}
		return
	}

	c.logger.Info(ctx, "token revoked",
		logging.Field{Key: "token_type", Value: req.TokenType},
	)

	api.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
}

// handleHealth returns a simple liveness response for the identity service.
func (c *Controller) handleHealth(w http.ResponseWriter, r *http.Request) {
	api.JSON(r.Context(), w, c.logger, http.StatusOK, map[string]string{
		"status":  "healthy",
		"service": "keelgate-identity",
	})
}

// handleJWKS returns the public key set used to verify platform tokens.
// Downstream services and the gateway can cache this response.
func (c *Controller) handleJWKS(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "public, max-age=3600")
	api.JSON(ctx, w, c.logger, http.StatusOK, json.RawMessage(c.svc.JWKSJSON()))
}

// handleDiscoverTenant implements GET /identity/tenants/discover?email=user@example.com
// It resolves the OIDC tenant for an email address via Home Realm Discovery (docs/adr/2026-04-01-home-realm-discovery-and-email-based-tenant-routing.md).
// The response contains only public OIDC config — never the client secret.
// Returns 404 if no tenant claims the email domain, 400 if the email is missing/malformed.
func (c *Controller) handleDiscoverTenant(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	email := r.URL.Query().Get("email")
	if email == "" {
		apiErr := api.BadRequestError(api.ErrCodeInvalidField, "email query parameter is required", map[string]any{
			"field": "email",
		})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	discovery, err := c.svc.DiscoverTenantByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrInvalidEmailFormat) {
			apiErr := api.BadRequestError(api.ErrCodeInvalidField, "malformed email address", map[string]any{
				"field": "email",
			})
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrTenantNotFound) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "no tenant found for the provided email domain", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "tenant discovery failed", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusOK, discovery)
}

// ─── Error mapping helpers ────────────────────────────────────────────────────

// handleSessionError maps service-layer session errors to structured HTTP responses.
func (c *Controller) handleSessionError(w http.ResponseWriter, r *http.Request, err error) {
	ctx := r.Context()

	switch {
	// Device flow — the client must keep polling; surface these as 202 Accepted
	// with a machine-readable code so CLI tooling can act on them.
	case errors.Is(err, ErrAuthorizationPending):
		api.JSON(ctx, w, c.logger, http.StatusAccepted, map[string]string{
			"code":    "authorization_pending",
			"message": "the user has not yet completed authorisation — continue polling",
		})

	case errors.Is(err, ErrSlowDown):
		api.JSON(ctx, w, c.logger, http.StatusAccepted, map[string]string{
			"code":    "slow_down",
			"message": "polling too frequently — increase the interval",
		})

	// Terminal device flow errors.
	case errors.Is(err, ErrAccessDenied):
		apiErr := api.ForbiddenError(api.ErrCodeForbidden, "the user denied the authorisation request", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)

	case errors.Is(err, ErrDeviceCodeExpired):
		apiErr := api.BadRequestError(api.ErrCodeInvalidField, "device code has expired — start a new device flow", map[string]any{
			"field": "device_code",
		})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)

	case errors.Is(err, ErrOIDCProviderUnavailable):
		api.ErrorResponse(ctx, w, c.logger, providerUnavailableError(), err)

	case errors.Is(err, ErrOIDCNotConfigured):
		apiErr := api.BadRequestError("oidc_not_configured",
			"federated authentication is not configured for this environment", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)

	// OIDC id_token grant errors.
	case errors.Is(err, ErrIDTokenInvalid):
		apiErr := api.UnauthorizedError(api.ErrCodeUnauthorized, "id_token verification failed — token may be expired, tampered with, or issued by an unexpected provider", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)

	case errors.Is(err, ErrClaimBindingMismatch):
		apiErr := api.ForbiddenError(api.ErrCodeForbidden, "the account is not a member of this tenant", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)

	case errors.Is(err, ErrTenantSwitchDenied):
		apiErr := api.ForbiddenError("tenant_switch_denied", "the account cannot switch to this tenant", eligibleDetails(err))
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)

	case errors.Is(err, ErrMultipleTenantsMatch):
		apiErr := api.ConflictError("multiple_tenants_match", "the account matches several tenants", eligibleDetails(err))
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)

	// Refresh token errors.
	case errors.Is(err, ErrRefreshTokenNotFound), errors.Is(err, ErrRefreshTokenRevoked):
		apiErr := api.UnauthorizedError(api.ErrCodeUnauthorized, "refresh token is invalid or has been revoked", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)

	case errors.Is(err, ErrRefreshTokenExpired):
		apiErr := api.UnauthorizedError(api.ErrCodeUnauthorized, "refresh token has expired — please sign in again", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)

	case errors.Is(err, ErrTokenRevoked):
		apiErr := api.UnauthorizedError(api.ErrCodeUnauthorized, "session has been revoked", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)

	case errors.Is(err, ErrSessionNotFound):
		apiErr := api.UnauthorizedError(api.ErrCodeUnauthorized, "session not found", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)

	default:
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to create session", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
	}
}

// providerUnavailableError answers for a known tenant whose identity provider
// cannot be reached.
func providerUnavailableError() *api.APIError {
	return api.ServiceUnavailableError("oidc_provider_unavailable",
		"the identity provider of this tenant cannot be reached; try again shortly", nil)
}

// eligibleDetails renders the eligible set a binding or switch error carries as
// the error details, with an empty list when there is none.
func eligibleDetails(err error) map[string]any {
	tenants := []EligibleTenant{}
	var tme *TenantMatchError
	if errors.As(err, &tme) && tme.Tenants != nil {
		tenants = tme.Tenants
	}
	return map[string]any{"tenants": tenants}
}
