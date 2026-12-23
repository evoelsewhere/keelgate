package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// declaredBundleStore is the repository surface the SkillBundle applier uses.
type declaredBundleStore interface {
	GetBundle(ctx context.Context, tenantID, slug string) (*Bundle, error)
	PutDeclaredBundle(ctx context.Context, b Bundle) (*Bundle, error)
	DeleteDeclaredBundle(ctx context.Context, tenantID, slug string) error
	ListDeclaredBundles(ctx context.Context, tenantID string) ([]declarative.Declared, error)
}

// BundleApplier projects SkillBundle resources into skill_bundles
// (docs/adr/2026-10-24-declarative-resources.md).
type BundleApplier struct {
	store    declaredBundleStore
	registry marketplaceFinder
	plugins  pluginReader
}

// WithPlugins lets declared bundles hold the plugins that reader stores.
func (a *BundleApplier) WithPlugins(reader pluginReader) *BundleApplier {
	a.plugins = reader
	return a
}

// NewBundleApplier returns the declarative.Applier for KindSkillBundles.
func NewBundleApplier(store declaredBundleStore, registry marketplaceFinder) *BundleApplier {
	return &BundleApplier{store: store, registry: registry, plugins: noPlugins{}}
}

// Apply creates or updates the bundle named item.Name. A Marketplace skills-service does not serve yet leaves it Pending.
func (a *BundleApplier) Apply(ctx context.Context, item declarative.Item) (declarative.Result, error) {
	var spec v1alpha1.SkillBundleSpec
	if err := json.Unmarshal(item.Spec, &spec); err != nil {
		return invalid(fmt.Errorf("decode spec: %w", err)), nil
	}
	b := Bundle{
		TenantID: item.TenantID, Slug: item.Name, Name: spec.Name, Description: spec.Description, Skills: []SkillRef{},
		Source: declarative.SourceDeclared, ResourceUID: item.UID, ResourceGeneration: item.Generation, Repository: item.Repository,
	}
	for _, s := range spec.Skills {
		b.Skills = append(b.Skills, SkillRef{Marketplace: s.Marketplace, Path: s.Path})
	}
	for _, p := range spec.Plugins {
		b.Plugins = append(b.Plugins, PluginRef{Source: p.Source, Name: p.Name})
	}
	if err := validateBundle(b); err != nil {
		return invalid(err), nil
	}
	missing, err := a.missing(ctx, b)
	if err != nil {
		return declarative.Result{}, err
	}
	if missing != "" {
		return declarative.Result{Outcome: declarative.OutcomePending, Message: missing}, nil
	}
	row, err := a.store.GetBundle(ctx, b.TenantID, b.Slug)
	if err != nil && !errors.Is(err, ErrBundleNotFound) {
		return declarative.Result{}, fmt.Errorf("get skill bundle %q: %w", b.Slug, err)
	}
	if row != nil && row.Source != declarative.SourceDeclared {
		return nameConflict(b.Slug), nil
	}
	if row != nil && sameDeclared(*row, b) {
		return projected(row.ID), nil
	}
	put, err := a.store.PutDeclaredBundle(ctx, b)
	if err != nil {
		return declarative.Result{}, fmt.Errorf("apply skill bundle %q: %w", b.Slug, err)
	}
	if put == nil {
		return nameConflict(b.Slug), nil
	}
	return projected(put.ID), nil
}

// missing says what b names that is not there yet, "" for nothing. `keelgate
// apply` checked the SkillMarketplace resources, but the registry here can lag
// behind the file it wrote, and a source is imported in the console. A pending
// bundle is sent again.
func (a *BundleApplier) missing(ctx context.Context, b Bundle) (string, error) {
	err := checkMarketplaces(ctx, a.registry, b.TenantID, b.Skills)
	if err == nil {
		err = checkPlugins(ctx, a.plugins, b.TenantID, b.Plugins)
	}
	switch {
	case err == nil:
		return "", nil
	case errors.Is(err, ErrUnknownMarketplace), errors.Is(err, ErrUnknownPlugin):
		return err.Error(), nil
	}
	return "", err
}

// Delete deletes the declared bundle. A bundle built through the API stays.
func (a *BundleApplier) Delete(ctx context.Context, tenantID, name string) error {
	return a.store.DeleteDeclaredBundle(ctx, tenantID, name)
}

// List returns the tenant's declared bundles.
func (a *BundleApplier) List(ctx context.Context, tenantID string) ([]declarative.Declared, error) {
	return a.store.ListDeclaredBundles(ctx, tenantID)
}

// sameDeclared reports whether row already holds the declared fields of b.
func sameDeclared(row, b Bundle) bool {
	return row.ResourceUID == b.ResourceUID && row.ResourceGeneration == b.ResourceGeneration && row.Repository == b.Repository &&
		row.Name == b.Name && row.Description == b.Description && slices.Equal(row.Skills, b.Skills) && slices.Equal(row.Plugins, b.Plugins)
}

func projected(id string) declarative.Result {
	return declarative.Result{Outcome: declarative.OutcomeProjected, ID: id, Ready: true}
}

func invalid(err error) declarative.Result {
	return declarative.Result{Outcome: declarative.OutcomeInvalid, Message: err.Error()}
}

func nameConflict(slug string) declarative.Result {
	return declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: fmt.Sprintf("a skill bundle named %q was created through the API", slug)}
}
