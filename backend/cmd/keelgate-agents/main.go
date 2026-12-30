package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"go.opentelemetry.io/otel/sdk/resource"

	agentsConfig "github.com/evoelsewhere/keelgate/backend/cmd/keelgate-agents/config"
	"github.com/evoelsewhere/keelgate/backend/internal/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	atlassianclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/atlassian"
	declaredclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/declared"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/egressgateway"
	eventsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/events"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	gitlabclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/gitlab"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	inferenceclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	planeclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/plane"
	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	servicenowclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/servicenow"
	smclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	slackclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/slack"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	atlassianint "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/atlassian"
	gitlabint "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/gitlab"
	planeint "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/plane"
	servicenowint "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/servicenow"
	slackint "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/slack"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	platformmetrics "github.com/evoelsewhere/keelgate/backend/internal/platform/metrics"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

func main() {
	// landlock-probe is the preflight's check that a container can create a Landlock ruleset: it exits zero when it can.
	if len(os.Args) > 1 && os.Args[1] == "landlock-probe" {
		os.Exit(landlockProbe(os.Stdout))
	}

	if err := realMain(); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
}

func realMain() error {
	if err := agentsConfig.Validate(agentsConfig.Current); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	if err := agentsConfig.ValidateConsole(agentsConfig.Current); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	// The key seals the credentials of the integrations connected in the console; there is no fallback.
	box, err := secretbox.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger := initLogger()
	shutdownObs, res, err := initObservability(ctx, logger)
	if err != nil {
		return fmt.Errorf("setup observability: %w", err)
	}
	defer shutdownObs()

	logger.Info(ctx, "keelgate-agents starting",
		logging.Field{Key: "version", Value: agentsConfig.Current.App.Version},
	)

	metrics, err := platformmetrics.Setup(ctx, agentsConfig.Current.Metrics, res, agentsConfig.Current.Observability.ServiceName, logger)
	if err != nil {
		return fmt.Errorf("setup metrics: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), agentsConfig.Current.Metrics.ShutdownTimeout())
		defer cancel()
		metrics.Shutdown(shutdownCtx, logger)
	}()

	db, redis, err := initStorage(ctx, logger)
	if err != nil {
		return fmt.Errorf("initialize storage: %w", err)
	}
	defer db.Close()
	defer func() { _ = redis.Close() }()

	eval := initPolicyEvaluator(ctx, logger)

	// The identity client authenticates keelgate-agents' own service-to-service
	// calls: it exchanges the component credential for the platform token used as
	// the bearer for the policy client, the session-manager API, delegation
	// revocation and route registration. One cached token source serves them
	// all, so the exchange stays off the hot path.
	// Required, not optional. Without it keelgate-agents has no bearer for the
	// policy client, no bearer for the session-manager API, and no delegation
	// broker, so the process would come up having silently dropped three
	// security controls. Local development runs the Compose bundle with a real
	// identity service, so an empty value is a broken install, not a mode.
	if agentsConfig.Current.Platform.IdentityServiceURL == "" {
		return fmt.Errorf("platform.identityServiceURL is required")
	}
	idClient := identityclient.NewClient(agentsConfig.Current.Platform.IdentityServiceURL, logger)
	selfToken := idClient.SelfTokenSource()

	// The product name goes into the brief and default environment, and to session instances as an env var.
	b, err := brand.Load(logger)
	if err != nil {
		return fmt.Errorf("load brand: %w", err)
	}

	server, repo, atSvc, runSvc, draftSvc, scaler, rt, err := initServer(ctx, logger, db, storage.NewJTIBlocklist(redis), runtimeSignal(redis), eval, idClient, selfToken, metrics, b, box)
	if err != nil {
		return fmt.Errorf("initialize server: %w", err)
	}

	go runSvc.StartReaper(ctx)
	go atSvc.ApplyAll(ctx, repo)
	go atSvc.StartGrantSync(ctx, repo)
	runSvc.StartScheduler(ctx)
	go scaler.Start(ctx)
	go draftSvc.StartReaper(ctx)
	go agents.NewRunRecordSweeper(repo, agentsConfig.Current.RunRecords.KeptDays, logger).Start(ctx)
	run(ctx, logger, server, runSvc, rt, metrics)
	return nil
}

// initPolicyEvaluator constructs an in-process OPA evaluator and starts the
// background bundle poll. The evaluator is consulted by the agents authz layer
// on every public request — zero network hops on the eval hot path.
func initPolicyEvaluator(ctx context.Context, logger logging.Logger) policy.Evaluator {
	cfg := agentsConfig.Current
	bundleToken := identityclient.NewClient(cfg.Platform.IdentityServiceURL, logger).SelfTokenSource()
	eval := policy.NewEvaluatorWithToken(cfg.Policy.BundleEndpoint, cfg.Policy.BundlePollInterval(), bundleToken, logger)
	eval.Start(ctx)
	return eval
}

func initObservability(ctx context.Context, logger logging.Logger) (func(), *resource.Resource, error) {
	shutdown, res, err := observability.Setup(ctx, observability.Config{
		ServiceName:     agentsConfig.Current.Observability.ServiceName,
		ServiceVersion:  agentsConfig.Current.App.Version,
		Environment:     config.Environment(),
		ShutdownTimeout: agentsConfig.Current.ShutdownTimeout(),
		Logger:          logger,
	})
	if err != nil {
		return nil, nil, err
	}
	return func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), agentsConfig.Current.ShutdownTimeout())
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

// initStorage opens the Postgres pool and the Redis client. Redis holds the
// shared revoked-JTI blocklist that refuses a revoked delegation before it expires.
func initStorage(ctx context.Context, logger logging.Logger) (*storage.DB, *storage.RedisClient, error) {
	cfg, err := storage.LoadStorageConfig()
	if err != nil {
		return nil, nil, err
	}
	db, err := storage.New(ctx, &cfg.Postgres, logger)
	if err != nil {
		return nil, nil, err
	}
	rc, err := storage.NewRedis(ctx, &cfg.Redis, logger)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	logger.Info(ctx, "Storage initialized successfully")
	return db, rc, nil
}

func initServer(ctx context.Context, logger logging.Logger, db *storage.DB, blocklist mw.JTIBlocklist, signal agents.RuntimeSignal, eval policy.Evaluator, idClient *identityclient.Client, selfToken func(context.Context) (string, error), metrics *platformmetrics.Bootstrap, b brand.Brand, box *secretbox.Box) (*http.Server, *agents.PostgresRepository, *agents.AgentTypeService, *agents.RunService, *agents.DraftService, *agents.Scaler, *agents.RuntimeProvisioner, error) {
	apiServer := api.NewAPI(ctx, logger)

	cfg := agentsConfig.Current

	// Required for the same reason as the identity service. An empty value used
	// to mean "skip grant management", so agent types would provision with no
	// grants written, and initScopeRegistration returned nil, so this service
	// never published its routes. Under fail-closed Layer 1 enforcement an
	// unregistered route denies every request, so a blank string took out both
	// grant management and the entire agents API, silently.
	if cfg.Platform.PolicyServiceURL == "" {
		return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("platform.policyServiceURL is required")
	}
	pc := policyclient.NewClient(cfg.Platform.PolicyServiceURL, selfToken, logger)

	pool := storage.NewPool(db.Pool())
	instances := agents.NewRuntimeRegistry(pool, signal, logger)
	// The runtime is checked before the service takes traffic: an engine that lacks a capability fails startup with a message
	// that names it, and the registry is reconciled with the engine's containers.
	rt, err := initRuntime(ctx, logger, instances, pc, b)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("initialize runtime: %w", err)
	}
	repo := agents.NewPostgresRepository(pool)
	// The session-manager on each agent instance authenticates its caller and checks
	// the principal is keelgate-agents, so the same self-token source that bears
	// the policy client's calls bears these.
	sm := smclient.NewClient(logger, selfToken)
	pubsub := agents.NewPubSub()

	verifier := token.NewVerifierFromConfig(ctx, token.LoadConfig())
	authz := agents.NewAuthz(eval)
	// The tenants registry can lock a tenant's agents and environments to its declarative resources.
	tenants := declarative.NewRegistry(cfg.Agents.TenantsPath)

	atSvc := agents.NewAgentTypeService(repo, repo, rt, authz, pubsub, tenants, agents.AgentTypeServiceConfig{
		MaxConcurrentRuns: cfg.Agents.MaxConcurrentRuns,
	}, logger)

	sizes := environmentSizes(cfg)
	if validateErr := sizes.Validate(); validateErr != nil {
		return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("agents.environments: %w", validateErr)
	}
	currentSizes, err := followEnvironmentSizes(sizes, logger)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("agents.environments: %w", err)
	}
	allowance := cfg.Agents.Scheduling.StartingRunAllowance
	allowances := agents.NewStartingRunAllowances(allowance.ClaudeCode.Int64(), allowance.Codex.Int64(), allowance.Evo.Int64())
	imageStore := agents.NewSandboxImageStore(pool)
	// The services look images up by tenant ID, so the catalog has no prefix to strip.
	images := agents.NewSandboxImageCatalog(imageStore, "", b, cfg.Agents.SandboxImage, cfg.Agents.BundledSandboxImages)
	// The services of the team's own join the catalog of each tenant.
	teamServices := agents.NewTeamServices(agents.NewTeamServiceStore(pool),
		consoleRegistry(os.Getenv(allowPrivateEndpointsEnv) == "true"), rt, box, tenants, logger)

	runSvc, err := agents.NewRunService(repo, repo, sm, rt, pubsub, authz, repo, images, rt, rt, repo, repo, agents.RunServiceConfig{
		DefaultEnvironmentSize: sizes.Default,
		Server:                 rt.Server,
		CurrentEnvironmentSize: func() agents.EnvironmentSize { return agents.ResolveSizes(currentSizes(), rt.Server()).Default },
		SandboxGuardrails:      sandboxGuardrails(cfg),
		IdleTimeouts: agents.IdleTimeouts{
			Manual:  cfg.Agents.IdleTimeout.ManualSecs,
			Trigger: cfg.Agents.IdleTimeout.TriggerSecs,
		},
		SandboxMount:          cfg.Agents.SandboxMount,
		ActiveSilenceTimeout:  time.Duration(cfg.Agents.SilenceTimeoutSecs) * time.Second,
		StartBudget:           time.Duration(cfg.Agents.Scheduling.StartBudgetSecs) * time.Second,
		ProvisionBudget:       time.Duration(cfg.Agents.Scheduling.ProvisionBudgetSecs) * time.Second,
		StartPollInterval:     time.Duration(cfg.Agents.Scheduling.PollIntervalSecs) * time.Second,
		WorkerConcurrency:     cfg.Agents.Scheduling.WorkerConcurrency,
		PlacementWatermark:    cfg.Agents.Scheduling.PlacementWatermark,
		StartingRunAllowances: allowances,
		StartingRunWindow:     time.Duration(cfg.Agents.Scheduling.StartingRunWindowSecs) * time.Second,
		Brand:                 b,
		TeamServices:          teamServices,
	}, logger)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("initialize run service: %w", err)
	}
	runMetrics, err := agents.NewMetrics(metrics.Meter())
	if err != nil {
		return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("initialize run metrics: %w", err)
	}
	runSvc.SetMetrics(runMetrics)
	if err = rt.RegisterRuntimeMetrics(metrics.Meter()); err != nil {
		return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("register runtime metrics: %w", err)
	}
	// Set with the warm tier off too, so instances left warm when it was turned off still grow before a run.
	runSvc.SetInstanceGrower(rt)
	runSvc.SetSetups(repo, rt, agents.ExecRunner{})
	runSvc.SetChecks(repo, agents.ExecRunner{})
	rt.RecordUsage(repo, logger)
	runSvc.SetGradeReader(repo)
	runSvc.SetLinkChainReader(repo)

	envSvc := agents.NewEnvironmentService(repo, repo, images, rt, atSvc, tenants, agents.EnvironmentServiceConfig{
		EnvironmentSizes: sizes,
		CurrentSizes:     currentSizes,
		Server:           rt.Server,
		SoftwarePolicy:   followSoftwarePolicy(platformsettings.NewFollower(platformsettings.Path, logger)),
		TeamServices:     teamServices,
	}, logger)
	envSvc.SetUsageReader(repo)
	envSvc.SetSetups(repo, rt, runSvc)
	atSvc.SetSetupRemover(runSvc.RemoveAgentSetups)
	atSvc.SetDeletionLocker(storage.NewSessionLocker(db.Pool()))
	envSvc.SetImageHost(rt)
	envSvc.SetSoftwareHost(rt)
	// The registry of a console image is an address an admin entered, so it is read through the guard, as is the token
	// server the registry names.
	consoleImages := agents.NewConsoleImages(imageStore, consoleRegistry(os.Getenv(allowPrivateEndpointsEnv) == "true"), rt, box, tenants, logger)
	images.SetConsoleImages(consoleImages)
	// Lists the images and returns; the pulls run in the background, one at a time.
	agents.PullWarmImages(ctx, imageStore, rt, logger)
	consoleImages.PullWarm(ctx, imageStore)

	draftSvc := agents.NewDraftService(repo, authz, agents.DraftServiceConfig{
		ReaperInterval: cfg.Drafts.ReaperInterval(),
		Retention:      cfg.Drafts.RetentionDuration(),
	}, logger)

	// Each replica reads the run changes of every tenant for the run streams open on it.
	if cfg.Platform.EventsURL == "" {
		return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("platform.eventsURL is required")
	}
	feed := agents.NewRunFeed(eventsclient.NewClient(cfg.Platform.EventsURL, selfToken, logger), repo, logger)
	go feed.Start(ctx)
	controller := agents.NewController(atSvc, runSvc, envSvc, draftSvc, feed, verifier, blocklist, eval, agentRoutes(), cfg.Server.BasePath, logger)
	controller.SetConsoleImages(consoleImages)
	defaults := agents.NewAgentDefaultsService(repo, authz, tenants)
	controller.SetAgentDefaults(defaults)
	runSvc.SetTickets(repo, defaults)
	runSvc.SetConfigStore(repo)
	atSvc.SetConfigStore(repo)
	runSvc.SetMemories(repo)
	runSvc.SetEvals(repo)
	atSvc.SetGates(repo)
	controller.SetEvals(agents.NewEvalService(repo, atSvc, runSvc, authz, logger))
	memories := agents.NewMemoryService(repo, atSvc, authz, repo, logger)
	memories.SetDreamStore(repo)
	memories.SetGitHubWebURL(cfg.GitHub.WebURL)
	controller.SetMemories(memories)
	runSvc.SetTicketTimes(repo)
	runSvc.SetFactoryRuns(repo)
	controller.SetTeamServices(teamServices)

	// connections.json, which the egress gateway brokers from: the console's connections and the grant compiler read it.
	catalog := agents.NewConnectionCatalog(cfg.Agents.ConnectionRegistryPath, logger)

	// The integrations: those of the registry file `keelgate apply` renders, and the ones connected in the console.
	consoleStore := agents.NewConsoleStore(pool)
	integrationSvc := agents.NewIntegrationService(cfg.Agents.IntegrationRegistryPath, repo, logger).
		WithConsole(consoleStore, tenants, cfg.GitHub.WebURL)
	authoring := agents.NewIntegrationAuthoring(consoleStore, ghclient.NewClient(cfg.GitHub.APIURL, logger), box, tenants, integrationSvc,
		agents.IntegrationAuthoringConfig{
			ConsoleURL: cfg.Console.URL, APIURL: cfg.Console.APIURL,
			GitHubWebURL: cfg.GitHub.WebURL, GitHubAPIURL: cfg.GitHub.APIURL, Product: b,
			IntegrationsPath: cfg.Agents.IntegrationRegistryPath, ConnectionsPath: cfg.Agents.ConnectionRegistryPath,
			MCPServersPath: cfg.MCPServersPath(),
		}, logger).WithConnectors(consoleConnectors(logger, os.Getenv(allowPrivateEndpointsEnv) == "true"))
	go authoring.StartReaper(ctx, cfg.Drafts.ReaperInterval())
	integrationController := agents.NewIntegrationController(integrationSvc, verifier, blocklist, eval, agentRoutes(), cfg.Server.BasePath, logger).
		WithAuthoring(authoring)

	// Connections, MCP servers and OAuth clients: those of the registry files and the ones added in the console.
	items := agents.NewConsoleItems(consoleStore, box, tenants, authz, catalog, agents.ConsoleItemsConfig{
		IntegrationsPath: cfg.Agents.IntegrationRegistryPath, ConnectionsPath: cfg.Agents.ConnectionRegistryPath,
		MCPServersPath: cfg.MCPServersPath(), OAuthClientsPath: cfg.OAuthClientsPath(),
		AllowPrivateEndpoints: os.Getenv(allowPrivateEndpointsEnv) == "true",
	})
	itemController := agents.NewConsoleItemController(items, verifier, blocklist, eval, agentRoutes(), cfg.Server.BasePath, logger)

	// The scope resolver adds the attached environments' egress, connectors and connector auto-egress to each agent's grant.
	// The agent type service validates attachments against the same environment store.
	resolver := agents.NewScopeResolver(repo, catalog)
	rt.SetScopeResolver(resolver)
	rt.SetOpenRunModels(repo)
	atSvc.SetEnvironmentLookup(repo)
	atSvc.SetScopeResolver(resolver)
	atSvc.SetBundleAgents(repo)
	if url := cfg.Platform.SkillsServiceURL; url != "" {
		skills := skillsclient.NewClient(url, selfToken, logger)
		atSvc.SetBundleSource(skills)
		runSvc.SetSkillResolver(skills)
		runSvc.SetRepositoryContent(skillsclient.NewRepositoryClient(url, selfToken, logger), agents.NewConnectionCatalog(cfg.Agents.ConnectionRegistryPath, logger),
			cfg.Agents.IntegrationRegistryPath, cfg.GitHub.WebURL)
	}
	envSvc.SetScopeResolver(resolver)
	// An autonomous agent's grant may not exceed the scopes of whoever creates or changes it.
	atSvc.SetCallerScopes(pc)
	runSvc.SetScopeResolver(resolver)

	// Delegated identity model: StartRun on a delegated agent mints a delegation forwarding
	// the CALLER's bearer; terminal run states revoke it with keelgate-agents' own
	// exchanged token (the same token source the policy client uses).
	broker := agents.NewDelegationBroker(idClient, selfToken, logger)
	runSvc.SetDelegationBroker(broker)
	atSvc.SetDelegationBroker(broker)
	runSvc.SetPersonNames(repo)
	mentionSources := agents.MentionSources{
		Connections: catalog, IntegrationsPath: cfg.Agents.IntegrationRegistryPath, Store: repo, Files: sm,
	}
	if url := cfg.Platform.EgressGatewayURL; url != "" {
		mentionSources.Repositories = egressgateway.NewClient(url, selfToken, logger)
	}
	agents.NewMentionService(runSvc, mentionSources, logger)

	suggestions := agents.SuggestionSources{
		Repositories: ghclient.NewPublicClient(ghclient.PublicConfig{}, &httpclient.EndpointGuard{}, logger),
		Connections:  catalog, Policy: eval,
	}
	if url := cfg.Platform.EgressGatewayURL; url != "" {
		gateway := egressgateway.NewClient(url, selfToken, logger)
		suggestions.Lister, suggestions.Minter = gateway, gateway
		go agents.NewIntegrationChecker(integrationSvc.WithChecks(repo), repo, gateway, logger).Run(ctx)
	}
	suggestionSvc := agents.NewSuggestionService(envSvc, suggestions, logger)
	controller.SetSuggestions(suggestionSvc)

	imported := agents.NewRepositoryImportStore(pool)
	// Register now and keep it registered. The shared helper owns the retry
	// and re-registration cadence.
	register := initScopeRegistration(logger, selfToken, repo, imported, atSvc)
	go routescopes.KeepRegistered(ctx, logger, "keelgate-agents", register)
	factories := agents.NewFactoryService(imported, authz, tenants, atSvc.ScopesChanged)
	factories.SetManagers(agents.NewFactoryManagers(register, pc, eval))
	factories.SetLimitedAgents(repo, resolver)
	atSvc.SetFactoryLimits(imported)
	runSvc.SetFactoryLimits(imported)
	controller.SetFactories(factories)

	// Agents and environments are this service's own. Triggers belong to keelgate-triggers.
	if url := cfg.Platform.TriggersURL; url != "" {
		imports := agents.NewRepositoryImportService(imported, suggestionSvc, map[string]declarative.ImportApplier{
			declarative.KindEnvironments: agents.NewEnvironmentApplier(repo, envSvc),
			declarative.KindAgents:       agents.NewAgentApplier(repo, atSvc),
			declarative.KindTriggers:     declaredclient.NewClient(url, selfToken, logger).Kind(declarative.KindTriggers),
		}, pc, tenants, logger)
		imports.OnScopesChanged(atSvc.ScopesChanged)
		imports.SetWriter(factories, imported, ghclient.NewClient(ghclient.DefaultBaseURL, logger))
		controller.SetRepositoryImports(imports)
		go imports.Run(ctx)
	}

	// The grading principal's grant follows the models of each tenant's Graders.
	grader := agents.NewGraderPrincipal(pc, idClient, logger)

	atSvc.SetModelGrant(agents.SyncModelGrant(repo, grader))

	// Graders written in the console. Without an inference gateway no model can be chosen.
	consoleGraders := agents.NewConsoleGraders(atSvc, repo, grader, gradingModels(cfg.Platform.InferenceGatewayURL, logger), authz, logger)
	controller.SetConsoleGraders(consoleGraders)
	go consoleGraders.StartReconcile(ctx, tenants)

	// A budget stop records the ceiling the gateway says the run reached.
	if url := cfg.Platform.InferenceGatewayURL; url != "" {
		runSvc.SetBudgetReader(inferenceclient.NewClient(url, logger), selfToken)
		runSvc.SetModelFactsReader(inferenceclient.NewClient(url, logger), selfToken)
		// Ended runs are graded as the tenant's grading principal.
		asker := agents.NewModelAsker(inferenceclient.NewClientWithTimeout(url, logger, agents.GradeClientTimeout).WithChatTimeout(agents.GradeChatTimeout),
			selfToken, cfg.Agents.Grading.WindowTokens)
		go agents.NewGradeWorker(repo, grader, asker, agents.GradeWorkerConfig{
			Concurrency:  cfg.Agents.Grading.Concurrency,
			PollInterval: time.Duration(cfg.Agents.Grading.PollIntervalSecs) * time.Second,
		}, logger).Start(ctx)
		go agents.NewEvalWorker(repo, runSvc, agents.NewCaseAsker(repo, grader, asker), logger).Start(ctx)
		go agents.NewDreamer(repo, inferenceclient.NewClient(url, logger).WithChatTimeout(agents.GradeChatTimeout), grader, logger).Start(ctx)
	}

	// Per-route, not in the global chain below: it must run after RoutePattern
	// has set the route on the request context. See Mux.HandleWithMiddleware.
	apiServer.SetMetricsMiddleware(metrics.Middleware())

	server := apiServer.Server(
		ctx,
		cfg.Server.Port,
		cfg.Server.BasePath,
		serverMiddleware(logger),
		controller,
		itemController,
		integrationController,
		agents.NewConsoleResourcesController(consoleStore, verifier, logger),
		declaredController(verifier, logger, repo, atSvc, envSvc, grader, imageStore, rt).WithEvents(pool),
		agents.NewRuntimeInstancesController(instances, verifier, logger),
	)
	scaler := agents.NewScaler(repo, rt, sm, runSvc, agents.ScalerConfig{
		MinReplicas:           cfg.Agents.Scheduling.MinReplicas,
		MaxReplicas:           cfg.Agents.Scheduling.MaxReplicas,
		PlacementWatermark:    cfg.Agents.Scheduling.PlacementWatermark,
		StartingRunAllowances: allowances,
		StartingRunWindow:     time.Duration(cfg.Agents.Scheduling.StartingRunWindowSecs) * time.Second,
		Concurrency:           cfg.Agents.Scheduling.ScalerConcurrency,
		WarmAfter:             time.Duration(cfg.Agents.Scheduling.WarmAfterSecs) * time.Second,
		ColdAfter:             time.Duration(cfg.Agents.Scheduling.ColdAfterSecs) * time.Second,
	}, logger)

	return server, repo, atSvc, runSvc, draftSvc, scaler, rt, nil
}

// serverMiddleware wraps every route.
func serverMiddleware(logger logging.Logger) mw.MiddlewareHandler {
	return mw.MiddlewareChain(
		mw.TracingMiddleware(),
		mw.LoggingMiddleware(logger),
		mw.URLTextMiddleware(),
		// Rewrites /run/{run_id}/… to /… with the run in context, so an agent's
		// call through the keelgate MCP carries its run (event spine ADR, section 7).
		mw.NewMiddleware(mw.StripRunPrefix),
	)
}

// declaredController serves the declared-item endpoints for tenants, sandbox images, environments, agents and graders.
func declaredController(verifier *token.Verifier, logger logging.Logger, repo *agents.PostgresRepository, atSvc *agents.AgentTypeService, envSvc *agents.EnvironmentService, grader *agents.GraderPrincipal, images *agents.SandboxImageStore, rt *agents.RuntimeProvisioner) *declarative.Controller {
	return declarative.NewController(verifier, logger, map[string]declarative.Applier{
		declarative.KindTenants:       agents.NewTenantApplier(rt),
		declarative.KindSandboxImages: sandboximages.NewApplier(images, sandboximages.RemoteRegistry{}, rt),
		declarative.KindEnvironments:  agents.NewEnvironmentApplier(repo, envSvc),
		declarative.KindAgents:        agents.NewAgentApplier(repo, atSvc),
		declarative.KindGraders:       agents.NewGraderApplier(repo, grader),
	})
}

// consoleRegistry reads the registries of console images. It reaches only the addresses the console may, and only
// over https unless private addresses are allowed.
func consoleRegistry(allowPrivate bool) sandboximages.Registry {
	guard := &httpclient.EndpointGuard{AllowPrivate: allowPrivate}
	transport := http.RoundTripper(guard.Transport())
	if !allowPrivate {
		transport = httpclient.HTTPSOnly(transport)
	}
	return sandboximages.RemoteRegistry{Transport: transport}
}

// gradingModels lists the models that can grade, or is nil without an inference gateway.
func gradingModels(url string, logger logging.Logger) agents.GradingModels {
	if url == "" {
		return nil
	}
	return inferenceclient.NewClient(url, logger)
}

// sandboxGuardrails reads the install's sandbox provisioning settings.
func sandboxGuardrails(cfg *agentsConfig.Config) agents.SandboxGuardrails {
	return agents.SandboxGuardrails{
		ProvisionAttempts:    cfg.Agents.Guardrails.SandboxProvisionAttempts,
		ProvisionBackoffSecs: cfg.Agents.Guardrails.SandboxProvisionBackoffSecs,
		ProvisionBudgetSecs:  cfg.Agents.Guardrails.SandboxProvisionBudgetSecs,
	}
}

// environmentSizes converts the configured environment sizes.
func environmentSizes(cfg *agentsConfig.Config) agents.EnvironmentSizes {
	size := func(s agentsConfig.EnvironmentSize) agents.EnvironmentSize {
		return agents.EnvironmentSize{CPU: s.CPU, Memory: s.Memory, Disk: s.Disk}
	}
	return agents.EnvironmentSizes{
		Default: size(cfg.Agents.Environments.DefaultSize),
		Max:     size(cfg.Agents.Environments.MaxSize),
	}
}

// agentTypeSlugLister is the single repository method scope registration needs:
// the slugs that expand into the per-agent-type scope vocabulary.
type agentTypeSlugLister interface {
	ListAllAgentTypeSlugs(ctx context.Context) ([]string, error)
}

// factoryScopeLister reads the factories with their agents, which expand into the scopes of factories.
type factoryScopeLister interface {
	FactoryScopes(ctx context.Context) ([]agents.FactoryScope, error)
}

// initScopeRegistration wires the policy-service scope vocabulary for keelgate-agents.
// It installs a hook on the agent type service so the vocabulary is re-synced
// whenever an agent type is created, deleted or moved and a factory comes or goes, and returns the register
// function; the caller hands it to routescopes.KeepRegistered, which owns the
// initial registration and the periodic self-heal loop.
func initScopeRegistration(logger logging.Logger, selfToken routescopes.TokenSource, repo agentTypeSlugLister, factories factoryScopeLister, atSvc *agents.AgentTypeService) func(context.Context) error {
	client := routescopes.NewClient(agentsConfig.Current.Platform.PolicyServiceURL, selfToken, logger)

	register := func(registerCtx context.Context) error {
		slugs, err := repo.ListAllAgentTypeSlugs(registerCtx)
		if err != nil {
			return fmt.Errorf("list agent type slugs for scope registration: %w", err)
		}
		held, err := factories.FactoryScopes(registerCtx)
		if err != nil {
			return fmt.Errorf("list factories for scope registration: %w", err)
		}
		if err := client.Register(registerCtx, "keelgate-agents", agentRoutes(), agentScopes(slugs, held)); err != nil {
			return fmt.Errorf("register routes: %w", err)
		}
		return nil
	}

	// The hook fires whenever an agent type is written, which changes the
	// per-slug scopes and so has to be republished without waiting for the next
	// tick. SetAgentTypeHook invokes it synchronously inside the write, so the
	// callback must not block on a policy-service round trip; RepublishOnEvent
	// guarantees that.
	atSvc.SetAgentTypeHook(routescopes.RepublishOnEvent(logger, "keelgate-agents", register))

	return register
}

// allowPrivateEndpointsEnv lets an address typed into the console use http, and an image registry private addresses.
// The services that call the address read it too, for private addresses.
const allowPrivateEndpointsEnv = "KEELGATE_ENDPOINTS_ALLOW_PRIVATE"

// consoleConnectors are the checks of the forms that connect a provider. Only a
// self-hosted GitLab or Plane may be on a private address.
func consoleConnectors(logger logging.Logger, allowPrivate bool) map[string]integrations.ConsoleConnector {
	public := &httpclient.EndpointGuard{}
	operator := &httpclient.EndpointGuard{AllowPrivate: allowPrivate}
	return map[string]integrations.ConsoleConnector{
		slackint.Provider:      slackint.NewConnector(slackclient.NewGuardedClient(logger, public)),
		gitlabint.Provider:     gitlabint.NewConnector(gitlabclient.NewGuardedClient(logger, operator)),
		planeint.Provider:      planeint.NewConnector(planeclient.NewGuardedClient(logger, operator)),
		atlassianint.Provider:  atlassianint.NewConnector(atlassianclient.NewGuardedClient(logger, public)),
		servicenowint.Provider: servicenowint.NewConnector(servicenowclient.NewGuardedClient(logger, public)),
	}
}

// agentRoutes returns the static route→scope bindings for keelgate-agents.
//
// Registered with policy-service at startup and also consumed at
// request time by ScopeEnforcementMiddleware. Exact-method
// routes beat "*" and the longest prefix wins, so a method under a broader
// prefix (e.g. PATCH on /agent-types/) needs its own explicit entry.
func agentRoutes() []routescopes.RouteScope {
	return []routescopes.RouteScope{
		// Agent-type WRITE routes are authenticated-only at the route layer:
		// the required scope is mode-qualified (agents:types:{mode}:write,
		// delegated-agent-identity ADR Decision 1) and the mode comes from the
		// request body on create and the stored row on update/delete — neither
		// is visible to a static route map. The authoritative check lives in
		// AgentTypeService via Authz.checkAgentTypeModeWrite. The policy
		// service registers empty-scope routes as authenticated-only.
		{PathPrefix: "/api/v1/agent-types", Method: "POST", RequiredScope: ""},
		// Agent-type reads are authenticated-only too. The governing scope is
		// per-agent (agents:types:{slug}:read) and the creator may read their own
		// type (Authz.ownerAllowed). AgentTypeService filters lists and checks single reads through
		// Authz.filterAgentTypes and Authz.checkAgentType.
		{PathPrefix: "/api/v1/agent-types", Method: "GET", RequiredScope: ""},
		{PathPrefix: "/api/v1/agent-types/", Method: "GET", RequiredScope: ""},
		{PathPrefix: "/api/v1/agent-types/", Method: "PATCH", RequiredScope: ""},
		// Replacing a Grader of an agent needs what editing the agent needs.
		{PathPrefix: "/api/v1/agent-types/", Method: "PUT", RequiredScope: ""},
		{PathPrefix: "/api/v1/agent-types/", Method: "DELETE", RequiredScope: ""},
		// Drafts: sibling prefix (ServeMux ambiguity — see server.go Boot).
		// Draft writes mirror the agent-type write posture: authenticated-only
		// at the route layer, with the service requiring create authority for
		// at least one identity mode (Authz.checkAnyAgentTypeWrite) so a
		// delegated-only creator can still use the builder. Everybody reads their own drafts and no others.
		// The defaults change every agent of the tenant, so they need the scope over all agent types.
		{PathPrefix: "/api/v1/agent-defaults", Method: "GET", RequiredScope: "agents:types:read"},
		{PathPrefix: "/api/v1/agent-defaults", Method: "PUT", RequiredScope: "agents:types:write"},
		{PathPrefix: "/api/v1/agent-type-drafts", Method: "POST", RequiredScope: ""},
		{PathPrefix: "/api/v1/agent-type-drafts", Method: "GET", RequiredScope: ""},
		{PathPrefix: "/api/v1/agent-type-drafts/", Method: "GET", RequiredScope: ""},
		{PathPrefix: "/api/v1/agent-type-drafts/", Method: "PATCH", RequiredScope: ""},
		{PathPrefix: "/api/v1/agent-type-drafts/", Method: "DELETE", RequiredScope: ""},
		// Handler-owned: the evals of an agent follow the right to that agent.
		{PathPrefix: "/api/v1/eval-cases/", Method: "PUT", RequiredScope: ""},
		{PathPrefix: "/api/v1/eval-cases/", Method: "DELETE", RequiredScope: ""},
		{PathPrefix: "/api/v1/eval-cases/", Method: "POST", RequiredScope: ""},
		{PathPrefix: "/api/v1/eval-trials/", Method: "GET", RequiredScope: ""},
		{PathPrefix: "/api/v1/eval-trials/", Method: "POST", RequiredScope: ""},
		// Handler-owned: the notes of an agent follow the right to the agent, those of a repository take agents:memories.
		{PathPrefix: "/api/v1/memories", Method: "GET", RequiredScope: ""},
		{PathPrefix: "/api/v1/memories", Method: "POST", RequiredScope: ""},
		{PathPrefix: "/api/v1/memories/dreams", Method: "PUT", RequiredScope: "agents:memories:write"},
		{PathPrefix: "/api/v1/memories/", Method: "PATCH", RequiredScope: ""},
		{PathPrefix: "/api/v1/environments", Method: "POST", RequiredScope: "agents:environments:write"},
		{PathPrefix: "/api/v1/environments", Method: "GET", RequiredScope: "agents:environments:read"},
		{PathPrefix: "/api/v1/environments/", Method: "GET", RequiredScope: "agents:environments:read"},
		{PathPrefix: "/api/v1/environments/", Method: "PUT", RequiredScope: "agents:environments:write"},
		{PathPrefix: "/api/v1/environments/", Method: "DELETE", RequiredScope: "agents:environments:write"},
		{PathPrefix: "/api/v1/sandbox-images", Method: "GET", RequiredScope: "agents:environments:read"},
		{PathPrefix: "/api/v1/sandbox-services", Method: "GET", RequiredScope: "agents:environments:read"},
		// Writes are authenticated-only here: the service checks the write scope of each item the repository holds.
		{PathPrefix: "/api/v1/repository-imports", Method: "GET", RequiredScope: "agents:types:read"},
		{PathPrefix: "/api/v1/repository-imports", Method: "POST", RequiredScope: ""},
		{PathPrefix: "/api/v1/repository-imports", Method: "PATCH", RequiredScope: ""},
		{PathPrefix: "/api/v1/repository-imports", Method: "DELETE", RequiredScope: ""},
		// Handler-owned: the list holds the factories that the caller may see (Authz.visibleFactories).
		{PathPrefix: "/api/v1/factories", Method: "GET", RequiredScope: ""},
		// Writes are authenticated-only here: the service asks for the right to write agents.
		{PathPrefix: "/api/v1/factories", Method: "POST", RequiredScope: ""},
		{PathPrefix: "/api/v1/factories", Method: "PATCH", RequiredScope: ""},
		{PathPrefix: "/api/v1/factories", Method: "PUT", RequiredScope: ""},
		{PathPrefix: "/api/v1/factories", Method: "DELETE", RequiredScope: ""},
		{PathPrefix: "/api/v1/environment-suggestions", Method: "POST", RequiredScope: "agents:environments:write"},
		{PathPrefix: "/api/v1/environment-suggestions/", Method: "GET", RequiredScope: "agents:environments:write"},
		{PathPrefix: "/api/v1/sandbox-services", Method: "POST", RequiredScope: "platform:sandbox-images:write"},
		{PathPrefix: "/api/v1/sandbox-services", Method: "PATCH", RequiredScope: "platform:sandbox-images:write"},
		{PathPrefix: "/api/v1/sandbox-services", Method: "DELETE", RequiredScope: "platform:sandbox-images:write"},
		{PathPrefix: "/api/v1/environment-sizes", Method: "GET", RequiredScope: "agents:environments:read"},
		// The figures of the host, which the sizes hold too, and what of them the caller's agents hold.
		{PathPrefix: "/api/v1/runtime-capacity", Method: "GET", RequiredScope: "agents:environments:read"},
		{PathPrefix: "/api/v1/environment-software", Method: "GET", RequiredScope: "agents:environments:read"},
		{PathPrefix: "/api/v1/sandbox-images", Method: "POST", RequiredScope: "platform:sandbox-images:write"},
		{PathPrefix: "/api/v1/sandbox-images", Method: "PATCH", RequiredScope: "platform:sandbox-images:write"},
		{PathPrefix: "/api/v1/sandbox-images", Method: "DELETE", RequiredScope: "platform:sandbox-images:write"},
		// Integrations: every write needs the write scope, and so does the list of unfinished setups.
		{PathPrefix: "/api/v1/integrations", Method: "GET", RequiredScope: "platform:integrations:read"},
		{PathPrefix: "/api/v1/integrations/setups", Method: "GET", RequiredScope: "platform:integrations:write"},
		{PathPrefix: "/api/v1/integrations", Method: "POST", RequiredScope: "platform:integrations:write"},
		{PathPrefix: "/api/v1/integrations", Method: "PUT", RequiredScope: "platform:integrations:write"},
		{PathPrefix: "/api/v1/integrations", Method: "DELETE", RequiredScope: "platform:integrations:write"},
		// Connections, MCP servers and OAuth clients. The egress gateway publishes the connections' two scopes.
		{PathPrefix: "/api/v1/connections", Method: "GET", RequiredScope: "platform:connections:read"},
		{PathPrefix: "/api/v1/connections", Method: "POST", RequiredScope: "platform:connections:write"},
		{PathPrefix: "/api/v1/connections", Method: "PATCH", RequiredScope: "platform:connections:write"},
		{PathPrefix: "/api/v1/connections", Method: "DELETE", RequiredScope: "platform:connections:write"},
		{PathPrefix: "/api/v1/mcp-servers", Method: "GET", RequiredScope: "platform:mcp-servers:read"},
		{PathPrefix: "/api/v1/mcp-servers", Method: "POST", RequiredScope: "platform:mcp-servers:write"},
		{PathPrefix: "/api/v1/mcp-servers", Method: "PATCH", RequiredScope: "platform:mcp-servers:write"},
		{PathPrefix: "/api/v1/mcp-servers", Method: "DELETE", RequiredScope: "platform:mcp-servers:write"},
		{PathPrefix: "/api/v1/oauth-clients", Method: "GET", RequiredScope: "platform:oauth-clients:read"},
		{PathPrefix: "/api/v1/oauth-clients", Method: "POST", RequiredScope: "platform:oauth-clients:write"},
		{PathPrefix: "/api/v1/oauth-clients", Method: "PATCH", RequiredScope: "platform:oauth-clients:write"},
		{PathPrefix: "/api/v1/oauth-clients", Method: "DELETE", RequiredScope: "platform:oauth-clients:write"},
		// Starting a run is authenticated-only at the route layer, on the same
		// reasoning as the agent-type writes above: the scope that governs it is
		// per-agent (agents:runs:{slug}:write), and the slug comes from the agent
		// type named in the request body — invisible to a static route map. The
		// authoritative check is Authz.checkRun, run in RunService.authorizeStart
		// before the first write, so a refused start still leaves nothing behind.
		//
		// A route-level agents:runs:write here would not narrow anything, it
		// would widen: every principal allowed to start any run would need the
		// parent scope, which prefix-covers every per-agent child. That is what
		// made a webhook source's token able to start any agent in its tenant.
		// The parent scope still covers the per-agent check for the admin roles
		// that legitimately hold it.
		{PathPrefix: "/api/v1/runs", Method: "POST", RequiredScope: ""},
		// Every other run route is authenticated-only for the same reason: the
		// governing scope is per-agent and the agent comes from the stored run.
		// RunService checks single runs through Authz.checkRun and scopes lists,
		// outcomes and stats through Authz.readableRunAgentTypes, plus the
		// caller's own runs. A route-level parent scope would lock out every
		// per-agent holder.
		{PathPrefix: "/api/v1/runs", Method: "GET", RequiredScope: ""},
		{PathPrefix: "/api/v1/runs/skill-usage", Method: "GET", RequiredScope: "skills:read"},
		{PathPrefix: "/api/v1/run-outcomes", Method: "GET", RequiredScope: ""},
		// One agent's run counts and durations. A sibling prefix of /api/v1/agent-types/.
		{PathPrefix: "/api/v1/run-stats/", Method: "GET", RequiredScope: ""},
		{PathPrefix: "/api/v1/runs/", Method: "GET", RequiredScope: ""},
		{PathPrefix: "/api/v1/runs/", Method: "DELETE", RequiredScope: ""},
		{PathPrefix: "/api/v1/runs/", Method: "POST", RequiredScope: ""},
	}
}

// agentScopes builds the full scope declaration list from the current agent type slugs and factories.
// Static top-level scopes are always included; those of each slug and each factory are added dynamically.
func agentScopes(slugs []string, factories []agents.FactoryScope) []routescopes.ScopeDeclaration {
	decls := []routescopes.ScopeDeclaration{
		{Scope: "agents:types:read", ResourceType: "agents", PathSegments: []string{"types"}, Action: "read", Description: "View and list every agent type definition (prefix-covers the per-agent type scopes)"},
		{Scope: "agents:types:write", ResourceType: "agents", PathSegments: []string{"types"}, Action: "write", Description: "Create and mutate agent type definitions of any identity mode (prefix-covers the delegated and autonomous child scopes)"},
		// Mode-qualified creation scopes (delegated-agent-identity ADR,
		// Decision 1): creating an agent confers its authority, so the two
		// identity modes are separately grantable. agents:types:write
		// prefix-covers both via the scope_covers hierarchy, so existing
		// grants and the reserved admin roles keep their current power.
		{Scope: "agents:types:delegated:write", ResourceType: "agents", PathSegments: []string{"types", "delegated"}, Action: "write", Description: "Create and mutate delegated agent types (safe self-service: every model, tool and connection call is bounded by both the agent's grants and the access of the person running it; network egress follows the agent's own posture)"},
		{Scope: "agents:types:autonomous:write", ResourceType: "agents", PathSegments: []string{"types", "autonomous"}, Action: "write", Description: "Create and mutate autonomous agent types (higher privilege: confers standing authority the agent holds on its own, whoever starts it)"},
		{Scope: "agents:runs:read", ResourceType: "agents", PathSegments: []string{"runs"}, Action: "read", Description: "View runs and stream agent events"},
		{Scope: "agents:runs:write", ResourceType: "agents", PathSegments: []string{"runs"}, Action: "write", Description: "Start, message, and terminate runs of every agent, autonomous and delegated"},
		// Not a prefix cover of the per-agent run scopes. Authz.checkRun accepts it
		// by name for delegated agents only. The slugs delegated and autonomous are
		// reserved so no agent's scope can take this path.
		{Scope: "agents:runs:delegated:write", ResourceType: "agents", PathSegments: []string{"runs", "delegated"}, Action: "write", Description: "Start runs of any delegated agent and message, interrupt and terminate the runs you started (each run acts with the starter's own access; autonomous agents are not included)"},
		{Scope: "agents:usage:read", ResourceType: "agents", PathSegments: []string{"usage"}, Action: "read", Description: "View every agent's usage, spend and budgets (prefix-covers the per-agent usage scopes)"},
		{Scope: "agents:delegated:read", ResourceType: "agents", PathSegments: []string{"delegated"}, Action: "read", Description: "View the runs of delegated agents that other people started, with their messages, events and outputs"},
		{Scope: "agents:environments:read", ResourceType: "agents", PathSegments: []string{"environments"}, Action: "read", Description: "View and list sandbox environments and the registered sandbox images"},
		{Scope: "agents:environments:write", ResourceType: "agents", PathSegments: []string{"environments"}, Action: "write", Description: "Create, edit, and delete sandbox environments"},
		{Scope: "agents:memories:read", ResourceType: "agents", PathSegments: []string{"memories"}, Action: "read", Description: "View the memories of repositories, which the runs that work on them start with"},
		{Scope: "agents:memories:write", ResourceType: "agents", PathSegments: []string{"memories"}, Action: "write", Description: "Write, accept and retire the memories of repositories. A memory of an agent needs the right to change that agent instead"},
		{Scope: "platform:integrations:read", ResourceType: "platform", PathSegments: []string{"integrations"}, Action: "read", Description: "View integrations and their status"},
		{Scope: "platform:integrations:write", ResourceType: "platform", PathSegments: []string{"integrations"}, Action: "write", Description: "Connect, change and disconnect integrations in the console"},
		{Scope: "platform:mcp-servers:read", ResourceType: "platform", PathSegments: []string{"mcp-servers"}, Action: "read", Description: "View MCP servers and their settings"},
		{Scope: "platform:mcp-servers:write", ResourceType: "platform", PathSegments: []string{"mcp-servers"}, Action: "write", Description: "Add, test, change and delete MCP servers in the console"},
		{Scope: "platform:oauth-clients:read", ResourceType: "platform", PathSegments: []string{"oauth-clients"}, Action: "read", Description: "View the applications that sign people in"},
		{Scope: "platform:oauth-clients:write", ResourceType: "platform", PathSegments: []string{"oauth-clients"}, Action: "write", Description: "Add, change and delete OAuth clients in the console"},
		{Scope: "platform:sandbox-images:write", ResourceType: "platform", PathSegments: []string{"sandbox-images"}, Action: "write", Description: "Add, change, check and delete sandbox images and the team's own services in the console"},
	}
	for _, slug := range slugs {
		decls = append(decls,
			routescopes.ScopeDeclaration{
				Scope:        "agents:types:" + slug + ":read",
				ResourceType: "agents",
				PathSegments: []string{"types", slug},
				Action:       "read",
				Description:  "View the " + slug + " agent type definition",
			},
			routescopes.ScopeDeclaration{
				Scope:        "agents:runs:" + slug + ":read",
				ResourceType: "agents",
				PathSegments: []string{"runs", slug},
				Action:       "read",
				Description:  "View runs and events for the " + slug + " agent type",
			},
			routescopes.ScopeDeclaration{
				Scope:        "agents:runs:" + slug + ":write",
				ResourceType: "agents",
				PathSegments: []string{"runs", slug},
				Action:       "write",
				Description:  "Start, message, and terminate runs for the " + slug + " agent type",
			},
			routescopes.ScopeDeclaration{
				Scope:        "agents:usage:" + slug + ":read",
				ResourceType: "agents",
				PathSegments: []string{"usage", slug},
				Action:       "read",
				Description:  "View usage, spend and budget for the " + slug + " agent type",
			},
			// Of the triggers that start this agent. keelgate-triggers checks them, below its own triggers:read, triggers:write and
			// trigger:fire.
			routescopes.ScopeDeclaration{
				Scope: "trigger:agents:" + slug + ":fire", ResourceType: "trigger", PathSegments: []string{"agents", slug}, Action: "fire",
				Description: "Fire the manual triggers that start the " + slug + " agent type",
			},
		)
		decls = append(decls, triggerScopes([]string{"agents", slug}, "the triggers that start the "+slug+" agent type")...)
	}
	return append(decls, factoryScopes(slugs, factories)...)
}

// triggerScopes are the scopes of some triggers, by the path that reaches them.
func triggerScopes(path []string, what string) []routescopes.ScopeDeclaration {
	var out []routescopes.ScopeDeclaration
	for _, a := range []struct{ action, says string }{
		{"read", "View " + what + ", with their sources and deliveries"},
		{"switch", "Turn " + what + " on and off"},
		{"write", "Create, edit and delete " + what},
	} {
		out = append(out, routescopes.ScopeDeclaration{
			Scope: "triggers:" + strings.Join(path, ":") + ":" + a.action, ResourceType: "triggers", PathSegments: path, Action: a.action, Description: a.says,
		})
	}
	return out
}

// builderNeeds are what the console and the API show to somebody who puts an agent together: the models, environments,
// connections and skills to choose among. None of them lets the agent use one, which the ceiling of its maker bounds.
var builderNeeds = []string{"inference:list", "agents:environments:read", "platform:connections:read", "platform:integrations:read", "skills:read"}

// factoryScopes are the scopes of factories. Each carries those of the agents in the factory through Requires, so whoever holds
// it sees an agent that joins and no longer sees one that leaves, and most checks need not know of factories. Only a write of
// an agent asks for the scope of its factory. The scope names the id: the vocabulary is one for every tenant, and two of them
// may have a factory with the same name.
func factoryScopes(slugs []string, factories []agents.FactoryScope) []routescopes.ScopeDeclaration {
	known := make(map[string]bool, len(slugs))
	for _, slug := range slugs {
		known[slug] = true
	}
	scope := func(name, description string, requires ...string) routescopes.ScopeDeclaration {
		parts := strings.Split(name, ":")
		return routescopes.ScopeDeclaration{
			Scope: name, ResourceType: parts[0], PathSegments: parts[1 : len(parts)-1], Action: parts[len(parts)-1], Description: description, Requires: requires,
		}
	}
	decls := []routescopes.ScopeDeclaration{
		scope("factories:read", "View every factory with its agents, triggers, deliveries, runs and spend",
			"agents:types:read", "agents:runs:read", "agents:usage:read", "triggers:read"),
		scope("factories:run", "View every factory, start and message its agents and fire its manual triggers",
			"factories:read", "agents:runs:write", "trigger:fire"),
		scope(policy.FactoriesCreate, "Make a factory. Whoever makes one manages it", []string{}...),
	}
	for _, f := range factories {
		// each lists what is held for the triggers of the factory without an agent, and for each of its agents.
		each := func(own string, of ...string) []string {
			var out []string
			if own != "" {
				out = append(out, "triggers:factories:"+f.ID+":"+own)
			}
			for _, slug := range f.Slugs {
				// One that was made between the two reads comes with the next registration, which its creation asks for.
				if known[slug] {
					for _, pattern := range of {
						out = append(out, strings.Replace(pattern, "*", slug, 1))
					}
				}
			}
			return out
		}
		read := policy.FactoryScope(f.ID, policy.FactoryRead)
		with := func(more []string, first ...string) []string {
			return append(append([]string{read}, first...), more...)
		}
		decls = append(decls,
			scope(read, "View one factory with its agents, triggers, deliveries, runs and spend",
				each("read", "agents:types:*:read", "agents:runs:*:read", "agents:usage:*:read", "triggers:agents:*:read")...),
			scope(policy.FactoryScope(f.ID, policy.FactoryRun), "View one factory, start and message its agents and fire its manual triggers",
				with(each("", "agents:runs:*:write", "trigger:agents:*:fire"))...),
			scope(policy.FactoryScope(f.ID, policy.FactoryTriggersSwitch), "Turn the triggers of one factory on and off",
				with(each("switch", "triggers:agents:*:switch"))...),
			scope(policy.FactoryScope(f.ID, policy.FactoryTriggersWrite), "Create, edit and delete the triggers of one factory, on any source",
				with(each("write", "triggers:agents:*:write"), "platform:integrations:read")...),
			scope(policy.FactoryScope(f.ID, policy.FactoryDelegatedWrite), "Create, change and delete the delegated agents of one factory", with(builderNeeds)...),
			scope(policy.FactoryScope(f.ID, policy.FactoryAutonomousWrite), "Create, change and delete the autonomous agents of one factory", with(builderNeeds)...),
			scope(policy.FactoryScope(f.ID, policy.FactoryManage), "Change the name, repository and people of one factory, and delete it", with(nil, "identity:users:read")...),
		)
		decls = append(decls, triggerScopes([]string{"factories", f.ID}, "the triggers of one factory that start no agent")...)
	}
	return decls
}

func run(ctx context.Context, logger logging.Logger, server *http.Server, runSvc *agents.RunService, rt *agents.RuntimeProvisioner, metrics *platformmetrics.Bootstrap) {
	go func() {
		logger.Info(ctx, "Starting HTTP server", logging.Field{Key: "addr", Value: server.Addr})
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error(ctx, "Failed to start server", logging.Field{Key: "error", Value: err.Error()})
		}
	}()
	metrics.Start(ctx, logger)

	<-ctx.Done()
	logger.Info(ctx, "Shutting down keelgate-agents...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), agentsConfig.Current.ShutdownTimeout())
	defer cancel()

	// Let a run start in flight finish rather than leave the run in starting. Open
	// run streams hold Shutdown until its timeout, so the wait runs beside it.
	scheduled := make(chan struct{})
	go func() { runSvc.WaitScheduler(shutdownCtx); close(scheduled) }()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error(ctx, "Server forced to shutdown", logging.Field{Key: "error", Value: err.Error()})
	}
	<-scheduled
	// A removal that is draining a container finishes, or the shutdown timeout ends the wait.
	drained := make(chan struct{})
	go func() { rt.Wait(); close(drained) }()
	select {
	case <-drained:
	case <-shutdownCtx.Done():
	}
	metrics.StopServer(shutdownCtx, logger)

	logger.Info(ctx, "keelgate-agents shutdown complete")
}

// runtimeSignal publishes the instance registry's changes on Redis pub/sub, where the enforcement proxy subscribes.
func runtimeSignal(redis *storage.RedisClient) agents.RuntimeSignal {
	return func(ctx context.Context, channel string, payload []byte) error {
		return redis.Client().Publish(ctx, channel, payload).Err()
	}
}
