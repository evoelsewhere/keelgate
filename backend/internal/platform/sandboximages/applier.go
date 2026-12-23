// Package sandboximages applies the SandboxImage resources `keelgate apply`
// sends keelgate-agents, through /internal/declared/sandboximages. It reads each
// image from its registry, judges it (it runs as the sandbox uid and is built on
// the base image), pins its digest and records the verdict. keelgate-agents
// reads the record when it starts a sandbox.
//
// See docs/adr/2026-10-03-sandbox-environments.md.
package sandboximages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	siv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
)

// Reasons on the Valid condition besides the two the types name.
const (
	ReasonValidated       = "Validated"
	ReasonRegistryError   = "RegistryError"
	ReasonPullSecretError = "PullSecretError"
)

// ErrReserved refuses an image named like one the platform provides.
var ErrReserved = errors.New("the name belongs to an image the platform provides")

// ErrNameHeld refuses a file's image whose name an image of the console holds.
var ErrNameHeld = errors.New("an image added in the console holds the name")

// OriginConsole marks an image added in the console. A file's image has no origin.
const OriginConsole = "console"

// ImageConfig is what the registry says about an image.
type ImageConfig struct {
	Digest string
	User   string
	Labels map[string]string
	// Cmd, ExposedPorts and Volumes are what the image says about how it runs, as the registry gave them.
	Cmd          []string
	ExposedPorts []string
	Volumes      []string
}

// Registry reads the config of an image. pullAuth is the content of a Docker
// config.json that holds the registry credentials, or nil for the host's own.
type Registry interface {
	Read(ctx context.Context, ref string, pullAuth []byte) (ImageConfig, error)
}

// Puller brings an image to the host in the background. auths are encoded
// registry credentials to try in order.
type Puller interface {
	PrefetchImage(ctx context.Context, ref string, auths []string)
}

// Record is one image a service holds: the declared spec and the verdict.
type Record struct {
	TenantID   string
	Namespace  string
	Name       string
	UID        string
	Repository string
	Generation int64
	Spec       siv1.Spec
	Status     siv1.Status

	// The fields below are of an image of the console. A file's image leaves them zero.
	Origin    string
	Version   int64
	CreatedBy string
	UpdatedBy string
	// SealedCredentials are the registry user and password, sealed for the tenant, the name and RegistryHost.
	SealedCredentials string
	RegistryHost      string
	// DownloadError says why the last download failed, and DownloadFailedAt when.
	DownloadError    string
	DownloadFailedAt *time.Time
}

// SandboxImage returns the record as the resource keelgate-agents reads.
func (r Record) SandboxImage() *siv1.SandboxImage {
	return &siv1.SandboxImage{
		ObjectMeta: dv1.ObjectMeta{Name: r.Name, Namespace: r.Namespace},
		Spec:       r.Spec, Status: r.Status,
	}
}

// Store keeps the records. keelgate-agents implements it on its database.
type Store interface {
	// Get returns the record, or nil when the tenant has none of that name.
	Get(ctx context.Context, tenantID, name string) (*Record, error)
	// Put inserts the record or replaces the one of its tenant and name. It returns ErrNameHeld, and writes nothing,
	// when the console holds the name.
	Put(ctx context.Context, r Record) error
	// Delete removes the record of a file. A missing one is not an error.
	Delete(ctx context.Context, tenantID, name string) error
	// List returns the tenant's records.
	List(ctx context.Context, tenantID string) ([]Record, error)
}

// registryReadTimeout bounds one registry read.
const registryReadTimeout = 30 * time.Second

// Applier serves declarative.KindSandboxImages.
type Applier struct {
	store    Store
	registry Registry
	puller   Puller // nil pulls nothing ahead of the first sandbox
}

var _ declarative.Applier = (*Applier)(nil)

// NewApplier returns the Applier for declarative.KindSandboxImages. puller may be nil.
func NewApplier(store Store, registry Registry, puller Puller) *Applier {
	return &Applier{store: store, registry: registry, puller: puller}
}

// Builtin reports whether name is an image keelgate provides in every tenant:
// the base image and the bundled ones.
func Builtin(name string) bool {
	if name == siv1.BaseName {
		return true
	}
	for _, b := range siv1.Bundled {
		if b.Name == name {
			return true
		}
	}
	return false
}

// Apply validates the spec, reads the image and records the verdict. The pull
// credentials a spec.pullSecretRef names arrive as item.Secret, the content of a
// Docker config.json.
//
// An accepted image is Ready and its ID is the digest-pinned reference. An image
// the registry refuses to show is Pending, and a rejected one is Invalid. A
// registry outage keeps an image that was accepted for the same reference
// serving with its pinned digest.
//
// An accepted image that is warm or has pull credentials is pulled to the host
// now. The credentials are not stored, so this is the only pull that has them. A
// later apply pulls the image again if the host no longer holds it.
func (a *Applier) Apply(ctx context.Context, item declarative.Item) (declarative.Result, error) {
	var spec siv1.Spec
	if err := json.Unmarshal(item.Spec, &spec); err != nil {
		return declarative.Result{Outcome: declarative.OutcomeInvalid, Message: "spec is not a SandboxImage spec: " + err.Error()}, nil
	}
	img := siv1.SandboxImage{ObjectMeta: dv1.ObjectMeta{Name: item.Name, Namespace: item.Namespace}, Spec: spec}
	if err := img.Validate(); err != nil {
		return declarative.Result{Outcome: declarative.OutcomeInvalid, Message: err.Error()}, nil
	}
	if Builtin(item.Name) {
		return declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: fmt.Sprintf("%q: %v", item.Name, ErrReserved)}, nil
	}
	prev, err := a.store.Get(ctx, item.TenantID, item.Name)
	if err != nil {
		return declarative.Result{}, fmt.Errorf("read sandbox image %s: %w", item.Name, err)
	}
	if prev != nil && prev.Origin == OriginConsole {
		return nameHeld(item.Name), nil
	}
	rec := Record{
		TenantID: item.TenantID, Namespace: item.Namespace, Name: item.Name, UID: item.UID,
		Repository: item.Repository, Generation: item.Generation, Spec: spec,
	}
	if prev != nil && prev.Status.Image == spec.Image {
		rec.Status = prev.Status // what was read for this reference stays until a read replaces it
	}
	rec.Status.ObservedGeneration = item.Generation

	cfg, readErr := Check(ctx, a.registry, spec.Image, item.Secret)
	res := Judge(&rec, cfg, readErr)
	if err := a.store.Put(ctx, rec); errors.Is(err, ErrNameHeld) {
		return nameHeld(item.Name), nil
	} else if err != nil {
		return declarative.Result{}, fmt.Errorf("record sandbox image %s: %w", item.Name, err)
	}
	if err := a.prefetch(ctx, item, spec.Warm, res); err != nil {
		return declarative.Result{}, err
	}
	return res, nil
}

// prefetch pulls an accepted image to the host when it is warm or has pull credentials.
func (a *Applier) prefetch(ctx context.Context, item declarative.Item, warm bool, res declarative.Result) error {
	if !res.Ready || a.puller == nil || (!warm && len(item.Secret) == 0) {
		return nil
	}
	auths, err := EngineAuths(item.Secret, res.ID)
	if err != nil {
		return fmt.Errorf("read the pull credentials of sandbox image %s: %w", item.Name, err)
	}
	a.puller.PrefetchImage(ctx, res.ID, auths)
	return nil
}

func nameHeld(name string) declarative.Result {
	return declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: fmt.Sprintf("%q: %v", name, ErrNameHeld)}
}

// Check reads the image ref from its registry, within the time one read may take.
func Check(ctx context.Context, registry Registry, ref string, pullAuth []byte) (ImageConfig, error) {
	ctx, cancel := context.WithTimeout(ctx, registryReadTimeout)
	defer cancel()
	return registry.Read(ctx, ref, pullAuth)
}

// Judge records on rec the verdict on what the registry said and returns the Result for it.
func Judge(rec *Record, cfg ImageConfig, readErr error) declarative.Result {
	img := rec.SandboxImage()
	switch {
	case readErr != nil && img.Valid():
		// A registry outage keeps an accepted image in service with its pinned digest.
		return declarative.Result{Outcome: declarative.OutcomeProjected, ID: img.PinnedRef(), Ready: true,
			Message: "the registry could not be read; keeping the pinned digest: " + readErr.Error()}
	case readErr != nil && img.Rejected():
		// An outage keeps a rejection, so provisioning still refuses the image.
		return declarative.Result{Outcome: declarative.OutcomeInvalid, Message: img.Problem()}
	case readErr != nil:
		reason := ReasonRegistryError
		if errors.Is(readErr, ErrPullAuth) {
			reason = ReasonPullSecretError
		}
		dv1.SetCondition(&rec.Status.Conditions, dv1.Condition{Type: siv1.ConditionValid, Status: dv1.ConditionFalse, Reason: reason,
			Message: readErr.Error(), ObservedGeneration: rec.Generation})
		return declarative.Result{Outcome: declarative.OutcomePending, Message: readErr.Error()}
	}
	rec.Status.Image = rec.Spec.Image
	if reason, message := Problem(cfg); reason != "" {
		rec.Status.Digest = ""
		dv1.SetCondition(&rec.Status.Conditions, dv1.Condition{Type: siv1.ConditionValid, Status: dv1.ConditionFalse, Reason: reason,
			Message: message, ObservedGeneration: rec.Generation})
		return declarative.Result{Outcome: declarative.OutcomeInvalid, Message: message}
	}
	rec.Status.Digest = cfg.Digest
	dv1.SetCondition(&rec.Status.Conditions, dv1.Condition{Type: siv1.ConditionValid, Status: dv1.ConditionTrue, Reason: ReasonValidated,
		Message: "built on keelgate-sandbox-base " + cfg.Labels[siv1.BaseLabel], ObservedGeneration: rec.Generation})
	return declarative.Result{Outcome: declarative.OutcomeProjected, ID: rec.SandboxImage().PinnedRef(), Ready: true}
}

// Problem checks an image is built on the base image. It returns the
// failure reason and message, or empty strings for a valid image.
func Problem(cfg ImageConfig) (reason, message string) {
	uid, _, _ := strings.Cut(cfg.User, ":")
	if uid != strconv.Itoa(siv1.SandboxUID) {
		return siv1.ReasonWrongUser, fmt.Sprintf("image runs as user %q; sandbox images run as uid %d", cfg.User, siv1.SandboxUID)
	}
	if cfg.Labels[siv1.BaseLabel] == "" {
		return siv1.ReasonMissingBaseLabel, fmt.Sprintf("image has no %s label; build it FROM keelgate-sandbox-base", siv1.BaseLabel)
	}
	return "", ""
}

// Delete removes the record of a file's image. A missing one is success, and an image of the console stays.
func (a *Applier) Delete(ctx context.Context, tenantID, name string) error {
	return a.store.Delete(ctx, tenantID, name)
}

// List returns the tenant's images of files. `keelgate apply` neither sees nor prunes those of the console.
func (a *Applier) List(ctx context.Context, tenantID string) ([]declarative.Declared, error) {
	recs, err := a.store.List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]declarative.Declared, 0, len(recs))
	for _, r := range recs {
		if r.Origin != OriginConsole {
			out = append(out, declarative.Declared{Name: r.Name, UID: r.UID})
		}
	}
	return out, nil
}
