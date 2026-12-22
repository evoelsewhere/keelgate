# Identity

Every principal in keelgate has one verifiable identity. People authenticate through their tenant's OIDC provider. An agent or sandbox container is identified by the network address it holds on its tenant network, which `keelgate-agents` records before the container starts. The enforcement proxy turns that address into a platform token, so an agent never holds a secret of its own.

![Identity](../diagrams/identity.svg)

```mermaid
sequenceDiagram
    autonumber
    participant C as agent or sandbox container
    participant P as enforcement proxy
    participant R as keelgate-agents (registry)
    participant ID as identity
    participant S as platform service
    C->>P: request, no credential
    P->>R: lookup (tenant network, source address)
    R-->>P: instance: tenant, agent type, run, kind
    P->>ID: POST /v1/exchange/instance
    ID-->>P: platform token (15 min)
    Note over P: cache by instance generation, refresh before expiry
    P->>S: request + Authorization: Bearer <token>
```

## Why the address is enough

A tenant network is internal and is created for one tenant. A container's address on it is fixed before the container starts, and `keelgate-agents` records the address, the tenant, the agent type and the run in the `runtime_instances` table. The containers run without `NET_RAW` and `NET_ADMIN`, so one cannot send a packet from another's address. The proxy trusts the source address of a connection because nothing else can use it. A request from an address the registry does not hold is denied.

The registry changes on every bind and remove, and each change publishes an event, so the proxy refreshes a cached entry as soon as an instance changes. Only `keelgate-agents` can write the registry.

People and agents share one principal model. A person can [delegate](../concepts/platform-tokens.md#delegation) to an agent, and a delegated request is allowed only when both the agent's grants and the person's live access cover it.

## Instance kinds

| Kind | Identity | What it can do |
| --- | --- | --- |
| Pool | None until bound | An unbound pool container gets no agent token. It holds no grants |
| Agent | The agent type's principal | Call the platform with the agent type's grants |
| Sandbox | The agent type's principal, with the run | Make requests as the agent, attributed to the run |

Binding a pool container to an agent type updates its registry row, and the proxy then exchanges it for the agent's token. Only `keelgate-agents` binds an instance. See [agent execution](agent-execution.md#pool-and-binding).

## Control-plane components

A platform service proves itself with a credential file that Compose mounts as a secret. It sends the credential to `identity` and receives a short-lived system token. The `keelgate apply` command presents the same kind of credential and acts as the `config` system principal.

## Grading principal

Each tenant has a service principal `grader:<tenant>` that `keelgate-agents` uses to call the decision model when it grades a run. `keelgate-agents` asks `identity` for a short-lived service token over `POST /identity/internal/service-token`, authenticated by its component credential. `identity` accepts the call only for that tenant's own grading principal. The principal's grant covers `inference:invoke` and the models the tenant's Graders use. See [run grading](agent-execution.md#run-grading).

## Integration account links

Identity stores the link between a person and an account in GitHub, Slack, Plane, GitLab or Atlassian in `integration_account_links`, keyed by tenant, integration and the outside user id. A person links an account through an OAuth sign-in at the outside system. The outside system redirects to the console's `/api/integration-links/callback`, and the console calls identity with the person's session token. Identity completes the link only for the person who started it, reads the account with the returned token and discards the token. A Slack integration with email matching also stores a match for a sender whose confirmed Slack email equals one tenant member's identity provider email.

Identity reads each integration's sign-in client from the integrations registry that `keelgate apply` writes, and the client secret and bot token from the integration secrets next to it. `keelgate-triggers` resolves the sender of an integration's delivery through `POST /identity/internal/integration-links/resolve`. The delivery and the run record the matched person, and the run keeps the trigger principal as `created_by`. No authorization, visibility or budget rule reads the match. Removing an integration removes its links.

ADRs: [unified-identity-model](../adr/2026-03-05-unified-identity-model.md), [docker-runtime](../adr/2026-12-15-docker-runtime.md), [agent-cold-tier](../adr/2026-11-22-agent-cold-tier.md), [integration-account-links-and-run-attribution](../adr/2026-12-01-integration-account-links-and-run-attribution.md).
