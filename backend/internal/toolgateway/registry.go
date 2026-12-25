// File-backed, hot-reloadable MCP server registry.
//
// `keelgate apply` writes servers.json, a JSON array of Server entries. This
// reader parses it and holds the parsed servers in memory, hot-reloading on
// change. It mirrors the egress gateway's ConnectionRegistry
// (internal/credentials/connection_registry.go): same fsnotify directory watch,
// same debounce, same OnReload hook, which the introspection worker uses to
// re-sync.
package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// registryReloadDebounce coalesces a burst of fsnotify events into one reload.
const registryReloadDebounce = 200 * time.Millisecond

// errEmptyRegistry is a registry file with nothing in it, which is no list.
var errEmptyRegistry = errors.New("the MCP server registry file is empty")

// Registry is the in-memory, hot-reloadable view of servers.json.
type Registry struct {
	path   string
	logger logging.Logger
	// platformEndpoints are the endpoints of the MCP servers keelgate itself
	// runs, from the gateway's config.
	platformEndpoints []string

	mu      sync.RWMutex
	servers []Server
	loaded  bool
	// complete is set while servers holds the entries of both writers of the file.
	complete bool
	// refused are the names of the servers that exist and cannot be served now.
	refused  []string
	onReload func(ctx context.Context)
}

// LoadRegistry reads servers.json from path and returns a Registry holding the
// parsed servers. An empty path or absent file is permitted (`keelgate apply`
// may not have run yet) and yields an empty registry that is NOT marked loaded.
// A server whose endpoint is one of platformEndpoints is marked
// PlatformEndpoint.
func LoadRegistry(ctx context.Context, path string, logger logging.Logger, platformEndpoints ...string) (*Registry, error) {
	r := &Registry{path: path, logger: logger, platformEndpoints: platformEndpoints}
	servers, found, list, err := r.load(ctx)
	if err != nil {
		return nil, err
	}
	r.servers, r.loaded, r.complete, r.refused = servers, found, list.Complete, list.Refused
	logger.Info(ctx, "MCP server registry loaded",
		logging.Field{Key: "path", Value: path},
		logging.Field{Key: "servers", Value: len(servers)},
		logging.Field{Key: "file_found", Value: found},
	)
	return r, nil
}

// OnReload registers a callback invoked after every successful reload (not at
// initial load). The introspection worker uses it to re-introspect + republish.
func (r *Registry) OnReload(fn func(ctx context.Context)) {
	r.mu.Lock()
	r.onReload = fn
	r.mu.Unlock()
}

// Servers returns a copy of the current server list.
func (r *Registry) Servers() []Server {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Server, len(r.servers))
	copy(out, r.servers)
	return out
}

// ServersAndLoaded returns the servers and whether the registry file was read,
// in one read. Read apart, an empty list from before the file existed would pass
// for a read one.
func (r *Registry) ServersAndLoaded() ([]Server, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Server, len(r.servers))
	copy(out, r.servers)
	return out, r.loaded
}

// ServersAndComplete returns the servers and whether they are those of both the
// files and the console, in one read. The prune-guard requires it: a server that
// a complete list leaves out is gone, unless refused names it: that one cannot be
// served now.
func (r *Registry) ServersAndComplete() (servers []Server, refused []string, complete bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.servers), r.refused, r.complete
}

// lookup returns the server with the given name that the tenant may reach: a
// global server if one exists, otherwise the tenant's own. Another tenant's
// same-named server is never returned, so it cannot shadow the caller's.
// Returns false if no such server.
func (r *Registry) lookup(name, tenantID string) (Server, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var own *Server
	for i := range r.servers {
		s := &r.servers[i]
		if s.Name != name {
			continue
		}
		if s.TenantID == "" {
			return *s, true
		}
		if s.TenantID == tenantID {
			own = s
		}
	}
	if own != nil {
		return *own, true
	}
	return Server{}, false
}

// Watch watches the directory containing servers.json and reloads on change,
// mirroring the connection registry's watch. A debounce coalesces event bursts.
// The goroutine exits when ctx is canceled; an empty path disables the watch.
func (r *Registry) Watch(ctx context.Context) {
	if r.path == "" {
		return
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		r.logger.Error(ctx, "failed to create fsnotify watcher for MCP server registry — hot-reload disabled",
			logging.Field{Key: "error", Value: err.Error()})
		return
	}
	defer func() {
		if cerr := watcher.Close(); cerr != nil {
			r.logger.Error(ctx, "failed to close MCP server registry fsnotify watcher",
				logging.Field{Key: "error", Value: cerr.Error()})
		}
	}()

	dir := filepath.Dir(r.path)
	base := filepath.Base(r.path)
	if addErr := watcher.Add(dir); addErr != nil {
		r.logger.Error(ctx, "failed to watch MCP server registry directory — hot-reload disabled",
			logging.Field{Key: "path", Value: dir},
			logging.Field{Key: "error", Value: addErr.Error()})
		return
	}

	r.logger.Info(ctx, "watching MCP server registry for changes",
		logging.Field{Key: "path", Value: r.path})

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
			if !isRelevantRegistryEvent(event, base) {
				continue
			}
			if debounce != nil {
				debounce.Stop()
			}
			debounce = time.AfterFunc(registryReloadDebounce, func() { r.reload(ctx) })

		case watchErr, ok := <-watcher.Errors:
			if !ok {
				return
			}
			r.logger.Error(ctx, "MCP server registry watcher error",
				logging.Field{Key: "error", Value: watchErr.Error()})
		}
	}
}

// reload re-reads servers.json and swaps in the new set under a write lock, then
// fires the OnReload hook. A read error keeps the current set, so a malformed or
// empty file never blanks the registry, and neither does a file that is gone
// after a list was read: an empty set takes a written [].
func (r *Registry) reload(ctx context.Context) {
	servers, found, list, err := r.load(ctx)
	if err != nil {
		r.logger.Error(ctx, "MCP server registry reload failed — keeping current servers",
			logging.Field{Key: "error", Value: err.Error()})
		return
	}

	r.mu.Lock()
	if !found && r.loaded {
		r.mu.Unlock()
		r.logger.Warn(ctx, "MCP server registry file is gone — keeping current servers",
			logging.Field{Key: "path", Value: r.path})
		return
	}
	r.servers, r.complete, r.refused = servers, list.Complete, list.Refused
	r.loaded = r.loaded || found
	hook := r.onReload
	r.mu.Unlock()

	r.logger.Info(ctx, "MCP server registry reloaded",
		logging.Field{Key: "servers", Value: len(servers)})
	if hook != nil {
		hook(ctx)
	}
}

// load reads servers.json and marks the servers at a platform endpoint. The
// match is on the whole endpoint string. A server made in the console never is
// one: its address is typed, and would otherwise skip the address check.
func (r *Registry) load(ctx context.Context) (servers []Server, found bool, list declarative.RegistryList, err error) {
	servers, found, list, err = loadServers(ctx, r.path, r.logger)
	for i := range servers {
		// A person typed the address of a standalone console server, so it is never one of keelgate's own.
		typed := servers[i].Origin == declarative.OriginConsole && servers[i].IntegrationNamespace == ""
		servers[i].PlatformEndpoint = !typed && slices.Contains(r.platformEndpoints, servers[i].Endpoint)
	}
	return servers, found, list, err
}

// loadServers reads and parses servers.json. found reports whether the file was
// found and read, distinct from "parsed to zero servers". An empty path or absent
// file is not found, which is not an error. An empty file is an error: keelgate
// apply writes [] for no servers. list is what servers was parsed from.
func loadServers(ctx context.Context, path string, logger logging.Logger) (servers []Server, found bool, list declarative.RegistryList, err error) {
	none := declarative.RegistryList{}
	if path == "" {
		logger.Warn(ctx, "MCP server registry path is empty — no servers will be introspected")
		return nil, false, none, nil
	}

	list, err = declarative.ReadRegistryList(path)
	if err != nil {
		if os.IsNotExist(err) {
			logger.Warn(ctx, "MCP server registry file does not exist — no servers until `keelgate apply` writes it",
				logging.Field{Key: "path", Value: path})
			return nil, false, none, nil
		}
		return nil, false, none, err
	}

	trimmed := strings.TrimSpace(string(list.Data))
	if trimmed == "" {
		return nil, false, none, errEmptyRegistry
	}

	if err := json.Unmarshal([]byte(trimmed), &servers); err != nil {
		return nil, false, none, err
	}
	return servers, true, list, nil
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
