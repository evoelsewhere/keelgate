package credentials

// ConnectionRegistry is the gateway's connection registry, read from the
// connections.json file `keelgate apply` writes: a JSON array of registry
// entries. The gateway parses it into Connection values, serving the
// ListByHost and ListByTenant lookups the broker and ScopePublisher use.
//
// Hot-reload watches the directory with fsnotify, since `keelgate apply`
// replaces the file with a rename. Reload fires the OnReload hook, which
// republishes the connection scope vocabulary.

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// registryEntry is the wire shape of one element of connections.json, the
// contract with `keelgate apply`. tenant_id equals claims.Keelgate.TenantID;
// secret_ref is a flat file name the secretfile resolver reads under the
// connection-secret root.
type registryEntry struct {
	TenantID  string `json:"tenant_id"`
	Name      string `json:"name"`
	Adapter   string `json:"adapter"`
	BaseHost  string `json:"base_host"`
	SecretRef string `json:"secret_ref"`
	// CommentTokenRef is the flat file name of the token that posts new comments, or "".
	CommentTokenRef string          `json:"comment_token_ref,omitempty"`
	Config          json.RawMessage `json:"config,omitempty"`
	CACert          string          `json:"ca_cert,omitempty"`
	// Integration is the Integration that projects the connection, or "".
	Integration string `json:"integration,omitempty"`
	// Provider is that Integration's provider, or "".
	Provider string `json:"provider,omitempty"`
	// Origin is "console" for a connection made in the console.
	Origin string `json:"origin,omitempty"`
}

// ConnectionRegistry is the gateway's connection registry: file-backed and
// hot-reloadable. It holds the parsed connections in memory behind an RWMutex.
// Components take the narrow interface they call, so this concrete type is what
// binaries wire.
type ConnectionRegistry struct {
	path   string
	logger logging.Logger

	mu    sync.RWMutex
	conns []*Connection
	// loaded is set once a list was read. Until then an empty registry says
	// nothing about which connections exist.
	loaded bool
	// complete is set while conns holds the entries of both writers of the file.
	complete bool
	// refused are the names of the connections that exist and cannot be served now.
	refused  []string
	onReload func(ctx context.Context)
}

// LoadConnectionRegistry reads connections.json from path and returns a registry
// holding the parsed connections. An empty path or an absent file is permitted
// (`keelgate apply` may not have run yet) and yields an empty registry that
// returns ErrConnectionNotFound for every host until a reload populates it.
func LoadConnectionRegistry(ctx context.Context, path string, logger logging.Logger) (*ConnectionRegistry, error) {
	r := &ConnectionRegistry{path: path, logger: logger}
	conns, found, list, err := loadConnections(ctx, path, logger)
	if err != nil {
		return nil, err
	}
	r.conns, r.loaded, r.complete, r.refused = conns, found, list.Complete, list.Refused
	logger.Info(ctx, "connection registry loaded",
		logging.Field{Key: "path", Value: path},
		logging.Field{Key: "connections", Value: len(conns)},
	)
	return r, nil
}

// OnReload registers a callback invoked after every successful reload (and not
// at initial load). The gateway uses it to republish the connection scope
// vocabulary to the policy service.
func (r *ConnectionRegistry) OnReload(fn func(ctx context.Context)) {
	r.mu.Lock()
	r.onReload = fn
	r.mu.Unlock()
}

// ListByHost returns every connection serving host within tenantID, in load
// order. A connection serves its base_host and the family of hosts its adapter
// declares. Comparison is case-insensitive and ignores any :port suffix.
// Returns ErrConnectionNotFound when no connection serves host.
func (r *ConnectionRegistry) ListByHost(_ context.Context, tenantID, host string) ([]*Connection, error) {
	want := normalizeHost(host)
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []*Connection
	for _, c := range r.conns {
		if c.TenantID == tenantID && serves(c, want) {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return nil, ErrConnectionNotFound
	}
	return out, nil
}

// serves reports whether c serves the normalized host.
func serves(c *Connection, host string) bool {
	if normalizeHost(c.BaseHost) == host {
		return true
	}
	for _, h := range platformconns.EgressHosts(string(c.Adapter), c.BaseHost) {
		if hostPatternMatches(normalizeHost(h), host) {
			return true
		}
	}
	return false
}

// hostPatternMatches reports whether the (already normalized) host matches the
// (already normalized) pattern: either an exact host or a "*.suffix" wildcard
// covering any subdomain of suffix.
func hostPatternMatches(pattern, host string) bool {
	if pattern == host {
		return true
	}
	if strings.HasPrefix(pattern, "*.") {
		suffix := pattern[1:] // ".githubusercontent.com"
		return strings.HasSuffix(host, suffix) && len(host) > len(suffix)
	}
	return false
}

// ListByTenant returns connections for tenantID. An empty tenantID returns ALL
// connections across every tenant. The ScopePublisher relies on this to
// publish the full connection:<name>:<action> vocabulary on reload.
func (r *ConnectionRegistry) ListByTenant(_ context.Context, tenantID string) ([]*Connection, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.byTenant(tenantID), nil
}

// byTenant is ListByTenant with the lock held.
func (r *ConnectionRegistry) byTenant(tenantID string) []*Connection {
	out := make([]*Connection, 0, len(r.conns))
	for _, c := range r.conns {
		if tenantID == "" || c.TenantID == tenantID {
			out = append(out, c)
		}
	}
	return out
}

// ListAndComplete is ListByTenant, and whether the list holds the connections of
// both the files and the console, in one read. A connection that a complete list
// leaves out is gone, unless refused names it: that one cannot be served now.
func (r *ConnectionRegistry) ListAndComplete(tenantID string) (conns []*Connection, refused []string, complete bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.byTenant(tenantID), r.refused, r.complete
}

// Watch watches the directory containing connections.json and reloads the
// registry on change. It watches the directory, not the file, because each
// write replaces the file. A 200ms debounce coalesces event bursts. Watch
// returns when ctx is canceled. Run it in a goroutine; an empty path disables
// the watch.
func (r *ConnectionRegistry) Watch(ctx context.Context) {
	if r.path == "" {
		return
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		r.logger.Error(ctx, "failed to create fsnotify watcher for connection registry; hot-reload disabled",
			logging.Field{Key: "error", Value: err.Error()},
		)
		return
	}
	defer func() {
		if cerr := watcher.Close(); cerr != nil {
			r.logger.Error(ctx, "failed to close connection registry fsnotify watcher",
				logging.Field{Key: "error", Value: cerr.Error()},
			)
		}
	}()

	dir := filepath.Dir(r.path)
	base := filepath.Base(r.path)
	if addErr := watcher.Add(dir); addErr != nil {
		r.logger.Error(ctx, "failed to watch connection registry directory; hot-reload disabled",
			logging.Field{Key: "path", Value: dir},
			logging.Field{Key: "error", Value: addErr.Error()},
		)
		return
	}

	r.logger.Info(ctx, "watching connection registry for changes",
		logging.Field{Key: "path", Value: r.path},
	)

	var debounce *time.Timer
	const debounceDelay = 200 * time.Millisecond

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
			if !isRelevantRegistryEvent(event, base) {
				continue
			}
			if debounce != nil {
				debounce.Stop()
			}
			debounce = time.AfterFunc(debounceDelay, func() { r.reload(ctx) })

		case watchErr, ok := <-watcher.Errors:
			if !ok {
				return
			}
			r.logger.Error(ctx, "connection registry watcher error",
				logging.Field{Key: "error", Value: watchErr.Error()},
			)
		}
	}
}

// reload re-reads connections.json and swaps in the new set under a write lock,
// then fires the OnReload hook. A read error keeps the current set, so a
// malformed file never blanks the registry, and neither does a file that is
// empty or gone after a list was read: `keelgate apply` writes [] for none.
func (r *ConnectionRegistry) reload(ctx context.Context) {
	conns, found, list, err := loadConnections(ctx, r.path, r.logger)
	if err != nil {
		r.logger.Error(ctx, "connection registry reload failed; keeping current connections",
			logging.Field{Key: "error", Value: err.Error()},
		)
		return
	}

	r.mu.Lock()
	if !found && r.loaded {
		r.mu.Unlock()
		r.logger.Warn(ctx, "connection registry file is empty or gone; keeping current connections",
			logging.Field{Key: "path", Value: r.path})
		return
	}
	r.conns, r.complete, r.refused = conns, list.Complete, list.Refused
	r.loaded = r.loaded || found
	hook := r.onReload
	r.mu.Unlock()

	r.logger.Info(ctx, "connection registry reloaded",
		logging.Field{Key: "connections", Value: len(conns)},
	)
	if hook != nil {
		hook(ctx)
	}
}

// loadConnections reads and parses connections.json into Connection values.
// found reports whether a list was read. An empty path, an absent file and a file
// with nothing in it hold none, which is not an error. list is what conns was
// parsed from.
func loadConnections(ctx context.Context, path string, logger logging.Logger) (conns []*Connection, found bool, list declarative.RegistryList, err error) {
	none := declarative.RegistryList{}
	if path == "" {
		logger.Warn(ctx, "connection registry path is empty; no connections will be brokered")
		return nil, false, none, nil
	}

	list, err = declarative.ReadRegistryList(path)
	if err != nil {
		if os.IsNotExist(err) {
			logger.Warn(ctx, "connection registry file does not exist; no connections until `keelgate apply` writes it",
				logging.Field{Key: "path", Value: path})
			return nil, false, none, nil
		}
		return nil, false, none, fmt.Errorf("read connection registry %q: %w", path, err)
	}

	trimmed := strings.TrimSpace(string(list.Data))
	if trimmed == "" {
		return nil, false, none, nil
	}

	var entries []registryEntry
	if err := json.Unmarshal([]byte(trimmed), &entries); err != nil {
		return nil, false, none, fmt.Errorf("parse connection registry %q: %w", path, err)
	}

	conns = make([]*Connection, 0, len(entries))
	for _, e := range entries {
		conns = append(conns, &Connection{
			// ID is derived (tenant|name) so the github_app adapter's token
			// cache key, which is conn.ID, stays stable across reloads.
			ID:              e.TenantID + "|" + e.Name,
			TenantID:        e.TenantID,
			Name:            e.Name,
			Adapter:         AdapterType(e.Adapter),
			BaseHost:        e.BaseHost,
			SecretRef:       e.SecretRef,
			CommentTokenRef: e.CommentTokenRef,
			Config:          e.Config,
			CACert:          e.CACert,
			Integration:     e.Integration,
			Provider:        e.Provider,
			Origin:          e.Origin,
		})
	}
	return conns, true, list, nil
}

// normalizeHost lowercases a host and strips any :port suffix so base_host
// "github.com" matches a request authority "github.com:443".
func normalizeHost(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	if stripped, _, err := net.SplitHostPort(h); err == nil {
		h = stripped
	}
	// net/http accepts a fully-qualified "github.com." and passes it through as
	// the request Host. Left in place it misses every registered connection,
	// and the broker falls back to passthrough: no action classification and no
	// connection-scope check on a host that has both.
	if len(h) > 1 {
		h = strings.TrimSuffix(h, ".")
	}
	return h
}

// isRelevantRegistryEvent reports whether an fsnotify event on the watched
// directory is a change of the registry file or of one of the files beside it.
func isRelevantRegistryEvent(event fsnotify.Event, base string) bool {
	if !declarative.IsRegistryFile(filepath.Base(event.Name), base) {
		return false
	}
	return event.Has(fsnotify.Write) ||
		event.Has(fsnotify.Create) ||
		event.Has(fsnotify.Rename) ||
		event.Has(fsnotify.Remove)
}
