// keelgate-slack-mcp is the Slack MCP server: Slack tools for every tenant over
// Streamable HTTP, behind the tool gateway. It holds no token. Each call
// carries the Slack token the tool gateway sends for the integration.
//
// The ServiceNow MCP server runs in the same process, on a route of its own: it
// is as small, and a small host has one container less.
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

	smc "github.com/evoelsewhere/keelgate/backend/cmd/keelgate-slack-mcp/config"
	platformapi "github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	servicenowclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/servicenow"
	slackclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/slack"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	platformmetrics "github.com/evoelsewhere/keelgate/backend/internal/platform/metrics"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/servicenowmcp"
	"github.com/evoelsewhere/keelgate/backend/internal/slackmcp"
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

	logger.Info(ctx, "Slack MCP starting", logging.Field{Key: "version", Value: smc.Current.App.Version})

	metrics, err := platformmetrics.Setup(ctx, smc.Current.Metrics, res, smc.Current.Observability.ServiceName, logger)
	if err != nil {
		return fmt.Errorf("setup metrics: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), smc.Current.Metrics.ShutdownTimeout())
		defer cancel()
		metrics.Shutdown(shutdownCtx, logger)
	}()

	srv := slackmcp.NewServer(slackclient.NewWebClient(logger), smc.Current.Slack.APIURL)
	apiServer := platformapi.NewAPI(ctx, logger)
	apiServer.SetMetricsMiddleware(metrics.Middleware())
	httpSrv := apiServer.Server(
		ctx,
		smc.Current.Server.HTTPPort,
		smc.Current.Server.BasePath,
		mw.MiddlewareChain(mw.TracingMiddleware(), mw.LoggingMiddleware(logger)),
		slackmcp.NewController(srv, logger),
		servicenowmcp.NewController(servicenowmcp.NewServer(servicenowclient.NewClient(logger)), logger),
	)

	serverErr := make(chan error, 1)
	go func() {
		logger.Info(ctx, "Starting HTTP server", logging.Field{Key: "addr", Value: httpSrv.Addr})
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()
	metrics.Start(ctx, logger)

	// A server that cannot listen stops the process, and Compose restarts it.
	select {
	case err := <-serverErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	logger.Info(ctx, "Shutting down keelgate-slack-mcp...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), smc.Current.ShutdownTimeout())
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Error(ctx, "HTTP server forced shutdown", logging.Field{Key: "error", Value: err.Error()})
	}
	metrics.StopServer(shutdownCtx, logger)
	logger.Info(ctx, "Slack MCP shutdown complete")
	return nil
}

func initObservability(ctx context.Context, logger logging.Logger) (func(), *resource.Resource, error) {
	shutdown, res, err := observability.Setup(ctx, observability.Config{
		ServiceName:     smc.Current.Observability.ServiceName,
		ServiceVersion:  smc.Current.App.Version,
		Environment:     config.Environment(),
		ShutdownTimeout: smc.Current.ShutdownTimeout(),
		Logger:          logger,
	})
	if err != nil {
		return nil, nil, err
	}
	return func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), smc.Current.ShutdownTimeout())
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
