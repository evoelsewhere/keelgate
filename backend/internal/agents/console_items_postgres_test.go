package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

func testConsoleItems(t *testing.T) (*ConsoleItems, *ConsoleStore, *PostgresRepository, string) {
	t.Helper()
	store, repo, tenant := testConsoleStore(t)
	t.Cleanup(func() {
		ctx := context.Background()
		for _, id := range []string{tenant, tenant + "-other"} {
			for _, table := range []string{"console_resources", "agent_types", "environments", "event_outbox"} {
				_, _ = repo.pool.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id = $1`, id)
			}
		}
	})
	box, err := secretbox.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	items := NewConsoleItems(store, box, switchFake{off: map[string]bool{}}, visibleSlugs{}, NewConnectionCatalog("", logging.NewLogger()), ConsoleItemsConfig{})
	return items, store, repo, tenant
}

func addConnection(t *testing.T, items *ConsoleItems, tenant, name string) {
	t.Helper()
	if _, err := items.CreateConnection(context.Background(), tenant, "ann", ConnectionCreate{
		Name: name, Adapter: "apikey", BaseHost: name + ".test", Credential: secretbox.Secret("k"),
	}); err != nil {
		t.Fatalf("CreateConnection: %v", err)
	}
}

func addServer(t *testing.T, items *ConsoleItems, tenant, name string) {
	t.Helper()
	if _, err := items.CreateMCPServer(context.Background(), tenant, "ann", MCPServerCreate{
		Name: name, Endpoint: "https://" + name + ".test/mcp",
	}); err != nil {
		t.Fatalf("CreateMCPServer: %v", err)
	}
}

// The rows, versions and events of the three kinds on the real tables.
func TestPostgres_ConsoleItemLife(t *testing.T) {
	items, _, repo, tenant := testConsoleItems(t)
	ctx := context.Background()
	addConnection(t, items, tenant, "acme")
	addServer(t, items, tenant, "tools")
	client := "client-" + uuid.NewString()
	if _, err := items.CreateOAuthClient(ctx, tenant, "ann", OAuthClientCreate{Name: "app", ClientID: client, RedirectURIs: []string{"https://a.test/cb"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := items.CreateOAuthClient(ctx, tenant+"-other", "ann", OAuthClientCreate{Name: "app", ClientID: client, RedirectURIs: []string{"https://a.test/cb"}}); !errors.Is(err, errClientIDTaken) {
		t.Errorf("a client id of another tenant: %v", err)
	}
	host := "api.acme.test"
	got, err := items.UpdateConnection(ctx, tenant, "ann", "acme", ConnectionChange{Version: 1, BaseHost: &host, Credential: secretbox.Secret("k2")})
	if err != nil || got.Version != 2 {
		t.Fatalf("update: %+v, %v", got, err)
	}
	// A change of nothing records nothing, whatever order Postgres keeps the spec in.
	got, err = items.UpdateConnection(ctx, tenant, "ann", "acme", ConnectionChange{Version: 2, BaseHost: &host, Config: &ConnectionConfig{}})
	if err != nil || got.Version != 2 {
		t.Errorf("a change of nothing: %+v, %v", got, err)
	}
	if _, err = items.UpdateConnection(ctx, tenant, "ann", "acme", ConnectionChange{Version: 1}); !errors.Is(err, ErrResourceVersion) {
		t.Errorf("stale version: %v", err)
	}
	for kind, name := range map[string]string{v1.KindConnection: "acme", v1.KindMCPServer: "tools", v1.KindOAuthClient: "app"} {
		if err := items.Delete(ctx, tenant, kind, name); err != nil {
			t.Errorf("delete %s: %v", kind, err)
		}
	}
	rows, err := repo.pool.Query(ctx, `SELECT type FROM event_outbox WHERE tenant_id = $1 ORDER BY type`, tenant)
	if err != nil {
		t.Fatal(err)
	}
	types, err := pgx.CollectRows(rows, pgx.RowTo[string])
	want := []string{
		"agents.connection.created.v1", "agents.connection.deleted.v1", "agents.connection.updated.v1",
		"agents.mcp_server.created.v1", "agents.mcp_server.deleted.v1",
		"agents.oauth_client.created.v1", "agents.oauth_client.deleted.v1",
	}
	if err != nil || !slices.Equal(types, want) {
		t.Errorf("events = %v, %v", types, err)
	}
}

// Which agents hold a delete: by their own connectors, those of an attached
// environment, their tool grants and their typed scopes.
func TestPostgres_ConsoleDeleteInUse(t *testing.T) {
	items, store, repo, tenant := testConsoleItems(t)
	ctx := context.Background()
	for _, name := range []string{"direct", "viaenv", "scoped", "free"} {
		addConnection(t, items, tenant, name)
	}
	for _, name := range []string{"tools", "typed", "idle"} {
		addServer(t, items, tenant, name)
	}
	env := Environment{
		ID: uuid.NewString(), TenantID: tenant, Slug: "env-" + uuid.NewString()[:8], Name: "E", EgressHosts: []string{},
		Connectors: []Connector{{Connection: "viaenv", Actions: []string{"read"}}},
	}
	if err := repo.CreateEnvironment(ctx, env); err != nil {
		t.Fatal(err)
	}
	agent := func(edit func(*AgentType)) AgentType {
		at := testAgentType(tenant)
		at.MCPTools = []string{}
		edit(&at)
		if err := repo.CreateAgentType(ctx, at); err != nil {
			t.Fatalf("CreateAgentType: %v", err)
		}
		return at
	}
	agent(func(at *AgentType) { at.Connectors = []Connector{{Connection: "direct", Actions: []string{"read"}}} })
	agent(func(at *AgentType) { at.Environments = []AgentEnvironment{{EnvironmentID: env.ID, IsDefault: true}} })
	agent(func(at *AgentType) {
		at.GrantScopes = []string{"connection:scoped:read", "mcp:typed:use", "mcp:use", "mcp:invoke", "connection:read"}
		at.MCPTools = []string{"mcp:tools:search:use"}
	})
	gone := agent(func(at *AgentType) { at.Connectors = []Connector{{Connection: "free", Actions: []string{"read"}}} })
	if err := repo.SoftDeleteAgentType(ctx, gone.ID); err != nil {
		// A deletion needs the deleting state first.
		if err = repo.SetAgentTypeState(ctx, gone.ID, AgentTypeStateActive, AgentTypeStateDeleting); err != nil {
			t.Fatal(err)
		}
		if err = repo.SoftDeleteAgentType(ctx, gone.ID); err != nil {
			t.Fatal(err)
		}
	}

	for _, c := range []struct {
		kind, name string
		users      int
	}{
		{v1.KindConnection, "direct", 1}, {v1.KindConnection, "viaenv", 1}, {v1.KindConnection, "scoped", 1},
		{v1.KindMCPServer, "tools", 1}, {v1.KindMCPServer, "typed", 1},
		{v1.KindConnection, "free", 0}, {v1.KindMCPServer, "idle", 0},
	} {
		err := store.DeleteResource(ctx, tenant, c.kind, c.name)
		var used *inUseError
		switch {
		case c.users == 0 && err != nil:
			t.Errorf("delete %s: %v", c.name, err)
		case c.users > 0 && (!errors.As(err, &used) || len(used.Agents) != c.users || used.Agents[0].Slug == ""):
			t.Errorf("delete %s = %v, want %d users", c.name, err, c.users)
		}
	}
}

// A delete and a save that run at once: the second waits for the first, and
// neither leaves an agent with an item that is gone.
func TestPostgres_ConsoleDeleteRacesASave(t *testing.T) {
	items, store, repo, tenant := testConsoleItems(t)
	ctx := context.Background()
	attach := func(name string) AgentType {
		at := testAgentType(tenant)
		at.MCPTools = []string{}
		at.Connectors = []Connector{{Connection: name, Actions: []string{"read"}}}
		return at
	}
	// held runs first in a transaction that stays open while second runs, and returns second's error.
	held := func(first func(context.Context) error, second func() error) error {
		t.Helper()
		done := make(chan error, 1)
		err := storage.WithTransaction(ctx, repo.pool, func(txCtx context.Context, _ pgx.Tx) error {
			if err := first(txCtx); err != nil {
				return err
			}
			go func() { done <- second() }()
			select {
			case err := <-done:
				t.Errorf("did not wait: %v", err)
				done <- err
			case <-time.After(500 * time.Millisecond):
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return <-done
	}
	remove := func(ctx context.Context, name string) error {
		return store.DeleteResource(ctx, tenant, v1.KindConnection, name)
	}

	t.Run("a new agent saves first", func(t *testing.T) {
		addConnection(t, items, tenant, "first")
		err := held(func(tx context.Context) error { return repo.CreateAgentType(tx, attach("first")) },
			func() error { return remove(ctx, "first") })
		var used *inUseError
		if !errors.As(err, &used) {
			t.Errorf("delete = %v, want in use", err)
		}
	})
	t.Run("the delete runs first", func(t *testing.T) {
		addConnection(t, items, tenant, "second")
		at := attach("second")
		err := held(func(tx context.Context) error { return remove(tx, "second") },
			func() error { return repo.CreateAgentType(ctx, at) })
		if !errors.Is(err, ErrAttachmentDeleted) {
			t.Errorf("save = %v, want refused", err)
		}
		if _, err := repo.GetAgentType(ctx, at.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("the refused agent is stored: %v", err)
		}
	})
	t.Run("an agent is edited", func(t *testing.T) {
		addConnection(t, items, tenant, "third")
		at := attach("nothing-yet")
		if err := repo.CreateAgentType(ctx, at); err != nil {
			t.Fatal(err)
		}
		at.Connectors = attach("third").Connectors
		err := held(func(tx context.Context) error { return repo.UpdateAgentType(tx, at) },
			func() error { return remove(ctx, "third") })
		var used *inUseError
		if !errors.As(err, &used) {
			t.Errorf("delete = %v, want in use", err)
		}
	})
	t.Run("an environment gets the connection", func(t *testing.T) {
		addConnection(t, items, tenant, "fourth")
		env := Environment{ID: uuid.NewString(), TenantID: tenant, Slug: "env-" + uuid.NewString()[:8], Name: "E", EgressHosts: []string{}}
		if err := repo.CreateEnvironment(ctx, env); err != nil {
			t.Fatal(err)
		}
		agent := testAgentType(tenant, AgentEnvironment{EnvironmentID: env.ID, IsDefault: true})
		if err := repo.CreateAgentType(ctx, agent); err != nil {
			t.Fatal(err)
		}
		env.Connectors = attach("fourth").Connectors
		err := held(func(tx context.Context) error { return repo.UpdateEnvironment(tx, env) },
			func() error { return remove(ctx, "fourth") })
		var used *inUseError
		if !errors.As(err, &used) {
			t.Errorf("delete = %v, want in use", err)
		}
	})
}

// Two creates of one name, or of one client id, at once make one item.
func TestPostgres_ConsoleNamesAreTakenOnce(t *testing.T) {
	items, _, _, tenant := testConsoleItems(t)
	ctx := context.Background()
	for i := range 5 {
		name := "n" + string(rune('a'+i))
		var wg sync.WaitGroup
		var errConn, errServer error
		wg.Go(func() {
			_, errConn = items.CreateConnection(ctx, tenant, "ann", ConnectionCreate{Name: name, Adapter: "apikey", BaseHost: name + ".test", Credential: secretbox.Secret("k")})
		})
		wg.Go(func() {
			_, errServer = items.CreateMCPServer(ctx, tenant, "ann", MCPServerCreate{Name: name, Endpoint: "https://a.test"})
		})
		wg.Wait()
		if (errConn == nil) == (errServer == nil) {
			t.Fatalf("connection %v, server %v: want one of the two", errConn, errServer)
		}

		client := uuid.NewString()
		var errOne, errTwo error
		create := func(tenantID string) error {
			_, err := items.CreateOAuthClient(ctx, tenantID, "ann", OAuthClientCreate{Name: name, ClientID: client, RedirectURIs: []string{"https://a.test/cb"}})
			return err
		}
		wg.Go(func() { errOne = create(tenant) })
		wg.Go(func() { errTwo = create(tenant + "-other") })
		wg.Wait()
		if (errOne == nil) == (errTwo == nil) {
			t.Fatalf("one client id: %v and %v", errOne, errTwo)
		}
	}
	rows, err := NewConsoleStore(items.store.(*ConsoleStore).pool).TenantResources(ctx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Kind == v1.KindConnection {
			var spec v1.ConnectionSpec
			if err := json.Unmarshal(r.Spec, &spec); err != nil || spec.SecretRef != consoleSecretName {
				t.Errorf("spec = %s", r.Spec)
			}
		}
	}
}
