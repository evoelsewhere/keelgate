package agents

import (
	"context"
	"errors"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// The write routes of the sandbox images. No request body is logged: it may carry a registry password.

// maxImageBody bounds a request body.
const maxImageBody = 32 << 10

// SetConsoleImages adds the routes that add, change, check and delete sandbox images.
func (c *Controller) SetConsoleImages(images *ConsoleImages) { c.images = images }

func (c *Controller) bootImageWrites(mux *api.Mux) {
	if c.images == nil {
		return
	}
	mux.Handle("POST /api/v1/sandbox-images", c.handleCreateImage)
	mux.Handle("POST /api/v1/sandbox-images/check", c.handleCheckReference)
	mux.Handle("PATCH /api/v1/sandbox-images/{name}", c.handleUpdateImage)
	mux.Handle("POST /api/v1/sandbox-images/{name}/check", c.handleRecheckImage)
	mux.Handle("DELETE /api/v1/sandbox-images/{name}", c.handleDeleteImage)
}

// consoleWriter returns the tenant and principal of a write, or answers 401.
func consoleWriter(w http.ResponseWriter, r *http.Request, logger logging.Logger) (tenantID, principalID string, ok bool) {
	ctx := r.Context()
	claims, ok := token.ClaimsFromContext(ctx)
	if !ok || claims.Keelgate.TenantID == "" || claims.Subject == "" {
		api.ErrorResponse(ctx, w, logger, api.UnauthorizedError(api.ErrCodeUnauthorized, "missing tenant in token", nil), nil)
		return "", "", false
	}
	return claims.Keelgate.TenantID, claims.Subject, true
}

// ImageWritten is the answer to a write of an image.
type ImageWritten struct {
	Name    string `json:"name"`
	Image   string `json:"image"`
	Digest  string `json:"digest,omitempty"`
	Valid   bool   `json:"valid"`
	Problem string `json:"problem,omitempty"`
	Version int64  `json:"version"`
	// ReadProblem says why a check could not read the registry. The pinned digest then stays in use.
	ReadProblem string `json:"read_problem,omitempty"`
}

func imageWritten(rec sandboximages.Record) ImageWritten {
	img := rec.SandboxImage()
	out := ImageWritten{Name: rec.Name, Image: rec.Spec.Image, Digest: rec.Status.Digest, Valid: img.Valid(), Version: rec.Version}
	if !out.Valid {
		out.Problem = sandboxImageProblem(img)
	}
	return out
}

func (c *Controller) imageRequest(w http.ResponseWriter, r *http.Request) (ImageRequest, string, string, bool) {
	var req ImageRequest
	tenantID, principalID, ok := consoleWriter(w, r, c.logger)
	if !ok {
		return req, "", "", false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxImageBody)
	return req, tenantID, principalID, api.DecodeJSON(r.Context(), r, w, c.logger, &req)
}

// imageRefused answers a failed write of an image.
func (c *Controller) imageRefused(ctx context.Context, w http.ResponseWriter, err error) {
	if declarative.WriteRefusal(ctx, w, c.logger, err) {
		return
	}
	var apiErr *api.APIError
	var inUse *imageInUseError
	var logged error
	switch {
	case errors.As(err, &apiErr):
	case errors.As(err, &inUse):
		apiErr = api.ConflictError(errCodeImageInUse, inUse.Error(), map[string]any{"environments": inUse.Environments})
	case errors.Is(err, errImageVersion):
		apiErr = api.ConflictError(api.ErrCodeConflict, err.Error(), nil)
	case errors.Is(err, ErrNotFound):
		apiErr = api.NotFoundError(api.ErrCodeResourceNotFound, "sandbox image not found", nil)
	default:
		apiErr, logged = api.InternalError(api.ErrCodeInternalError, "failed to write the sandbox image", nil), err
	}
	api.ErrorResponse(ctx, w, c.logger, apiErr, logged)
}

func (c *Controller) handleCreateImage(w http.ResponseWriter, r *http.Request) {
	req, tenantID, principalID, ok := c.imageRequest(w, r)
	if !ok {
		return
	}
	rec, err := c.images.Create(r.Context(), tenantID, principalID, req)
	if err != nil {
		c.imageRefused(r.Context(), w, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusCreated, imageWritten(rec))
}

func (c *Controller) handleCheckReference(w http.ResponseWriter, r *http.Request) {
	req, tenantID, _, ok := c.imageRequest(w, r)
	if !ok {
		return
	}
	out, err := c.images.Check(r.Context(), tenantID, req)
	if err != nil {
		c.imageRefused(r.Context(), w, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, out)
}

func (c *Controller) handleUpdateImage(w http.ResponseWriter, r *http.Request) {
	req, tenantID, principalID, ok := c.imageRequest(w, r)
	if !ok {
		return
	}
	rec, err := c.images.Update(r.Context(), tenantID, principalID, r.PathValue("name"), req)
	if err != nil {
		c.imageRefused(r.Context(), w, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, imageWritten(rec))
}

func (c *Controller) handleRecheckImage(w http.ResponseWriter, r *http.Request) {
	tenantID, principalID, ok := consoleWriter(w, r, c.logger)
	if !ok {
		return
	}
	rec, readProblem, err := c.images.Recheck(r.Context(), tenantID, principalID, r.PathValue("name"))
	if err != nil {
		c.imageRefused(r.Context(), w, err)
		return
	}
	out := imageWritten(rec)
	out.ReadProblem = readProblem
	api.JSON(r.Context(), w, c.logger, http.StatusOK, out)
}

func (c *Controller) handleDeleteImage(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := consoleWriter(w, r, c.logger)
	if !ok {
		return
	}
	if err := c.images.Delete(r.Context(), tenantID, r.PathValue("name")); err != nil {
		c.imageRefused(r.Context(), w, err)
		return
	}
	api.NoBody(w, http.StatusNoContent)
}
