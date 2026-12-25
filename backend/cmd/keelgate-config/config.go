// Command keelgate-config applies declarative resource files: `keelgate apply
// <dir>`. It reads a directory of manifests (apiVersion, kind, metadata, spec),
// validates them, resolves the references between them and calls the owning
// services' declared-item endpoints as the SYSTEM principal config. It deletes
// the items the directory no longer declares, and renders the files the
// services read for the kinds that have no endpoint.
//
// `keelgate sync-console` is config-sync: it projects the resources created in
// the console.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"
)

// Command names.
const (
	cmdApply    = "apply"
	cmdValidate = "validate"
	// cmdSyncConsole runs until it is stopped and takes no directory: it reads keelgate-agents.
	cmdSyncConsole = "sync-console"
)

// options are the command line and environment of one run.
type options struct {
	command string
	dir     string

	out string
	// platformOut is a second directory for the platform settings file, for a service that does not mount the registry.
	platformOut string
	secretsDir  string
	prune       bool
	allowEmpty  bool
	watch       bool
	poll        time.Duration
	resync      time.Duration
	retries     int
	retryDelay  time.Duration

	agentsURL, triggersURL, policyURL, inferenceURL, skillsURL, identityURL string
	token, tokenFile                                                        string
	platformMCP                                                             stringMap
	keelgateMCP                                                             string
}

// stringMap is a repeatable key=value flag.
type stringMap map[string]string

func (m *stringMap) String() string { return fmt.Sprint(map[string]string(*m)) }

func (m *stringMap) Set(v string) error {
	k, val, ok := strings.Cut(v, "=")
	if !ok || k == "" {
		return fmt.Errorf("%q is not provider=endpoint", v)
	}
	if *m == nil {
		*m = stringMap{}
	}
	(*m)[k] = val
	return nil
}

// Defaults are the service addresses of the Compose bundle. Each includes the
// service's base path, which the declared-item endpoints sit under. The identity
// client adds its own, so that address has none.
const (
	defaultAgentsURL    = "http://agents:8080"
	defaultTriggersURL  = "http://triggers:8097/api/v1"
	defaultPolicyURL    = "http://policy-service:8083/api/v1"
	defaultInferenceURL = "http://inference-gateway:8081/v1"
	defaultSkillsURL    = "http://skills-service:8098"
	defaultIdentityURL  = "http://identity:8080"
	defaultOut          = "/etc/keelgate/config"
)

var errUsage = errors.New("usage")

const usage = `usage: keelgate-config apply [flags] <dir>
       keelgate-config validate <dir>
       keelgate-config sync-console [flags]

apply reads the manifests under <dir>, applies them through the services, deletes
the items the directory no longer declares and renders the files services read.
With --watch it applies again when a file changes, and on a timer. A directory
that declares nothing is refused while tenants are in service: --allow-empty
applies it, which removes them all.

validate loads the directory and reports every problem, and contacts no service.

sync-console reads the resources created in the console from keelgate-agents and
projects them beside those of the files, until it is stopped. It seals their
credentials with KEELGATE_SECRETS_ENCRYPTION_KEY.

A flag with a variable in brackets also reads that environment variable.
`

// parse reads the command line. Errors go to stderr.
func parse(args []string, getenv func(string) string, stderr io.Writer) (*options, error) {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return nil, errUsage
	}
	o := &options{command: args[0]}
	if o.command != cmdApply && o.command != cmdValidate && o.command != cmdSyncConsole {
		fmt.Fprint(stderr, usage)
		return nil, fmt.Errorf("%w: unknown command %q", errUsage, o.command)
	}
	env := func(name, def string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return def
	}
	// A flag replaces the variable's endpoint for its provider and keeps the others.
	if err := o.addPlatformMCP(getenv("KEELGATE_CONFIG_PLATFORM_MCP")); err != nil {
		return nil, fmt.Errorf("%w: KEELGATE_CONFIG_PLATFORM_MCP: %w", errUsage, err)
	}
	fs := flag.NewFlagSet("keelgate-config "+o.command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.out, "out", env("KEELGATE_CONFIG_OUT", defaultOut), "directory the files services read are written to [KEELGATE_CONFIG_OUT]; empty writes none")
	fs.StringVar(&o.platformOut, "platform-out", env("KEELGATE_CONFIG_PLATFORM_OUT", ""), "second directory sync-console writes the platform settings to, for a service that must not read the registry [KEELGATE_CONFIG_PLATFORM_OUT]")
	fs.StringVar(&o.secretsDir, "secrets", env("KEELGATE_CONFIG_SECRETS_DIR", ""), "directory of Secrets no manifest declares: <namespace>/<name>/<key> files [KEELGATE_CONFIG_SECRETS_DIR]")
	fs.BoolVar(&o.prune, "prune", env("KEELGATE_CONFIG_PRUNE", "true") != "false", "delete the items the directory no longer declares [KEELGATE_CONFIG_PRUNE]")
	fs.BoolVar(&o.allowEmpty, "allow-empty", env("KEELGATE_CONFIG_ALLOW_EMPTY", "") == "true", "apply a directory that declares nothing, which removes every tenant [KEELGATE_CONFIG_ALLOW_EMPTY]")
	fs.BoolVar(&o.watch, "watch", env("KEELGATE_CONFIG_WATCH", "") == "true", "apply again when a file changes [KEELGATE_CONFIG_WATCH]")
	fs.DurationVar(&o.poll, "poll", 2*time.Second, "how often --watch looks for a change")
	fs.DurationVar(&o.resync, "resync", 5*time.Minute, "how long --watch waits before it applies again without a change")
	fs.IntVar(&o.retries, "retries", 3, "extra passes for a resource that waits for a reference to become ready")
	fs.DurationVar(&o.retryDelay, "retry-delay", 2*time.Second, "pause between those passes")
	fs.StringVar(&o.agentsURL, "agents-url", env("KEELGATE_AGENTS_URL", defaultAgentsURL), "keelgate-agents base URL [KEELGATE_AGENTS_URL]")
	fs.StringVar(&o.triggersURL, "triggers-url", env("KEELGATE_TRIGGERS_URL", defaultTriggersURL), "keelgate-triggers base URL [KEELGATE_TRIGGERS_URL]")
	fs.StringVar(&o.policyURL, "policy-url", env("KEELGATE_POLICY_URL", defaultPolicyURL), "policy-service base URL [KEELGATE_POLICY_URL]")
	fs.StringVar(&o.inferenceURL, "inference-url", env("KEELGATE_INFERENCE_URL", defaultInferenceURL), "inference-gateway base URL [KEELGATE_INFERENCE_URL]")
	fs.StringVar(&o.skillsURL, "skills-url", env("KEELGATE_SKILLS_URL", defaultSkillsURL), "skills-service base URL [KEELGATE_SKILLS_URL]")
	fs.StringVar(&o.identityURL, "identity-url", env("KEELGATE_IDENTITY_URL", defaultIdentityURL), "identity base URL: issues the config token and sweeps account links [KEELGATE_IDENTITY_URL]")
	fs.StringVar(&o.tokenFile, "token-file", env("KEELGATE_CONFIG_TOKEN_FILE", ""), "file holding the config platform token, read on every call [KEELGATE_CONFIG_TOKEN_FILE]")
	fs.StringVar(&o.token, "token", env("KEELGATE_CONFIG_TOKEN", ""), "the config platform token [KEELGATE_CONFIG_TOKEN]")
	fs.Var(&o.platformMCP, "platform-mcp", "provider=endpoint of the MCP server keelgate runs for an integration provider (repeatable) [KEELGATE_CONFIG_PLATFORM_MCP, comma-separated]")
	fs.StringVar(&o.keelgateMCP, "keelgate-mcp", env("KEELGATE_CONFIG_KEELGATE_MCP", ""), "endpoint of keelgate's own MCP server, registered for every tenant unless a file declares it; empty registers none [KEELGATE_CONFIG_KEELGATE_MCP]")
	if err := fs.Parse(args[1:]); err != nil {
		return nil, fmt.Errorf("%w: %w", errUsage, err)
	}
	if err := o.check(fs.NArg(), stderr); err != nil {
		return nil, err
	}
	o.dir = fs.Arg(0)
	return o, nil
}

// addPlatformMCP sets each provider=endpoint of the comma-separated list, "" for none.
func (o *options) addPlatformMCP(list string) error {
	if list == "" {
		return nil
	}
	for entry := range strings.SplitSeq(list, ",") {
		if err := o.platformMCP.Set(strings.TrimSpace(entry)); err != nil {
			return err
		}
	}
	return nil
}

// check refuses flags and a number of arguments that do not fit the command.
func (o *options) check(args int, stderr io.Writer) error {
	switch {
	case o.command == cmdSyncConsole && args != 0:
		fmt.Fprint(stderr, usage)
		return fmt.Errorf("%w: sync-console takes no directory", errUsage)
	case o.command == cmdSyncConsole && o.out == "":
		return fmt.Errorf("%w: sync-console needs --out", errUsage)
	case o.command != cmdSyncConsole && args != 1:
		fmt.Fprint(stderr, usage)
		return fmt.Errorf("%w: give one directory", errUsage)
	}
	if o.watch && o.command == cmdValidate {
		return fmt.Errorf("%w: validate does not watch", errUsage)
	}
	if o.command != cmdValidate && o.token != "" && o.tokenFile != "" {
		return fmt.Errorf("%w: set --token or --token-file, not both", errUsage)
	}
	return nil
}

// exitCode maps an error to the process exit code: 2 for a command line
// problem, 1 for anything else.
func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		return 2
	default:
		return 1
	}
}
