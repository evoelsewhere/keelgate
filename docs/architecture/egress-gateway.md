# Enforcement proxy

The `egress-gateway` binary is the enforcement proxy. Every request from an agent or sandbox container passes through it. The proxy attributes the request by source address, authorizes it, attaches the platform token for a platform service or injects a just-in-time credential for an external system, and forwards it. The agent never handles a credential.

![Enforcement proxy](../diagrams/egress-gateway.svg)

## Per-request steps

1. **Attribute.** The proxy resolves the source address to an instance through the registry in `keelgate-agents`. A request from an address the registry does not hold is denied and logged.
2. **Authorize.** The proxy evaluates the tenant's policy in-process, on the request, the attributed principal and the route. It loads each tenant's bundle from `policy-service` with its own component token on the tenant's first request, polls it every 30 to 60 seconds and keeps the last good bundle. It fails closed when the bundle, the token or the registry is unavailable, and a tenant with no bundle is denied. A stopped proxy leaves the agent with no route at all.
3. **Forward.**
   - For a platform service, the proxy sets `Authorization: Bearer <platform token>` and forwards. It obtains the token from the instance's cached exchange at `identity`.
   - For an external host, the proxy runs the connection path below.

A harness reaches a platform service by name on its tenant network: the proxy answers there as `inference-gateway`, `tool-gateway` and the other services an agent calls. For an external host the harness uses `HTTPS_PROXY` and the proxy opens a CONNECT tunnel.

## Two-layer authorization

An outbound call to an external system is authorized twice. The proxy first checks the destination at `egress:<host>:connect` and opens the tunnel only when the principal holds it. It then authorizes `connection:<name>:<action>` against the matched tenant connection before it uses the connection.

## Credential brokering

Once authorized, the proxy mints a scoped, short-lived credential or a static secret for the destination and injects it on the outbound leg: a GitHub App installation token, a Kubernetes bearer token or an API key. It strips the platform token first. The agent never sees the injected credential, and the upstream system stays the authority on what it permits. A host with no matching connection falls through to passthrough and gets no credential. Reachability was already gated at `egress:<host>:connect`.

## Connections

An external system is a tenant `Connection`: an adapter, a host and a secret. `keelgate apply` registers it and the proxy reads the registry. Adapters are the credential mechanisms: `github_app`, `kubernetes`, `apikey` and `slack_bot`. A `github_app` connection exists only as the child of a GitHub `Integration`, and a `slack_bot` connection only as the child of a Slack `Integration`. A connection with no `Integration` owner stays out of the registry. The `apikey` adapter injects a static secret for exactly the connection's declared host, in one to eight configurable headers.

## Minted tokens for keelgate components

The admin listener serves `POST /api/v1/internal/connections/{name}/token` to the tool gateway and `keelgate-triggers` alone. It mints a token from the connection of an `Integration`. The tool gateway sends it to the MCP server that the same `Integration` projects, and `keelgate-triggers` uses it to write feedback to the item that started a run. The listener is on the control network only, and the ingress does not route the path.

- The endpoint returns 404 for a connection the tenant does not have and 403 for a connection no `Integration` owns.
- A request may name `permissions`, such as `{"statuses": "write"}`. The GitHub App adapter asks GitHub for those permissions alone.
- Each caller mints only what it uses, and the endpoint refuses anything else with 403. The tool gateway mints `github_app` connections with their whole ceiling. `keelgate-triggers` mints `slack_bot` connections, and `github_app` connections only with a non-empty `permissions` drawn from `statuses`, `issues` and `pull_requests` at `write`.
- It returns 409 when the adapter cannot mint a standalone token, a requested permission is above the connection's `permissions` ceiling, or the upstream refuses the permissions.
- The GitHub App adapter caches each token until one minute before it expires. The egress path never returns that token.
- The `slack_bot` adapter returns the bot token with no expiry. It serves no host and refuses every agent request.
- Agent calls to slack.com never reach a `slack_bot` connection.
- The proxy logs the caller, the tenant, the connection, the integration and the expiry of each mint, and never the token.

## ADRs

[docker-runtime](../adr/2026-12-15-docker-runtime.md), [jit-credential-brokering-egress-gateway](../adr/2026-06-06-jit-credential-brokering-egress-gateway.md), [connection-scope-qualifiers](../adr/2026-07-22-connection-scope-qualifiers.md), [credential-aware-outbound-gateway](../adr/2026-03-05-credential-aware-outbound-gateway.md), [integrations-contract-and-projection](../adr/2026-12-01-integrations-contract-and-projection.md), [integration-feedback](../adr/2026-12-05-integration-feedback.md).

## See also

- [Connectivity](connectivity.md) for the connector call sequence.
- [Identity](identity.md) for how the proxy knows who is calling.
