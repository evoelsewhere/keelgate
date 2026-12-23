package skills

import (
	"context"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// marketplaceWriter is the write service surface the handlers use.
type marketplaceWriter interface {
	Create(ctx context.Context, tenantID string, req CreateMarketplaceRequest) (MarketplaceSummary, error)
	Update(ctx context.Context, tenantID, slug string, req UpdateMarketplaceRequest) (MarketplaceSummary, error)
	Delete(ctx context.Context, tenantID, slug string, confirmed bool) error
}

// MarketplaceController serves the Marketplace write API, which needs
// skills:marketplaces:write.
type MarketplaceController struct {
	writer     marketplaceWriter
	logger     logging.Logger
	middleware mw.MiddlewareHandler
}

// NewMarketplaceController protects every route like the read API.
func NewMarketplaceController(logger logging.Logger, writer marketplaceWriter, verifier *token.Verifier, eval policy.Evaluator, revoked mw.RevocationChecker) *MarketplaceController {
	return &MarketplaceController{writer: writer, logger: logger, middleware: publicMiddleware(logger, verifier, eval, revoked)}
}

// GroupedBy puts the routes under the public API prefix.
func (c *MarketplaceController) GroupedBy() string { return apiPrefix }

// Middleware returns the auth, delegation and scope chain.
func (c *MarketplaceController) Middleware() mw.MiddlewareHandler { return c.middleware }

// Boot registers the routes.
func (c *MarketplaceController) Boot(mux *api.Mux) {
	mux.Handle("POST /marketplaces", c.handleCreate)
	mux.Handle("PATCH /marketplaces/{slug}", c.handleUpdate)
	mux.Handle("DELETE /marketplaces/{slug}", c.handleDelete)
}

func (c *MarketplaceController) handleCreate(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantOf(w, r, c.logger)
	if !ok {
		return
	}
	var req CreateMarketplaceRequest
	if !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
		return
	}
	out, err := c.writer.Create(r.Context(), tenantID, req)
	if err != nil {
		respondError(w, r, c.logger, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusCreated, out)
}

func (c *MarketplaceController) handleUpdate(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantOf(w, r, c.logger)
	if !ok {
		return
	}
	var req UpdateMarketplaceRequest
	if !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
		return
	}
	out, err := c.writer.Update(r.Context(), tenantID, r.PathValue("slug"), req)
	if err != nil {
		respondError(w, r, c.logger, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, out)
}

func (c *MarketplaceController) handleDelete(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantOf(w, r, c.logger)
	if !ok {
		return
	}
	confirmed := r.URL.Query().Get("confirm") == "true"
	if err := c.writer.Delete(r.Context(), tenantID, r.PathValue("slug"), confirmed); err != nil {
		respondError(w, r, c.logger, err)
		return
	}
	api.NoBody(w, http.StatusNoContent)
}
