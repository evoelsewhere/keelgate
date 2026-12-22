// Package v1alpha1 holds the SandboxImage API types. keelgate-agents validates each image, pins its digest
// and reads the status when it starts a sandbox.
//
// See docs/adr/2026-10-03-sandbox-environments.md.
package v1alpha1

import (
	"fmt"
	"regexp"
	"strings"

	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// BaseLabel marks an image built on keelgate-sandbox-base. Its value is the base version.
const BaseLabel = "io.keelgate.sandbox.base"

// BaseName is the SandboxImage every tenant has for the base image. An
// environment without an image uses it.
const BaseName = "keelgate-base"

// BaseDescription describes the base image wherever it is listed.
func BaseDescription(product string) string {
	return "The " + product + " base image: general command-line tools, Go and Python."
}

// BundledImage is one sandbox image keelgate ships and keelgate-agents offers
// in every tenant (docs/adr/2026-10-07-bundled-sandbox-images.md).
type BundledImage struct {
	// Key is the image's key under agents.bundledSandboxImages in the keelgate-agents config.
	Key  string
	Name string
	// Extras is what the image adds to the base image, for Description.
	Extras string
}

// Description describes the image wherever it is listed.
func (b BundledImage) Description(product string) string {
	return "The " + product + " base image plus " + b.Extras + "."
}

// Bundled lists the bundled sandbox images.
var Bundled = []BundledImage{
	{Key: "go", Name: "keelgate-go", Extras: "golangci-lint, buf and protoc"},
	{Key: "python", Name: "keelgate-python", Extras: "ruff and pytest"},
	{Key: "node", Name: "keelgate-node", Extras: "Node LTS and pnpm"},
}

// SandboxUID is the user every sandbox image runs as.
const SandboxUID = 100

// ConditionValid is the condition type on SandboxImage status that says whether the image may run.
const ConditionValid = "Valid"

// SandboxImage registers one sandbox image for the tenant whose namespace holds
// it. The image must be built on keelgate-sandbox-base: it runs as uid 100 and
// carries the io.keelgate.sandbox.base label. keelgate-agents validates it and
// resolves its digest. Environments select it by name. The platform provides
// keelgate-base, the base image, in every tenant, and the enabled bundled
// images keelgate-go, keelgate-python and keelgate-node.
type SandboxImage struct {
	dv1.TypeMeta   `json:",inline"`
	dv1.ObjectMeta `json:"metadata"`

	Spec   Spec   `json:"spec"`
	Status Status `json:"status"`

	// Builtin marks an image the platform provides. The install chooses its reference, so it needs no verdict and runs by
	// that reference: an image built on the host has no registry digest.
	Builtin bool `json:"-"`
}

// Spec names the image and how to pull it.
type Spec struct {
	// Image is the image reference, by tag or by digest.
	Image string `json:"image"`
	// Description is shown to people choosing an image for an environment.
	Description string `json:"description,omitempty"`
	// PullSecretRef is a docker-registry Secret in this namespace.
	// keelgate-agents reads the registry with it when it validates the image.
	PullSecretRef *SecretNameRef `json:"pullSecretRef,omitempty"`
	// Warm asks for the image to be on the host before a sandbox starts from it:
	// it is pulled when it is applied and when keelgate-agents starts.
	Warm bool `json:"warm"`
}

// SecretNameRef names a Secret in the resource's namespace.
type SecretNameRef struct {
	Name string `json:"name"`
}

// Status is written by keelgate-agents. Image and Digest are the reference it
// last read from the registry and the digest that reference resolved to.
type Status struct {
	// Image is the image reference keelgate-agents last read from the registry.
	// Digest is what it resolved to.
	Image string `json:"image,omitempty"`
	// Digest is the resolved image digest. Sandboxes pull the image by it.
	Digest             string          `json:"digest,omitempty"`
	ObservedGeneration int64           `json:"observedGeneration,omitempty"`
	Conditions         []dv1.Condition `json:"conditions,omitempty"`
}

// Valid reasons that reject an image. Any other not-valid state may still pass on a later read.
const (
	ReasonWrongUser        = "WrongUser"
	ReasonMissingBaseLabel = "MissingBaseLabel"
)

// Valid reports whether keelgate-agents accepted the image the spec names now.
func (s *SandboxImage) Valid() bool {
	if s.Builtin {
		return true
	}
	c := dv1.FindCondition(s.Status.Conditions, ConditionValid)
	return s.Status.Digest != "" && s.Status.Image == s.Spec.Image && c != nil && c.Status == dv1.ConditionTrue
}

// Rejected reports whether keelgate-agents read the image the spec names and refused it.
func (s *SandboxImage) Rejected() bool {
	c := dv1.FindCondition(s.Status.Conditions, ConditionValid)
	return s.Status.Image == s.Spec.Image && c != nil && c.Status == dv1.ConditionFalse &&
		(c.Reason == ReasonWrongUser || c.Reason == ReasonMissingBaseLabel)
}

// PinnedRef is the validated image reference pinned to its digest, or the reference of a builtin image.
func (s *SandboxImage) PinnedRef() string {
	if s.Builtin {
		return s.Spec.Image
	}
	return pin(s.Status.Image, s.Status.Digest)
}

// pin replaces any tag or digest on ref with digest.
func pin(ref, digest string) string {
	repo := ref
	if i := strings.IndexByte(repo, '@'); i >= 0 {
		repo = repo[:i]
	}
	// A colon after the last slash starts a tag. A colon before it is a registry port.
	if i, j := strings.LastIndexByte(repo, ':'), strings.LastIndexByte(repo, '/'); i > j {
		repo = repo[:i]
	}
	return repo + "@" + digest
}

// Problem is the message of the Valid condition when it is false, or "". It
// says why the image cannot run, such as that it runs as root.
func (s *SandboxImage) Problem() string {
	if c := dv1.FindCondition(s.Status.Conditions, ConditionValid); c != nil && c.Status == dv1.ConditionFalse {
		return c.Message
	}
	return ""
}

var dnsLabelRE = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

// Validate checks the SandboxImage's fields.
func (s *SandboxImage) Validate() error {
	var problems []string
	if !dnsLabelRE.MatchString(s.Name) || len(s.Name) > 63 {
		problems = append(problems, "metadata.name: must be a DNS label of at most 63 characters")
	}
	if s.Spec.Image == "" {
		problems = append(problems, "spec.image: must not be empty")
	}
	if r := s.Spec.PullSecretRef; r != nil && r.Name == "" {
		problems = append(problems, "spec.pullSecretRef.name: must not be empty")
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", dv1.ErrInvalid, strings.Join(problems, "; "))
	}
	return nil
}
