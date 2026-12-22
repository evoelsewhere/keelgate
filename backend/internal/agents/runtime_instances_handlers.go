package agents

import (
	"context"
	"errors"
	"net/http"
	"net/netip"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// Components of the platform that read the instance registry: the enforcement proxy, which runs as the
// egress-gateway binary in host mode, and the identity service, which checks the instance the proxy names before it
// exchanges it for a token. The names are the SYSTEM principals the identity service issues.
const (
	ProxyComponent         = "proxy"
	EgressGatewayComponent = "egress-gateway"
	IdentityComponent      = "identity"
)

// instanceLookup is what the registry endpoint reads.
type instanceLookup interface {
	LookupInstance(ctx context.Context, tenantID string, addr netip.Addr) (dockerruntime.Record, error)
}

// RuntimeInstanceView is the body of GET /internal/runtime/instances. The enforcement proxy depends on this shape
// (internal/platform/clients/agents).
type RuntimeInstanceView struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenant_id"`
	Kind        string `json:"kind"`
	AgentTypeID string `json:"agent_type_id"`
	RunID       string `json:"run_id"`
	Addr        string `json:"addr"`
	State       string `json:"state"`
	Generation  int64  `json:"generation"`
}

// RuntimeInstancesController serves the instance registry to the enforcement proxy:
//
//	GET /internal/runtime/instances?tenant=<id>&addr=<ip>
//
// It answers 200 with the instance at that address of that tenant, 400 for a missing or malformed parameter and 404
// when no live instance holds the address. Only the proxy and the identity service may call it.
type RuntimeInstancesController struct {
	lookup   instanceLookup
	verifier *token.Verifier
	logger   logging.Logger
}

// NewRuntimeInstancesController builds the controller.
func NewRuntimeInstancesController(lookup instanceLookup, verifier *token.Verifier, logger logging.Logger) *RuntimeInstancesController {
	return &RuntimeInstancesController{lookup: lookup, verifier: verifier, logger: logger}
}

// GroupedBy implements api.Controller.
func (c *RuntimeInstancesController) GroupedBy() string { return "" }

// Middleware verifies the platform token and admits only the proxy and the identity service.
func (c *RuntimeInstancesController) Middleware() mw.MiddlewareHandler {
	return mw.MiddlewareChain(mw.AuthMiddleware(c.verifier, c.logger), mw.RequireSystemCaller(c.logger, ProxyComponent, EgressGatewayComponent, IdentityComponent))
}

// Boot implements api.Controller.
func (c *RuntimeInstancesController) Boot(mux *api.Mux) {
	mux.Handle("GET /internal/runtime/instances", c.handleLookup)
}

func (c *RuntimeInstancesController) handleLookup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenant := r.URL.Query().Get("tenant")
	rawAddr := r.URL.Query().Get("addr")
	if tenant == "" || rawAddr == "" {
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeMissingField, "tenant and addr are required", nil), nil)
		return
	}
	addr, err := netip.ParseAddr(rawAddr)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeInvalidField, "addr is not an IP address", nil), nil)
		return
	}
	rec, err := c.lookup.LookupInstance(ctx, tenant, addr.Unmap())
	if errors.Is(err, dockerruntime.ErrNoRecord) {
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "no runtime instance holds this address", nil), nil)
		return
	}
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "look up runtime instance", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, RuntimeInstanceView{
		ID: rec.ID, TenantID: rec.TenantID, Kind: string(rec.Kind), AgentTypeID: rec.AgentTypeID, RunID: rec.RunID,
		Addr: rec.Addr.String(), State: string(rec.State), Generation: rec.Generation,
	})
}
