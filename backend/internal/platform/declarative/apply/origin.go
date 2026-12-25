package apply

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// `keelgate apply` and config-sync write the same registry files. Each owns the
// entries of its origin, replaces them, and copies the other's as they are.

// sharedFiles are the registry files both writers hold entries in.
var sharedFiles = []string{
	pathJoin(ConnectionsDir, ConnectionsFile),
	pathJoin(MCPServersDir, MCPServersFile),
	pathJoin(IntegrationsDir, IntegrationsFile),
	pathJoin(OAuthClientsDir, OAuthClientsFile),
}

// foreignEntry is an entry of the other origin.
type foreignEntry struct {
	raw json.RawMessage

	Origin   string          `json:"origin"`
	TenantID string          `json:"tenant_id"`
	Name     string          `json:"name"`
	ClientID string          `json:"client_id"`
	Adapter  string          `json:"adapter"`
	BaseHost string          `json:"base_host"`
	Config   json.RawMessage `json:"config"`
}

// snapshot is what the shared files held when the run took the lock.
type snapshot struct {
	// present marks the files that were there.
	present map[string]bool
	foreign map[string][]foreignEntry
	// own marks the files that hold an entry of this run's origin.
	own map[string]bool
	// ownTenants are the tenants of those entries.
	ownTenants map[string]bool
}

// readSnapshot reads the shared files. A file that is there and cannot be read
// or parsed is an error: writing over it would drop the other writer's entries.
func readSnapshot(dir, origin string) (*snapshot, error) {
	s := &snapshot{present: map[string]bool{}, foreign: map[string][]foreignEntry{}, own: map[string]bool{}, ownTenants: map[string]bool{}}
	if dir == "" {
		return s, nil
	}
	for _, rel := range sharedFiles {
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if errors.Is(err, fs.ErrNotExist) || err == nil && len(data) == 0 {
			continue
		}
		s.present[rel] = true
		var raws []json.RawMessage
		if err == nil {
			err = json.Unmarshal(data, &raws)
		}
		for i := 0; err == nil && i < len(raws); i++ {
			e := foreignEntry{raw: raws[i]}
			if err = json.Unmarshal(raws[i], &e); err != nil {
				break
			}
			if e.Origin == origin {
				s.own[rel], s.ownTenants[e.TenantID] = true, true
				continue
			}
			s.foreign[rel] = append(s.foreign[rel], e)
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w. It holds entries of both `keelgate apply` and the console, so it is not overwritten. Repair or delete it", rel, err)
		}
	}
	return s, nil
}

// holdsName reports whether the other writer has an entry of the name in the
// tenant, in any of the files of connections, MCP servers and integrations. An
// empty tenant matches every tenant, and an entry without one is global.
func (s *snapshot) holdsName(tenantID, name string) bool {
	for rel, entries := range s.foreign {
		// An OAuth client's name is its own.
		if rel == pathJoin(OAuthClientsDir, OAuthClientsFile) {
			continue
		}
		if slices.ContainsFunc(entries, func(e foreignEntry) bool {
			return e.Name == name && (tenantID == "" || e.TenantID == "" || e.TenantID == tenantID)
		}) {
			return true
		}
	}
	return false
}

// clientIDs are the OAuth client ids of the other writer, in any tenant.
func (s *snapshot) clientIDs() map[string]bool {
	out := map[string]bool{}
	for _, e := range s.foreign[pathJoin(OAuthClientsDir, OAuthClientsFile)] {
		out[e.ClientID] = true
	}
	return out
}

// conflictingConnection returns the name of a connection of the other writer
// that the egress gateway could not tell from c, or "".
func (s *snapshot) conflictingConnection(tenantID string, c *v1.ConnectionSpec) string {
	mine := platformconns.Identity{Adapter: c.Adapter, BaseHost: c.BaseHost, Owner: platformconns.ConfigOwner(c.Config)}
	for _, e := range s.foreign[pathJoin(ConnectionsDir, ConnectionsFile)] {
		other := platformconns.Identity{Adapter: e.Adapter, BaseHost: e.BaseHost, Owner: platformconns.ConfigOwner(e.Config)}
		if e.TenantID == tenantID && platformconns.Conflict(mine, other) {
			return e.Name
		}
	}
	return ""
}

// console reports whether the run writes the items created in the console.
func (rn *run) console() bool { return rn.r.opts.Origin == declarative.OriginConsole }

// otherSide names where the other writer's items come from.
func (rn *run) otherSide() string {
	if rn.console() {
		return "declared in a file"
	}
	return "added in the console"
}

// writeEntries writes a shared file: own, and the entries of the other origin.
// Without any of those the file is own as it is. A console run that has no
// entry and had none leaves the file alone.
func writeEntries[T any](rn *run, rel string, own []T, key func(T) (tenantID, name string), indent bool) error {
	if rn.console() && len(own) == 0 && !rn.files.own[rel] {
		return nil
	}
	var content any = own
	if foreign := rn.files.foreign[rel]; len(foreign) > 0 {
		type keyed struct {
			tenantID, name string
			raw            json.RawMessage
		}
		all := make([]keyed, 0, len(own)+len(foreign))
		for _, e := range own {
			tenantID, name := key(e)
			all = append(all, keyed{tenantID, name, mustJSON(e)})
		}
		for _, e := range foreign {
			all = append(all, keyed{e.TenantID, cmp.Or(e.ClientID, e.Name), e.raw})
		}
		// Both writers order a mixed file the same way, so neither rewrites what the other wrote.
		slices.SortStableFunc(all, func(a, b keyed) int {
			return cmp.Or(cmp.Compare(a.tenantID, b.tenantID), cmp.Compare(a.name, b.name))
		})
		raws := make([]json.RawMessage, len(all))
		for i, e := range all {
			raws[i] = e.raw
		}
		content = raws
	}
	return rn.write(rel, func() ([]byte, error) {
		if indent {
			return json.MarshalIndent(content, "", "  ")
		}
		return json.Marshal(content)
	}, 0o644)
}

// writeList is writeEntries for the list of a kind whose reader takes away what
// it leaves out: it also names this run as a writer of the list, and the items
// it refused, for declarative.ReadRegistryList.
func writeList[T any](rn *run, kind, rel string, own []T, key func(T) (tenantID, name string), indent bool) error {
	if !rn.files.present[rel] {
		if rn.console() && len(own) == 0 {
			return nil
		}
		// A lost list takes the other writer's entries with it, so the names start
		// again, and before the list: one without names passes for an earlier version's.
		if err := rn.writeWriters(rel, []string{rn.writer()}); err != nil {
			return err
		}
		return writeWithRefused(rn, kind, rel, own, key, indent)
	}
	if err := writeWithRefused(rn, kind, rel, own, key, indent); err != nil {
		return err
	}
	// Without a tenant config-sync leaves out every item, so its entries are still to come.
	if rn.console() && len(rn.set.Tenants()) == 0 {
		return nil
	}
	writers, found := declarative.RegistryWriters(filepath.Join(rn.r.opts.OutDir, rel))
	if !found && rn.console() {
		// The list is from an earlier version. `keelgate apply` wrote it: config-sync
		// has no item to write before apply has declared a tenant.
		writers = []string{declarative.OriginFiles}
	}
	return rn.writeWriters(rel, append(writers, rn.writer()))
}

// writeWithRefused writes the entries, and beside them the names of the items
// this run refused. An item is named before the list leaves it out, and until
// the list holds it again, so that no reader finds it in neither.
func writeWithRefused[T any](rn *run, kind, rel string, own []T, key func(T) (tenantID, name string), indent bool) error {
	refused, err := declarative.RegistryRefused(filepath.Join(rn.r.opts.OutDir, rel))
	if err != nil {
		// What the other writer refused is lost, so its name goes until it has run again.
		if err := rn.writeWriters(rel, []string{}); err != nil {
			return err
		}
	}
	if refused == nil {
		refused = declarative.RefusedItems{}
	}
	now := rn.refusedNames(kind)
	before := refused[rn.writer()]
	refused[rn.writer()] = append(slices.Clone(now), before...)
	if err := rn.writeRefused(rel, refused); err != nil {
		return err
	}
	if err := writeEntries(rn, rel, own, key, indent); err != nil {
		return err
	}
	refused[rn.writer()] = now
	return rn.writeRefused(rel, refused)
}

// refusedNames are the names of the items of kind that this run has and did not
// serve. An Integration that projects nothing has none of its children, and may
// have had one of either kind.
func (rn *run) refusedNames(kind string) []string {
	var names []string
	for _, o := range rn.report.Outcomes {
		if o.Status == StatusRefused && (o.Kind == kind || o.Kind == v1.KindIntegration) {
			names = append(names, o.Name)
		}
	}
	for _, ig := range rn.igs {
		if ig.problem != "" && ig.last == nil {
			names = append(names, ig.res.Name)
		}
	}
	return names
}

// writeRefused writes the names of the refused items. Without any it makes no file.
func (rn *run) writeRefused(rel string, refused declarative.RefusedItems) error {
	named := declarative.RefusedItems{}
	for writer, names := range refused {
		if len(names) > 0 {
			slices.Sort(names)
			named[writer] = slices.Compact(names)
		}
	}
	file := declarative.RegistryRefusedFile(rel)
	if _, err := os.Stat(filepath.Join(rn.r.opts.OutDir, file)); len(named) == 0 && errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return rn.write(file, func() ([]byte, error) { return json.Marshal(named) }, 0o644)
}

// writer is the name of this run among the writers of a list.
func (rn *run) writer() string { return cmp.Or(rn.r.opts.Origin, declarative.OriginFiles) }

func (rn *run) writeWriters(rel string, writers []string) error {
	slices.Sort(writers)
	return rn.write(declarative.RegistryWritersFile(rel), func() ([]byte, error) { return json.Marshal(slices.Compact(writers)) }, 0o644)
}

// ownsSecret reports whether a file of a secrets directory is this run's: the
// console's files are sealed and the declared ones are not.
func (rn *run) ownsSecret(data []byte) bool { return secretbox.Sealed(data) == rn.console() }

// sealSecret returns what a console run writes to a secrets file: the value
// sealed for the file. The content that is there stays when it already holds the
// value, because each seal differs and would read as a change.
func (rn *run) sealSecret(subdir, name string, value []byte) ([]byte, error) {
	place := secretbox.RegistryFilePlace(subdir, name)
	old, err := os.ReadFile(filepath.Join(rn.r.opts.OutDir, subdir, name))
	if err == nil && secretbox.Sealed(old) {
		if plain, openErr := rn.r.opts.Box.Open(place, string(old)); openErr == nil && string(plain) == string(value) {
			return old, nil
		}
	}
	sealed, err := rn.r.opts.Box.Seal(place, value)
	if err != nil {
		return nil, fmt.Errorf("seal %s/%s: %w", subdir, name, err)
	}
	return []byte(sealed), nil
}
