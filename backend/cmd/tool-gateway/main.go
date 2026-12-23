// The tool-gateway binary governs MCP tool access. One image runs in two modes,
// as two services of the Compose bundle:
//
//   - publisher: reads the server registry `keelgate apply` writes, introspects
//     each server's tool surface (initialize + tools/list), publishes
//     the discovered tools as mcp:<server>:<tool>:use scopes, and writes the tool
//     catalog.
//   - proxy: the request-path PEP (per-tool authorization) and the Streamable-HTTP
//     proxy to the upstream MCP server.
//
// Run exactly one publisher: DeleteOrphans is destructive (it revokes pruned
// scopes from grants/roles), so two concurrent writers could race. The proxy is
// stateless on the request path.
//
// The rendered config file of each service selects its mode. See
// docs/adr/2026-06-29-mcp-server-registration-and-introspection.md.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"go.opentelemetry.io/otel/sdk/resource"

	tgc "github.com/evoelsewhere/keelgate/backend/cmd/tool-gateway/config"
	platformapi "github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	egressclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/egressgateway"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	platformmetrics "github.com/evoelsewhere/keelgate/backend/internal/platform/metrics"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	platformtoken "github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/toolgateway"
)

func main() {
	if err := realMain(); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
}

func realMain() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger := initLogger()
	shutdownObservability, res, err := initObservability(ctx, logger)
	if err != nil {
		return fmt.Errorf("setup observability: %w", err)
	}
	defer shutdownObservability()

	metrics, err := platformmetrics.Setup(ctx, tgc.Current.Metrics, res, tgc.Current.Observability.ServiceName, logger)
	if err != nil {
		return fmt.Errorf("setup metrics: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), tgc.Current.Metrics.ShutdownTimeout())
		defer cancel()
		metrics.Shutdown(shutdownCtx, logger)
	}()

	// Trusted-host allowlist for the host-derived RFC 9728 protected-resource
	// metadata and 401 challenge (ADR 2026-07-04).
	platformapi.ConfigureTrustedHosts(tgc.Current.PublicHosts)
	proxyMode := tgc.Current.IsProxyMode()
	logger.Info(ctx, "Tool gateway starting",
		logging.Field{Key: "version", Value: tgc.Current.App.Version},
		logging.Field{Key: "mode", Value: map[bool]string{true: "proxy", false: "publisher"}[proxyMode]})

	// ── MCP server registry ──────────────────────────────────────────────────
	// Read from the servers.json `keelgate apply` writes and hot-reloaded on
	// change. Both modes read it.
	registry, err := toolgateway.LoadRegistry(ctx, tgc.Current.Registry.ServersPath, logger, tgc.Current.Registry.PlatformEndpoints...)
	if err != nil {
		return fmt.Errorf("init MCP server registry: %w", err)
	}

	// ── Storage (catalog) ────────────────────────────────────────────────────
	db, err := initStorage(ctx, logger)
	if err != nil {
		return fmt.Errorf("init storage: %w", err)
	}
	defer db.Close()
	catalogRepo := toolgateway.NewPostgresCatalog(db.Pool())

	verifier := platformtoken.NewVerifierFromConfig(ctx, platformtoken.LoadConfig())
	// Both modes build upstream requests from the same credential lookup.
	// The gateway's own platform token: the publisher registers scopes with it,
	// and both modes ask the egress gateway for an integration's token with it.
	selfToken := identityclient.NewClient(tgc.Current.Identity.InternalURL, logger).SelfTokenSource()
	minter := egressclient.NewClient(tgc.Current.EgressGateway.InternalURL, selfToken, logger)
	box, err := secretsBox()
	if err != nil {
		return err
	}
	creds := toolgateway.NewUpstreamCredentials(tgc.Current.Registry.SecretsDir, minter, toolgateway.WithSecretsBox(box))
	console := toolgateway.NewConsoleEndpoints(&httpclient.EndpointGuard{AllowPrivate: os.Getenv(allowPrivateEndpointsEnv) == "true"})
	// The publisher serves no route: the edge and the portal reach the proxy alone.
	var controllers []platformapi.Controller

	if proxyMode {
		// ── Request-path PEP + proxy ─────────────────────────────────────────
		eval := policy.NewEvaluatorWithToken(tgc.Current.Policy.BundleEndpoint, tgc.Current.BundlePollInterval(), selfToken, logger)
		eval.Start(ctx)
		// The shared revoked-JTI blocklist rejects a revoked delegation before
		// its token expires (docs/adr/2026-07-23-delegated-agent-identity.md).
		redis, err := initRedis(ctx, logger)
		if err != nil {
			return fmt.Errorf("init redis: %w", err)
		}
		defer func() { _ = redis.Close() }()
		blocklist := storage.NewJTIBlocklist(redis)
		proxy := toolgateway.NewProxy(creds, tgc.Current.App.Version, logger).WithConsoleEndpoints(console)
		// MCP OAuth (RFC 9728): the MCP route challenges unauthenticated clients
		// toward the protected-resource metadata, which the metadata controller
		// serves and which points at the identity authorization server. All URLs
		// are derived from the request host — only the base path is configured.
		basePath := tgc.Current.Server.BasePath
		controllers = append(controllers,
			toolgateway.NewCatalogController(catalogRepo, registry, verifier, blocklist, logger),
			toolgateway.NewMCPController(verifier, eval, catalogRepo, registry, proxy, blocklist, basePath, logger),
			toolgateway.NewOAuthMetadataController(basePath, logger),
			toolgateway.NewServerTestController(toolgateway.ServerTestConfig{
				Registry: registry, Credentials: creds, Console: console, Version: tgc.Current.App.Version,
				Verifier: verifier, Revoked: blocklist, Evaluator: eval, BasePath: basePath,
			}, logger),
		)
		go registry.Watch(ctx) // keep the registry fresh for server resolution
	} else {
		// ── Publisher: introspection + scope publishing + catalog write ──────
		introspector := toolgateway.NewIntrospector(creds, tgc.Current.App.Version, logger).WithConsoleEndpoints(console)
		scopeClient := routescopes.NewClient(tgc.Current.Policy.PolicyServiceInternalURL, selfToken, logger)
		publisher := toolgateway.NewPublisher(registry, introspector, scopeClient, logger)

		// Re-introspect servers, publish scopes (prune-guarded), rebuild the
		// catalog. Serialized so the reload hook and timer never race.
		//
		// force=true (registry reload, and the initial boot cycle) introspects
		// every server unconditionally; force=false (a periodic timer tick)
		// introspects only servers due per their own ReintrospectIntervalSeconds
		// (0 = reload-only, honored by Introspector.Sync).
		var cycleMu sync.Mutex
		publishAndRebuild := func(ctx context.Context) {
			if pubErr := publisher.Publish(ctx); pubErr != nil {
				logger.Error(ctx, "MCP scope publish failed", logging.Field{Key: "error", Value: pubErr.Error()})
			}
			if replaceErr := toolgateway.RebuildCatalog(ctx, catalogRepo, registry, introspector); replaceErr != nil {
				logger.Error(ctx, "MCP catalog rebuild failed", logging.Field{Key: "error", Value: replaceErr.Error()})
			}
		}
		cycle := func(ctx context.Context, force bool) {
			cycleMu.Lock()
			defer cycleMu.Unlock()
			introspector.Sync(ctx, registry.Servers(), force)
			publishAndRebuild(ctx)
		}
		// A retry publishes only when a server answers again, never after a failed attempt.
		retry := func(ctx context.Context) {
			cycleMu.Lock()
			defer cycleMu.Unlock()
			servers := registry.Servers()
			before := introspector.Failing(servers)
			introspector.Sync(ctx, servers, false)
			if introspector.Failing(servers) < before {
				publishAndRebuild(ctx)
			}
		}
		failing := func() bool { return introspector.Failing(registry.Servers()) > 0 }
		reloaded := make(chan struct{}, 1)
		registry.OnReload(func(ctx context.Context) {
			cycle(ctx, true)
			select {
			case reloaded <- struct{}{}:
			default:
			}
		})
		go registry.Watch(ctx)
		// Discovery can take longer than a route lease. Renew independently of cycleMu.
		go routescopes.KeepRegistered(ctx, logger, toolgateway.ServiceName, publisher.Renew)
		go runIntrospectionLoop(ctx, cycle, retry, failing, reloaded, tgc.Current.ReintrospectInterval(), logger)
	}

	// ── HTTP server (health + catalog [+ MCP proxy in proxy mode]) ───────────
	apiServer := platformapi.NewAPI(ctx, logger)
	// Per-route, not in the global chain below: it must run after RoutePattern
	// has set the route on the request context. See Mux.HandleWithMiddleware.
	apiServer.SetMetricsMiddleware(metrics.Middleware())
	srv := apiServer.Server(
		ctx,
		tgc.Current.Server.HTTPPort,
		tgc.Current.Server.BasePath,
		mw.MiddlewareChain(
			mw.TracingMiddleware(),
			mw.LoggingMiddleware(logger),
			// Rewrites /run/{run_id}/v1/mcp/… → /v1/mcp/… with the run identity
			// in context — the same mechanism the inference gateway mounts, so
			// per-run MCP configs carry run identity for delegation binding.
			// See docs/adr/2026-07-23-delegated-agent-identity.md, Decision 4.
			mw.NewMiddleware(mw.StripRunPrefix),
		),
		controllers...,
	)
	go func() {
		logger.Info(ctx, "Starting tool-gateway HTTP server", logging.Field{Key: "addr", Value: srv.Addr})
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error(ctx, "tool-gateway HTTP server error", logging.Field{Key: "error", Value: err.Error()})
		}
	}()
	metrics.Start(ctx, logger)

	<-ctx.Done()
	logger.Info(ctx, "Shutting down tool gateway...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), tgc.Current.ShutdownTimeout())
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error(ctx, "tool-gateway HTTP server forced shutdown", logging.Field{Key: "error", Value: err.Error()})
	}
	metrics.StopServer(shutdownCtx, logger)

	logger.Info(ctx, "Tool gateway shutdown complete")
	return nil
}

// allowPrivateEndpointsEnv lets an address typed into the console use http and
// private addresses.
const allowPrivateEndpointsEnv = "KEELGATE_ENDPOINTS_ALLOW_PRIVATE"

// secretsBox opens the credentials config-sync sealed. It is nil without a key,
// and then only the sealed files fail.
func secretsBox() (*secretbox.Box, error) {
	if os.Getenv(secretbox.EnvKey) == "" {
		return nil, nil
	}
	return secretbox.Load()
}

// runIntrospectionLoop runs the introspection cycle once (forced) at startup
// and then on a timer (unforced — each server's own reintrospect interval
// applies) until ctx is canceled. Between ticks, retry runs on a backoff while
// any server has never been reached or failed last time. A reload re-checks that.
func runIntrospectionLoop(
	ctx context.Context,
	cycle func(context.Context, bool),
	retry func(context.Context),
	failing func() bool,
	reloaded <-chan struct{},
	interval time.Duration,
	logger logging.Logger,
) {
	cycle(ctx, true)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	failures := 0
	for {
		var retryC <-chan time.Time
		if failing() {
			failures++
			retryC = time.After(retryDelay(failures))
		} else {
			failures = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-reloaded:
		case <-ticker.C:
			logger.Debug(ctx, "periodic re-introspection tick")
			cycle(ctx, false)
		case <-retryC:
			retry(ctx)
		}
	}
}

// retryDelay is 2s doubling per attempt, capped at a minute.
func retryDelay(attempt int) time.Duration {
	return min(time.Minute, 2*time.Second<<min(attempt-1, 5))
}

func initRedis(ctx context.Context, logger logging.Logger) (*storage.RedisClient, error) {
	cfg, err := storage.LoadRedisConfig()
	if err != nil {
		return nil, err
	}
	rc, err := storage.NewRedis(ctx, cfg, logger)
	if err != nil {
		return nil, err
	}
	logger.Info(ctx, "Redis initialized successfully")
	return rc, nil
}

func initStorage(ctx context.Context, logger logging.Logger) (*storage.DB, error) {
	cfg, err := storage.LoadPostgresConfig()
	if err != nil {
		return nil, err
	}
	db, err := storage.New(ctx, cfg, logger)
	if err != nil {
		return nil, err
	}
	logger.Info(ctx, "Database initialized successfully")
	return db, nil
}

func initObservability(ctx context.Context, logger logging.Logger) (func(), *resource.Resource, error) {
	shutdown, res, err := observability.Setup(ctx, observability.Config{
		ServiceName:     tgc.Current.Observability.ServiceName,
		ServiceVersion:  tgc.Current.App.Version,
		Environment:     config.Environment(),
		ShutdownTimeout: tgc.Current.ShutdownTimeout(),
		Logger:          logger,
	})
	if err != nil {
		return nil, nil, err
	}
	return func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), tgc.Current.ShutdownTimeout())
		defer cancel()
		if err := shutdown(shutdownCtx); err != nil {
			fmt.Fprintf(os.Stderr, "Error shutting down observability: %v\n", err)
		}
	}, res, nil
}

func initLogger() logging.Logger {
	if observability.DefaultConfig.LogFormat == "console" {
		return logging.NewDevelopmentLogger()
	}
	return logging.NewLogger()
}
