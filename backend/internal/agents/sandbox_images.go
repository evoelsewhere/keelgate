package agents

import (
	"context"
	"net/http"
	"sort"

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

// PullWarmImages starts the pull of every accepted warm image the host does not hold, such as after its images were
// pruned. It does not wait for the pulls. Pull credentials are not stored, so an image that needs them comes back only
// with the next keelgate apply; its failed pull is logged.
func PullWarmImages(ctx context.Context, images warmImageLister, puller imagePuller, logger logging.Logger) {
	recs, err := images.ListWarm(ctx)
	if err != nil {
		logger.Error(ctx, "cannot list the warm sandbox images", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	for _, r := range recs {
		if img := r.SandboxImage(); img.Valid() {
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
	for i := range imgs {
		img := &imgs[i]
		v := SandboxImageView{
			Name:        img.Name,
			Description: img.Spec.Description,
			Image:       img.Spec.Image,
			Digest:      img.Status.Digest,
			Valid:       img.Valid(),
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

func (c *Controller) handleListSandboxImages(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	imgs, err := c.environments.ListSandboxImages(ctx)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger,
			api.InternalError(api.ErrCodeInternalError, "failed to list sandbox images", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"sandbox_images": imgs})
}
