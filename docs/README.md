# Documentation

Use this index to find keelgate's concepts, guides, architecture, reference, contributor docs and decision records.

## Concepts

Learning about keelgate.

- [Runs and sessions](concepts/runs-and-sessions.md): what a run is, how it starts, its states and how to steer it.
- [Sandboxes](concepts/sandboxes.md): the isolated containers agents provision for compute, and the environments and images behind them.
- [Identity](concepts/identity.md): agent identity, and the difference between autonomous and delegated agents.
- [Graders](concepts/graders.md): how keelgate scores an agent's ended runs against fixed questions, and what the verdicts mean.
- [Connectivity](concepts/connectivity.md): how agents reach models, MCP servers and external systems without holding credentials.
- [Events](concepts/events.md): the durable record of what happens in a tenant, and how triggers and agents read it.

## Guides

Tasks for platform teams running keelgate.

- [Deployment](guides/deployment.md): install keelgate on one host with Docker Compose.
- [Tenants](guides/tenants.md): onboard a tenant so its team can sign in and get their own workspace.
- [Register an inference provider](guides/register-inference-provider.md): connect the platform to upstream inference providers and offer models to agents.
- [Register an MCP server](guides/register-mcp-server.md): give agents and humans governed access to a set of tools.
- [Register a skill marketplace](guides/register-skill-marketplace.md): publish a GitHub repository of agent skills to a tenant's Catalogs page.
- [Add skills](guides/add-skills.md): import skills from a plugin marketplace or a repository, or upload them.
- [Use plugins](guides/use-plugins.md): what each harness uses of a plugin, its options, hooks and servers, and what a repository brings along.
- [Register a connection](guides/register-connection.md): give agents access to an external system without holding its credentials.
- [Connect GitHub, Slack, Plane, GitLab and Atlassian](guides/integrations.md): declare an integration that provides a system's events, credentials, tools and account links.
- [OAuth clients](guides/oauth-clients.md): configure clients that authenticate users against keelgate.
- [Policy and roles](guides/policy-and-roles.md): configure roles, grants and route access.
- [Create a Grader](guides/create-a-grader.md): score an agent's runs and read the grades.
- [Declarative resources](guides/declarative-resources.md): define virtual models, environments, agents, integrations, trigger sources, triggers, Graders and roles as files in Git.

## Architecture

The [architecture overview](../ARCHITECTURE.md) explains the platform as a whole. These pages cover the moving parts behind each concept.

### Agent execution

- [Agent execution](architecture/agent-execution.md): the runtime interface, the container pool, scaling, warm and cold agents, and the session-manager.
- [Sandboxes](architecture/sandboxes.md): the sandbox container, how commands reach it, run volumes and recovery.

### Identity

- [Identity](architecture/identity.md): human and workload identity, OIDC, instance identity by network address, sessions and platform tokens.

### Events

- [Event spine](architecture/event-spine.md): how events are recorded, relayed, streamed to readers and fired on by triggers.

### Policy

- [Policy](architecture/policy.md): the authorisation model and where policy is enforced.
- [Policy plane](architecture/policy-plane.md): the policy services, bundles and request path.

### Connectivity

- [Connectivity](architecture/connectivity.md): the request path for MCP calls and connections.
- [Inference gateway](architecture/inference-gateway.md): model-provider routing and the OpenAI- and Anthropic-compatible APIs.
- [MCP tool gateway](architecture/mcp-tool-gateway.md): tool discovery, policy enforcement and execution.
- [Enforcement proxy](architecture/egress-gateway.md): attribution, policy and just-in-time credential injection for every agent request.

[Runtime topology](architecture/runtime-topology.md) maps these onto the host's services and networks.

## Reference

- [Event types](reference/events.md): the event catalog and the attributes every event carries.
- [Skill sources API](reference/skill-sources.md): the routes that import, upload, update and remove skills.
- [Secrets](reference/secrets.md): secret sources, projection and rotation responsibilities.
- [Telemetry configuration](reference/telemetry.md): the observability settings for logs, traces and exporters.

## Contributing

People working on keelgate itself start with [CONTRIBUTING.md](../CONTRIBUTING.md).

- [Local development](contributing/local-development.md): set up the development environment and work against the local stack.
- [Troubleshooting](contributing/troubleshooting.md): diagnose common failures in the local environment.
- [Code organisation](code-organization.md): binaries, ports, feature packages, dependency boundaries and repository structure.
- [Backend golden path](contributing/backend-golden-path.md): add a backend feature from storage through to its HTTP API.
- [Configuration](contributing/configuration.md): typed service configuration and environment overlays.
- [Observability](contributing/observability.md), [logging](contributing/logging.md) and [tracing](contributing/tracing.md): instrumenting keelgate's services.
- [Frontend testing](contributing/frontend-testing.md): run and write frontend tests.
- [Frontend documentation](../frontend/docs/README.md): Hades, component placement, state patterns and frontend conventions.
- [Agent development guide](../AGENTS.md): the machine-enforced coding rules used by development agents.

## Decision records

keelgate uses a PRD to agree the problem and scope, then an ADR to record the technical decision before significant implementation begins.

- [Product requirements](prd/README.md): accepted requirements and feature scope.
- [Architecture decisions](adr/README.md): the technical decisions and their consequences.
- [PRD template](prd/template.md) and [ADR template](adr/template.md): starting points for new records.

ADRs are named `YYYY-MM-DD-kebab-slug.md` and cited by slug. Bug fixes and minor changes do not require a PRD or ADR. The full workflow is in [CONTRIBUTING.md](../CONTRIBUTING.md).
