// MCP tool catalog.
//
// The catalog is the tool-gateway's read-only projection of what each MCP server
// exposes — display metadata (description, input schema) for the admin UI. It is
// DERIVED state: the policy scope vocabulary remains the source of truth for
// authorisation; this table is rebuilt on each introspection.
//
// It lives with the tool-gateway (NOT keelgate-agents): the catalog is an MCP
// governance concern, and the BFF reaches the tool-gateway directly over HTTP.
// See the 2026-07-01 amendment to
// docs/adr/2026-06-29-mcp-server-registration-and-introspection.md.
package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// CatalogTool is one row of the mcp_tools catalog.
type CatalogTool struct {
	TenantID     string          `json:"tenant_id"`
	ServerSlug   string          `json:"server_slug"`
	ToolName     string          `json:"tool_name"`
	Scope        string          `json:"scope"`
	Description  string          `json:"description"`
	InputSchema  json.RawMessage `json:"input_schema"`
	DiscoveredAt time.Time       `json:"discovered_at"`
}

// CatalogRepository is the storage contract for the mcp_tools catalog.
type CatalogRepository interface {
	// Replace rebuilds the entire catalog transactionally from the current
	// introspection. The one tool-gateway publisher is the single writer. The
	// rows of the servers in keep stay as they are. A server whose rows cannot
	// be stored keeps its earlier ones: the others are still written, and the
	// failure is returned.
	Replace(ctx context.Context, tools []CatalogTool, keep []Server) error
	// ListByTenant returns the tenant's own tools plus all global ("") tools.
	ListByTenant(ctx context.Context, tenantID string) ([]CatalogTool, error)
}

// PostgresCatalog implements CatalogRepository against a pgxpool.
type PostgresCatalog struct {
	pool *pgxpool.Pool
}

// NewPostgresCatalog creates a catalog repository backed by the given pool.
func NewPostgresCatalog(pool *pgxpool.Pool) *PostgresCatalog {
	return &PostgresCatalog{pool: pool}
}

// Replace rebuilds the catalog in one transaction, so a reader never sees it
// half rebuilt: the rows of servers that are in neither tools nor keep are
// deleted, and the rows of each server in tools are replaced in a savepoint of
// their own. One server's text cannot stop the catalog of the rest, whosever it
// is.
func (c *PostgresCatalog) Replace(ctx context.Context, tools []CatalogTool, keep []Server) error {
	var refused []error
	err := storage.WithTransaction(ctx, c.pool, func(ctx context.Context, tx pgx.Tx) error {
		servers := byServer(tools)
		tenants, slugs := make([]string, len(servers)), make([]string, len(servers))
		for n, rows := range servers {
			tenants[n], slugs[n] = rows[0].TenantID, rows[0].ServerSlug
		}
		for _, s := range keep {
			tenants, slugs = append(tenants, s.TenantID), append(slugs, s.Name)
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM mcp_tools WHERE (tenant_id, server_slug) NOT IN (SELECT * FROM unnest($1::text[], $2::text[]))`,
			tenants, slugs); err != nil {
			return fmt.Errorf("delete the rows of removed servers: %w", err)
		}
		for n, rows := range servers {
			if err := storage.WithSavepoint(ctx, func(ctx context.Context) error {
				return replaceServer(ctx, tx, rows)
			}); err != nil {
				refused = append(refused, fmt.Errorf("server %q of tenant %q keeps its earlier tools: %w", slugs[n], tenants[n], err))
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("replace mcp_tools: %w", err)
	}
	return errors.Join(refused...)
}

// catalogWriter is the part of the catalog a rebuild uses.
type catalogWriter interface {
	Replace(ctx context.Context, tools []CatalogTool, keep []Server) error
}

// RebuildCatalog writes the catalog from the introspector's answers. It keeps
// the rows of a listed server that has not answered since the gateway started,
// and writes nothing before the list of servers was read.
func RebuildCatalog(ctx context.Context, catalog catalogWriter, registry *Registry, introspector *Introspector) error {
	// One read of the list: see Registry.ServersAndLoaded.
	servers, loaded := registry.ServersAndLoaded()
	if !loaded {
		return nil
	}
	snapshots := introspector.Snapshot()
	return catalog.Replace(ctx, CatalogToolsFromSnapshots(snapshots), unreached(servers, snapshots))
}

// unreached returns the listed servers that no introspection has reached.
func unreached(servers []Server, snapshots []ServerSnapshot) []Server {
	reached := make(map[string]bool, len(snapshots))
	for i := range snapshots {
		reached[serverKey(snapshots[i].Server.TenantID, snapshots[i].Server.Name)] = snapshots[i].Reached
	}
	var out []Server
	for _, s := range servers {
		if !reached[serverKey(s.TenantID, s.Name)] {
			out = append(out, s)
		}
	}
	return out
}

// byServer splits tools into the rows of each server, in the order given.
func byServer(tools []CatalogTool) [][]CatalogTool {
	index := make(map[string]int)
	var servers [][]CatalogTool
	for _, t := range tools {
		key := serverKey(t.TenantID, t.ServerSlug)
		n, ok := index[key]
		if !ok {
			n = len(servers)
			index[key] = n
			servers = append(servers, nil)
		}
		servers[n] = append(servers[n], t)
	}
	return servers
}

// replaceServer replaces the rows of the one server that tools belong to.
func replaceServer(ctx context.Context, tx pgx.Tx, tools []CatalogTool) error {
	if _, err := tx.Exec(ctx, `DELETE FROM mcp_tools WHERE tenant_id = $1 AND server_slug = $2`,
		tools[0].TenantID, tools[0].ServerSlug); err != nil {
		return fmt.Errorf("delete mcp_tools rows: %w", err)
	}
	for _, t := range tools {
		schema := t.InputSchema
		if len(schema) == 0 {
			schema = json.RawMessage("{}")
		}
		var discovered *time.Time
		if !t.DiscoveredAt.IsZero() {
			discovered = &t.DiscoveredAt
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO mcp_tools (tenant_id, server_slug, tool_name, scope, description, input_schema, discovered_at)
			 VALUES ($1, $2, $3, $4, $5, $6, COALESCE($7, now()))`,
			t.TenantID, t.ServerSlug, t.ToolName, t.Scope, t.Description, []byte(schema), discovered,
		); err != nil {
			return fmt.Errorf("insert mcp_tools row %q: %w", t.ToolName, err)
		}
	}
	return nil
}

// ListByTenant returns the tenant's own tools plus all global ("") tools,
// ordered for a stable UI.
func (c *PostgresCatalog) ListByTenant(ctx context.Context, tenantID string) ([]CatalogTool, error) {
	rows, err := c.pool.Query(ctx,
		`SELECT tenant_id, server_slug, tool_name, scope, description, input_schema, discovered_at
		   FROM mcp_tools
		  WHERE tenant_id = $1 OR tenant_id = ''
		  ORDER BY server_slug, tool_name`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("query mcp_tools: %w", err)
	}
	defer rows.Close()

	var out []CatalogTool
	for rows.Next() {
		var t CatalogTool
		var schema []byte
		if err := rows.Scan(&t.TenantID, &t.ServerSlug, &t.ToolName, &t.Scope, &t.Description, &schema, &t.DiscoveredAt); err != nil {
			return nil, fmt.Errorf("scan mcp_tools row: %w", err)
		}
		t.InputSchema = schema
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate mcp_tools rows: %w", err)
	}
	return out, nil
}

// CatalogToolsFromSnapshots flattens the introspection snapshots into catalog
// rows, computing each tool's leaf scope. Only servers with tools (OK or
// degraded-with-retained) contribute.
func CatalogToolsFromSnapshots(snapshots []ServerSnapshot) []CatalogTool {
	var out []CatalogTool
	for si := range snapshots {
		snap := &snapshots[si]
		for _, t := range snap.Tools {
			scope := scopeString(toolScopePath(snap.Server.Name, t.Name))
			// The tools of a server that does not answer keep the time of its
			// last answer, so that they become stale.
			var discovered time.Time
			if snap.Failed {
				discovered = snap.AnsweredAt
			}
			out = append(out, CatalogTool{
				TenantID:     snap.Server.TenantID,
				ServerSlug:   snap.Server.Name,
				ToolName:     t.Name,
				Scope:        scope,
				Description:  t.Description,
				InputSchema:  t.InputSchema,
				DiscoveredAt: discovered,
			})
		}
	}
	return out
}
