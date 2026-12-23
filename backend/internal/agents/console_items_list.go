package agents

import (
	"context"
	"slices"
	"strings"
	"time"

	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// The connections, MCP servers and OAuth clients as the console reads them:
// those of the registry files, and the console's rows, which the files follow.

// The owners of an item.
const (
	managedByFile    = "file"
	managedByConsole = "console"
)

// ItemMeta says who owns an item. Version and the fields after it are set for a
// console item that the API can change.
type ItemMeta struct {
	ManagedBy string `json:"managed_by"`
	// State is connecting until config-sync has put a console item into service, else connected.
	State               string     `json:"state"`
	Version             int64      `json:"version,omitempty"`
	CreatedBy           string     `json:"created_by,omitempty"`
	CreatedAt           *time.Time `json:"created_at,omitempty"`
	UpdatedAt           *time.Time `json:"updated_at,omitempty"`
	CredentialUpdatedAt *time.Time `json:"credential_updated_at,omitempty"`
}

func fileMeta(origin string) ItemMeta {
	m := ItemMeta{ManagedBy: managedByFile, State: integrationConnected}
	if origin == declarative.OriginConsole {
		m.ManagedBy = managedByConsole
	}
	return m
}

func rowMeta(r consoleResource, inService bool) ItemMeta {
	m := ItemMeta{
		ManagedBy: managedByConsole, State: integrationConnecting, Version: r.Version, CreatedBy: r.CreatedBy,
		CreatedAt: &r.CreatedAt, UpdatedAt: &r.UpdatedAt,
	}
	if len(r.Sealed) > 0 {
		m.CredentialUpdatedAt = &r.CredentialUpdatedAt
	}
	if inService {
		m.State = integrationConnected
	}
	return m
}

// ConnectionItem is one connection. It never carries a credential.
type ConnectionItem struct {
	ConnectionCatalogEntry
	BaseHost string            `json:"base_host"`
	CACert   string            `json:"ca_cert,omitempty"`
	Config   *ConnectionConfig `json:"config,omitempty"`
	ItemMeta
}

func catalogEntry(name, adapter, integration string) ConnectionCatalogEntry {
	entry := ConnectionCatalogEntry{
		Name: name, Adapter: adapter, Integration: integration,
		Actions: platformconns.ActionNames(adapter), Baseline: platformconns.BaselineActions(adapter),
	}
	if qm := platformconns.Qualifier(adapter); qm != nil {
		entry.Qualifier = &ConnectionQualifierEntry{Name: qm.Name, Description: qm.Description}
	}
	return entry
}

// merged joins the registry entries of one kind with the console rows. A
// declared entry wins over a row of its name. A console entry without a row is
// being withdrawn and is left out, unless an integration projects it.
type merged[E any] struct {
	entry *E
	row   *consoleResource
}

func mergeItems[E any](entries []E, rows []consoleResource, describe func(E) (name, origin string, part bool)) []merged[E] {
	byName := map[string]*consoleResource{}
	for i := range rows {
		byName[rows[i].Name] = &rows[i]
	}
	var out []merged[E]
	served := map[string]*E{}
	for i := range entries {
		name, origin, part := describe(entries[i])
		switch {
		case origin != declarative.OriginConsole:
			out = append(out, merged[E]{entry: &entries[i]})
			delete(byName, name)
		case part:
			out = append(out, merged[E]{entry: &entries[i]})
		default:
			served[name] = &entries[i]
		}
	}
	for i := range rows {
		if byName[rows[i].Name] != nil {
			out = append(out, merged[E]{entry: served[rows[i].Name], row: &rows[i]})
		}
	}
	return out
}

// Connections returns the tenant's connections by name.
func (s *ConsoleItems) Connections(ctx context.Context, tenantID string) ([]ConnectionItem, error) {
	all, err := s.catalog.load(ctx)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(e connectionRegistryEntry) bool { return e.TenantID != tenantID })
	rows, err := s.store.ListResources(ctx, tenantID, v1.KindConnection)
	if err != nil {
		return nil, err
	}
	out := []ConnectionItem{}
	for _, m := range mergeItems(all, rows, func(e connectionRegistryEntry) (string, string, bool) {
		return e.Name, e.Origin, e.Integration != ""
	}) {
		if m.row == nil {
			out = append(out, ConnectionItem{
				ConnectionCatalogEntry: catalogEntry(m.entry.Name, m.entry.Adapter, m.entry.Integration),
				BaseHost:               m.entry.BaseHost, ItemMeta: fileMeta(m.entry.Origin),
			})
			continue
		}
		spec, err := specOf[v1.ConnectionSpec](*m.row)
		if err != nil {
			return nil, err
		}
		out = append(out, ConnectionItem{
			ConnectionCatalogEntry: catalogEntry(m.row.Name, spec.Adapter, ""),
			BaseHost:               spec.BaseHost, CACert: spec.CACert, Config: configView(spec.Config),
			ItemMeta: rowMeta(*m.row, m.entry != nil),
		})
	}
	slices.SortStableFunc(out, func(a, b ConnectionItem) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// MCPHeaderName is a credential header without its value.
type MCPHeaderName struct {
	Name   string `json:"name"`
	Prefix string `json:"prefix"`
}

// MCPServerItem is one MCP server. It never carries a credential. The headers,
// auth_headers and interval are those of a console server.
type MCPServerItem struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Endpoint    string `json:"endpoint"`
	// Global is set for a platform-wide server, which every tenant sees.
	Global                      bool                 `json:"global"`
	Integration                 string               `json:"integration,omitempty"`
	AuthHeaders                 []MCPHeaderName      `json:"auth_headers,omitempty"`
	Headers                     []v1.MCPServerHeader `json:"headers,omitempty"`
	ReintrospectIntervalSeconds *int                 `json:"reintrospect_interval_seconds,omitempty"`
	ItemMeta
}

// mcpRegistryEntry is what this service reads of an element of servers.json.
type mcpRegistryEntry struct {
	TenantID    string `json:"tenant_id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Endpoint    string `json:"endpoint"`
	Integration string `json:"integration"`
	Origin      string `json:"origin"`
}

// MCPServers returns the tenant's MCP servers and the platform-wide ones, by name.
func (s *ConsoleItems) MCPServers(ctx context.Context, tenantID string) ([]MCPServerItem, error) {
	all, err := readFile[mcpRegistryEntry](s.cfg.MCPServersPath)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(e mcpRegistryEntry) bool { return e.TenantID != tenantID && e.TenantID != "" })
	rows, err := s.store.ListResources(ctx, tenantID, v1.KindMCPServer)
	if err != nil {
		return nil, err
	}
	out := []MCPServerItem{}
	for _, m := range mergeItems(all, rows, func(e mcpRegistryEntry) (string, string, bool) {
		return e.Name, e.Origin, e.Integration != ""
	}) {
		if m.row == nil {
			out = append(out, MCPServerItem{
				Name: m.entry.Name, DisplayName: m.entry.DisplayName, Endpoint: m.entry.Endpoint,
				Global: m.entry.TenantID == "", Integration: m.entry.Integration, ItemMeta: fileMeta(m.entry.Origin),
			})
			continue
		}
		spec, err := specOf[v1.MCPServerSpec](*m.row)
		if err != nil {
			return nil, err
		}
		item := MCPServerItem{
			Name: m.row.Name, DisplayName: spec.DisplayName, Endpoint: spec.Endpoint, Headers: spec.Headers,
			ReintrospectIntervalSeconds: &spec.ReintrospectIntervalSeconds, ItemMeta: rowMeta(*m.row, m.entry != nil),
		}
		for _, h := range headersOf(spec.Auth) {
			item.AuthHeaders = append(item.AuthHeaders, MCPHeaderName{Name: h.Name, Prefix: h.Prefix})
		}
		out = append(out, item)
	}
	slices.SortStableFunc(out, func(a, b MCPServerItem) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// OAuthClientItem is one OAuth client.
type OAuthClientItem struct {
	Name         string   `json:"name"`
	ClientID     string   `json:"client_id"`
	ClientName   string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
	ItemMeta
}

// oauthRegistryEntry is what this service reads of an element of oauth-clients.json.
type oauthRegistryEntry struct {
	TenantID     string   `json:"tenant_id"`
	Name         string   `json:"name"`
	ClientID     string   `json:"client_id"`
	ClientName   string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
	Origin       string   `json:"origin"`
}

// OAuthClients returns the tenant's OAuth clients by client id.
func (s *ConsoleItems) OAuthClients(ctx context.Context, tenantID string) ([]OAuthClientItem, error) {
	all, err := readFile[oauthRegistryEntry](s.cfg.OAuthClientsPath)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(e oauthRegistryEntry) bool { return e.TenantID != tenantID })
	rows, err := s.store.ListResources(ctx, tenantID, v1.KindOAuthClient)
	if err != nil {
		return nil, err
	}
	out := []OAuthClientItem{}
	for _, m := range mergeItems(all, rows, func(e oauthRegistryEntry) (string, string, bool) {
		return e.Name, e.Origin, false
	}) {
		if m.row == nil {
			out = append(out, OAuthClientItem{
				Name: m.entry.Name, ClientID: m.entry.ClientID, ClientName: m.entry.ClientName,
				RedirectURIs: m.entry.RedirectURIs, ItemMeta: fileMeta(m.entry.Origin),
			})
			continue
		}
		spec, err := specOf[v1.OAuthClientSpec](*m.row)
		if err != nil {
			return nil, err
		}
		out = append(out, OAuthClientItem{
			Name: m.row.Name, ClientID: spec.ClientID, ClientName: spec.ClientName, RedirectURIs: spec.RedirectURIs,
			ItemMeta: rowMeta(*m.row, m.entry != nil),
		})
	}
	slices.SortStableFunc(out, func(a, b OAuthClientItem) int { return strings.Compare(a.ClientID, b.ClientID) })
	return out, nil
}

// itemNamed returns the console item of name after a write.
func itemNamed[T any](list []T, managed func(T) (string, string), name string) (T, error) {
	for _, item := range list {
		if n, by := managed(item); n == name && by == managedByConsole {
			return item, nil
		}
	}
	var none T
	return none, ErrResourceNotFound
}

func (s *ConsoleItems) connection(ctx context.Context, tenantID, name string) (ConnectionItem, error) {
	list, err := s.Connections(ctx, tenantID)
	if err != nil {
		return ConnectionItem{}, err
	}
	return itemNamed(list, func(i ConnectionItem) (string, string) { return i.Name, i.ManagedBy }, name)
}

func (s *ConsoleItems) mcpServer(ctx context.Context, tenantID, name string) (MCPServerItem, error) {
	list, err := s.MCPServers(ctx, tenantID)
	if err != nil {
		return MCPServerItem{}, err
	}
	return itemNamed(list, func(i MCPServerItem) (string, string) { return i.Name, i.ManagedBy }, name)
}

func (s *ConsoleItems) oauthClient(ctx context.Context, tenantID, name string) (OAuthClientItem, error) {
	list, err := s.OAuthClients(ctx, tenantID)
	if err != nil {
		return OAuthClientItem{}, err
	}
	return itemNamed(list, func(i OAuthClientItem) (string, string) { return i.Name, i.ManagedBy }, name)
}
