package skills

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

// sourceManager is the source service surface the handlers use.
type sourceManager interface {
	List(ctx context.Context, tenantID string) (ListSourcesResponse, error)
	Get(ctx context.Context, tenantID, slug string) (SourceDetail, error)
	CreateDraft(ctx context.Context, tenantID string, actor Actor, req CreateDraftRequest) (DraftView, error)
	CreateUpload(ctx context.Context, tenantID string, actor Actor, upload Upload) (DraftView, error)
	GetDraft(ctx context.Context, tenantID string, actor Actor, id string) (DraftView, error)
	GetDraftPlugin(ctx context.Context, tenantID string, actor Actor, id, name string) (DraftPluginView, error)
	GetDraftFile(ctx context.Context, tenantID string, actor Actor, id, plugin, skill, file string) (SkillFileContent, error)
	Accept(ctx context.Context, tenantID string, actor Actor, id string, req AcceptRequest) (AcceptResponse, error)
	Check(ctx context.Context, tenantID string, actor Actor, slug string) (CheckResponse, error)
	Update(ctx context.Context, tenantID string, actor Actor, slug string, req UpdateSourceRequest) (SourceDetail, error)
	Delete(ctx context.Context, tenantID, slug string) error
	DeleteUpload(ctx context.Context, tenantID string, actor Actor, name string) error
}

// skillArchiver packs a skill for download. *Service implements it.
type skillArchiver interface {
	Archive(ctx context.Context, tenantID, slug, path string) ([]byte, error)
}

// SourceController serves the source, draft and upload API. Reading a source
// needs skills:read and everything else skills:write.
type SourceController struct {
	service    sourceManager
	archiver   skillArchiver
	plugins    pluginManager
	logger     logging.Logger
	middleware mw.MiddlewareHandler
}

// NewSourceController protects every route like the Marketplace API.
func NewSourceController(logger logging.Logger, service interface {
	sourceManager
	pluginManager
}, archiver skillArchiver, verifier *token.Verifier, eval policy.Evaluator, revoked mw.RevocationChecker) *SourceController {
	return &SourceController{service: service, plugins: service, archiver: archiver, logger: logger, middleware: publicMiddleware(logger, verifier, eval, revoked)}
}

// GroupedBy puts the routes under the public API prefix.
func (c *SourceController) GroupedBy() string { return apiPrefix }

// Middleware returns the auth, delegation and scope chain.
func (c *SourceController) Middleware() mw.MiddlewareHandler { return c.middleware }

// Boot registers the routes.
func (c *SourceController) Boot(mux *api.Mux) {
	c.bootPlugins(mux)
	mux.Handle("GET /skill-sources", c.handleList)
	mux.Handle("GET /skill-sources/{slug}", c.handleGet)
	mux.Handle("GET /skill-sources/{slug}/archive/{path...}", c.handleArchive)
	mux.Handle("POST /skill-sources/{slug}/check", c.handleCheck)
	mux.Handle("PUT /skill-sources/{slug}", c.handleUpdate)
	mux.Handle("DELETE /skill-sources/{slug}", c.handleDelete)
	mux.Handle("DELETE /skill-sources/uploads/skills/{name}", c.handleDeleteUpload)
	mux.Handle("POST /skill-drafts", c.handleCreateDraft)
	mux.Handle("GET /skill-drafts/{id}", c.handleGetDraft)
	mux.Handle("GET /skill-drafts/{id}/plugins/{name}", c.handleGetDraftPlugin)
	mux.Handle("GET /skill-drafts/{id}/plugins/{name}/file", c.handleGetDraftFile)
	mux.Handle("POST /skill-drafts/{id}/accept", c.handleAccept)
	mux.Handle("POST /skill-uploads", c.handleUpload)
}

// caller returns the tenant and person of the verified token. A delegated call
// is recorded for the person it acts for, together with the caller.
func (c *SourceController) caller(w http.ResponseWriter, r *http.Request) (string, Actor, bool) {
	tenantID, ok := tenantOf(w, r, c.logger)
	if !ok {
		return "", Actor{}, false
	}
	claims, _ := token.ClaimsFromContext(r.Context())
	actor := Actor{ID: claims.Subject, Name: claims.Keelgate.DisplayName}
	return tenantID, actor, true
}

// reply answers out with status, or the error.
func reply[T any](c *SourceController, w http.ResponseWriter, r *http.Request, status int, out T, err error) {
	if err != nil {
		respondError(w, r, c.logger, err)
		return
	}
	api.JSON(r.Context(), w, c.logger, status, out)
}

func (c *SourceController) handleList(w http.ResponseWriter, r *http.Request) {
	if tenantID, _, ok := c.caller(w, r); ok {
		out, err := c.service.List(r.Context(), tenantID)
		reply(c, w, r, http.StatusOK, out, err)
	}
}

func (c *SourceController) handleGet(w http.ResponseWriter, r *http.Request) {
	if tenantID, _, ok := c.caller(w, r); ok {
		out, err := c.service.Get(r.Context(), tenantID, r.PathValue("slug"))
		reply(c, w, r, http.StatusOK, out, err)
	}
}

func (c *SourceController) handleArchive(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := c.caller(w, r)
	if !ok {
		return
	}
	p := r.PathValue("path")
	if !isSkillPath(p) {
		respondError(w, r, c.logger, ErrSkillNotFound)
		return
	}
	data, err := c.archiver.Archive(r.Context(), tenantID, r.PathValue("slug"), p)
	if err != nil {
		respondError(w, r, c.logger, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(p) + ".zip"}))
	h.Set("X-Content-Type-Options", "nosniff")
	if _, err := io.Copy(w, bytes.NewReader(data)); err != nil {
		c.logger.Debug(r.Context(), "skill download stopped", logging.Field{Key: "error", Value: err.Error()})
	}
}

func (c *SourceController) handleCheck(w http.ResponseWriter, r *http.Request) {
	if tenantID, actor, ok := c.caller(w, r); ok {
		out, err := c.service.Check(r.Context(), tenantID, actor, r.PathValue("slug"))
		reply(c, w, r, http.StatusOK, out, err)
	}
}

func (c *SourceController) handleUpdate(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := c.caller(w, r)
	var req UpdateSourceRequest
	if !ok || !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
		return
	}
	out, err := c.service.Update(r.Context(), tenantID, actor, r.PathValue("slug"), req)
	reply(c, w, r, http.StatusOK, out, err)
}

func (c *SourceController) handleDelete(w http.ResponseWriter, r *http.Request) {
	if tenantID, _, ok := c.caller(w, r); ok {
		if err := c.service.Delete(r.Context(), tenantID, r.PathValue("slug")); err != nil {
			respondError(w, r, c.logger, err)
			return
		}
		api.NoBody(w, http.StatusNoContent)
	}
}

func (c *SourceController) handleDeleteUpload(w http.ResponseWriter, r *http.Request) {
	if tenantID, actor, ok := c.caller(w, r); ok {
		if err := c.service.DeleteUpload(r.Context(), tenantID, actor, r.PathValue("name")); err != nil {
			respondError(w, r, c.logger, err)
			return
		}
		api.NoBody(w, http.StatusNoContent)
	}
}

func (c *SourceController) handleCreateDraft(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := c.caller(w, r)
	var req CreateDraftRequest
	if !ok || !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
		return
	}
	out, err := c.service.CreateDraft(r.Context(), tenantID, actor, req)
	reply(c, w, r, http.StatusCreated, out, err)
}

func (c *SourceController) handleGetDraft(w http.ResponseWriter, r *http.Request) {
	if tenantID, actor, ok := c.caller(w, r); ok {
		out, err := c.service.GetDraft(r.Context(), tenantID, actor, r.PathValue("id"))
		reply(c, w, r, http.StatusOK, out, err)
	}
}

func (c *SourceController) handleGetDraftPlugin(w http.ResponseWriter, r *http.Request) {
	if tenantID, actor, ok := c.caller(w, r); ok {
		out, err := c.service.GetDraftPlugin(r.Context(), tenantID, actor, r.PathValue("id"), r.PathValue("name"))
		reply(c, w, r, http.StatusOK, out, err)
	}
}

func (c *SourceController) handleGetDraftFile(w http.ResponseWriter, r *http.Request) {
	if tenantID, actor, ok := c.caller(w, r); ok {
		q := r.URL.Query()
		out, err := c.service.GetDraftFile(r.Context(), tenantID, actor, r.PathValue("id"), r.PathValue("name"), q.Get("skill"), q.Get("file"))
		reply(c, w, r, http.StatusOK, out, err)
	}
}

func (c *SourceController) handleAccept(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := c.caller(w, r)
	var req AcceptRequest
	if !ok || !api.DecodeJSON(r.Context(), r, w, c.logger, &req) {
		return
	}
	out, err := c.service.Accept(r.Context(), tenantID, actor, r.PathValue("id"), req)
	reply(c, w, r, http.StatusOK, out, err)
}

// maxUploadBody is the upload limit with room for the form around the files.
const maxUploadBody = 32<<20 + 2<<20

func (c *SourceController) handleUpload(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := c.caller(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBody)
	upload, err := readUpload(r)
	if err != nil {
		respondError(w, r, c.logger, err)
		return
	}
	out, err := c.service.CreateUpload(r.Context(), tenantID, actor, upload)
	reply(c, w, r, http.StatusCreated, out, err)
}

// readUpload reads a multipart form into memory: one ZIP or .skill file, or
// the files of a folder, each named by its path in the folder. Nothing is
// written to disk.
func readUpload(r *http.Request) (Upload, error) {
	form, err := r.MultipartReader()
	if err != nil {
		return Upload{}, fmt.Errorf("%w: send the files as multipart/form-data", ErrInvalidSource)
	}
	var files []source.UploadedFile
	for {
		part, err := form.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Upload{}, uploadReadError(err)
		}
		// Part.FileName drops the folders, which a folder upload needs.
		_, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		if err != nil || params["filename"] == "" {
			continue
		}
		data, err := io.ReadAll(part)
		if err != nil {
			return Upload{}, uploadReadError(err)
		}
		if len(files) >= source.DefaultUploadLimits.Entries {
			return Upload{}, fmt.Errorf("%w: over %d files", source.ErrTooLarge, source.DefaultUploadLimits.Entries)
		}
		files = append(files, source.UploadedFile{Name: params["filename"], Data: data})
	}
	if len(files) == 0 {
		return Upload{}, fmt.Errorf("%w: the form holds no file", ErrInvalidSource)
	}
	if name := strings.ToLower(files[0].Name); len(files) == 1 && (strings.HasSuffix(name, ".zip") || strings.HasSuffix(name, ".skill")) {
		return Upload{Archive: files[0].Data}, nil
	}
	return Upload{Files: files}, nil
}

func uploadReadError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return fmt.Errorf("%w: the upload is over %d bytes", source.ErrTooLarge, source.DefaultUploadLimits.Received)
	}
	return fmt.Errorf("%w: the form cannot be read", ErrInvalidSource)
}

// Archive packs the skill at path as a ZIP file whose one folder is the skill.
func (s *Service) Archive(ctx context.Context, tenantID, slug, p string) ([]byte, error) {
	m, _, _, man, err := s.skill(ctx, tenantID, slug, p)
	if err != nil {
		return nil, err
	}
	contents, errs, err := s.readFiles(ctx, m, man.Files)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i, f := range man.Files {
		if errs[i] != nil {
			return nil, errs[i]
		}
		h := &zip.FileHeader{Name: path.Join(path.Base(p), f.Path), Method: zip.Deflate}
		h.SetMode(0o644)
		if f.Executable {
			h.SetMode(0o755)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			return nil, fmt.Errorf("pack skill: %w", err)
		}
		if _, err := io.WriteString(w, contents[i]); err != nil {
			return nil, fmt.Errorf("pack skill: %w", err)
		}
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("pack skill: %w", err)
	}
	return buf.Bytes(), nil
}
