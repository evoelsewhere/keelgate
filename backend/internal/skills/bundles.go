package skills

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"time"
	"unicode/utf8"

	"golang.org/x/sync/semaphore"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// Bundle limits. A declared SkillBundle has the same ones.
const (
	maxBundleName        = 100
	maxBundleDescription = 500
	maxBundleSkills      = 50
)

// slugPattern is a DNS label, so a slug can also be a SkillBundle's metadata.name.
var slugPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

// SkillRef names one skill by its Marketplace slug and folder path.
type SkillRef = skillsclient.SkillRef

// Bundle is one row of skill_bundles.
type Bundle struct {
	ID                 string
	TenantID           string
	Slug               string
	Name               string
	Description        string
	Skills             []SkillRef
	Plugins            []PluginRef
	Source             string
	ResourceUID        string
	ResourceGeneration int64
	Repository         string
	CreatedAt          time.Time
	UpdatedAt          time.Time
	// SourceID, SourceSlug and Plugin name the plugin the bundle was made
	// from. Edited means a person changed it since, so updates leave it.
	SourceID   string
	SourceSlug string
	Plugin     string
	Edited     bool
}

// BundleSkill is one skill of a bundle as the API returns it. Skill and Commit
// are empty while the skill's Marketplace cannot be read.
type BundleSkill struct {
	Marketplace string        `json:"marketplace"`
	Path        string        `json:"path"`
	Skill       *SkillSummary `json:"skill"`
	Repository  string        `json:"repository"`
	Ref         string        `json:"ref"`
	Commit      string        `json:"commit"`
}

// BundleView is a bundle in the API. Failures lists the Marketplaces whose
// skills could not be described.
type BundleView struct {
	ID          string               `json:"id"`
	Slug        string               `json:"slug"`
	Name        string               `json:"name"`
	Description string               `json:"description"`
	Skills      []BundleSkill        `json:"skills"`
	Plugins     []BundlePlugin       `json:"plugins"`
	Source      string               `json:"source"`
	Repository  string               `json:"repository,omitempty"`
	FromPlugin  *BundleOrigin        `json:"fromPlugin,omitempty"`
	CreatedAt   time.Time            `json:"createdAt"`
	UpdatedAt   time.Time            `json:"updatedAt"`
	Failures    []MarketplaceFailure `json:"failures,omitempty"`
}

// BundleOrigin is the imported plugin a bundle was made from.
type BundleOrigin struct {
	Source string `json:"source"`
	Plugin string `json:"plugin"`
	Edited bool   `json:"edited"`
}

// ListBundlesResponse is the response of GET /v1/bundles.
type ListBundlesResponse struct {
	Bundles  []BundleView         `json:"bundles"`
	Failures []MarketplaceFailure `json:"failures,omitempty"`
}

// CreateBundleRequest is the body of POST /v1/bundles.
type CreateBundleRequest struct {
	Slug        string      `json:"slug"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Skills      []SkillRef  `json:"skills"`
	Plugins     []PluginRef `json:"plugins"`
}

// UpdateBundleRequest is the body of PATCH /v1/bundles/{slug}. A nil field is
// left unchanged. A replacement and a membership edit are mutually exclusive.
type UpdateBundleRequest struct {
	Name         *string     `json:"name"`
	Description  *string     `json:"description"`
	Skills       *[]SkillRef `json:"skills"`
	AddSkills    []SkillRef  `json:"add_skills,omitempty"`
	RemoveSkills []SkillRef  `json:"remove_skills,omitempty"`
	// Plugins, AddPlugins and RemovePlugins work like the skill fields.
	Plugins       *[]PluginRef `json:"plugins"`
	AddPlugins    []PluginRef  `json:"add_plugins,omitempty"`
	RemovePlugins []PluginRef  `json:"remove_plugins,omitempty"`
}

// bundleStore is the repository surface the bundle service uses.
type bundleStore interface {
	BundlesBySlug(ctx context.Context, tenantID string, slugs []string) ([]Bundle, error)
	ListBundles(ctx context.Context, tenantID string) ([]Bundle, error)
	GetBundle(ctx context.Context, tenantID, slug string) (*Bundle, error)
	CreateBundle(ctx context.Context, b Bundle) (*Bundle, error)
	UpdateBundle(ctx context.Context, tenantID, slug string, apply func(*Bundle) error) (*Bundle, error)
	DeleteBundle(ctx context.Context, tenantID, slug string) error
}

// bundleCatalog describes and resolves the skills bundles reference. *Service implements it.
type bundleCatalog interface {
	describe(ctx context.Context, tenantID string, refs []SkillRef) (map[SkillRef]BundleSkill, []failedMarketplace, error)
	resolveRun(ctx context.Context, tenantID string, refs []SkillRef, limit int64) (map[SkillRef]RunSkill, error)
	blobs(ctx context.Context, tenantID string, req BlobsRequest, limit int64) (map[string]string, error)
}

// BundleService serves a tenant's skill bundles.
type BundleService struct {
	store    bundleStore
	registry marketplaceFinder
	catalog  bundleCatalog
	logger   logging.Logger
	runs     RunLimits
	// runSlots bounds concurrent run resolutions; nil is no bound.
	runSlots *semaphore.Weighted
	plugins  pluginReader
	// snapshots holds the repositories read for runs; nil is none.
	snapshots snapshotStore
}

// WithRepositories serves the files of the repositories read into store.
func (s *BundleService) WithRepositories(store snapshotStore) *BundleService {
	s.snapshots = store
	return s
}

// WithPlugins lets bundles hold the plugins that reader stores.
func (s *BundleService) WithPlugins(reader pluginReader) *BundleService {
	s.plugins = reader
	return s
}

// RunLimits bound the run resolution API. Zero is no cap.
type RunLimits struct {
	// SkillBytes caps the file bytes of the skills one run starts with.
	SkillBytes int64
	// Resolutions caps concurrent resolutions, so a burst of run starts queues
	// instead of holding every response in memory at once.
	Resolutions int64
}

// NewBundleService returns a BundleService that checks Marketplaces against
// registry, reads skills through catalog and resolves runs within runs.
func NewBundleService(store bundleStore, registry marketplaceFinder, catalog bundleCatalog, runs RunLimits, logger logging.Logger) *BundleService {
	s := &BundleService{store: store, registry: registry, catalog: catalog, runs: runs, logger: logger, plugins: noPlugins{}}
	if runs.Resolutions > 0 {
		s.runSlots = semaphore.NewWeighted(runs.Resolutions)
	}
	return s
}

// ListBundles returns the tenant's bundles in slug order with their skills.
func (s *BundleService) ListBundles(ctx context.Context, tenantID string) (ListBundlesResponse, error) {
	bundles, err := s.store.ListBundles(ctx, tenantID)
	if err != nil {
		return ListBundlesResponse{}, err
	}
	set := newPluginSet(s.plugins, tenantID)
	refs, err := pluginRefs(ctx, set, bundles)
	if err != nil {
		return ListBundlesResponse{}, err
	}
	for _, b := range bundles {
		refs = append(refs, b.Skills...)
	}
	described, failed, err := s.catalog.describe(ctx, tenantID, uniqueRefs(refs))
	if err != nil {
		return ListBundlesResponse{}, err
	}
	out := ListBundlesResponse{Bundles: make([]BundleView, len(bundles)), Failures: failures(failed)}
	for i, b := range bundles {
		out.Bundles[i] = view(b, described)
		if out.Bundles[i].Plugins, err = pluginViews(ctx, set, b, described); err != nil {
			return ListBundlesResponse{}, err
		}
	}
	return out, nil
}

// GetBundle returns one bundle with its skills.
func (s *BundleService) GetBundle(ctx context.Context, tenantID, slug string) (BundleView, error) {
	b, err := s.store.GetBundle(ctx, tenantID, slug)
	if err != nil {
		return BundleView{}, err
	}
	return s.describeOne(ctx, *b)
}

// CreateBundle stores a new API bundle.
func (s *BundleService) CreateBundle(ctx context.Context, tenantID string, req CreateBundleRequest) (BundleView, error) {
	b := Bundle{TenantID: tenantID, Slug: req.Slug, Name: req.Name, Description: req.Description, Skills: nonNilRefs(req.Skills), Plugins: req.Plugins, Source: declarative.SourceAPI}
	if err := s.validate(ctx, b); err != nil {
		return BundleView{}, err
	}
	created, err := s.store.CreateBundle(ctx, b)
	if err != nil {
		return BundleView{}, err
	}
	return s.writtenView(ctx, *created), nil
}

func (req UpdateBundleRequest) validateEdits() error {
	if len(req.AddSkills) > maxBundleSkills || len(req.RemoveSkills) > maxBundleSkills {
		return fmt.Errorf("%w: too many skill edits", ErrInvalidBundle)
	}
	if req.Skills != nil && (req.AddSkills != nil || req.RemoveSkills != nil) {
		return fmt.Errorf("%w: cannot combine skills with add_skills or remove_skills", ErrInvalidBundle)
	}
	for _, ref := range req.RemoveSkills {
		if ref.Marketplace == "" || !isSkillPath(ref.Path) || slices.Contains(req.AddSkills, ref) {
			return fmt.Errorf("%w: invalid or conflicting skill removal", ErrInvalidBundle)
		}
	}
	return req.validatePluginEdits()
}

func (req UpdateBundleRequest) validatePluginEdits() error {
	if len(req.AddPlugins) > maxBundlePlugins || len(req.RemovePlugins) > maxBundlePlugins {
		return fmt.Errorf("%w: too many plugin edits", ErrInvalidBundle)
	}
	if req.Plugins != nil && (req.AddPlugins != nil || req.RemovePlugins != nil) {
		return fmt.Errorf("%w: cannot combine plugins with add_plugins or remove_plugins", ErrInvalidBundle)
	}
	for _, ref := range req.RemovePlugins {
		if ref.Source == "" || ref.Name == "" || slices.Contains(req.AddPlugins, ref) {
			return fmt.Errorf("%w: invalid or conflicting plugin removal", ErrInvalidBundle)
		}
	}
	return nil
}

// UpdateBundle changes an API bundle. The fields
// merge under the row lock. Only the Marketplaces of added skills are checked.
// A declared bundle is refused with declarative.ErrManagedByResource.
func (s *BundleService) UpdateBundle(ctx context.Context, tenantID, slug string, req UpdateBundleRequest) (BundleView, error) {
	if err := req.validateEdits(); err != nil {
		return BundleView{}, err
	}
	var before []SkillRef
	var held []PluginRef
	updated, err := s.store.UpdateBundle(ctx, tenantID, slug, func(b *Bundle) error {
		before, held = slices.Clone(b.Skills), slices.Clone(b.Plugins)
		if req.Name != nil {
			b.Name = *req.Name
		}
		if req.Description != nil {
			b.Description = *req.Description
		}
		if req.Skills != nil {
			b.Skills = nonNilRefs(*req.Skills)
		} else {
			// Merge into the locked row. A catalog view can omit an absent skill.
			b.Skills = slices.DeleteFunc(slices.Clone(b.Skills), func(ref SkillRef) bool { return slices.Contains(req.RemoveSkills, ref) })
			for _, ref := range req.AddSkills {
				if !slices.Contains(b.Skills, ref) {
					b.Skills = append(b.Skills, ref)
				}
			}
		}
		req.mergePlugins(b)
		if err := validateBundle(*b); err != nil {
			return err
		}
		if err := checkPlugins(ctx, s.plugins, tenantID, addedPlugins(held, b.Plugins)); err != nil {
			return err
		}
		return checkMarketplaces(ctx, s.registry, tenantID, addedRefs(before, b.Skills))
	})
	if err != nil {
		return BundleView{}, err
	}
	return s.writtenView(ctx, *updated), nil
}

// mergePlugins applies the plugin fields of the request to b.
func (req UpdateBundleRequest) mergePlugins(b *Bundle) {
	if req.Plugins != nil {
		b.Plugins = slices.Clone(*req.Plugins)
		return
	}
	b.Plugins = slices.DeleteFunc(slices.Clone(b.Plugins), func(ref PluginRef) bool { return slices.Contains(req.RemovePlugins, ref) })
	for _, ref := range req.AddPlugins {
		if !slices.Contains(b.Plugins, ref) {
			b.Plugins = append(b.Plugins, ref)
		}
	}
}

// writtenView describes a bundle that is already stored. A describe failure
// is logged and the skills are returned without catalog fields, so a
// committed write never answers as failed.
func (s *BundleService) writtenView(ctx context.Context, b Bundle) BundleView {
	v, err := s.describeOne(ctx, b)
	if err == nil {
		return v
	}
	s.logger.Warn(ctx, "failed to describe a written skill bundle", logging.Field{Key: "slug", Value: b.Slug}, logging.Field{Key: "error", Value: err.Error()})
	v = view(b, nil)
	for _, ref := range b.Skills {
		skill := BundleSkill{Marketplace: ref.Marketplace, Path: ref.Path}
		if m, ok, err := s.registry.Find(ctx, b.TenantID, ref.Marketplace); err == nil && ok {
			skill.Repository, skill.Ref = m.Repository(), m.Ref
		}
		v.Skills = append(v.Skills, skill)
	}
	for _, ref := range b.Plugins {
		v.Plugins = append(v.Plugins, BundlePlugin{Source: ref.Source, Name: ref.Name, Counts: map[string]int{}, Skills: []BundleSkill{}, Uses: leftOutLines(nil)})
	}
	return v
}

// DeleteBundle deletes an API bundle. A declared bundle is refused.
func (s *BundleService) DeleteBundle(ctx context.Context, tenantID, slug string) error {
	return s.store.DeleteBundle(ctx, tenantID, slug)
}

// validate checks the fields of b and that each Marketplace exists for its tenant.
func (s *BundleService) validate(ctx context.Context, b Bundle) error {
	if err := validateBundle(b); err != nil {
		return err
	}
	if err := checkPlugins(ctx, s.plugins, b.TenantID, b.Plugins); err != nil {
		return err
	}
	return checkMarketplaces(ctx, s.registry, b.TenantID, b.Skills)
}

func (s *BundleService) describeOne(ctx context.Context, b Bundle) (BundleView, error) {
	set := newPluginSet(s.plugins, b.TenantID)
	refs, err := pluginRefs(ctx, set, []Bundle{b})
	if err != nil {
		return BundleView{}, err
	}
	described, failed, err := s.catalog.describe(ctx, b.TenantID, uniqueRefs(append(refs, b.Skills...)))
	if err != nil {
		return BundleView{}, err
	}
	v := view(b, described)
	v.Failures = failures(failed)
	if v.Plugins, err = pluginViews(ctx, set, b, described); err != nil {
		return BundleView{}, err
	}
	return v, nil
}

// view builds the API bundle. A skill described as absent is left out.
func view(b Bundle, described map[SkillRef]BundleSkill) BundleView {
	v := BundleView{
		ID: b.ID, Slug: b.Slug, Name: b.Name, Description: b.Description, Skills: []BundleSkill{}, Plugins: []BundlePlugin{},
		Source: b.Source, Repository: b.Repository, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt,
	}
	if b.SourceSlug != "" && b.Plugin != "" {
		v.FromPlugin = &BundleOrigin{Source: b.SourceSlug, Plugin: b.Plugin, Edited: b.Edited}
	}
	for _, ref := range b.Skills {
		if skill, ok := described[ref]; ok {
			v.Skills = append(v.Skills, skill)
		}
	}
	return v
}

func failures(failed []failedMarketplace) []MarketplaceFailure {
	var out []MarketplaceFailure
	for _, f := range failed {
		out = append(out, MarketplaceFailure{Marketplace: f.slug, Message: failureMessage(f.err)})
	}
	return out
}

// validateBundle checks the fields of a bundle without the Marketplaces.
func validateBundle(b Bundle) error {
	switch {
	case !slugPattern.MatchString(b.Slug):
		return fmt.Errorf("%w: slug must be a lowercase DNS label of at most 63 characters", ErrInvalidBundle)
	case b.Name == "" || utf8.RuneCountInString(b.Name) > maxBundleName:
		return fmt.Errorf("%w: name must be 1 to %d characters", ErrInvalidBundle, maxBundleName)
	case utf8.RuneCountInString(b.Description) > maxBundleDescription:
		return fmt.Errorf("%w: description must be at most %d characters", ErrInvalidBundle, maxBundleDescription)
	case len(b.Skills)+len(b.Plugins) == 0 || len(b.Skills)+len(b.Plugins) > maxBundleItems:
		return fmt.Errorf("%w: a bundle holds 1 to %d skills and plugins", ErrInvalidBundle, maxBundleItems)
	case len(b.Skills) > maxBundleSkills:
		return fmt.Errorf("%w: a bundle holds at most %d skills", ErrInvalidBundle, maxBundleSkills)
	case len(b.Plugins) > maxBundlePlugins:
		return fmt.Errorf("%w: a bundle holds at most %d plugins", ErrInvalidBundle, maxBundlePlugins)
	}
	if err := validatePluginRefs(b.Plugins); err != nil {
		return err
	}
	seen := make(map[SkillRef]bool, len(b.Skills))
	for _, ref := range b.Skills {
		if ref.Marketplace == "" || !isSkillPath(ref.Path) {
			return fmt.Errorf("%w: each skill needs a marketplace and a folder path", ErrInvalidBundle)
		}
		if seen[ref] {
			return fmt.Errorf("%w: skill %s:%s is listed twice", ErrInvalidBundle, ref.Marketplace, ref.Path)
		}
		seen[ref] = true
	}
	return nil
}

// validatePluginRefs checks that each plugin is named whole and once.
func validatePluginRefs(refs []PluginRef) error {
	held := make(map[PluginRef]bool, len(refs))
	for _, ref := range refs {
		if ref.Source == "" || ref.Name == "" || held[ref] {
			return fmt.Errorf("%w: each plugin needs a source and a name, and is listed once", ErrInvalidBundle)
		}
		held[ref] = true
	}
	return nil
}

// checkMarketplaces returns ErrUnknownMarketplace for the first ref whose
// Marketplace the tenant does not have.
func checkMarketplaces(ctx context.Context, registry marketplaceFinder, tenantID string, refs []SkillRef) error {
	for _, ref := range refs {
		_, ok, err := registry.Find(ctx, tenantID, ref.Marketplace)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: %q", ErrUnknownMarketplace, ref.Marketplace)
		}
	}
	return nil
}

// addedRefs lists the refs of after that before does not hold.
func addedRefs(before, after []SkillRef) []SkillRef {
	var out []SkillRef
	for _, ref := range after {
		if !slices.Contains(before, ref) {
			out = append(out, ref)
		}
	}
	return out
}

// uniqueRefs keeps the first of each ref.
func uniqueRefs(refs []SkillRef) []SkillRef {
	seen := make(map[SkillRef]bool, len(refs))
	return slices.DeleteFunc(slices.Clone(refs), func(r SkillRef) bool {
		if seen[r] {
			return true
		}
		seen[r] = true
		return false
	})
}

func nonNilRefs(refs []SkillRef) []SkillRef {
	if refs == nil {
		return []SkillRef{}
	}
	return refs
}
