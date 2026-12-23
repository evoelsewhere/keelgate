package skills

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/marketplace"
)

// Marketplace origins.
const (
	originInternal = "internal"
	originExternal = "external"
)

// ReservedMarketplaceSlug is the dashboard path segment of bundle pages,
// /skills/bundles/{slug}. A Marketplace with this slug would be unreachable there.
const ReservedMarketplaceSlug = "bundles"

// registryReloadDebounce coalesces a burst of fsnotify events into one reload.
const registryReloadDebounce = 200 * time.Millisecond

// maxKeySize bounds one private key.
const maxKeySize = 16 << 10

// Where a Marketplace is managed.
const (
	sourceDeclared = declarative.SourceDeclared
	sourceAPI      = declarative.SourceAPI
)

// tokenSource returns a token that reads one Marketplace's repository.
type tokenSource interface {
	Token(ctx context.Context) (string, error)
}

// Marketplace is one registered Marketplace and its credential.
type Marketplace struct {
	TenantID string
	marketplace.Marketplace

	// key is the private key, compared on reload so a token provider
	// and its cached token survive an unrelated change.
	key    []byte
	tokens tokenSource

	// integration and connection are set on a console Marketplace only.
	integration string
	connection  string
}

// Repository is owner/repo.
func (m *Marketplace) Repository() string {
	return m.Owner + "/" + m.Repo
}

// source identifies what a crawl reads, with which App installation and in
// which list shape, so a cache entry from another repository, ref, credential
// or an older shape is ignored.
func (m *Marketplace) source() string {
	source := fmt.Sprintf("%s %s/%s@%s app %s/%d", listShape, m.Owner, m.Repo, m.Ref, m.AppID, m.InstallationID)
	if m.integration != "" {
		source += " integration " + m.integration
	}
	return source
}

// listShape marks the cached head, summaries and manifest shape. Bump it on
// any change to them, so older cached commits are crawled again.
const listShape = "v7"

// Token returns an installation token that reads only this repository.
func (m *Marketplace) Token(ctx context.Context) (string, error) {
	if m.tokens == nil {
		return "", ErrCredentialUnavailable
	}
	return m.tokens.Token(ctx)
}

// Registry holds the Marketplaces and keys `keelgate apply` writes and reloads
// both on change, together with the console Marketplaces. It is safe for
// concurrent use.
type Registry struct {
	path    string
	keysDir string
	minter  installationTokenMinter
	logger  logging.Logger

	// reloadMu runs reloads one at a time, so the newest file read is the one served.
	reloadMu sync.Mutex
	mu       sync.RWMutex
	byTenant map[string][]*Marketplace
	// added are the console Marketplaces, also guarded by mu.
	added   map[string][]*Marketplace
	console *consoleState
}

// NewRegistry reads the Marketplaces file at path and the keys in keysDir. An
// absent file gives an empty registry: `keelgate apply` may not have run yet.
func NewRegistry(ctx context.Context, path, keysDir string, minter installationTokenMinter, logger logging.Logger) (*Registry, error) {
	r := &Registry{path: path, keysDir: keysDir, minter: minter, logger: logger, byTenant: map[string][]*Marketplace{}}
	if err := r.reload(ctx); err != nil {
		return nil, err
	}
	return r, nil
}

// Marketplaces returns the Marketplaces served to the tenant: the declared
// ones, then the console ones, each oldest first.
func (r *Registry) Marketplaces(tenantID string) []*Marketplace {
	r.mu.RLock()
	defer r.mu.RUnlock()
	served, _ := merge(r.byTenant[tenantID], r.added[tenantID])
	return served
}

// Declared returns the tenant's declared Marketplaces.
func (r *Registry) Declared(tenantID string) []*Marketplace {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.byTenant[tenantID]
}

// Shadowed returns the tenant's console Marketplaces that are not served,
// because a declared one holds their slug or repository.
func (r *Registry) Shadowed(tenantID string) []*Marketplace {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, shadowed := merge(r.byTenant[tenantID], r.added[tenantID])
	return shadowed
}

// merge adds the console Marketplaces to the declared ones, which win a slug or
// repository both name.
func merge(declared, console []*Marketplace) (served, shadowed []*Marketplace) {
	served = slices.Clip(declared)
	for _, m := range console {
		if slices.ContainsFunc(declared, func(d *Marketplace) bool { return d.Slug == m.Slug || sameRepository(d, m.Owner, m.Repo) }) {
			shadowed = append(shadowed, m)
			continue
		}
		served = append(served, m)
	}
	return served, shadowed
}

// All returns every tenant's served Marketplaces.
func (r *Registry) All() []*Marketplace {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []*Marketplace
	for _, ms := range r.byTenant {
		out = append(out, ms...)
	}
	for tenantID, ms := range r.added {
		served, _ := merge(r.byTenant[tenantID], ms)
		out = append(out, served[len(r.byTenant[tenantID]):]...)
	}
	return out
}

// Find returns the tenant's served Marketplace with this slug.
func (r *Registry) Find(tenantID, slug string) (*Marketplace, bool) {
	for _, m := range r.Marketplaces(tenantID) {
		if m.Slug == slug {
			return m, true
		}
	}
	return nil, false
}

// reload swaps in the current file and keys. A file that cannot be read or
// parsed keeps the previous Marketplaces.
func (r *Registry) reload(ctx context.Context) error {
	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()
	var file marketplace.File
	data, err := os.ReadFile(r.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return fmt.Errorf("read %s: %w", r.path, err)
	default:
		if err := json.Unmarshal(data, &file); err != nil {
			return fmt.Errorf("parse %s: %w", r.path, err)
		}
	}

	r.mu.RLock()
	previous := r.byTenant
	r.mu.RUnlock()

	next := make(map[string][]*Marketplace, len(file.Tenants))
	total := 0
	for _, tenant := range file.Tenants {
		for _, spec := range tenant.Marketplaces {
			// A SkillMarketplace requires origin, so an entry without a known one is invalid.
			if spec.Origin != originInternal && spec.Origin != originExternal {
				r.logger.Warn(ctx, "skipping skill marketplace without a valid origin",
					logging.Field{Key: "tenant", Value: tenant.ID},
					logging.Field{Key: "marketplace", Value: spec.Slug},
					logging.Field{Key: "origin", Value: spec.Origin},
				)
				continue
			}
			if spec.Slug == ReservedMarketplaceSlug {
				r.logger.Warn(ctx, "skipping skill marketplace with a reserved slug",
					logging.Field{Key: "tenant", Value: tenant.ID},
					logging.Field{Key: "marketplace", Value: spec.Slug},
				)
				continue
			}
			next[tenant.ID] = append(next[tenant.ID], r.build(ctx, tenant.ID, spec, previous))
			total++
		}
	}

	r.mu.Lock()
	r.byTenant = next
	r.mu.Unlock()
	r.logger.Info(ctx, "skill marketplace registry loaded",
		logging.Field{Key: "tenants", Value: len(next)},
		logging.Field{Key: "marketplaces", Value: total},
	)
	return nil
}

// build returns the Marketplace for spec, reusing the previous one when
// neither the spec nor the key changed. A missing or invalid key leaves the
// Marketplace without a credential, so browsing it fails closed.
func (r *Registry) build(ctx context.Context, tenantID string, spec marketplace.Marketplace, previous map[string][]*Marketplace) *Marketplace {
	key := r.readKey(spec.PrivateKeySecretKey)
	for _, old := range previous[tenantID] {
		if old.Marketplace == spec && bytes.Equal(old.key, key) {
			return old
		}
	}
	m := &Marketplace{TenantID: tenantID, Marketplace: spec, key: key}
	if key == nil {
		r.logger.Warn(ctx, "skill marketplace has no private key",
			logging.Field{Key: "tenant", Value: tenantID},
			logging.Field{Key: "marketplace", Value: spec.Slug},
		)
		return m
	}
	tokens, err := newTokenProvider(r.minter, spec.AppID, spec.InstallationID, spec.Repo, key)
	if err != nil {
		r.logger.Warn(ctx, "skill marketplace private key is invalid",
			logging.Field{Key: "tenant", Value: tenantID},
			logging.Field{Key: "marketplace", Value: spec.Slug},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return m
	}
	m.tokens = tokens
	return m
}

// readKey returns the key in the file named name, or nil. Names are flat file
// names.
func (r *Registry) readKey(name string) []byte {
	if name == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\`) {
		return nil
	}
	f, err := os.Open(filepath.Join(r.keysDir, name))
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	key, err := io.ReadAll(io.LimitReader(f, maxKeySize+1))
	if err != nil || len(key) == 0 || len(key) > maxKeySize {
		return nil
	}
	return key
}

// Watch reloads on a change to the Marketplaces file or the keys directory
// until ctx ends. Each write replaces a file, so the directories are watched
// rather than the files.
func (r *Registry) Watch(ctx context.Context) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		r.logger.Error(ctx, "skill marketplace registry watch failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	defer func() { _ = watcher.Close() }()
	for _, dir := range []string{filepath.Dir(r.path), r.keysDir} {
		if err := watcher.Add(dir); err != nil {
			r.logger.Error(ctx, "skill marketplace registry watch failed",
				logging.Field{Key: "path", Value: dir},
				logging.Field{Key: "error", Value: err.Error()})
		}
	}

	base := filepath.Base(r.path)
	var debounce *time.Timer
	for {
		select {
		case <-ctx.Done():
			if debounce != nil {
				debounce.Stop()
			}
			return
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			if !isRelevantEvent(event, base, r.keysDir) {
				continue
			}
			if debounce != nil {
				debounce.Stop()
			}
			debounce = time.AfterFunc(registryReloadDebounce, func() {
				if err := r.reload(ctx); err != nil {
					r.logger.Error(ctx, "skill marketplace registry reload failed, keeping the current Marketplaces",
						logging.Field{Key: "error", Value: err.Error()})
				}
			})
		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			r.logger.Error(ctx, "skill marketplace registry watcher error", logging.Field{Key: "error", Value: err.Error()})
		}
	}
}

// isRelevantEvent reports whether an event changes the file or a key: a write
// to the file, or any change in the keys directory.
func isRelevantEvent(event fsnotify.Event, base, keysDir string) bool {
	if filepath.Base(event.Name) != base && filepath.Dir(event.Name) != filepath.Clean(keysDir) {
		return false
	}
	return event.Has(fsnotify.Write) || event.Has(fsnotify.Create) || event.Has(fsnotify.Rename) || event.Has(fsnotify.Remove)
}
