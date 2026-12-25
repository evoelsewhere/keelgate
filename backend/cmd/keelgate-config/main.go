package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/declared"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/apply"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// Errors of a run.
var (
	// ErrNotApplied is a run that loaded the directory and left something
	// unapplied: a resource waits, was refused, or failed.
	ErrNotApplied = errors.New("not every resource was applied")
	// ErrNoToken is a missing credential for the services.
	ErrNoToken = errors.New("no platform token: set --token, --token-file or --identity-url")
)

func main() { os.Exit(realMain()) }

// realMain runs the command and returns its exit code, after its deferred calls.
func realMain() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	if err != nil && !errors.Is(err, errUsage) {
		fmt.Fprintln(os.Stderr, "keelgate-config:", err)
	}
	return exitCode(err)
}

// run executes one command line.
func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	o, err := parse(args, getenv, stderr)
	if err != nil {
		return err
	}
	logger := logging.NewLoggerWithOutput(stderr)
	var secrets manifest.SecretStore
	if o.secretsDir != "" {
		secrets = manifest.DirSecrets{Root: o.secretsDir}
	}
	if o.command == cmdValidate {
		set, loadErr := manifest.LoadDir(o.dir, secrets)
		if loadErr != nil {
			return fmt.Errorf("load %s: %w", o.dir, loadErr)
		}
		fmt.Fprintf(stdout, "%d resources in %s are valid\n", len(set.Resources), o.dir)
		return nil
	}

	token, err := tokenSource(o, logger)
	if err != nil {
		return err
	}
	if o.command == cmdSyncConsole {
		return syncConsole(ctx, o, token, logger, stdout)
	}
	rec := apply.New(apply.Options{
		Clients: apply.Clients{
			Agents:    declared.NewClient(o.agentsURL, token, logger),
			Triggers:  declared.NewClient(o.triggersURL, token, logger),
			Policy:    declared.NewClient(o.policyURL, token, logger),
			Inference: declared.NewClient(o.inferenceURL, token, logger),
			Skills:    declared.NewClient(o.skillsURL, token, logger),
		},
		OutDir: o.out, Prune: o.prune, AllowEmpty: o.allowEmpty, PlatformMCP: o.platformMCP, KeelgateMCP: o.keelgateMCP,
		SweepLinks: sweepLinks(o, token, logger, ""),
		Retries:    o.retries, RetryDelay: o.retryDelay, Logger: logger, Out: stdout,
	})
	if o.watch {
		return rec.Watch(ctx, o.dir, apply.WatchOptions{Poll: o.poll, Resync: o.resync, Secrets: secrets, SecretsDir: o.secretsDir})
	}
	rep, err := rec.ReconcileDir(ctx, o.dir, secrets)
	if err != nil {
		return err
	}
	if !rep.OK() {
		return ErrNotApplied
	}
	return nil
}

// syncConsole projects the resources created in the console until ctx ends.
func syncConsole(ctx context.Context, o *options, token declared.TokenSource, logger logging.Logger, stdout io.Writer) error {
	box, err := secretbox.Load()
	if err != nil {
		return err
	}
	agents := declared.NewClient(o.agentsURL, token, logger)
	rec := apply.New(apply.Options{
		Clients: apply.Clients{Triggers: declared.NewClient(o.triggersURL, token, logger)},
		OutDir:  o.out, Prune: true, PlatformMCP: o.platformMCP,
		Origin: declarative.OriginConsole, Box: box,
		SweepLinks: sweepLinks(o, token, logger, declarative.OriginConsole),
		Retries:    o.retries, RetryDelay: o.retryDelay, Logger: logger,
	})
	fmt.Fprintln(stdout, "projecting the resources created in the console")
	go watchPlatformSettings(ctx, o, token, logger)
	return rec.WatchConsole(ctx, apply.SyncOptions{Poll: o.poll, Resync: o.resync, Fetch: agents.ConsoleResources})
}

// tokenSource returns the credential for the services: a fixed token, a file
// read on every call so a rotation reaches a long --watch run, or the platform
// token identity issues to this instance.
func tokenSource(o *options, logger logging.Logger) (declared.TokenSource, error) {
	switch {
	case o.token != "":
		return func(context.Context) (string, error) { return o.token, nil }, nil
	case o.tokenFile != "":
		return func(context.Context) (string, error) {
			b, err := os.ReadFile(o.tokenFile)
			if err != nil {
				return "", fmt.Errorf("read the token file: %w", err)
			}
			tok := strings.TrimSpace(string(b))
			if tok == "" {
				return "", fmt.Errorf("the token file %s is empty", o.tokenFile)
			}
			return tok, nil
		}, nil
	case o.identityURL != "":
		return identityclient.NewClient(o.identityURL, logger).SelfTokenSource(), nil
	}
	return nil, ErrNoToken
}

// sweepLinks returns the account link sweep identity serves for one origin, or
// nil without an identity address.
func sweepLinks(o *options, token declared.TokenSource, logger logging.Logger, origin string) func(context.Context, string, []apply.IntegrationRef) error {
	if o.identityURL == "" {
		return nil
	}
	identity := identityclient.NewClient(o.identityURL, logger)
	return func(ctx context.Context, tenantID string, keep []apply.IntegrationRef) error {
		bearer, err := token(ctx)
		if err != nil {
			return err
		}
		refs := make([]identityclient.IntegrationRef, 0, len(keep))
		for _, k := range keep {
			refs = append(refs, identityclient.IntegrationRef{Name: k.Name, UID: k.UID})
		}
		return identity.SweepIntegrationLinks(ctx, bearer, tenantID, origin, refs)
	}
}
