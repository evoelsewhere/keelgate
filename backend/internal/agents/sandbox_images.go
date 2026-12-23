package agents

import (
	"context"
	"net/http"
	"sort"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages"
)

// SandboxImageView is a registered sandbox image as an environment author sees it.
type SandboxImageView struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Image       string `json:"image"`
	Digest      string `json:"digest,omitempty"`
	Valid       bool   `json:"valid"`
	// Problem says why an invalid image cannot be selected.
	Problem string `json:"problem,omitempty"`
	// Warm reports that the host holds the image, so a sandbox starts from it without a download.
	Warm bool `json:"warm"`
	// Origin is "console" for an image added here, "file" for a declared one and "builtin" for one the platform
	// provides. Only an image of the console can be changed.
	Origin string `json:"origin,omitempty"`
	// Version is the version a change is made on.
	Version       int64 `json:"version,omitempty"`
	WarmRequested bool  `json:"warm_requested,omitempty"`
	// HasCredentials reports stored registry credentials. They are never returned.
	HasCredentials   bool       `json:"has_credentials,omitempty"`
	RegistryHost     string     `json:"registry_host,omitempty"`
	DownloadError    string     `json:"download_error,omitempty"`
	DownloadFailedAt *time.Time `json:"download_failed_at,omitempty"`
	// Environments are the names of the environments that use the image.
	Environments []string `json:"environments,omitempty"`
}

// sandboxImageRows reads the rows behind the images of a tenant, for what a list says beyond the resource.
type sandboxImageRows interface {
	Rows(ctx context.Context, namespace string) (map[string]sandboximages.Record, error)
}

// imageHost tells whether the host holds an image.
type imageHost interface {
	ImageOnHost(ctx context.Context, ref string) (bool, error)
}

// SetImageHost makes ListSandboxImages report the images the host holds as warm.
func (s *EnvironmentService) SetImageHost(h imageHost) { s.host = h }

// onHost reports whether the host holds the image. A host that cannot be asked holds none: the badge is a hint, and the
// list of images is still right without it.
func (s *EnvironmentService) onHost(ctx context.Context, ref string) bool {
	if s.host == nil {
		return false
	}
	ok, err := s.host.ImageOnHost(ctx, ref)
	if err != nil {
		s.logger.Warn(ctx, "cannot tell whether the host holds a sandbox image",
			logging.Field{Key: "image", Value: ref}, logging.Field{Key: "error", Value: err.Error()})
	}
	return ok
}

// warmImageLister lists the images every tenant asks to have on the host.
type warmImageLister interface {
	ListWarm(ctx context.Context) ([]sandboximages.Record, error)
}

// imagePuller pulls an image in the background.
type imagePuller interface {
	PrefetchImage(ctx context.Context, ref string, auths []string)
}

// PullWarmImages starts the pull of every accepted warm image of a file the host does not hold, such as after its
// images were pruned. It does not wait for the pulls. The pull credentials of a file are not stored, so such an image
// that needs them comes back only with the next keelgate apply; its failed pull is logged. ConsoleImages.PullWarm
// pulls those of the console.
func PullWarmImages(ctx context.Context, images warmImageLister, puller imagePuller, logger logging.Logger) {
	recs, err := images.ListWarm(ctx)
	if err != nil {
		logger.Error(ctx, "cannot list the warm sandbox images", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	for _, r := range recs {
		if img := r.SandboxImage(); r.Origin != sandboximages.OriginConsole && img.Valid() {
			puller.PrefetchImage(ctx, img.PinnedRef(), nil)
		}
	}
}

// ListSandboxImages lists the caller's tenant's registered sandbox images by name.
func (s *EnvironmentService) ListSandboxImages(ctx context.Context) ([]SandboxImageView, error) {
	out := []SandboxImageView{}
	imgs, err := s.images.SandboxImages(ctx, s.cfg.TenantNamespaceFn(tenantFromContext(ctx)))
	if err != nil {
		return nil, err
	}
	rows := map[string]sandboximages.Record{}
	if r, ok := s.images.(sandboxImageRows); ok {
		if rows, err = r.Rows(ctx, s.cfg.TenantNamespaceFn(tenantFromContext(ctx))); err != nil {
			return nil, err
		}
	}
	used, err := s.imageUsage(ctx, tenantFromContext(ctx))
	if err != nil {
		return nil, err
	}
	for i := range imgs {
		img := &imgs[i]
		v := SandboxImageView{
			Name:          img.Name,
			Description:   img.Spec.Description,
			Image:         img.Spec.Image,
			Digest:        img.Status.Digest,
			Valid:         img.Valid(),
			Origin:        "file",
			WarmRequested: img.Spec.Warm,
			Environments:  used[img.Name],
		}
		if img.Builtin {
			v.Origin = "builtin"
		} else if r, ok := rows[img.Name]; ok && r.Origin == sandboximages.OriginConsole {
			v.Origin, v.Version = sandboximages.OriginConsole, r.Version
			v.HasCredentials, v.RegistryHost = r.SealedCredentials != "", r.RegistryHost
			v.DownloadError, v.DownloadFailedAt = r.DownloadError, r.DownloadFailedAt
		}
		if v.Valid {
			v.Warm = s.onHost(ctx, img.PinnedRef())
		} else {
			v.Problem = sandboxImageProblem(img)
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// imageUsage lists the names of the environments that use each image.
func (s *EnvironmentService) imageUsage(ctx context.Context, tenantID string) (map[string][]string, error) {
	envs, err := s.repo.ListEnvironments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, e := range envs {
		out[e.SandboxImage] = append(out[e.SandboxImage], e.Slug)
	}
	return out, nil
}

func (c *Controller) handleListSandboxImages(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	imgs, err := c.environments.ListSandboxImages(ctx)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger,
			api.InternalError(api.ErrCodeInternalError, "failed to list sandbox images", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{
		"sandbox_images": imgs, "api_authoring": c.environments.authoring.APIAuthoringEnabled(tenantFromContext(ctx)),
	})
}
