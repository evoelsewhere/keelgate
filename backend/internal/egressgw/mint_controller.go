package egressgw

import (
	"errors"
	"net/http"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	platformtoken "github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

const (
	toolGatewayCaller      = "tool-gateway"
	keelgateTriggersCaller = "keelgate-triggers"
	keelgateAgentsCaller   = "keelgate-agents"
)

// mintCallers are the only SYSTEM components the mint endpoint answers: the
// tool-gateway for MCP servers, keelgate-triggers for feedback writes and keelgate-agents to read a repository a
// person may read, for suggestions.
var mintCallers = []string{toolGatewayCaller, keelgateTriggersCaller, keelgateAgentsCaller}

// mintGrant is what one caller may mint. narrowTo, when set, lists the GitHub App
// permissions the caller must ask from, keeping it off the whole ceiling.
type mintGrant struct {
	adapters map[credentials.AdapterType]bool
	narrowTo map[string]string
}

// mintGrants binds each caller to the adapters and permissions it uses.
var mintGrants = map[string]mintGrant{
	toolGatewayCaller: {adapters: map[credentials.AdapterType]bool{credentials.AdapterGitHubApp: true}},
	keelgateTriggersCaller: {
		adapters: map[credentials.AdapterType]bool{credentials.AdapterGitHubApp: true, credentials.AdapterSlackBot: true},
		narrowTo: github.FeedbackPermissions,
	},
	keelgateAgentsCaller: {
		adapters: map[credentials.AdapterType]bool{credentials.AdapterGitHubApp: true},
		narrowTo: map[string]string{"contents": "read", "metadata": "read"},
	},
}

// callerOf names the verified SYSTEM component that sent r, or "".
func callerOf(r *http.Request) string {
	claims, ok := platformtoken.ClaimsFromContext(r.Context())
	if !ok || claims == nil {
		return ""
	}
	return claims.Keelgate.DisplayName
}

// errMintNotGranted is the refusal of a mint outside the caller's grant.
var errMintNotGranted = errors.New("the caller may not mint this token")

// allows reports whether the grant admits a mint of adapter with permissions. A
// narrowed caller names some of its list, or none for a bot token.
func (g mintGrant) allows(adapter credentials.AdapterType, permissions map[string]string) bool {
	if !g.adapters[adapter] {
		return false
	}
	if g.narrowTo == nil {
		return true
	}
	if adapter != credentials.AdapterGitHubApp {
		return len(permissions) == 0
	}
	if len(permissions) == 0 {
		return false
	}
	for key, level := range permissions {
		if g.narrowTo[key] != level {
			return false
		}
	}
	return true
}

// MintController serves POST /internal/connections/{name}/token. It returns a
// credential minted from an integration's connection, and the connection's
// secret stays in this process.
type MintController struct {
	connRegistry connLister
	registry     *AdapterRegistry
	verifier     *platformtoken.Verifier
	logger       logging.Logger
}

// NewMintController constructs the internal mint controller.
func NewMintController(connRegistry connLister, registry *AdapterRegistry, verifier *platformtoken.Verifier, logger logging.Logger) *MintController {
	return &MintController{connRegistry: connRegistry, registry: registry, verifier: verifier, logger: logger}
}

// GroupedBy returns the route group prefix for this controller.
func (c *MintController) GroupedBy() string { return "" }

// Middleware admits the platform token of a mintCallers component and no other caller.
func (c *MintController) Middleware() mw.MiddlewareHandler {
	return mw.MiddlewareChain(mw.AuthMiddleware(c.verifier, c.logger), mw.RequireSystemCaller(c.logger, mintCallers...))
}

// Boot registers the mint route.
func (c *MintController) Boot(mux *api.Mux) {
	mux.Handle("POST /internal/connections/{name}/token", c.handleMint)
	mux.Handle("POST /internal/connections/{name}/check", c.handleCheck)
}

type mintRequest struct {
	TenantID string `json:"tenant_id"`
	// Permissions narrows a GitHub App token to these permissions, or is empty
	// for the connection's whole ceiling.
	Permissions map[string]string `json:"permissions,omitempty"`
}

type mintResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// connectionOf returns the tenant's connection the path names. It answers the request and returns nil when there is
// none, or when it is standalone.
func (c *MintController) connectionOf(w http.ResponseWriter, r *http.Request, tenantID string) *credentials.Connection {
	ctx := r.Context()
	if tenantID == "" {
		api.ErrorResponse(ctx, w, c.logger,
			api.ValidationError(api.ErrCodeMissingField, "tenant_id is required", nil), nil)
		return nil
	}
	name := r.PathValue("name")
	conns, err := c.connRegistry.ListByTenant(ctx, tenantID)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger,
			api.InternalError(api.ErrCodeInternalError, "failed to list connections", nil), err)
		return nil
	}
	var conn *credentials.Connection
	for _, cn := range conns {
		if cn != nil && cn.Name == name {
			conn = cn
			break
		}
	}
	if conn == nil {
		api.ErrorResponse(ctx, w, c.logger,
			api.NotFoundError(api.ErrCodeResourceNotFound, "connection not found", nil), nil)
		return nil
	}
	if conn.Integration == "" {
		api.ErrorResponse(ctx, w, c.logger,
			api.ForbiddenError(api.ErrCodeForbidden, "connection does not belong to an integration", nil), nil)
		return nil
	}
	return conn
}

// handleMint returns a token for the connection, narrowed to the requested
// permissions when the request names any. It serves only a
// connection an Integration projects: a standalone connection belongs to no
// integration whose components may hold its credential.
func (c *MintController) handleMint(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req mintRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	conn := c.connectionOf(w, r, req.TenantID)
	if conn == nil {
		return
	}
	caller := callerOf(r)
	if !mintGrants[caller].allows(conn.Adapter, req.Permissions) {
		api.ErrorResponse(ctx, w, c.logger,
			api.ForbiddenError(api.ErrCodeForbidden, "the caller may not mint this token", nil), errMintNotGranted)
		return
	}
	minter, err := c.open(conn)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger,
			api.ConflictError(api.ErrCodeConflict, "connection cannot mint a standalone token", nil), err)
		return
	}
	cred, err := minter.MintStandalone(ctx, req.Permissions)
	if err != nil {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to mint the connection token", nil)
		switch {
		case errors.Is(err, credentials.ErrPermissionAboveCeiling):
			apiErr = api.ConflictError(api.ErrCodeConflict, "a requested permission is above the connection's ceiling", nil)
		case errors.Is(err, credentials.ErrCredentialScopeRejected):
			apiErr = api.ConflictError(api.ErrCodeConflict, "the upstream refused the connection's permissions", nil)
		}
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	c.logger.Info(ctx, "returned a connection token",
		logging.Field{Key: "caller", Value: caller},
		logging.Field{Key: "tenant_id", Value: conn.TenantID},
		logging.Field{Key: "connection", Value: conn.Name},
		logging.Field{Key: "integration", Value: conn.Integration},
		logging.Field{Key: "expires_at", Value: cred.ExpiresAt.UTC().Format(time.RFC3339)},
	)
	w.Header().Set("Cache-Control", "no-store")
	api.JSON(ctx, w, c.logger, http.StatusOK, mintResponse{Token: cred.Token, ExpiresAt: cred.ExpiresAt})
}

// errNoCheck is returned for an adapter whose connector has no Checker.
var errNoCheck = errors.New("adapter has no check")

// errNoStandaloneMint is returned for an adapter that mints only for a classified request.
var errNoStandaloneMint = errors.New("adapter has no standalone mint")

// open binds the connection's adapter and returns its standalone mint.
func (c *MintController) open(conn *credentials.Connection) (credentials.StandaloneMinter, error) {
	adapter, ok := c.registry.Lookup(conn.Adapter)
	if !ok {
		return nil, credentials.ErrUnsupportedAdapter
	}
	connector, err := adapter.Open(*conn)
	if err != nil {
		return nil, err
	}
	minter, ok := connector.(credentials.StandaloneMinter)
	if !ok {
		return nil, errNoStandaloneMint
	}
	return minter, nil
}
