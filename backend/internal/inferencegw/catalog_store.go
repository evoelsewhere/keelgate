package inferencegw

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// CatalogStore is the write-side facade for the virtual model catalog.
// It coordinates DB writes (via CatalogRepository) with atomic cache refreshes
// (via RoutingEngine.LoadVirtualCatalog) so the routing engine's in-memory state
// always reflects what is persisted.
//
// All mutating methods write to the DB first, then refresh the cache. A write
// that committed has succeeded: a refresh that fails is logged, and the next
// load picks the write up, at the latest the periodic scope registration.
type CatalogStore struct {
	repo   CatalogRepository
	router *RoutingEngine
	logger logging.Logger
	// reload orders the reading of a snapshot with its storing, so that the last
	// reload to run holds every committed write.
	reload sync.Mutex
}

// catalogReloadTimeout bounds the refresh after a committed write.
const catalogReloadTimeout = 10 * time.Second

// NewCatalogStore constructs a CatalogStore.
func NewCatalogStore(repo CatalogRepository, router *RoutingEngine, logger logging.Logger) *CatalogStore {
	return &CatalogStore{repo: repo, router: router, logger: logger}
}

// Load reads the full catalog from the DB and atomically loads it into the
// routing engine. Called at startup and can be called manually to force a sync.
// Returns the number of virtual models loaded.
func (s *CatalogStore) Load(ctx context.Context) (int, error) {
	s.reload.Lock()
	defer s.reload.Unlock()
	snap, err := s.repo.LoadSnapshot(ctx)
	if err != nil {
		return 0, fmt.Errorf("catalog load: %w", err)
	}
	s.router.LoadVirtualCatalog(snap)
	return len(snap.list), nil
}

// SyncForScopeRegistration refreshes this replica from the shared catalog
// before it publishes a vocabulary snapshot. A write can reach another gateway
// replica, so the local cache alone is not authoritative for pruning scopes.
// This load must not fire the catalog hook: that hook starts registration.
func (s *CatalogStore) SyncForScopeRegistration(ctx context.Context) error {
	s.reload.Lock()
	defer s.reload.Unlock()
	snap, err := s.repo.LoadSnapshot(ctx)
	if err != nil {
		return fmt.Errorf("catalog load for scope registration: %w", err)
	}
	s.router.loadVirtualCatalog(snap, false)
	return nil
}

// ── Virtual model mutations ───────────────────────────────────────────────────

// CreateVirtualModel persists a new virtual model and refreshes the cache.
func (s *CatalogStore) CreateVirtualModel(ctx context.Context, vm VirtualModel) error {
	if err := s.repo.CreateVirtualModel(ctx, vm); err != nil {
		return err
	}
	s.refresh(ctx)
	return nil
}

// UpdateVirtualModel replaces a virtual model and refreshes the cache.
// Returns the updated model with DB-generated timestamps.
func (s *CatalogStore) UpdateVirtualModel(ctx context.Context, vm VirtualModel) (VirtualModel, error) {
	updated, err := s.repo.UpdateVirtualModel(ctx, vm)
	if err != nil {
		return VirtualModel{}, err
	}
	s.refresh(ctx)
	return updated, nil
}

// DeleteVirtualModel removes a virtual model and refreshes the cache.
func (s *CatalogStore) DeleteVirtualModel(ctx context.Context, id string) error {
	if err := s.repo.DeleteVirtualModel(ctx, id); err != nil {
		return err
	}
	s.refresh(ctx)
	return nil
}

// UpsertDeclaredVirtualModel projects a VirtualModel resource, returns its
// row id and refreshes the cache. The cache is left alone when the row already matched.
func (s *CatalogStore) UpsertDeclaredVirtualModel(ctx context.Context, vm VirtualModel) (string, error) {
	id, changed, err := s.repo.UpsertDeclaredVirtualModel(ctx, vm)
	if err != nil || !changed {
		return id, err
	}
	s.refresh(ctx)
	return id, nil
}

// DeleteDeclaredVirtualModel deletes a resource's row and refreshes the cache
// when there was one.
func (s *CatalogStore) DeleteDeclaredVirtualModel(ctx context.Context, resourceName string) error {
	deleted, err := s.repo.DeleteDeclaredVirtualModel(ctx, resourceName)
	if err != nil || !deleted {
		return err
	}
	s.refresh(ctx)
	return nil
}

// ListDeclaredVirtualModels returns the resource of every declared row.
func (s *CatalogStore) ListDeclaredVirtualModels(ctx context.Context) ([]declarative.Declared, error) {
	return s.repo.ListDeclaredVirtualModels(ctx)
}

// ── Read-only pass-throughs ───────────────────────────────────────────────────

// GetVirtualModel returns a single virtual model with its routes.
func (s *CatalogStore) GetVirtualModel(ctx context.Context, id string) (VirtualModel, error) {
	return s.repo.GetVirtualModel(ctx, id)
}

// ListVirtualModels returns all virtual models ordered by (family, name).
func (s *CatalogStore) ListVirtualModels(ctx context.Context) ([]VirtualModel, error) {
	return s.repo.ListVirtualModels(ctx)
}

// ── Provider model overrides ─────────────────────────────────────────────────

// SetProviderModelEnabled records an admin enable/disable decision for a provider
// model and refreshes the routing cache.
func (s *CatalogStore) SetProviderModelEnabled(
	ctx context.Context, provider ProviderName, modelID string, enabled bool,
) error {
	if err := s.repo.SetProviderModelEnabled(ctx, provider, modelID, enabled); err != nil {
		return err
	}
	s.refresh(ctx)
	return nil
}

// ListProviderModelOverrides returns all stored admin overrides.
func (s *CatalogStore) ListProviderModelOverrides(ctx context.Context) ([]ProviderModelOverride, error) {
	return s.repo.ListProviderModelOverrides(ctx)
}

// ListProviderModels returns the most recently discovered provider models from
// the routing engine's background discovery cache. Used by the admin Provider
// Catalog view. May return nil if no discovery sweep has completed yet.
func (s *CatalogStore) ListProviderModels() []ProviderModel {
	return s.router.ProviderModels()
}

// RefreshProviderModels triggers a live discovery sweep across all configured
// providers and updates the in-memory cache. Safe to call concurrently.
func (s *CatalogStore) RefreshProviderModels(ctx context.Context) error {
	_, err := s.router.ListModels(ctx)
	return err
}

// ── internal ─────────────────────────────────────────────────────────────────

// refresh reloads the catalog after a committed write. The write stands
// whatever happens here, so the reload does not depend on the caller staying,
// and a failure is logged.
func (s *CatalogStore) refresh(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), catalogReloadTimeout)
	defer cancel()
	if _, err := s.Load(ctx); err != nil {
		s.logger.Error(ctx, "catalog write stored but not loaded", logging.Field{Key: "error", Value: err.Error()})
	}
}
