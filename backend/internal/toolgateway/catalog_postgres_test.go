package toolgateway

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// testCatalog is an empty catalog. Replace rewrites the whole table, so these
// tests need a database of their own: KEELGATE_TEST_DB_URL.
func testCatalog(t *testing.T) *PostgresCatalog {
	t.Helper()
	dsn := os.Getenv("KEELGATE_TEST_DB_URL")
	if dsn == "" {
		t.Skip("set KEELGATE_TEST_DB_URL to run tool-gateway Postgres integration tests")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	catalog := NewPostgresCatalog(pool)
	t.Cleanup(func() {
		_ = catalog.Replace(context.Background(), nil, nil)
		pool.Close()
	})
	if err := catalog.Replace(context.Background(), nil, nil); err != nil {
		t.Fatalf("empty the catalog: %v", err)
	}
	return catalog
}

// toolNames lists a tenant's tools as server/tool.
func toolNames(t *testing.T, catalog *PostgresCatalog, tenant string) []string {
	t.Helper()
	tools, err := catalog.ListByTenant(context.Background(), tenant)
	if err != nil {
		t.Fatalf("ListByTenant: %v", err)
	}
	var names []string
	for _, tool := range tools {
		names = append(names, tool.ServerSlug+"/"+tool.ToolName)
	}
	return names
}

func catalogTool(tenant, server, name string) CatalogTool {
	return CatalogTool{TenantID: tenant, ServerSlug: server, ToolName: name, Scope: "mcp:" + server + ":" + name + ":use"}
}

// Rows that the database refuses keep their server's earlier tools and stop no
// other server, whatever the tenant.
func TestPostgres_Replace_AServerThatCannotBeStoredStopsNoOther(t *testing.T) {
	bad := catalogTool("evil", "x", "t")
	bad.Description = "a\x00b"
	schema := catalogTool("evil", "x", "t")
	schema.InputSchema = json.RawMessage(`{"d":"\u0000"}`)
	cases := map[string][]CatalogTool{
		"NUL in a description": {bad},
		"NUL in a schema":      {schema},
		"a repeated name":      {catalogTool("evil", "x", "t"), catalogTool("evil", "x", "t")},
	}
	for name, refused := range cases {
		t.Run(name, func(t *testing.T) {
			catalog := testCatalog(t)
			ctx := context.Background()
			if err := catalog.Replace(ctx, []CatalogTool{
				catalogTool("acme", "s", "old"), catalogTool("evil", "x", "earlier"), catalogTool("gone", "y", "t"),
			}, nil); err != nil {
				t.Fatalf("first Replace: %v", err)
			}

			err := catalog.Replace(ctx, append([]CatalogTool{catalogTool("acme", "s", "new")}, refused...), nil)

			if err == nil {
				t.Error("Replace reported no error for the rows it could not store")
			}
			if got := toolNames(t, catalog, "acme"); !slices.Equal(got, []string{"s/new"}) {
				t.Errorf("tools of acme = %v, want the new one", got)
			}
			if got := toolNames(t, catalog, "evil"); !slices.Equal(got, []string{"x/earlier"}) {
				t.Errorf("tools of evil = %v, want the earlier ones", got)
			}
			if got := toolNames(t, catalog, "gone"); len(got) != 0 {
				t.Errorf("a removed server keeps %v", got)
			}
		})
	}
}

func TestPostgres_Replace_KeepsTheTimeOfAFailingServersLastAnswer(t *testing.T) {
	catalog := testCatalog(t)
	ctx := context.Background()
	answered := time.Now().Add(-time.Hour).Truncate(time.Microsecond)
	tools := CatalogToolsFromSnapshots([]ServerSnapshot{
		{Server: Server{TenantID: "acme", Name: "down"}, State: StateDegraded, Reached: true, Failed: true, AnsweredAt: answered, Tools: []Tool{{Name: "t"}}},
		{Server: Server{TenantID: "acme", Name: "up"}, State: StateDegraded, Reached: true, AnsweredAt: answered, Tools: []Tool{{Name: "t"}}},
	})

	if err := catalog.Replace(ctx, tools, nil); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	stored, err := catalog.ListByTenant(ctx, "acme")
	if err != nil || len(stored) != 2 {
		t.Fatalf("ListByTenant = %v, %v", stored, err)
	}
	down, up := stored[0], stored[1]
	if !down.DiscoveredAt.Equal(answered) || serverStatus(down.DiscoveredAt, 1) == "healthy" {
		t.Errorf("a failing server: discovered_at = %s, want its last answer %s", down.DiscoveredAt, answered)
	}
	if time.Since(up.DiscoveredAt) > time.Minute {
		t.Errorf("a server that answers, with a scope conflict: discovered_at = %s, want now", up.DiscoveredAt)
	}
}
