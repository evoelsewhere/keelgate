package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/credentials/adapters/apikey"
	"github.com/evoelsewhere/keelgate/backend/internal/egressgw"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/apply"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mcpkit "github.com/evoelsewhere/keelgate/backend/internal/platform/mcp"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/toolgateway"
)

// The scopes the grants of the install name.
const (
	declaredScope   = "connection:stripe:read"
	consoleScope    = "connection:acme-api:read"
	consoleMCPScope = "mcp:acme-tools:echo:use"
	// Nothing declares these two any more, so a prune takes them.
	goneScope    = "connection:gone:read"
	goneMCPScope = "mcp:gone:echo:use"
)

// install is a running stack around one registry volume: the two commands that
// write it and the two gateways that read it, each with its real code. The other
// services, the policy service included, are stubs.
type install struct {
	out, dir string
	services *services
	url      string

	mu sync.Mutex
	// granted holds the scopes of the grants. A prune takes a scope out for good.
	granted map[string]bool
	// published is the last registration of each gateway.
	published map[string]publishedScopes
	// resources are the items made in the console, and agentsAway is set while keelgate-agents does not answer.
	resources  []declarative.ConsoleResource
	version    string
	agentsAway bool

	// conns and servers are the registries of the running gateways.
	conns   *credentials.ConnectionRegistry
	servers *toolgateway.Registry
}

type publishedScopes struct {
	scopes []string
	prune  bool
}

func newInstall(t *testing.T) *install {
	t.Helper()
	key := bytes.Repeat([]byte{7}, 32)
	t.Setenv("KEELGATE_SECRETS_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(key))
	in := &install{
		out: t.TempDir(), dir: t.TempDir(),
		services:  &services{items: map[string]map[string]declarative.Item{}},
		published: map[string]publishedScopes{},
		granted:   map[string]bool{},
	}
	for _, scope := range []string{declaredScope, consoleScope, consoleMCPScope, goneScope, goneMCPScope} {
		in.granted[scope] = true
	}
	// config-init of the compose file leaves this on a new volume.
	for _, sub := range []string{apply.ConnectionsDir, apply.MCPServersDir} {
		if err := os.MkdirAll(filepath.Join(in.out, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	in.writeFile(t, filepath.Join(in.out, apply.RegistryFile), "version: \"v1\"\ntenants: []\n")

	tenant, err := os.ReadFile(filepath.Join(exampleDir, "tenant.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	in.writeFile(t, filepath.Join(in.dir, "tenant.yaml"), string(tenant))
	in.writeFile(t, filepath.Join(in.dir, "stripe.yaml"), `apiVersion: v1
kind: Secret
metadata: {name: stripe}
stringData: {key: sk_test_example}
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Connection
metadata: {name: stripe}
spec: {adapter: apikey, baseHost: api.stripe.example, secretRef: stripe, secretKey: key}
`)

	mcp := mcpkit.NewServer("fake", "v0")
	mcp.AddTool(&sdk.Tool{Name: "echo", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{}, nil
		})
	mcpServer := httptest.NewServer(mcpkit.NewController("/mcp", mcp).Handler())
	t.Cleanup(mcpServer.Close)

	box, err := secretbox.New(key)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal(secretbox.ConsoleCredentialPlace(v1.KindConnection, "example", "acme-api", "credential"), []byte("test-only-key"))
	if err != nil {
		t.Fatal(err)
	}
	in.setConsole("v1",
		consoleItem(t, v1.KindConnection, "acme-api", v1.ConnectionSpec{
			Adapter: "apikey", BaseHost: "api.acme.test", SecretRef: manifest.ConsoleSecretName, SecretKey: "credential",
		}, map[string]string{"credential": sealed}),
		consoleItem(t, v1.KindMCPServer, "acme-tools", v1.MCPServerSpec{Endpoint: mcpServer.URL + "/mcp"}, nil))

	srv := httptest.NewServer(in)
	t.Cleanup(srv.Close)
	in.url = srv.URL
	return in
}

func consoleItem(t *testing.T, kind, name string, spec any, sealed map[string]string) declarative.ConsoleResource {
	t.Helper()
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	return declarative.ConsoleResource{ID: "id-" + name, TenantID: "example", Kind: kind, Name: name, Version: 1, Spec: raw, SealedCredentials: sealed}
}

func (in *install) writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (in *install) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/internal/console-resources":
		in.mu.Lock()
		defer in.mu.Unlock()
		if in.agentsAway {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(declarative.ConsoleResources{Version: in.version, Resources: in.resources})
	case "/api/v1/policy/routes/register":
		in.register(w, r)
	default:
		in.services.ServeHTTP(w, r)
	}
}

// register is what the policy service does with a registration, as far as the
// grants go: a scope of the service that a prune does not list is gone for good.
func (in *install) register(w http.ResponseWriter, r *http.Request) {
	var reg struct {
		Service     string                         `json:"service"`
		Scopes      []routescopes.ScopeDeclaration `json:"scopes"`
		SkipPrune   bool                           `json:"skip_prune"`
		PruneExcept []string                       `json:"prune_except"`
	}
	if err := json.NewDecoder(r.Body).Decode(&reg); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	p := publishedScopes{prune: !reg.SkipPrune || len(reg.PruneExcept) > 0}
	for _, s := range reg.Scopes {
		p.scopes = append(p.scopes, s.Scope)
	}
	in.published[reg.Service] = p
	owned := map[string]string{egressgw.ServiceName: "connection:", toolgateway.ServiceName: "mcp:"}[reg.Service]
	maps.DeleteFunc(in.granted, func(scope string, _ bool) bool {
		kept := slices.ContainsFunc(reg.PruneExcept, func(prefix string) bool { return strings.HasPrefix(scope, prefix) })
		return p.prune && strings.HasPrefix(scope, owned) && !slices.Contains(p.scopes, scope) && !kept
	})
	w.WriteHeader(http.StatusNoContent)
}

func (in *install) setConsole(version string, resources ...declarative.ConsoleResource) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.version, in.resources = version, resources
}

func (in *install) setAgentsAway(away bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.agentsAway = away
}

// apply runs `keelgate apply` on dir.
func (in *install) apply(t *testing.T, dir string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := run(t.Context(), []string{"apply", "--out", in.out, "--retries", "0",
		"--agents-url", in.url, "--triggers-url", in.url, "--policy-url", in.url, "--inference-url", in.url, "--skills-url", in.url,
		"--identity-url", "", "--token", "t", dir}, noEnv, &stdout, &stderr); err != nil {
		t.Fatalf("apply: %v\n%s%s", err, stdout.String(), stderr.String())
	}
}

// startSync runs `keelgate sync-console` until the returned function is called or the test ends.
func (in *install) startSync(t *testing.T) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"sync-console", "--out", in.out, "--poll", "20ms", "--retries", "0",
			"--agents-url", in.url, "--triggers-url", in.url, "--identity-url", "", "--token", "t"}, noEnv, io.Discard, io.Discard)
	}()
	stop = sync.OnceFunc(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("sync-console: %v", err)
		}
	})
	t.Cleanup(stop)
	return stop
}

// startGateways runs what the egress gateway and the publisher of the tool
// gateway do with the registry, as their main functions wire it.
func (in *install) startGateways(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	logger := logging.NewLoggerWithOutput(io.Discard)
	client := routescopes.NewClient(in.url, func(context.Context) (string, error) { return "t", nil }, logger)
	report := func(err error) {
		if err != nil && ctx.Err() == nil {
			t.Error(err)
		}
	}

	conns, err := credentials.LoadConnectionRegistry(ctx, filepath.Join(in.out, connectionsRel), logger)
	if err != nil {
		t.Fatal(err)
	}
	adapters := egressgw.NewAdapterRegistry()
	adapters.Register(apikey.New(nil, logger))
	scopes := egressgw.NewScopePublisher(conns, adapters, client, logger)
	conns.OnReload(func(ctx context.Context) { report(scopes.Publish(ctx, "")) })
	report(scopes.Publish(ctx, ""))
	go conns.Watch(ctx)

	servers, err := toolgateway.LoadRegistry(ctx, filepath.Join(in.out, serversRel), logger)
	if err != nil {
		t.Fatal(err)
	}
	introspector := toolgateway.NewIntrospector(toolgateway.NewUpstreamCredentials("", nil), "test", logger).
		WithConsoleEndpoints(toolgateway.NewConsoleEndpoints(&httpclient.EndpointGuard{AllowPrivate: true, Check: func(netip.Addr) error { return nil }}))
	tools := toolgateway.NewPublisher(servers, introspector, client, logger)
	cycle := func(ctx context.Context) {
		introspector.Sync(ctx, servers.Servers(), true)
		report(tools.Publish(ctx))
	}
	servers.OnReload(cycle)
	cycle(ctx)
	go servers.Watch(ctx)
	in.conns, in.servers = conns, servers
}

var (
	connectionsRel = filepath.Join(apply.ConnectionsDir, apply.ConnectionsFile)
	serversRel     = filepath.Join(apply.MCPServersDir, apply.MCPServersFile)
)

// eventually waits until ok, which runs with the lock held, and fails with the state otherwise.
func (in *install) eventually(t *testing.T, step string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		in.mu.Lock()
		done := ok()
		state := []any{step, slices.Sorted(maps.Keys(in.granted)), in.published}
		in.mu.Unlock()
		if done {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: grants hold %v, last registrations %+v", state...)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// grants fails unless the grants come to hold exactly the scopes.
func (in *install) grants(t *testing.T, step string, want ...string) {
	t.Helper()
	slices.Sort(want)
	in.eventually(t, step, func() bool { return slices.Equal(slices.Sorted(maps.Keys(in.granted)), want) })
}

// publishes waits until a gateway published the scope.
func (in *install) publishes(t *testing.T, step, service, scope string) {
	t.Helper()
	in.eventually(t, step, func() bool { return slices.Contains(in.published[service].scopes, scope) })
}

// removals deletes the console's items and then the declared connection. Each takes its scopes out of the grants.
func (in *install) removals(t *testing.T) {
	t.Helper()
	in.setConsole("v2")
	in.grants(t, "after the items were deleted in the console", declaredScope)
	if err := os.Remove(filepath.Join(in.dir, "stripe.yaml")); err != nil {
		t.Fatal(err)
	}
	in.apply(t, in.dir)
	in.grants(t, "after the connection left the files")
}

// `make up` with a new registry volume beside the database of an earlier install:
// the services and config-sync start, then `keelgate apply` runs, then config-sync
// adds what was made in the console.
func TestNewRegistryVolume_KeepsTheGrantsOfTheConsole(t *testing.T) {
	in := newInstall(t)
	in.startGateways(t)
	in.startSync(t)
	// Until the gateways have read what `keelgate apply` wrote.
	in.setAgentsAway(true)
	in.apply(t, in.dir)
	in.publishes(t, "after keelgate apply", egressgw.ServiceName, declaredScope)
	in.setAgentsAway(false)
	in.publishes(t, "after config-sync", egressgw.ServiceName, consoleScope)
	in.publishes(t, "after config-sync", toolgateway.ServiceName, consoleMCPScope)

	in.grants(t, "with both in the files", declaredScope, consoleScope, consoleMCPScope)
	in.removals(t)
}

// With nothing made in the console, config-sync leaves the lists as they are. The
// gateways still learn that they are complete.
func TestNewRegistryVolume_PrunesWithNothingInTheConsole(t *testing.T) {
	in := newInstall(t)
	in.setConsole("v1")
	in.startGateways(t)
	in.apply(t, in.dir)
	in.publishes(t, "after keelgate apply", egressgw.ServiceName, declaredScope)

	in.startSync(t)

	in.grants(t, "after config-sync", declaredScope)
}

// An install from before the lists said whose entries they hold. Its update
// restarts the gateways and config-sync. Nobody runs `keelgate apply`.
func TestUpdatedInstall_KeepsTheGrantsAndStillPrunes(t *testing.T) {
	in := newInstall(t)
	in.apply(t, in.dir)
	stop := in.startSync(t)
	for _, rel := range []string{connectionsRel, serversRel} {
		in.eventually(t, "before the update", func() bool {
			data, _ := os.ReadFile(filepath.Join(in.out, rel))
			return bytes.Contains(data, []byte(declarative.OriginConsole))
		})
	}
	stop()
	for _, sub := range []string{apply.ConnectionsDir, apply.MCPServersDir} {
		marks, err := filepath.Glob(filepath.Join(in.out, sub, "*.writers"))
		if err != nil {
			t.Fatal(err)
		}
		for _, mark := range marks {
			if err := os.Remove(mark); err != nil {
				t.Fatal(err)
			}
		}
	}

	in.startGateways(t)
	in.publishes(t, "the gateways alone", egressgw.ServiceName, consoleScope)
	in.publishes(t, "the gateways alone", toolgateway.ServiceName, consoleMCPScope)
	in.startSync(t)

	in.grants(t, "after the update", declaredScope, consoleScope, consoleMCPScope)
	in.removals(t)
}
