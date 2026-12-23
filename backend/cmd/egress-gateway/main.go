// The egress-gateway binary is the enforcement proxy of a host: the only way
// out of a tenant network (docs/adr/2026-12-15-docker-runtime.md, Decision 2).
// It attributes each request to a runtime instance by its source address,
// injects the instance's platform token, evaluates the tenant's policy in-process and
// forwards to a platform service, or terminates TLS for an external host,
// evaluates policy on the call, mints just-in-time credentials and forwards to
// the real upstream. See docs/adr/2026-06-06-jit-credential-brokering-egress-gateway.md.
//
// Topology: one listener per platform service, the CONNECT port and the admin port.
//
//	agent → http://inference-gateway:8081 (a network alias of the proxy on the tenant network)
//	  platform listener, one port per route
//	    attribute source address → runtime instance (registry)
//	    inject the instance's platform token, evaluate the tenant policy, forward on the control network
//
//	tool (HTTPS_PROXY)
//	  CONNECT host:443 →  egress-gateway :8085 (CONNECT port)
//	                        HostConnectHandler (attribute, token, egress posture)
//	                        ConnectHandler (CONNECT only; other verbs rejected)
//	                          terminate TLS via per-tenant CA leaf
//	                          ProxyHandler → Broker.Authorize
//	                            policy.Check connection:<name>:<action>
//	                            adapter.Resolve (mint)
//	                          inject minted credential, forward upstream
//
//	frontend BFF
//	  GET /api/v1/connections → egress-gateway :8086 (admin HTTP port)
//	                              platform API server (health + read-only
//	                              connections catalog). Plain HTTP, control
//	                              network only.
//
//	tool-gateway, keelgate-triggers
//	  POST /api/v1/internal/connections/{name}/token → egress-gateway :8086
//	                              mints a token from an integration's
//	                              connection. No other caller may call it.
//
// Connections are declared resources: `keelgate apply` writes them to the
// connections file the gateway parses into its in-memory registry (hot-reloaded
// on change). There is no Postgres dependency and no admin connections API.
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/otel/sdk/resource"

	egc "github.com/evoelsewhere/keelgate/backend/cmd/egress-gateway/config"
	platformapi "github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	platformmetrics "github.com/evoelsewhere/keelgate/backend/internal/platform/metrics"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	platformtoken "github.com/evoelsewhere/keelgate/backend/internal/platform/token"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/credentials/adapters/apikey"
	"github.com/evoelsewhere/keelgate/backend/internal/credentials/adapters/githubapp"
	"github.com/evoelsewhere/keelgate/backend/internal/credentials/adapters/k8sbearer"
	"github.com/evoelsewhere/keelgate/backend/internal/credentials/adapters/passthrough"
	"github.com/evoelsewhere/keelgate/backend/internal/credentials/adapters/slackbot"
	"github.com/evoelsewhere/keelgate/backend/internal/credentials/resolvers/secretfile"
	"github.com/evoelsewhere/keelgate/backend/internal/egressgw"
	"github.com/evoelsewhere/keelgate/backend/internal/egressgw/cabundle"
	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
)

func main() {
	if err := realMain(); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
}

// listen serves srv until it is shut down.
func listen(ctx context.Context, logger logging.Logger, name string, srv *http.Server) {
	logger.Info(ctx, "Starting "+name+" server", logging.Field{Key: "addr", Value: srv.Addr})
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error(ctx, name+" server error", logging.Field{Key: "error", Value: err.Error()})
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

	logger.Info(ctx, "Egress gateway starting", logging.Field{Key: "version", Value: egc.Current.App.Version})

	metrics, err := platformmetrics.Setup(ctx, egc.Current.Metrics, res, egc.Current.Observability.ServiceName, logger)
	if err != nil {
		return fmt.Errorf("setup metrics: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), egc.Current.Metrics.ShutdownTimeout())
		defer cancel()
		metrics.Shutdown(shutdownCtx, logger)
	}()

	// ── Policy evaluator ─────────────────────────────────────────────────────
	// The bundle download presents this gateway's component token.
	bundleToken := identityclient.NewClient(egc.Current.Identity.InternalURL, logger).SelfTokenSource()
	eval := policy.NewEvaluatorWithToken(egc.Current.Policy.BundleEndpoint, egc.Current.BundlePollInterval(), bundleToken, logger)
	eval.Start(ctx)

	// ── Connection registry ──────────────────────────────────────────────────
	// Read from the connections.json `keelgate apply` writes and hot-reloaded on
	// change.
	connRegistry, err := credentials.LoadConnectionRegistry(ctx, egc.Current.Secrets.ConnectionRegistryPath, logger)
	if err != nil {
		return fmt.Errorf("init connection registry: %w", err)
	}

	// ── Adapter registry ─────────────────────────────────────────────────────
	// Every supported credential mechanism is registered here. A connection
	// naming an unregistered adapter is rejected at request time with
	// credentials.ErrUnsupportedAdapter, never a panic.
	box, err := secretsBox()
	if err != nil {
		return err
	}
	secretResolver, err := secretfile.New(ctx, egc.Current.Secrets.ConnectionSecretRoot, logger, secretfile.WithBox(box))
	if err != nil {
		return fmt.Errorf("init secret resolver: %w", err)
	}
	registry := newAdapterRegistry(secretResolver, logger)

	// ── Per-tenant CA bundle ─────────────────────────────────────────────────
	caBundle, err := cabundle.LoadEager(ctx, egc.Current.Secrets.TenantCARoot, logger)
	if err != nil {
		return fmt.Errorf("init tenant CA bundle: %w", err)
	}

	// ── Broker + handlers ────────────────────────────────────────────────────
	// The passthrough adapter is passed to the broker rather than registered,
	// so a declared Connection cannot name it. It serves hosts with no connection,
	// which the egress whitelist alone authorizes.
	broker := egressgw.NewBroker(eval, connRegistry, registry, passthrough.New(), logger)
	forward, err := upstreamTransport()
	if err != nil {
		return fmt.Errorf("build upstream transport: %w", err)
	}
	// The product name reaches the denial messages agents read.
	b, err := brand.Load(logger)
	if err != nil {
		return fmt.Errorf("load brand: %w", err)
	}
	identity := identityclient.NewClient(egc.Current.Identity.InternalURL, logger)
	selfToken := identity.SelfTokenSource()
	agents := agentsclient.NewClient(egc.Current.Agents.InternalURL, logger).WithTokenSource(selfToken)
	objectReporter := egressgw.NewObjectReporter(agents, selfToken, logger)
	proxyHandler := egressgw.NewProxyHandler(broker, forward, b, objectReporter, logger)
	proxyHandler.Transports().AllowPrivateConsoleTargets(os.Getenv(allowPrivateEndpointsEnv) == "true")
	connectHandler := egressgw.NewConnectHandler(caBundle, proxyHandler, connRegistry, logger)
	connectHandler.WithTraceLinker(egressgw.NewTraceLinker(agents, selfToken, logger))

	verifier := platformtoken.NewVerifierFromConfig(ctx, platformtoken.LoadConfig())

	// The shared revoked-JTI blocklist rejects a revoked delegation before its
	// token expires (docs/adr/2026-07-23-delegated-agent-identity.md).
	redis, err := initRedis(ctx, logger)
	if err != nil {
		return fmt.Errorf("init redis: %w", err)
	}
	defer func() { _ = redis.Close() }()

	// ── Host mode ────────────────────────────────────────────────────────────
	// Redis carries the registry change feed as well as the revoked-JTI blocklist.
	host, err := initHostMode(logger, identity, agents, selfToken, redis.Client())
	if err != nil {
		return fmt.Errorf("init host mode: %w", err)
	}

	// ── Scope publisher ──────────────────────────────────────────────────────
	registerScopes := initScopeRegistration(logger, selfToken, connRegistry, registry)

	// ── Admin/read HTTP server (health + read-only connections) ──────────────
	// Served on its OWN plain-HTTP port (AdminHTTPPort), separate from the
	// CONNECT port, so the frontend BFF can issue a normal HTTP GET and a
	// tunnel never shares a listener with the admin API.
	//
	// The only controller is the read-only connections catalog. Its own
	// Middleware() enforces auth on its routes, and GET /connections/{name}/resources
	// also checks policy before minting; the health endpoint is
	// wired outside the controller mux and stays open.
	connectionsReadController := egressgw.NewConnectionsReadController(connRegistry, registry, eval, verifier, storage.NewJTIBlocklist(redis), logger)
	apiServer := platformapi.NewAPI(ctx, logger)
	// Per-route, not in the global chain below: it must run after RoutePattern
	// has set the route on the request context. See Mux.HandleWithMiddleware.
	apiServer.SetMetricsMiddleware(metrics.Middleware())

	adminHTTP := apiServer.Server(
		ctx,
		egc.Current.Server.AdminHTTPPort,
		egc.Current.Server.BasePath,
		mw.MiddlewareChain(
			mw.TracingMiddleware(),
			mw.LoggingMiddleware(logger),
		),
		connectionsReadController,
		// The mint endpoint. Its own middleware admits only the tool-gateway and keelgate-triggers.
		egressgw.NewMintController(connRegistry, registry, verifier, logger),
	)

	// ── CONNECT listener ─────────────────────────────────────────────────────
	// The CONNECT port serves ONLY CONNECT (agents only ever send CONNECT).
	// CONNECT bypasses the admin server's middleware, because the request body
	// of a CONNECT is a TLS stream that logging and tracing must not touch. The
	// host gate attributes the caller by its source address and injects its
	// platform token; the chain behind it still runs AuthMiddleware, so the
	// broker sees verified claims of that token.
	// The delegation middleware adds the run's verified delegator, which every
	// connection check intersects with, and refuses a revoked delegation.
	// ConnectHandler itself rejects any non-CONNECT verb with an error response.
	connectChain := mw.MiddlewareChain(
		mw.AuthMiddleware(verifier, logger),
		mw.DelegationMiddlewareWithBlocklist(logger, verifier, storage.NewJTIBlocklist(redis)),
	)
	authedConnect := connectChain(connectHandler)

	connectSrv := &http.Server{
		Addr:    fmt.Sprintf(":%d", egc.Current.Server.HTTPPort),
		Handler: egressgw.NewHostConnectHandler(host.gate, authedConnect),
		// CONNECT must support hijacking; net/http's stdlib server does this
		// automatically. ReadHeaderTimeout protects against slowloris on the
		// CONNECT preamble.
		ReadHeaderTimeout: 10 * time.Second,
	}

	// ── Scope vocabulary registration ────────────────────────────────────────
	// Publish the full connection:<name>:<action> vocabulary at startup
	// (ListByTenant("") returns every connection in the registry), republish on
	// every registry reload, and republish on a fixed cadence so the registration
	// does not expire. An unregistered route is denied.
	// The reload hook and the self-heal loop may overlap; that is harmless,
	// because the policy service's registration endpoint is idempotent.
	republish := routescopes.RepublishOnEvent(logger, egressgw.ServiceName, registerScopes)
	connRegistry.OnReload(func(context.Context) {
		// Drop every cached upstream transport so a rotated ca_cert takes
		// effect on the next forward without a gateway restart.
		proxyHandler.Transports().Invalidate()
		republish()
	})
	go connRegistry.Watch(ctx)
	go objectReporter.Run(ctx)
	go caBundle.Watch(ctx)
	go routescopes.KeepRegistered(ctx, logger, egressgw.ServiceName, registerScopes)
	host.start(ctx)

	go listen(ctx, logger, "CONNECT", connectSrv)
	go listen(ctx, logger, "admin HTTP", adminHTTP)
	metrics.Start(ctx, logger)

	<-ctx.Done()
	logger.Info(ctx, "Shutting down egress gateway...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), egc.Current.ShutdownTimeout())
	defer cancel()
	for name, srv := range map[string]*http.Server{"CONNECT": connectSrv, "admin HTTP": adminHTTP} {
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error(ctx, name+" server forced shutdown", logging.Field{Key: "error", Value: err.Error()})
		}
	}
	host.shutdown(shutdownCtx)
	metrics.StopServer(shutdownCtx, logger)

	logger.Info(ctx, "Egress gateway shutdown complete")
	return nil
}

// initScopeRegistration builds the register function that publishes this
// gateway's connection:<name>:<action> vocabulary. It is the one entry point
// for both the startup/self-heal loop and the registry-reload republish, so the
// publisher itself never has to escape this function.
func initScopeRegistration(logger logging.Logger, selfToken routescopes.TokenSource, conns *credentials.ConnectionRegistry, adapters *egressgw.AdapterRegistry) func(context.Context) error {
	client := routescopes.NewClient(egc.Current.Policy.PolicyServiceInternalURL, selfToken, logger)
	pub := egressgw.NewScopePublisher(conns, adapters, client, logger)
	// tenantID "" publishes the vocabulary for every connection in the registry.
	return func(ctx context.Context) error { return pub.Publish(ctx, "") }
}

// upstreamResponseHeaderTimeout bounds how long an upstream may take to return
// response headers. http.DefaultTransport leaves this unset, so a silent
// upstream otherwise holds a forward leg open indefinitely. It is generous
// because git upload-pack on a large repository counts objects before it
// answers; response bodies are not covered, so streaming is unaffected.
const upstreamResponseHeaderTimeout = 3 * time.Minute

// upstreamTransport is the base transport for the forward leg. TransportCache
// clones it per connection that declares a CA and wraps every result in the
// platform tracing transport, so the spans come from there, not here.
func upstreamTransport() (*http.Transport, error) {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("http.DefaultTransport is not an *http.Transport")
	}
	t := base.Clone()
	t.ResponseHeaderTimeout = upstreamResponseHeaderTimeout
	// The forward host comes from a sandbox, so the dial refuses the gateway's
	// own loopback and link-local targets. Timeouts match http.DefaultTransport.
	t.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: egressgw.RefuseLocalTarget}).DialContext
	return t, nil
}

func initObservability(ctx context.Context, logger logging.Logger) (func(), *resource.Resource, error) {
	shutdown, res, err := observability.Setup(ctx, observability.Config{
		ServiceName:     egc.Current.Observability.ServiceName,
		ServiceVersion:  egc.Current.App.Version,
		Environment:     config.Environment(),
		ShutdownTimeout: egc.Current.ShutdownTimeout(),
		Logger:          logger,
	})
	if err != nil {
		return nil, nil, err
	}
	return func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), egc.Current.ShutdownTimeout())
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

// newAdapterRegistry registers every supported credential adapter. Passthrough
// is deliberately absent: AdapterRegistry.Register refuses it.
func newAdapterRegistry(secretResolver credentials.SecretResolver, logger logging.Logger) *egressgw.AdapterRegistry {
	registry := egressgw.NewAdapterRegistry()
	// The default client serves a connection with no api_base_url. An
	// Integration that declares spec.endpoints.api gets a client per base URL,
	// which checks the address it connects to and follows no redirect.
	registry.Register(githubapp.New(
		ghclient.NewClient(ghclient.DefaultBaseURL, logger),
		secretResolver,
		logger,
	).WithAPIForBaseURL(func(baseURL string) githubapp.API {
		return ghclient.NewEndpointClient(baseURL, logger)
	}))
	// Static ServiceAccount bearer token of a customer's cluster, reusing the
	// same secret resolver as githubapp. No minting, no cache.
	registry.Register(k8sbearer.New(secretResolver, logger))
	// Static API key for hosts such as the GitHub Packages npm registry, sent in
	// configurable headers. Serves only the host a Connection declares; other
	// hosts stay passthrough.
	registry.Register(apikey.New(secretResolver, logger))
	// A Slack integration's bot token, for the mint endpoint only.
	registry.Register(slackbot.New(secretResolver))
	return registry
}

// allowPrivateEndpointsEnv lets a connection made in the console reach a
// private address.
const allowPrivateEndpointsEnv = "KEELGATE_ENDPOINTS_ALLOW_PRIVATE"

// secretsBox opens the connection secrets config-sync sealed. It is nil without
// a key, and then only the sealed files fail.
func secretsBox() (*secretbox.Box, error) {
	if os.Getenv(secretbox.EnvKey) == "" {
		return nil, nil
	}
	return secretbox.Load()
}
