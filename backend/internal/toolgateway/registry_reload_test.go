package toolgateway

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// reachedGateway is a gateway that read a list of one server and reached it.
type reachedGateway struct {
	path         string
	registry     *Registry
	introspector *Introspector
	reloads      int
}

func newReachedGateway(t *testing.T) *reachedGateway {
	t.Helper()
	ctx := context.Background()
	endpoint, _ := newFakeMCPServer(t)
	data, err := json.Marshal([]Server{{TenantID: "acme", Name: "s", Endpoint: endpoint}})
	if err != nil {
		t.Fatal(err)
	}
	g := &reachedGateway{path: filepath.Join(t.TempDir(), "servers.json")}
	g.write(t, string(data))
	g.writers(t, `["console","files"]`)
	if g.registry, err = LoadRegistry(ctx, g.path, testLogger()); err != nil {
		t.Fatalf("LoadRegistry: %v", err)
	}
	g.registry.OnReload(func(context.Context) { g.reloads++ })
	g.introspector = NewIntrospector(NewUpstreamCredentials("", nil), "test", testLogger())
	g.introspector.Sync(ctx, g.registry.Servers(), true)
	return g
}

func (g *reachedGateway) write(t *testing.T, content string) {
	t.Helper()
	if err := os.WriteFile(g.path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writers names who wrote the list.
func (g *reachedGateway) writers(t *testing.T, names string) {
	t.Helper()
	if err := os.WriteFile(declarative.RegistryWritersFile(g.path), []byte(names), 0o600); err != nil {
		t.Fatal(err)
	}
}

// publish runs one cycle after a change of the file and returns what reaches the policy service.
func (g *reachedGateway) publish(t *testing.T) scopeRegistration {
	t.Helper()
	ctx := context.Background()
	g.introspector.Sync(ctx, g.registry.Servers(), true)
	client := &recordingRegistrar{t: t, calls: make(chan scopeRegistration, 1)}
	if err := NewPublisher(g.registry, g.introspector, client, testLogger()).Publish(ctx); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	return <-client.calls
}

// A file that disappears or is emptied is not a list without servers: keelgate apply writes [] for that.
func TestRegistryReload_ALostFileKeepsTheList(t *testing.T) {
	for name, lose := range map[string]func(t *testing.T, g *reachedGateway){
		"removed": func(t *testing.T, g *reachedGateway) {
			if err := os.Remove(g.path); err != nil {
				t.Fatal(err)
			}
		},
		"emptied": func(t *testing.T, g *reachedGateway) { g.write(t, "") },
	} {
		t.Run(name, func(t *testing.T) {
			g := newReachedGateway(t)
			before := g.publish(t)
			lose(t, g)

			g.registry.reload(context.Background())

			if servers, loaded := g.registry.ServersAndLoaded(); len(servers) != 1 || !loaded {
				t.Errorf("servers = %v, loaded = %v, want the list as it was", servers, loaded)
			}
			if g.reloads != 0 {
				t.Errorf("reloads = %d, want none", g.reloads)
			}
			// The prune may run: it keeps every scope, since the list is whole.
			after := g.publish(t)
			if len(before.scopes) == 0 || len(after.scopes) != len(before.scopes) {
				t.Errorf("published %d scopes, want the %d from before", len(after.scopes), len(before.scopes))
			}
		})
	}
}

// On a new volume keelgate apply writes the list before the servers of the
// console are in it. The policy service takes what a prune leaves out from every
// grant, for good.
func TestRegistryReload_NoPruneWhileAWriterIsMissing(t *testing.T) {
	g := newReachedGateway(t)
	for _, tc := range []struct {
		writers string
		prune   bool
	}{{`["files"]`, false}, {`["console"]`, false}, {`["console",`, false}, {`["console","files"]`, true}} {
		g.write(t, "[]")
		g.writers(t, tc.writers)
		g.registry.reload(context.Background())
		if got := g.publish(t); got.prune != tc.prune {
			t.Errorf("written by %s: prune = %v, want %v", tc.writers, got.prune, tc.prune)
		}
	}
}

// A server that cannot be served now is not listed and keeps its scopes, under
// the name they have.
func TestRegistryReload_ThePruneLeavesTheScopesOfARefusedServer(t *testing.T) {
	g := newReachedGateway(t)
	g.write(t, "[]")
	g.writers(t, `["console","files"]`)
	if err := os.WriteFile(declarative.RegistryRefusedFile(g.path), []byte(`{"files":["acme.tools"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	g.registry.reload(context.Background())
	if _, found := g.registry.lookup("acme.tools", "acme"); found {
		t.Error("the refused server can be reached")
	}
	scope := scopeString(toolScopePath("acme.tools", "echo"))
	if got := g.publish(t); !got.prune || len(got.keep) != 1 || !strings.HasPrefix(scope, got.keep[0]) {
		t.Errorf("published %+v, want a prune that keeps %s", got, scope)
	}
}

func TestRegistryReload_AWrittenEmptyListRemovesEverything(t *testing.T) {
	g := newReachedGateway(t)
	g.write(t, "[]")

	g.registry.reload(context.Background())

	if servers := g.registry.Servers(); len(servers) != 0 || g.reloads != 1 {
		t.Errorf("servers = %v, reloads = %d, want none and one", servers, g.reloads)
	}
	// What is published with no server at all.
	root, _ := BuildScopes(nil)
	if got := g.publish(t); len(got.scopes) != len(root) || !got.prune {
		t.Errorf("published %d scopes, prune = %v, want %d and a prune", len(got.scopes), got.prune, len(root))
	}
}

func TestPostgres_RebuildCatalog_ARemovedFileKeepsTheTools(t *testing.T) {
	catalog := testCatalog(t)
	ctx := context.Background()
	g := newReachedGateway(t)
	rebuild := func(step string, want ...string) {
		t.Helper()
		g.introspector.Sync(ctx, g.registry.Servers(), true)
		if err := RebuildCatalog(ctx, catalog, g.registry, g.introspector); err != nil {
			t.Fatalf("RebuildCatalog: %v", err)
		}
		if got := toolNames(t, catalog, "acme"); !slices.Equal(got, want) {
			t.Errorf("%s: catalog = %v, want %v", step, got, want)
		}
	}
	rebuild("before", "s/echo")

	if err := os.Remove(g.path); err != nil {
		t.Fatal(err)
	}
	g.registry.reload(ctx)
	rebuild("file removed", "s/echo")

	g.write(t, "[]")
	g.registry.reload(ctx)
	rebuild("empty list written")
}
