package identity

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// Scopes of the platform settings.
const (
	PlatformSettingsReadScope  = "platform:settings:read"
	PlatformSettingsWriteScope = "platform:settings:write"
)

// Error codes of the platform settings.
const (
	errCodeNotPlatformTenant = "not_platform_tenant"
	errCodeManagedByFile     = "managed_by_file"
	errCodeTooManyFiles      = "too_many_files"
)

// maxSettingBodyBytes holds the largest theme with every byte escaped.
const maxSettingBodyBytes = 6*platformsettings.MaxThemeBytes + 1024

// PlatformSettingsController serves the settings of the install under /identity.
type PlatformSettingsController struct {
	*Controller
	settings *PlatformSettings
	pauses   *RunPauses
	health   *PlatformHealth
	// lastBackupPath is where `migrate backup` notes the last backup of the install.
	lastBackupPath string
}

// NewPlatformSettingsController returns the controller, with the middleware of c.
func NewPlatformSettingsController(c *Controller, settings *PlatformSettings, pauses *RunPauses) *PlatformSettingsController {
	return &PlatformSettingsController{Controller: c, settings: settings, pauses: pauses, lastBackupPath: platformsettings.LastBackupPath}
}

// Boot registers the routes.
//
//	GET    /identity/platform-settings            Every setting, and the last backup (platform:settings:read).
//	PUT    /identity/platform-settings/{key}      Save a value (platform:settings:write).
//	DELETE /identity/platform-settings/{key}      Go back to the default (platform:settings:write).
//	POST   /identity/platform-settings/theme-assets  Store a file for the theme (platform:settings:write).
//	GET    /identity/platform-settings/run-pause  The pause of new runs and the runs at work (platform:settings:read).
//	PUT    /identity/platform-settings/run-pause  Pause new runs (platform:settings:write).
//	DELETE /identity/platform-settings/run-pause  End the pause (platform:settings:write).
//	GET    /identity/platform-settings/service-health  How the services and what they stand on answer (platform:settings:read).
//	GET    /identity/run-pause                    The pause of new runs, for everybody who is signed in.
//	GET    /identity/appearance                   Product name and theme, for the sign-in page (no sign-in).
//	GET    /identity/theme-assets/{name}          A stored file of the theme, for the sign-in page (no sign-in).
//	GET    /identity/internal/platform-settings   The saved values (config-sync only).
func (c *PlatformSettingsController) Boot(mux *api.Mux) {
	mux.Handle("GET /appearance", c.handleAppearance)
	mux.Handle("GET /theme-assets/{name}", c.handleThemeAsset)
	directory := c.directoryChain()
	mux.HandleWithMiddleware("GET /platform-settings", directory, c.handleList)
	mux.HandleWithMiddleware("PUT /platform-settings/{key}", directory, c.handlePut)
	mux.HandleWithMiddleware("DELETE /platform-settings/{key}", directory, c.handleReset)
	mux.HandleWithMiddleware("POST /platform-settings/theme-assets", directory, c.handleUploadThemeAsset)
	mux.HandleWithMiddleware("GET /platform-settings/run-pause", directory, c.handleRunPauseOverview)
	mux.HandleWithMiddleware("PUT /platform-settings/run-pause", directory, c.handlePauseRuns)
	mux.HandleWithMiddleware("DELETE /platform-settings/run-pause", directory, c.handleEndRunPause)
	mux.HandleWithMiddleware("GET /platform-settings/service-health", directory, c.handleHealthOverview)
	mux.HandleWithMiddleware("GET /run-pause", directory, c.handleRunPause)
	// The ingress refuses the /api/v1/identity/internal/ prefix.
	config := mw.MiddlewareChain(c.svc.AuthMiddleware(c.logger), mw.RequireSystemCaller(c.logger, declarative.ConfigComponent))
	mux.HandleWithMiddleware("GET /internal/platform-settings", config, c.handleSaved)
}

// settingsResponse is the body of GET /identity/platform-settings.
type settingsResponse struct {
	Settings []SettingView `json:"settings"`
	// LastBackup is null when no backup was made.
	LastBackup *platformsettings.LastBackup `json:"last_backup"`
}

// putSettingRequest is the body of PUT /identity/platform-settings/{key}.
type putSettingRequest struct {
	Value json.RawMessage `json:"value"`
	// Version is the one the person saw.
	Version *int64 `json:"version"`
}

// claims returns the verified claims, or writes a 401.
func (c *PlatformSettingsController) claims(w http.ResponseWriter, r *http.Request) (*token.PlatformClaims, bool) {
	claims, ok := token.ClaimsFromContext(r.Context())
	if !ok {
		api.ErrorResponse(r.Context(), w, c.logger, api.UnauthorizedError(api.ErrCodeUnauthorized, "unauthorized", nil), nil)
	}
	return claims, ok
}

func (c *PlatformSettingsController) handleList(w http.ResponseWriter, r *http.Request) {
	claims, ok := c.claims(w, r)
	if !ok {
		return
	}
	settings, err := c.settings.List(r.Context(), claims.Keelgate.TenantID)
	if err != nil {
		c.settingError(w, r, err)
		return
	}
	backup, err := platformsettings.ReadLastBackup(c.lastBackupPath)
	if err != nil {
		c.logger.Warn(r.Context(), "cannot read when the last backup was made", logging.Field{Key: "error", Value: err.Error()})
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, settingsResponse{Settings: settings, LastBackup: backup})
}

func (c *PlatformSettingsController) handlePut(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := c.claims(w, r)
	if !ok {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSettingBodyBytes))
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.PayloadTooLargeError(api.ErrCodePayloadTooLarge, "request body too large", nil), err)
		return
	}
	// The decoder would replace bytes that are no UTF-8, which would save another theme than the one sent.
	if !utf8.Valid(body) {
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeInvalidJSON, "request body must be UTF-8", nil), nil)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	var req putSettingRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	if len(req.Value) == 0 || req.Version == nil {
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeMissingField, "value and version are required", nil), nil)
		return
	}
	view, err := c.settings.Put(ctx, claims.Keelgate.TenantID, claims.Subject, r.PathValue("key"), req.Value, *req.Version)
	if err != nil {
		c.settingError(w, r, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, view)
}

func (c *PlatformSettingsController) handleReset(w http.ResponseWriter, r *http.Request) {
	claims, ok := c.claims(w, r)
	if !ok {
		return
	}
	view, err := c.settings.Reset(r.Context(), claims.Keelgate.TenantID, claims.Subject, r.PathValue("key"))
	if err != nil {
		c.settingError(w, r, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, view)
}

func (c *PlatformSettingsController) handleAppearance(w http.ResponseWriter, r *http.Request) {
	appearance, err := c.settings.Appearance(r.Context())
	if err != nil {
		c.settingError(w, r, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, appearance)
}

func (c *PlatformSettingsController) handleUploadThemeAsset(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := c.claims(w, r)
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxThemeFontBytes))
	if err != nil {
		apiErr := api.ValidationError(api.ErrCodeInvalidField, "the file did not arrive whole", nil)
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			apiErr = api.PayloadTooLargeError(api.ErrCodePayloadTooLarge, "the file is larger than 2 MB", nil)
		}
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	view, err := c.settings.UploadThemeAsset(ctx, claims.Keelgate.TenantID, claims.Subject, data)
	if err != nil {
		c.settingError(w, r, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusCreated, view)
}

// themeAssetPolicy is for a person who opens the address of an SVG: nothing runs, loads or is sent from it.
const themeAssetPolicy = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox"

func (c *PlatformSettingsController) handleThemeAsset(w http.ResponseWriter, r *http.Request) {
	asset, err := c.settings.ThemeAsset(r.Context(), r.PathValue("name"))
	if err != nil {
		c.settingError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", asset.ContentType)
	h.Set("Content-Length", strconv.Itoa(len(asset.Content)))
	h.Set("Content-Security-Policy", themeAssetPolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	// The name is the hash of the bytes. A font is always a cross-origin request, and nothing here is private.
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("Access-Control-Allow-Origin", "*")
	if _, err := io.Copy(w, bytes.NewReader(asset.Content)); err != nil {
		c.logger.Debug(r.Context(), "theme asset stopped", logging.Field{Key: "error", Value: err.Error()})
	}
}

func (c *PlatformSettingsController) handleSaved(w http.ResponseWriter, r *http.Request) {
	values, err := c.settings.Saved(r.Context())
	if err != nil {
		c.settingError(w, r, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, http.StatusOK, values)
}

func (c *PlatformSettingsController) settingError(w http.ResponseWriter, r *http.Request, err error) {
	ctx := r.Context()
	var apiErr *api.APIError
	var internal error
	switch {
	case errors.Is(err, ErrNotPlatformTenant):
		apiErr = api.ForbiddenError(errCodeNotPlatformTenant, ErrNotPlatformTenant.Error(), map[string]any{"field": "spec.managesPlatform"})
	case errors.Is(err, declarative.ErrAPIAuthoringDisabled):
		apiErr = api.ForbiddenError(api.ErrCodeAPIAuthoringDisabled, declarative.ErrAPIAuthoringDisabled.Error(), nil)
	case errors.Is(err, ErrSettingFromFile):
		apiErr = api.ConflictError(errCodeManagedByFile, ErrSettingFromFile.Error(), nil)
	case errors.Is(err, ErrSettingVersion):
		apiErr = api.ConflictError(api.ErrCodeConflict, ErrSettingVersion.Error(), nil)
	case errors.Is(err, ErrThemeAssetsFull):
		apiErr = api.ConflictError(errCodeTooManyFiles, ErrThemeAssetsFull.Error(), nil)
	case errors.Is(err, ErrThemeAssetUnknown):
		apiErr = api.NotFoundError(api.ErrCodeResourceNotFound, ErrThemeAssetUnknown.Error(), nil)
	case errors.Is(err, ErrSettingUnknown):
		apiErr = api.NotFoundError(api.ErrCodeResourceNotFound, ErrSettingUnknown.Error(), nil)
	case errors.Is(err, platformsettings.ErrInvalid):
		apiErr = api.ValidationError(api.ErrCodeInvalidField, err.Error(), map[string]any{"field": "value"})
	default:
		apiErr, internal = api.InternalError(api.ErrCodeInternalError, "failed to handle the platform settings", nil), err
	}
	api.ErrorResponse(ctx, w, c.logger, apiErr, internal)
}
