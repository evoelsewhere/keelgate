package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"go.opentelemetry.io/otel/sdk/resource"

	sc "github.com/evoelsewhere/keelgate/backend/cmd/skills-service/config"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/egressgateway"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	platformmetrics "github.com/evoelsewhere/keelgate/backend/internal/platform/metrics"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/skills"
)

func main() {
	ctx := context.Background()
	logger := initLogger()

	shutdownObservability, res, err := initObservability(ctx, logger)
	if err != nil {
		logger.Error(ctx, "failed to setup observability", logging.Field{Key: "error", Value: err.Error()})
		os.Exit(1)
	}

	logger.Info(ctx, "skills-service starting", logging.Field{Key: "version", Value: sc.Current.App.Version})
	if err = sc.Current.Validate(); err != nil {
		logger.Error(ctx, "invalid config", logging.Field{Key: "error", Value: err.Error()})
		shutdownObservability()
		os.Exit(1)
	}

	metrics, err := platformmetrics.Setup(ctx, sc.Current.Metrics, res, sc.Current.Observability.ServiceName, logger)
	if err != nil {
		logger.Error(ctx, "failed to setup metrics", logging.Field{Key: "error", Value: err.Error()})
		shutdownObservability()
		os.Exit(1)
	}

	db, redis, err := initStorage(ctx, logger)
	if err != nil {
		logger.Error(ctx, "failed to initialize storage", logging.Field{Key: "error", Value: err.Error()})
		shutdownObservability()
		os.Exit(1)
	}

	gh := ghclient.NewClient(sc.Current.GitHub.APIBaseURL, logger)
	registry, err := skills.NewRegistry(ctx, sc.Current.Marketplace.SourcesPath, sc.Current.Marketplace.KeysDir, gh, logger)
	if err != nil {
		logger.Error(ctx, "failed to initialize marketplace registry", logging.Field{Key: "error", Value: err.Error()})
		_ = redis.Close()
		db.Close()
		shutdownObservability()
		os.Exit(1)
	}

	// backgroundCtx ends after the HTTP server stops. The policy bundle poll
	// stops with it.
	backgroundCtx, stopBackground := context.WithCancel(ctx)

	pool := storage.NewPool(db.Pool())
	identity := identityclient.NewClient(sc.Current.Identity.InternalURL, logger)
	if err = registry.UseConsole(ctx, skills.ConsoleSources{
		Store:            skills.NewMarketplacePostgres(pool),
		IntegrationsPath: sc.Current.Registry.IntegrationsPath,
		GitHubAPI:        sc.Current.GitHub.APIBaseURL,
		Minter:           egressgateway.NewClient(sc.Current.EgressGateway.InternalURL, identity.SelfTokenSource(), logger),
	}); err != nil {
		logger.Error(ctx, "failed to initialize console marketplaces", logging.Field{Key: "error", Value: err.Error()})
		stopBackground()
		_ = redis.Close()
		db.Close()
		shutdownObservability()
		os.Exit(1)
	}

	go registry.Watch(backgroundCtx)
	go registry.RunConsole(backgroundCtx)

	server, register := initServer(backgroundCtx, logger, pool, redis, registry, gh, metrics)

	exitCode := run(ctx, logger, server, register, metrics)
	stopBackground()

	metricsCtx, cancelMetrics := context.WithTimeout(context.Background(), sc.Current.Metrics.ShutdownTimeout())
	metrics.Shutdown(metricsCtx, logger)
	cancelMetrics()

	if err := redis.Close(); err != nil {
		logger.Error(ctx, "failed to close redis", logging.Field{Key: "error", Value: err.Error()})
	}
	db.Close()
	shutdownObservability()
	os.Exit(exitCode)
}

func initObservability(ctx context.Context, logger logging.Logger) (func(), *resource.Resource, error) {
	shutdown, res, err := observability.Setup(ctx, observability.Config{
		ServiceName:     sc.Current.Observability.ServiceName,
		ServiceVersion:  sc.Current.App.Version,
		Environment:     config.Environment(),
		ShutdownTimeout: sc.Current.ShutdownTimeout(),
		Logger:          logger,
	})
	if err != nil {
		return nil, nil, err
	}

	return func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), sc.Current.ShutdownTimeout())
		defer cancel()
		if err := shutdown(shutdownCtx); err != nil {
			logger.Error(
				shutdownCtx,
				"error shutting down observability",
				logging.Field{Key: "error", Value: err.Error()},
			)
		}
	}, res, nil
}

func initLogger() logging.Logger {
	if observability.DefaultConfig.LogFormat == "console" {
		return logging.NewDevelopmentLogger()
	}
	return logging.NewLogger()
}

// initStorage opens the Postgres pool that holds skill bundles and the Redis
// client that caches Marketplaces.
func initStorage(ctx context.Context, logger logging.Logger) (*storage.DB, *storage.RedisClient, error) {
	cfg, err := storage.LoadStorageConfig()
	if err != nil {
		return nil, nil, err
	}

	db, err := storage.New(ctx, &cfg.Postgres, logger)
	if err != nil {
		return nil, nil, err
	}

	redis, err := storage.NewRedis(ctx, &cfg.Redis, logger)
	if err != nil {
		db.Close()
		return nil, nil, err
	}

	logger.Info(ctx, "storage initialized successfully")
	return db, redis, nil
}

func initControllers(ctx context.Context, logger logging.Logger, pool *storage.Pool, redis *storage.RedisClient, registry *skills.Registry, gh *ghclient.Client) []api.Controller {
	limits := sc.Current.Marketplace.Limits
	crawler := skills.NewCrawler(gh, skills.Limits{
		SkillsPerMarketplace:       limits.SkillsPerMarketplace,
		FilesPerSkill:              limits.FilesPerSkill,
		BytesPerFile:               limits.BytesPerFile,
		SkillMdBytesPerMarketplace: limits.SkillMdBytesPerMarketplace,
		ArchiveBytes:               limits.ArchiveBytes,
		FallbackReads:              limits.FallbackReads,
	}, logger)
	cache := skills.NewCache(redis, sc.Current.FailureTTL())

	pol := policy.NewEvaluatorWithToken(
		sc.Current.Policy.BundleEndpoint,
		sc.Current.Policy.BundlePollInterval(),
		identityclient.NewClient(sc.Current.Identity.InternalURL, logger).SelfTokenSource(),
		logger,
	)
	pol.Start(ctx)

	verifier := token.NewVerifierFromConfig(ctx, token.LoadConfig())
	bundles := skills.NewBundlePostgres(pool)
	svc := skills.NewService(registry, cache, crawler, sc.Current.CheckInterval(), limits.BytesPerTenant, logger)
	// The check loop keeps every Marketplace current and reads them all again
	// when Redis loses a tenant's keys, first start included.
	go svc.Run(ctx)

	// Shared revoked-JTI blocklist: rejects logged-out platform tokens and
	// revoked delegation tokens before natural expiry.
	jtiBlocklist := storage.NewJTIBlocklist(redis)

	// `keelgate apply` declares SkillBundle resources (docs/adr/2026-10-24-declarative-resources.md).
	declared := declarative.NewController(verifier, logger, map[string]declarative.Applier{
		declarative.KindSkillBundles: skills.NewBundleApplier(bundles, registry),
	}).WithEvents(pool)

	bundleSvc := skills.NewBundleService(bundles, registry, svc, skills.RunLimits{
		SkillBytes:  sc.Current.Skills.RunSkillBytes,
		Resolutions: sc.Current.Skills.RunResolutions,
	}, logger)
	marketplaces := skills.NewMarketplaceWriter(skills.NewMarketplacePostgres(pool), registry, crawler, bundles,
		declarative.NewRegistry(sc.Current.Registry.TenantsPath), skills.NewPolicyAccess(pol))
	return []api.Controller{
		skills.NewController(logger, svc, verifier, pol, jtiBlocklist),
		skills.NewMarketplaceController(logger, marketplaces, verifier, pol, jtiBlocklist),
		skills.NewBundleController(logger, bundleSvc, verifier, pol, jtiBlocklist),
		skills.NewInternalController(bundles, bundleSvc, verifier, logger),
		skills.NewBlobController(bundleSvc, verifier, pol, jtiBlocklist, logger),
		declared,
	}
}

// initScopeRegistration returns a function that registers the skills
// route and scope vocabulary with the policy service. The caller passes it to
// routescopes.KeepRegistered, which owns the initial registration and the
// periodic self-heal loop.
func initScopeRegistration(logger logging.Logger) func(context.Context) error {
	identityClient := identityclient.NewClient(sc.Current.Identity.InternalURL, logger)
	selfToken := identityClient.SelfTokenSource()

	client := routescopes.NewClient(
		sc.Current.Policy.PolicyServiceURL,
		selfToken,
		logger,
	)

	return func(registerCtx context.Context) error {
		// Empty-scope routes are published too: the policy service registers
		// them as authenticated-only.
		if err := client.Register(
			registerCtx,
			"skills-service",
			skills.Routes(),
			skills.Scopes(),
		); err != nil {
			return fmt.Errorf("register routes: %w", err)
		}

		return nil
	}
}

func initServer(
	ctx context.Context,
	logger logging.Logger,
	pool *storage.Pool,
	redis *storage.RedisClient,
	registry *skills.Registry,
	gh *ghclient.Client,
	metrics *platformmetrics.Bootstrap,
) (*http.Server, func(context.Context) error) {
	apiServer := api.NewAPI(ctx, logger)
	// Per route, after RoutePattern has set the route on the request context.
	apiServer.SetMetricsMiddleware(metrics.Middleware())
	controllers := initControllers(ctx, logger, pool, redis, registry, gh)

	var register func(context.Context) error

	if sc.Current.Policy.RegisterRoutes {
		register = initScopeRegistration(logger)
	}

	server := apiServer.Server(
		ctx,
		sc.Current.Server.Port,
		"/",
		mw.MiddlewareChain(
			mw.TracingMiddleware(),
			mw.LoggingMiddleware(logger),
			// Session-manager fetches a run's skill files under /run/{run_id}, so
			// the enforcement proxy attaches the run's delegation for the bundle check.
			mw.NewMiddleware(mw.StripRunPrefix),
		),
		controllers...,
	)

	return server, register
}

func run(
	ctx context.Context,
	logger logging.Logger,
	server *http.Server,
	register func(context.Context) error,
	metrics *platformmetrics.Bootstrap,
) int {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	serverErr := make(chan error, 1)

	go func() {
		logger.Info(
			ctx,
			"starting HTTP server",
			logging.Field{Key: "addr", Value: server.Addr},
		)

		if err := server.ListenAndServe(); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
			return
		}

		serverErr <- nil
	}()

	metrics.Start(ctx, logger)

	if register != nil {
		// Register now and keep the vocabulary registered.
		go routescopes.KeepRegistered(ctx, logger, "skills-service", register)
	}

	select {
	case err := <-serverErr:
		if err != nil {
			logger.Error(
				ctx,
				"failed to start server",
				logging.Field{Key: "error", Value: err.Error()},
			)
			return 1
		}
	case <-quit:
		logger.Info(ctx, "shutting down skills-service...")
	}

	shutdownCtx, cancel := context.WithTimeout(ctx, sc.Current.ShutdownTimeout())
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error(
			ctx,
			"server forced to shutdown",
			logging.Field{Key: "error", Value: err.Error()},
		)
	}
	metrics.StopServer(shutdownCtx, logger)

	logger.Info(ctx, "skills-service shutdown complete")
	return 0
}
