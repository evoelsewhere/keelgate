package declarative

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// ConfigComponent is the SYSTEM principal name the platform token of the
// config command (keelgate apply) carries. It is the only caller the endpoints admit.
const ConfigComponent = "config"

// Controller serves the declared-item endpoints for the kinds a service owns:
//
//	POST   /internal/declared/{kind}
//	DELETE /internal/declared/{kind}/{tenant}/{name}
//	GET    /internal/declared/{kind}/{tenant}
//	GET    /internal/declared/{kind}/{tenant}/{name}
//	POST   /internal/declared/{kind}/{tenant}/release
//	GET    /internal/declared/{kind}/{tenant}/{id}/export
//	POST   /internal/declared/{kind}/{tenant}/{id}/change
//
// Paths sit under the service's base path. Only the config command may call them, and an importer the items of its
// imports.
type Controller struct {
	appliers map[string]Applier
	auth     mw.Middleware
	logger   logging.Logger
	// importer is the component that may write the items of imports from a repository, "" for none.
	importer string
	// events records an apply that was not projected. Nil records nothing.
	events *storage.Pool
}

// NewController returns a Controller serving one Applier per kind, keyed by
// the Kind constants.
func NewController(verifier *token.Verifier, logger logging.Logger, appliers map[string]Applier) *Controller {
	return &Controller{appliers: appliers, auth: mw.AuthMiddleware(verifier, logger), logger: logger}
}

// WithEvents records declarative.resource.failed.v1 for every apply whose
// result is not Projected.
func (c *Controller) WithEvents(pool *storage.Pool) *Controller {
	c.events = pool
	return c
}

// WithImporter lets the component write items of the kinds that are ImportAppliers, as items of an import from a
// repository only: nothing that a file or the console owns, and always with the import's terms.
func (c *Controller) WithImporter(component string) *Controller {
	c.importer = component
	return c
}

// GroupedBy implements api.Controller.
func (c *Controller) GroupedBy() string { return "" }

// Middleware verifies the platform token and admits only the config command and the importer.
func (c *Controller) Middleware() mw.MiddlewareHandler {
	callers := []string{ConfigComponent}
	if c.importer != "" {
		callers = append(callers, c.importer)
	}
	return mw.MiddlewareChain(c.auth, mw.RequireSystemCaller(c.logger, callers...))
}

func (c *Controller) importing(ctx context.Context) bool {
	return c.importer != "" && mw.IsSystemCaller(ctx, c.importer)
}

// refuseImport writes a 403 when the importer may not make the call, and reports that it did.
func (c *Controller) refuseImport(w http.ResponseWriter, r *http.Request, allowed bool) bool {
	if !c.importing(r.Context()) || allowed {
		return false
	}
	api.ErrorResponse(r.Context(), w, c.logger, api.ForbiddenError(api.ErrCodeForbidden, "an import writes the items of its repository only", nil), nil)
	return true
}

// Boot implements api.Controller.
func (c *Controller) Boot(mux *api.Mux) {
	mux.Handle("POST /internal/declared/{kind}", c.handleApply)
	mux.Handle("DELETE /internal/declared/{kind}/{tenant}/{name}", c.handleDelete)
	mux.Handle("GET /internal/declared/{kind}/{tenant}", c.handleList)
	mux.Handle("GET /internal/declared/{kind}/{tenant}/{name}", c.handleHolder)
	mux.Handle("GET /internal/declared/{kind}/{tenant}/{id}/export", c.handleExport)
	mux.Handle("POST /internal/declared/{kind}/{tenant}/{id}/change", c.handleChange)
	mux.Handle("POST /internal/declared/{kind}/{tenant}/release", c.handleRelease)
}

// applier returns the Applier for the request's kind, or writes a 404.
func (c *Controller) applier(w http.ResponseWriter, r *http.Request) (Applier, bool) {
	a, ok := c.appliers[r.PathValue("kind")]
	if !ok {
		api.ErrorResponse(r.Context(), w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "this service owns no such kind", nil), nil)
	}
	return a, ok
}

func (c *Controller) handleApply(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, ok := c.applier(w, r)
	if !ok {
		return
	}
	var item Item
	if !api.DecodeJSON(ctx, r, w, c.logger, &item) {
		return
	}
	if item.TenantID == "" || item.Namespace == "" || item.Name == "" || item.UID == "" || len(item.Spec) == 0 || string(item.Spec) == "null" {
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeMissingField, "tenant_id, namespace, name, uid and spec are required", nil), nil)
		return
	}
	_, holds := a.(ImportApplier)
	if c.refuseImport(w, r, holds && IsRepositoryUID(item.UID) && item.Import != nil) {
		return
	}
	res, err := a.Apply(ctx, item)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "apply declared item", nil), err)
		return
	}
	c.recordFailure(r, item, res)
	api.JSON(ctx, w, c.logger, http.StatusOK, res)
}

// recordFailure records an apply that was not projected, once per resource
// generation and outcome. Platform-wide kinds record nothing.
func (c *Controller) recordFailure(r *http.Request, item Item, res Result) {
	if c.events == nil || res.Outcome == OutcomeProjected || item.TenantID == PlatformTenant {
		return
	}
	ctx := r.Context()
	kind := r.PathValue("kind")
	key := fmt.Sprintf("%s/%d/%s", item.UID, item.Generation, res.Outcome)
	err := events.PublishOnce(ctx, c.events, key, events.Event{
		Type: events.DeclaredResourceFailed, Tenant: item.TenantID, Subject: "declared/" + kind + "/" + item.Name,
		Entity: events.DeclaredResourcePayload{
			Kind: kind, Namespace: item.Namespace, Name: item.Name,
			Generation: item.Generation, Outcome: res.Outcome,
		},
	})
	if err != nil {
		c.logger.Error(ctx, "failed to record declared resource failure",
			logging.Field{Key: "kind", Value: kind},
			logging.Field{Key: "name", Value: item.Name},
			logging.Field{Key: "error", Value: err.Error()},
		)
	}
}

func (c *Controller) handleDelete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, ok := c.applier(w, r)
	if !ok {
		return
	}
	if c.importing(ctx) {
		held, err := holderOf(ctx, a, r.PathValue("tenant"), r.PathValue("name"))
		if err != nil {
			api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "look up declared item", nil), err)
			return
		}
		if c.refuseImport(w, r, !held.Exists || IsRepositoryUID(held.UID)) {
			return
		}
	}
	err := a.Delete(ctx, r.PathValue("tenant"), r.PathValue("name"))
	switch {
	case errors.Is(err, ErrInUse):
		api.ErrorResponse(ctx, w, c.logger, api.ConflictError(api.ErrCodeConflict, ErrInUse.Error(), nil), err)
		return
	case err != nil:
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "delete declared item", nil), err)
		return
	}
	api.NoBody(w, http.StatusNoContent)
}

// holderOf is who holds the name. A kind that no import can hold has no answer.
func holderOf(ctx context.Context, a Applier, tenantID, name string) (Holding, error) {
	ia, ok := a.(ImportApplier)
	if !ok {
		return Holding{Exists: true}, nil
	}
	return ia.Holder(ctx, tenantID, name)
}

func (c *Controller) handleHolder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, ok := c.applier(w, r)
	if !ok {
		return
	}
	held, err := holderOf(ctx, a, r.PathValue("tenant"), r.PathValue("name"))
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "look up declared item", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, held)
}

func (c *Controller) handleExport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, ok := c.applier(w, r)
	if !ok {
		return
	}
	ia, holds := a.(ImportApplier)
	if !holds {
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "a repository cannot hold this kind", nil), nil)
		return
	}
	out, err := ia.Export(ctx, r.PathValue("tenant"), r.PathValue("id"))
	c.itemAnswer(ctx, w, out, err)
}

func (c *Controller) handleChange(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, ok := c.applier(w, r)
	if !ok {
		return
	}
	var change Change
	if !api.DecodeJSON(ctx, r, w, c.logger, &change) {
		return
	}
	ia, holds := a.(ImportApplier)
	if !holds {
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "a repository cannot hold this kind", nil), nil)
		return
	}
	out, err := ia.Change(ctx, r.PathValue("tenant"), r.PathValue("id"), change)
	c.itemAnswer(ctx, w, out, err)
}

func (c *Controller) itemAnswer(ctx context.Context, w http.ResponseWriter, out any, err error) {
	switch {
	case errors.Is(err, ErrNoItem):
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, ErrNoItem.Error(), nil), nil)
	case err != nil:
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "read a declared item", nil), err)
	default:
		api.JSON(ctx, w, c.logger, http.StatusOK, out)
	}
}

// ReleaseRequest is the body of the release endpoint.
type ReleaseRequest struct {
	// UIDs is what the UIDs of the items start with, which RepositoryUIDs returns.
	UIDs string `json:"uids"`
}

func (c *Controller) handleRelease(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, ok := c.applier(w, r)
	if !ok {
		return
	}
	var req ReleaseRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	ia, holds := a.(ImportApplier)
	if !holds || !NamesImport(req.UIDs) {
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeInvalidField, "uids must name the items of one import", nil), nil)
		return
	}
	if err := ia.Release(ctx, r.PathValue("tenant"), req.UIDs); err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "release declared items", nil), err)
		return
	}
	api.NoBody(w, http.StatusNoContent)
}

// listResponse is the body of the list endpoint.
type listResponse struct {
	Items []Declared `json:"items"`
}

func (c *Controller) handleList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, ok := c.applier(w, r)
	if !ok {
		return
	}
	items, err := a.List(ctx, r.PathValue("tenant"))
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "list declared items", nil), err)
		return
	}
	if items == nil {
		items = []Declared{}
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, listResponse{Items: items})
}
