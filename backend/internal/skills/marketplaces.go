package skills

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// ConsoleMarketplace is one row of skill_marketplaces: a Marketplace made in
// the console, read with the GitHub App of one of the tenant's integrations.
type ConsoleMarketplace struct {
	ID          string
	TenantID    string
	Slug        string
	Origin      string
	Owner       string
	Repo        string
	Ref         string
	Integration string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// CreateMarketplaceRequest is the body of POST /v1/marketplaces.
type CreateMarketplaceRequest struct {
	Slug        string `json:"slug"`
	Origin      string `json:"origin"`
	Owner       string `json:"owner"`
	Repo        string `json:"repo"`
	Ref         string `json:"ref"`
	Integration string `json:"integration"`
}

// UpdateMarketplaceRequest is the body of PATCH /v1/marketplaces/{slug}. A nil
// field is left unchanged. The slug cannot change: bundles refer to it.
type UpdateMarketplaceRequest struct {
	Origin      *string `json:"origin"`
	Owner       *string `json:"owner"`
	Repo        *string `json:"repo"`
	Ref         *string `json:"ref"`
	Integration *string `json:"integration"`
}

// BundleUse names a bundle that holds skills of a Marketplace.
type BundleUse struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// MarketplaceInUseError refuses an unconfirmed delete of a Marketplace that
// bundles use.
type MarketplaceInUseError struct {
	Bundles []BundleUse
}

func (e *MarketplaceInUseError) Error() string {
	names := make([]string, len(e.Bundles))
	for i, b := range e.Bundles {
		names[i] = b.Name
	}
	return "these bundles use the marketplace: " + strings.Join(names, ", ")
}

// Field limits of a console Marketplace.
const (
	maxRepositoryName = 100
	maxRef            = 255
)

// repositoryName matches a GitHub account or repository name, as the
// SkillMarketplace resource does.
var repositoryName = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// validate checks the fields of m. A console Marketplace keeps the rules of the
// SkillMarketplace resource.
func (m ConsoleMarketplace) validate() error {
	switch {
	case !slugPattern.MatchString(m.Slug):
		return fmt.Errorf("%w: slug must be a lowercase DNS label of at most 63 characters", ErrInvalidMarketplace)
	case m.Slug == ReservedMarketplaceSlug:
		return fmt.Errorf("%w: the slug %q is reserved", ErrInvalidMarketplace, m.Slug)
	case m.Origin != originInternal && m.Origin != originExternal:
		return fmt.Errorf("%w: origin must be internal or external", ErrInvalidMarketplace)
	case !isRepositoryName(m.Owner):
		return fmt.Errorf("%w: owner must name a GitHub account", ErrInvalidMarketplace)
	case !isRepositoryName(m.Repo):
		return fmt.Errorf("%w: repository must name a GitHub repository", ErrInvalidMarketplace)
	case !isRef(m.Ref):
		return fmt.Errorf("%w: ref must be a branch or commit SHA", ErrInvalidMarketplace)
	case m.Integration == "":
		return fmt.Errorf("%w: choose a GitHub integration", ErrInvalidMarketplace)
	}
	return nil
}

// isRepositoryName also refuses "." and "..", which would change the API path.
func isRepositoryName(s string) bool {
	return len(s) <= maxRepositoryName && s != "." && s != ".." && repositoryName.MatchString(s)
}

// isRef accepts the empty ref, the default branch, and refuses what no Git ref
// name holds.
func isRef(ref string) bool {
	if ref == "" {
		return true
	}
	return len(ref) <= maxRef && isSkillPath(ref) && !strings.Contains(ref, "..") &&
		!strings.ContainsFunc(ref, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(`~^:?*[\`, r)
		})
}

// sameRepository reports whether owner/repo is the repository of m.
func sameRepository(m *Marketplace, owner, repo string) bool {
	return strings.EqualFold(m.Owner, owner) && strings.EqualFold(m.Repo, repo)
}

// integrationAuthorizer decides whether the caller may read repository content
// through an integration's connection.
type integrationAuthorizer interface {
	MayUse(ctx context.Context, connection string) (bool, error)
}

// marketplaceStore is the repository surface the write service uses.
type marketplaceStore interface {
	GetMarketplace(ctx context.Context, tenantID, slug string) (*ConsoleMarketplace, error)
	CreateMarketplace(ctx context.Context, m ConsoleMarketplace) (*ConsoleMarketplace, error)
	UpdateMarketplace(ctx context.Context, m ConsoleMarketplace, readAt time.Time) (*ConsoleMarketplace, error)
	DeleteMarketplace(ctx context.Context, tenantID, slug string) error
}

// consoleRegistry is the registry surface the write service uses.
type consoleRegistry interface {
	Declared(tenantID string) []*Marketplace
	GitHubConnection(tenantID, integration string) (string, bool)
	Candidate(m ConsoleMarketplace) *Marketplace
	Refresh(ctx context.Context) error
}

// commitResolver checks that a Marketplace's repository and ref can be read.
type commitResolver interface {
	ResolveCommit(ctx context.Context, m *Marketplace, etag string) (string, string, error)
}

// bundleLister lists a tenant's bundles.
type bundleLister interface {
	ListBundles(ctx context.Context, tenantID string) ([]Bundle, error)
}

// authoringSwitch says whether a tenant authors its items through the API.
type authoringSwitch interface {
	APIAuthoringEnabled(tenantID string) bool
}

// MarketplaceWriter creates, changes and deletes console Marketplaces.
type MarketplaceWriter struct {
	store     marketplaceStore
	registry  consoleRegistry
	resolver  commitResolver
	bundles   bundleLister
	authoring authoringSwitch
	access    integrationAuthorizer
}

// NewMarketplaceWriter returns a MarketplaceWriter.
func NewMarketplaceWriter(store marketplaceStore, registry consoleRegistry, resolver commitResolver, bundles bundleLister, authoring authoringSwitch, access integrationAuthorizer) *MarketplaceWriter {
	return &MarketplaceWriter{store: store, registry: registry, resolver: resolver, bundles: bundles, authoring: authoring, access: access}
}

// Create stores a new console Marketplace.
func (w *MarketplaceWriter) Create(ctx context.Context, tenantID string, req CreateMarketplaceRequest) (MarketplaceSummary, error) {
	if !w.authoring.APIAuthoringEnabled(tenantID) {
		return MarketplaceSummary{}, errAuthoringDisabled
	}
	m := ConsoleMarketplace{
		TenantID: tenantID, Slug: req.Slug, Origin: req.Origin, Owner: req.Owner, Repo: req.Repo,
		Ref: req.Ref, Integration: req.Integration,
	}
	if err := m.validate(); err != nil {
		return MarketplaceSummary{}, err
	}
	for _, d := range w.registry.Declared(tenantID) {
		if d.Slug == m.Slug {
			return MarketplaceSummary{}, fmt.Errorf("%w: the slug %q is taken", ErrMarketplaceExists, m.Slug)
		}
		if sameRepository(d, m.Owner, m.Repo) {
			return MarketplaceSummary{}, fmt.Errorf("%w: %q already serves this repository", ErrMarketplaceExists, d.Slug)
		}
	}
	if err := w.verify(ctx, m); err != nil {
		return MarketplaceSummary{}, err
	}
	created, err := w.store.CreateMarketplace(ctx, m)
	if err != nil {
		return MarketplaceSummary{}, err
	}
	return w.written(ctx, *created), nil
}

// Update changes a console Marketplace. A declared one is refused.
func (w *MarketplaceWriter) Update(ctx context.Context, tenantID, slug string, req UpdateMarketplaceRequest) (MarketplaceSummary, error) {
	current, err := w.writable(ctx, tenantID, slug)
	if err != nil {
		return MarketplaceSummary{}, err
	}
	m := *current
	for _, f := range []struct {
		to   *string
		from *string
	}{{&m.Origin, req.Origin}, {&m.Owner, req.Owner}, {&m.Repo, req.Repo}, {&m.Ref, req.Ref}, {&m.Integration, req.Integration}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	if err = m.validate(); err != nil {
		return MarketplaceSummary{}, err
	}
	if !strings.EqualFold(m.Owner, current.Owner) || !strings.EqualFold(m.Repo, current.Repo) {
		for _, d := range w.registry.Declared(tenantID) {
			if sameRepository(d, m.Owner, m.Repo) {
				return MarketplaceSummary{}, fmt.Errorf("%w: %q already serves this repository", ErrMarketplaceExists, d.Slug)
			}
		}
	}
	if err = w.verify(ctx, m); err != nil {
		return MarketplaceSummary{}, err
	}
	// A write since the read would combine with fields that were not checked.
	updated, err := w.store.UpdateMarketplace(ctx, m, current.UpdatedAt)
	if err != nil {
		return MarketplaceSummary{}, err
	}
	return w.written(ctx, *updated), nil
}

// Delete deletes a console Marketplace. One that bundles use is refused with a
// *MarketplaceInUseError unless confirmed.
func (w *MarketplaceWriter) Delete(ctx context.Context, tenantID, slug string, confirmed bool) error {
	if _, err := w.writable(ctx, tenantID, slug); err != nil {
		return err
	}
	// Bundles of a slug a declared Marketplace holds read that one, and keep it.
	if !confirmed && !w.declared(tenantID, slug) {
		used, err := w.bundlesUsing(ctx, tenantID, slug)
		if err != nil {
			return err
		}
		if len(used) > 0 {
			return &MarketplaceInUseError{Bundles: used}
		}
	}
	if err := w.store.DeleteMarketplace(ctx, tenantID, slug); err != nil {
		return err
	}
	w.refresh(ctx)
	return nil
}

// writable returns the console Marketplace with slug. A slug only a declared
// Marketplace holds is managed by its resource.
func (w *MarketplaceWriter) writable(ctx context.Context, tenantID, slug string) (*ConsoleMarketplace, error) {
	if !w.authoring.APIAuthoringEnabled(tenantID) {
		return nil, errAuthoringDisabled
	}
	m, err := w.store.GetMarketplace(ctx, tenantID, slug)
	if errors.Is(err, ErrMarketplaceNotFound) && w.declared(tenantID, slug) {
		return nil, errDeclaredMarketplace
	}
	return m, err
}

func (w *MarketplaceWriter) declared(tenantID, slug string) bool {
	for _, d := range w.registry.Declared(tenantID) {
		if d.Slug == slug {
			return true
		}
	}
	return false
}

// verify checks that the caller may use the integration and that its App reads
// the repository at the ref.
func (w *MarketplaceWriter) verify(ctx context.Context, m ConsoleMarketplace) error {
	connection, ok := w.registry.GitHubConnection(m.TenantID, m.Integration)
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownIntegration, m.Integration)
	}
	allowed, err := w.access.MayUse(ctx, connection)
	if err != nil {
		return fmt.Errorf("check use of integration %q: %w", m.Integration, err)
	}
	if !allowed {
		return fmt.Errorf("%w: %s", ErrIntegrationForbidden, m.Integration)
	}
	_, _, err = w.resolver.ResolveCommit(ctx, w.registry.Candidate(m), "")
	if err == nil {
		return nil
	}
	return verifyError(err)
}

func (w *MarketplaceWriter) bundlesUsing(ctx context.Context, tenantID, slug string) ([]BundleUse, error) {
	bundles, err := w.bundles.ListBundles(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list bundles: %w", err)
	}
	var out []BundleUse
	for _, b := range bundles {
		for _, ref := range b.Skills {
			if ref.Marketplace == slug {
				out = append(out, BundleUse{Slug: b.Slug, Name: b.Name})
				break
			}
		}
	}
	return out, nil
}

// written serves a stored Marketplace at once and returns it.
func (w *MarketplaceWriter) written(ctx context.Context, m ConsoleMarketplace) MarketplaceSummary {
	w.refresh(ctx)
	return MarketplaceSummary{
		Slug: m.Slug, Origin: m.Origin, Name: m.Repo, Repository: m.Owner + "/" + m.Repo, Ref: m.Ref,
		Source: sourceAPI, Integration: m.Integration,
	}
}

// refresh reloads the registry after a committed write. A failure is logged by
// the registry, whose next reload picks the write up.
func (w *MarketplaceWriter) refresh(ctx context.Context) {
	_ = w.registry.Refresh(context.WithoutCancel(ctx))
}
