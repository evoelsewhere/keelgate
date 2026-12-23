# Runtime topology

keelgate runs on one host. The platform services, Postgres, Redis and the ingress run as Compose services on the `keelgate-control` network, and `keelgate-agents` starts agent and sandbox containers on one internal network per tenant. A container on a tenant network has no route out. The enforcement proxy is its only way to the platform and the internet. [Docker runtime](../adr/2026-12-15-docker-runtime.md) records the decision.

![Runtime topology](../diagrams/runtime-topology.svg)

## Networks

| Network | Holds | Route out |
| --- | --- | --- |
| `keelgate-control` | Platform services, Postgres, Redis, the ingress, `keelgate-agents` | Through `keelgate-egress` only for the services that call the internet |
| `keelgate-egress` | The enforcement proxy and the services that call the internet (inference gateway, skills service, Slack MCP) | Yes |
| `keelgate-engine` | `keelgate-agents` and the socket proxy | No (internal) |
| `keelgate-t-<id>` | One tenant's agent and sandbox containers | No (internal) |

The engine marks a network `internal` when it has no gateway, so a container on it can reach other containers on that network and nothing else. The enforcement proxy is attached to the control network, the egress network and every tenant network. It answers on the tenant network under the names of the platform services an agent calls, such as `inference-gateway`. For anything outside the platform the harness uses `HTTPS_PROXY`, and the proxy opens the connection. See the [enforcement proxy](egress-gateway.md).

## Services

- **Ingress.** HAProxy terminates TLS and routes by host and path: the console host to the frontend, the API host (`api.<host>` unless `KEELGATE_API_HOST` names another) to the platform services.
- **Platform services.** Identity, policy, the inference, tool and egress gateways, the agent control plane, triggers, the event spine and skills. They share Postgres and Redis. The `migrate` service applies every service's migrations before the others start.
- **`keelgate-agents`.** It owns agent types and runs, and it starts and removes containers through the [runtime interface](agent-execution.md#runtime-interface). It is the only workload that reaches the container engine, and it does so through a socket proxy that forwards the container, network, volume and image calls and refuses the rest.
- **Tenant containers.** The agent containers (an unbound pool and the ones bound to an agent type) and the per-run sandbox containers. Neither holds a credential or a mounted socket.

## Declared resources

Tenants, agents, models, roles and the other declared kinds are files. `keelgate apply` reads a directory and applies each file through the platform's own APIs as a system principal. It also writes the tenant registry that identity, the policy service, triggers and events read. See [declarative resources](../guides/declarative-resources.md).

## Supported engines

Docker Engine, Docker Desktop with the WSL2 backend and rootless Podman run the same bundle. `keelgate-agents` checks the engine at start and refuses to run agents when a capability is missing. See [Deploy keelgate](../guides/deployment.md#what-the-engine-check-covers).

## See also

- [Identity](identity.md), [Policy](policy.md), [Connectivity](connectivity.md)
- [Agent execution](agent-execution.md), [Sandboxes](sandboxes.md)
- [Event spine](event-spine.md)
