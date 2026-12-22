package toolgateway

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	mcpkit "github.com/evoelsewhere/keelgate/backend/internal/platform/mcp"
)

// downEndpoint refuses every connection.
const downEndpoint = "http://127.0.0.1:1/mcp"

// restartedGateway stores what the gateway held before it stopped, then runs the first cycle of a new one over the
// servers listed now. A nil list is a registry file that is not there.
func restartedGateway(t *testing.T, before []CatalogTool, listed []Server) *PostgresCatalog {
	t.Helper()
	catalog := testCatalog(t)
	ctx := context.Background()
	if err := catalog.Replace(ctx, before, nil); err != nil {
		t.Fatalf("store the earlier catalog: %v", err)
	}
	path := filepath.Join(t.TempDir(), "servers.json")
	if listed != nil {
		data, err := json.Marshal(listed)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	registry, err := LoadRegistry(ctx, path, testLogger())
	if err != nil {
		t.Fatalf("LoadRegistry: %v", err)
	}
	introspector := NewIntrospector(NewUpstreamCredentials("", nil), "test", testLogger())
	introspector.Sync(ctx, registry.Servers(), true)
	if err := RebuildCatalog(ctx, catalog, registry, introspector); err != nil {
		t.Fatalf("RebuildCatalog: %v", err)
	}
	return catalog
}

func wantTools(t *testing.T, catalog *PostgresCatalog, want ...string) {
	t.Helper()
	if got := toolNames(t, catalog, "acme"); !slices.Equal(got, want) {
		t.Errorf("catalog = %v, want %v", got, want)
	}
}

func TestPostgres_RebuildCatalog_KeepsTheToolsOfAServerThatIsDown(t *testing.T) {
	up, _ := newFakeMCPServer(t)
	catalog := restartedGateway(t,
		[]CatalogTool{catalogTool("acme", "down", "search"), catalogTool("acme", "up", "old")},
		[]Server{{TenantID: "acme", Name: "down", Endpoint: downEndpoint}, {TenantID: "acme", Name: "up", Endpoint: up}})

	wantTools(t, catalog, "down/search", "up/echo")
}

func TestPostgres_RebuildCatalog_DeletesTheToolsOfAServerNoLongerListed(t *testing.T) {
	up, _ := newFakeMCPServer(t)
	catalog := restartedGateway(t,
		[]CatalogTool{catalogTool("acme", "removed", "t")},
		[]Server{{TenantID: "acme", Name: "up", Endpoint: up}})

	wantTools(t, catalog, "up/echo")
}

func TestPostgres_RebuildCatalog_DeletesTheToolsOfAServerThatAnswersWithNone(t *testing.T) {
	bare := httptest.NewServer(mcpkit.NewController("/mcp", mcpkit.NewServer("bare", "v0")).Handler())
	t.Cleanup(bare.Close)
	catalog := restartedGateway(t,
		[]CatalogTool{catalogTool("acme", "bare", "t")},
		[]Server{{TenantID: "acme", Name: "bare", Endpoint: bare.URL + "/mcp"}})

	wantTools(t, catalog)
}

func TestPostgres_RebuildCatalog_WritesNothingBeforeTheListIsRead(t *testing.T) {
	catalog := restartedGateway(t, []CatalogTool{catalogTool("acme", "s", "t")}, nil)

	wantTools(t, catalog, "s/t")
}
