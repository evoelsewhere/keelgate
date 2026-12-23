package agents

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages"
	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// Sandbox images added in the console (docs/adr/2026-12-23-console-sandbox-images-and-graders.md). They are rows of the
// same table as the images of files, and are read and judged by the same functions.

const (
	// consoleImageKind names the kind in the place its credentials are sealed for.
	consoleImageKind = "SandboxImage"
	// consoleUIDPrefix marks the resource UID of a row of the console.
	consoleUIDPrefix = "console:"

	maxImageReference   = 512
	maxImageDescription = 1024
	maxRegistryUser     = 512
	maxRegistryPassword = 8 << 10
	maxProblem          = 500

	errCodeRegistryUnreachable = "registry_unreachable"
	errCodeRegistryAuth        = "registry_auth_failed"
	errCodeRegistryAddress     = "registry_address_refused"
	errCodeImageNotUsable      = "image_not_usable"
	errCodeImageInUse          = "image_in_use"
)

var (
	errImageNameTaken = errors.New("an image with this name already exists")
	errImageVersion   = errors.New("the image changed since it was read; reload it and try again")
)

// imageInUseError refuses to delete an image environments use.
type imageInUseError struct{ Environments []string }

func (e *imageInUseError) Error() string {
	return "environments use this image: " + strings.Join(e.Environments, ", ")
}

// consoleImageStore is what the console images need of the rows.
type consoleImageStore interface {
	Get(ctx context.Context, tenantID, name string) (*sandboximages.Record, error)
	InsertConsole(ctx context.Context, r sandboximages.Record) error
	UpdateConsole(ctx context.Context, r sandboximages.Record, rotated bool) (sandboximages.Record, error)
	DeleteConsole(ctx context.Context, tenantID, name string) error
	SetDownload(ctx context.Context, tenantID, name, digest, problem string) error
}

// consolePuller downloads an image and says how the download ended.
type consolePuller interface {
	PrefetchImageThen(ctx context.Context, ref string, auths []string, then func(context.Context, error))
	ImageOnHost(ctx context.Context, ref string) (bool, error)
}

// ConsoleImages adds, changes, checks and deletes the sandbox images of the console. registry reads their registries,
// through a transport that admits only the addresses the console may reach.
type ConsoleImages struct {
	store    consoleImageStore
	registry sandboximages.Registry
	puller   consolePuller
	box      *secretbox.Box
	tenants  authoringSwitch
	logger   logging.Logger
}

// NewConsoleImages returns the service of the console images.
func NewConsoleImages(store consoleImageStore, registry sandboximages.Registry, puller consolePuller, box *secretbox.Box,
	tenants authoringSwitch, logger logging.Logger,
) *ConsoleImages {
	return &ConsoleImages{store: store, registry: registry, puller: puller, box: box, tenants: tenants, logger: logger}
}

// ImageRequest is the body of a create, a change and a check of an image. An absent field of a change keeps its value.
type ImageRequest struct {
	Name        string  `json:"name"`
	Image       *string `json:"image"`
	Description *string `json:"description"`
	Warm        *bool   `json:"warm"`
	// Username and Password are the registry credentials. In a change both absent keep the stored ones, and both ""
	// remove them.
	Username *secretbox.Secret `json:"username"`
	Password *secretbox.Secret `json:"password"`
	// Version is the version of the image a change was made on.
	Version int64 `json:"version"`
}

// ImageCheck is what a check of a reference that is not saved found.
type ImageCheck struct {
	Image       string `json:"image"`
	Digest      string `json:"digest"`
	BaseVersion string `json:"base_version"`
}

// registryLogin are the credentials in clear text. It is only sealed, opened and handed to the registry and the engine.
type registryLogin struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (l registryLogin) set() bool { return l.Username != "" }

// pullAuth is the login as the registry reader takes it, or nil without one.
func (l registryLogin) pullAuth(host string) ([]byte, error) {
	if !l.set() {
		return nil, nil
	}
	return sandboximages.PullAuth(host, l.Username, l.Password)
}

// redact removes the password from a message of a registry or of the engine, which may repeat what it was sent, and
// bounds its length.
func (l registryLogin) redact(message string) string {
	if l.Password != "" {
		for _, secret := range []string{l.Password, base64.StdEncoding.EncodeToString([]byte(l.Username + ":" + l.Password))} {
			message = strings.ReplaceAll(message, secret, "[redacted]")
		}
	}
	if len(message) > maxProblem {
		message = strings.ToValidUTF8(message[:maxProblem], "")
	}
	return message
}

// login reads the credentials of a request. given is false when the request names neither field.
func (req ImageRequest) login() (l registryLogin, given bool, err error) {
	if req.Username == nil && req.Password == nil {
		return l, false, nil
	}
	if req.Username != nil {
		l.Username = req.Username.Reveal()
	}
	if req.Password != nil {
		l.Password = req.Password.Reveal()
	}
	if req.Username == nil || req.Password == nil || (l.Username == "") != (l.Password == "") {
		return l, true, invalidField("password", "give a user name and a password together")
	}
	if len(l.Username) > maxRegistryUser || len(l.Password) > maxRegistryPassword || strings.Contains(l.Username, ":") {
		return l, true, invalidField("username", "the user name or password is not valid")
	}
	return l, true, nil
}

func invalidField(field, message string) error {
	return api.ValidationError(api.ErrCodeValidationFailed, message, map[string]any{"field": field})
}

func unprocessable(code, message string, details map[string]any) error {
	return &api.APIError{Code: code, Message: message, Details: details, StatusCode: http.StatusUnprocessableEntity}
}

func (s *ConsoleImages) place(tenantID, name, host string) string {
	return secretbox.ConsoleCredentialPlace(consoleImageKind, tenantID, name, "registry/"+host)
}

func (s *ConsoleImages) seal(tenantID, name, host string, l registryLogin) (string, error) {
	return sealLogin(s.box, s.place(tenantID, name, host), l)
}

func (s *ConsoleImages) open(rec sandboximages.Record) (registryLogin, error) {
	return openLogin(s.box, s.place(rec.TenantID, rec.Name, rec.RegistryHost), rec.SealedCredentials)
}

// sealLogin seals credentials for their place, "" without any.
func sealLogin(box *secretbox.Box, place string, l registryLogin) (string, error) {
	if !l.set() {
		return "", nil
	}
	raw, err := json.Marshal(l) // #nosec G117 -- sealed at once
	if err != nil {
		return "", fmt.Errorf("encode registry credentials: %w", err)
	}
	return box.Seal(place, raw)
}

// openLogin opens the credentials sealed for place. Nothing sealed is no login.
func openLogin(box *secretbox.Box, place, sealed string) (registryLogin, error) {
	var l registryLogin
	if sealed == "" {
		return l, nil
	}
	raw, err := box.Open(place, sealed)
	if err != nil {
		return l, unprocessable(errCodeCredentialRequired, "The credential cannot be read. Enter it again.", nil)
	}
	if err := json.Unmarshal(raw, &l); err != nil {
		return l, fmt.Errorf("decode registry credentials: %w", err)
	}
	return l, nil
}

func (s *ConsoleImages) writable(tenantID string) error {
	if !s.tenants.APIAuthoringEnabled(tenantID) {
		return declarative.ErrAPIAuthoringDisabled
	}
	return nil
}

// checkReference refuses a reference no registry can be asked about, and returns its registry's host.
func checkReference(ref string) (string, error) {
	if ref == "" || len(ref) > maxImageReference {
		return "", invalidField("image", "give an image reference of at most 512 characters")
	}
	host, err := sandboximages.RegistryHost(ref)
	if err != nil {
		return "", invalidField("image", "this is not an image reference")
	}
	return host, nil
}

// registryRefusal is the answer to a form whose image the registry did not give.
func registryRefusal(err error, l registryLogin) error {
	switch {
	case errors.Is(err, integrations.ErrAddressRefused):
		return unprocessable(errCodeRegistryAddress, "The registry's address is not allowed.", map[string]any{"field": "image"})
	case errors.Is(err, sandboximages.ErrPullAuth):
		return unprocessable(errCodeRegistryAuth, "The registry refused the request: check the user name and password.",
			map[string]any{"field": "password"})
	}
	return unprocessable(errCodeRegistryUnreachable, "The image cannot be read: "+l.redact(err.Error()), map[string]any{"field": "image"})
}

// read reads the image and accepts it only when it may run, for the answer to a form.
func (s *ConsoleImages) read(ctx context.Context, ref, host string, l registryLogin) (sandboximages.ImageConfig, error) {
	auth, err := l.pullAuth(host)
	if err != nil {
		return sandboximages.ImageConfig{}, err
	}
	cfg, err := sandboximages.Check(ctx, s.registry, ref, auth)
	if err != nil {
		return cfg, registryRefusal(err, l)
	}
	if reason, message := sandboximages.Problem(cfg); reason != "" {
		return cfg, unprocessable(errCodeImageNotUsable, message, map[string]any{"field": "image", "reason": reason})
	}
	return cfg, nil
}

// Check reads a reference that is not saved, so that a form can show the verdict before it asks for a name.
func (s *ConsoleImages) Check(ctx context.Context, tenantID string, req ImageRequest) (ImageCheck, error) {
	if err := s.writable(tenantID); err != nil {
		return ImageCheck{}, err
	}
	ref := ""
	if req.Image != nil {
		ref = strings.TrimSpace(*req.Image)
	}
	host, err := checkReference(ref)
	if err != nil {
		return ImageCheck{}, err
	}
	l, _, err := req.login()
	if err != nil {
		return ImageCheck{}, err
	}
	cfg, err := s.read(ctx, ref, host, l)
	if err != nil {
		return ImageCheck{}, err
	}
	return ImageCheck{Image: ref, Digest: cfg.Digest, BaseVersion: cfg.Labels[si.BaseLabel]}, nil
}

// spec is base with the fields the request names.
func (req ImageRequest) spec(base si.Spec) (si.Spec, error) {
	if req.Image != nil {
		base.Image = strings.TrimSpace(*req.Image)
	}
	if req.Description != nil {
		if len(*req.Description) > maxImageDescription {
			return base, invalidField("description", "the description is too long")
		}
		base.Description = *req.Description
	}
	if req.Warm != nil {
		base.Warm = *req.Warm
	}
	return base, nil
}

// nameFree refuses a name the platform, a file or the console holds.
func (s *ConsoleImages) nameFree(ctx context.Context, tenantID, name string) error {
	if sandboximages.Builtin(name) {
		return api.ConflictError(api.ErrCodeResourceExists, sandboximages.ErrReserved.Error(), map[string]any{"field": "name"})
	}
	prev, err := s.store.Get(ctx, tenantID, name)
	switch {
	case err != nil:
		return err
	case prev == nil:
		return nil
	case prev.Origin != sandboximages.OriginConsole:
		return api.ConflictError(api.ErrCodeManagedByResource, "an image of a file holds this name", map[string]any{"field": "name"})
	}
	return api.ConflictError(api.ErrCodeResourceExists, errImageNameTaken.Error(), map[string]any{"field": "name"})
}

// Create reads, checks and saves an image.
func (s *ConsoleImages) Create(ctx context.Context, tenantID, principalID string, req ImageRequest) (sandboximages.Record, error) {
	var none sandboximages.Record
	if err := s.writable(tenantID); err != nil {
		return none, err
	}
	spec, err := req.spec(si.Spec{})
	if err != nil {
		return none, err
	}
	host, err := checkReference(spec.Image)
	if err != nil {
		return none, err
	}
	img := si.SandboxImage{ObjectMeta: dv1.ObjectMeta{Name: req.Name}, Spec: spec}
	if img.Validate() != nil {
		return none, invalidField("name", "the name must be at most 63 lower-case letters, digits and hyphens")
	}
	l, _, err := req.login()
	if err != nil {
		return none, err
	}
	if err = s.nameFree(ctx, tenantID, req.Name); err != nil {
		return none, err
	}
	cfg, err := s.read(ctx, spec.Image, host, l)
	if err != nil {
		return none, err
	}
	rec := sandboximages.Record{
		TenantID: tenantID, Name: req.Name, UID: consoleUIDPrefix + uuid.NewString(), Spec: spec,
		Origin: sandboximages.OriginConsole, Version: 1, CreatedBy: principalID, UpdatedBy: principalID, RegistryHost: host,
	}
	sandboximages.Judge(&rec, cfg, nil)
	if rec.SealedCredentials, err = s.seal(tenantID, rec.Name, host, l); err != nil {
		return none, err
	}
	if err = s.store.InsertConsole(ctx, rec); errors.Is(err, errImageNameTaken) {
		return none, api.ConflictError(api.ErrCodeResourceExists, err.Error(), map[string]any{"field": "name"})
	} else if err != nil {
		return none, err
	}
	if rec.Spec.Warm || l.set() {
		s.download(ctx, rec, l)
	}
	return rec, nil
}

// held returns the tenant's image of the console named name, or the refusal of a write to any other.
func (s *ConsoleImages) held(ctx context.Context, tenantID, name string) (sandboximages.Record, error) {
	if err := s.writable(tenantID); err != nil {
		return sandboximages.Record{}, err
	}
	if sandboximages.Builtin(name) {
		return sandboximages.Record{}, api.ConflictError(api.ErrCodeManagedByResource, "the platform provides this image", nil)
	}
	rec, err := s.store.Get(ctx, tenantID, name)
	switch {
	case err != nil:
		return sandboximages.Record{}, err
	case rec == nil:
		return sandboximages.Record{}, ErrNotFound
	case rec.Origin != sandboximages.OriginConsole:
		return sandboximages.Record{}, api.ConflictError(api.ErrCodeManagedByResource, "this image is declared in a file; change the file instead", nil)
	}
	return *rec, nil
}

// imageChange is a change of a saved image: the row to write, the credentials of its registry and what differs.
type imageChange struct {
	rec     sandboximages.Record
	login   registryLogin
	rotated bool // new credentials, or removed ones
	reread  bool // the registry has to be read again
}

// change applies req to before. A stored credential is only ever sent to the registry it was entered for.
func (s *ConsoleImages) change(before sandboximages.Record, req ImageRequest) (imageChange, error) {
	c := imageChange{rec: before}
	var err error
	if c.rec.Spec, err = req.spec(before.Spec); err != nil {
		return c, err
	}
	if c.rec.RegistryHost, err = checkReference(c.rec.Spec.Image); err != nil {
		return c, err
	}
	login, given, err := req.login()
	if err != nil {
		return c, err
	}
	if !given && c.rec.RegistryHost != before.RegistryHost && before.SealedCredentials != "" {
		return c, unprocessable(errCodeCredentialRequired, "Enter the credentials for the new registry.", map[string]any{"field": "password"})
	}
	c.rotated = given && (login.set() || before.SealedCredentials != "")
	c.reread = c.rec.Spec.Image != before.Spec.Image || c.rotated
	if given {
		c.login = login
		c.rec.SealedCredentials, err = s.seal(before.TenantID, before.Name, c.rec.RegistryHost, login)
		return c, err
	}
	// A stored credential that cannot be opened does not stop a change of the description.
	if c.login, err = s.open(before); err != nil && (c.reread || c.rec.Spec.Warm != before.Spec.Warm) {
		return c, err
	}
	return c, nil
}

// Update changes the description, the reference, the credentials or warm. A new reference or new credentials are
// read from the registry first.
func (s *ConsoleImages) Update(ctx context.Context, tenantID, principalID, name string, req ImageRequest) (sandboximages.Record, error) {
	var none sandboximages.Record
	before, err := s.held(ctx, tenantID, name)
	if err != nil {
		return none, err
	}
	if req.Version != before.Version {
		return none, errImageVersion
	}
	c, err := s.change(before, req)
	if err != nil {
		return none, err
	}
	c.rec.UpdatedBy = principalID
	if c.reread {
		cfg, readErr := s.read(ctx, c.rec.Spec.Image, c.rec.RegistryHost, c.login)
		if readErr != nil {
			return none, readErr
		}
		sandboximages.Judge(&c.rec, cfg, nil)
	}
	if c.rec.Spec == before.Spec && !c.rotated {
		return before, nil
	}
	out, err := s.store.UpdateConsole(ctx, c.rec, c.rotated)
	if err != nil {
		return none, err
	}
	warmed := out.Spec.Warm && !before.Spec.Warm
	if warmed || (c.reread && (out.Spec.Warm || c.login.set())) {
		s.download(ctx, out, c.login)
	}
	return out, nil
}

// Recheck reads the tag again and pins what it now points at. A registry that cannot be read keeps the pinned digest,
// and readProblem says why.
func (s *ConsoleImages) Recheck(ctx context.Context, tenantID, principalID, name string) (rec sandboximages.Record, readProblem string, err error) {
	rec, err = s.held(ctx, tenantID, name)
	if err != nil {
		return rec, "", err
	}
	l, err := s.open(rec)
	if err != nil {
		return rec, "", err
	}
	auth, err := l.pullAuth(rec.RegistryHost)
	if err != nil {
		return rec, "", err
	}
	cfg, readErr := sandboximages.Check(ctx, s.registry, rec.Spec.Image, auth)
	if readErr != nil {
		readProblem = l.redact(readErr.Error())
		readErr = errors.New(readProblem) // Judge records the text, which must not repeat the password.
	}
	rec.UpdatedBy = principalID
	sandboximages.Judge(&rec, cfg, readErr)
	if readProblem == "" {
		if rec, err = s.store.UpdateConsole(ctx, rec, false); err != nil {
			return rec, "", err
		}
	}
	if rec.SandboxImage().Valid() && (rec.Spec.Warm || l.set()) {
		s.download(ctx, rec, l)
	}
	return rec, readProblem, nil
}

// Delete deletes an image no environment uses.
func (s *ConsoleImages) Delete(ctx context.Context, tenantID, name string) error {
	if _, err := s.held(ctx, tenantID, name); err != nil {
		return err
	}
	return s.store.DeleteConsole(ctx, tenantID, name)
}

// download starts the download of the pinned digest and keeps how it ends with the row.
func (s *ConsoleImages) download(ctx context.Context, rec sandboximages.Record, l registryLogin) {
	if s.puller == nil || !rec.SandboxImage().Valid() {
		return
	}
	ref, digest := rec.SandboxImage().PinnedRef(), rec.Status.Digest
	var auths []string
	auth, err := l.pullAuth(rec.RegistryHost)
	if err == nil && auth != nil {
		auths, err = sandboximages.EngineAuths(auth, ref)
	}
	if err != nil {
		s.logger.Error(ctx, "cannot encode the pull credentials of a sandbox image",
			logging.Field{Key: "image", Value: ref}, logging.Field{Key: "error", Value: l.redact(err.Error())})
		return
	}
	s.puller.PrefetchImageThen(ctx, ref, auths, func(ctx context.Context, pullErr error) {
		problem := ""
		if pullErr != nil {
			problem = l.redact(pullErr.Error())
			for _, a := range auths {
				if a != "" {
					problem = strings.ReplaceAll(problem, a, "[redacted]")
				}
			}
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := s.store.SetDownload(ctx, rec.TenantID, rec.Name, digest, problem); err != nil {
			s.logger.Error(ctx, "cannot record the download of a sandbox image",
				logging.Field{Key: "image", Value: ref}, logging.Field{Key: "error", Value: err.Error()})
		}
	})
}

// fetch downloads the image of rec with its stored credentials when the host does not hold it.
func (s *ConsoleImages) fetch(ctx context.Context, rec sandboximages.Record) {
	if rec.Origin != sandboximages.OriginConsole || !rec.SandboxImage().Valid() || s.puller == nil {
		return
	}
	// A host that cannot be asked is asked to download: a held image costs the engine one look.
	if held, err := s.puller.ImageOnHost(ctx, rec.SandboxImage().PinnedRef()); err == nil && held {
		return
	}
	l, err := s.open(rec)
	if err != nil {
		s.logger.Error(ctx, "cannot read the credentials of a sandbox image", logging.Field{Key: "sandbox_image", Value: rec.Name})
		return
	}
	s.download(ctx, rec, l)
}

// Prepare downloads the tenant's image of the console before a sandbox starts from it, with the credentials a
// sandbox does not have. The start then waits for the download.
func (s *ConsoleImages) Prepare(ctx context.Context, tenantID, name string) {
	rec, err := s.store.Get(ctx, tenantID, name)
	if err != nil {
		s.logger.Warn(ctx, "cannot read a sandbox image before a start",
			logging.Field{Key: "sandbox_image", Value: name}, logging.Field{Key: "error", Value: err.Error()})
		return
	}
	if rec != nil {
		s.fetch(ctx, *rec)
	}
}

// PullWarm downloads the warm images of the console the host does not hold, when the service starts.
func (s *ConsoleImages) PullWarm(ctx context.Context, images warmImageLister) {
	recs, err := images.ListWarm(ctx)
	if err != nil {
		s.logger.Error(ctx, "cannot list the warm sandbox images", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	for _, r := range recs {
		s.fetch(ctx, r)
	}
}

// newSandboxImagePayload is what an event says about an image. It has no credential.
func newSandboxImagePayload(r sandboximages.Record) events.SandboxImagePayload {
	return events.SandboxImagePayload{
		Name: r.Name, Image: r.Spec.Image, Digest: r.Status.Digest, Description: r.Spec.Description, Warm: r.Spec.Warm,
		HasCredentials: r.SealedCredentials != "",
	}
}

func sandboxImageEvent(t events.Type, r sandboximages.Record, changed []string) events.Event {
	return events.Event{Type: t, Tenant: r.TenantID, Subject: "sandbox-images/" + r.Name, Entity: newSandboxImagePayload(r), Changed: changed}
}
