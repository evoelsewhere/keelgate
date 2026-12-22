# Proposal

## Why

The egress proxy is the only way out of a tenant network. It knows each caller by its network address, checks policy and adds credentials. A review found eight defects. Each was proven with a test that fails today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A sandbox can reach the platform's own networks. | With an open egress grant, a tunnel to an address on one of the proxy's own networks connects. Those networks hold Postgres, Redis, the internal APIs and the containers of other tenants. The proxy refuses only loopback, unspecified and link-local addresses. |
| 2 | A new container can get the identity of the previous one. | A lookup was in flight when the address changed hands. Its old answer was stored after the change, so the new container acted as the old agent for up to 30 seconds. |
| 3 | One client that hangs up fails the next request. | The token fetch uses the request's context. A canceled fetch counts as a failure, and the next request of the same healthy container gets the error. |
| 4 | The delegation cache grows without end. | A container asked for 5000 invented `/run/<id>` paths. A day later all 5000 entries are still in memory. |
| 5 | A tunnel that sends one way is closed while it is active. | Each direction has its own idle time. A download longer than ten minutes loses its other half. |
| 6 | The answer to a `HEAD` request is malformed. | `Content-Length` is dropped and a chunked body follows, although `HEAD`, 204 and 304 have none. |
| 7 | A new certificate authority may never be used. | A request that started before a reload stores the transport of the old authority after the reload. Every later request uses it. |
| 8 | A Kubernetes token with a line break fails every call. | The header becomes invalid. The other adapters trim the secret and refuse an empty one. |

The change touches **who is this agent** (2, 3), **what can it access** (1) and **how does it connect** (4 to 8).

## What Changes

- The proxy refuses client-chosen targets inside any network it is attached to, next to the addresses it refuses today. Other private addresses stay allowed.
- An identity lookup that started before an address change is not stored.
- Token fetches do not depend on the client that started them.
- Delegation entries are dropped when idle, and a container can hold a limited number.
- A tunnel is idle only when both directions are.
- Answers without a body have no body framing.
- The transport cache is keyed by the authority as well as the connection.
- The Kubernetes adapter trims its token and refuses an empty one.

## Capabilities

### New Capabilities
- `egress-proxy-targets`: which addresses a sandbox can reach through the proxy.
- `egress-proxy-identity`: how the proxy keeps the identity, tokens and delegations of each container.
- `egress-proxy-relay`: how the proxy passes traffic and credentials to the outside system.

### Modified Capabilities

None. No spec covers this area yet.

## Impact

- `backend/internal/egressgw/`, `backend/internal/identityproxy/`, `backend/internal/credentials/adapters/k8sbearer/` and `backend/cmd/egress-gateway/`.
- `docs/adr/2026-06-06-jit-credential-brokering-egress-gateway.md` and `docs/adr/2026-12-15-docker-runtime.md` get an amendment on refused targets.
- An operator who attached an own service to one of the platform's networks can no longer reach it from a sandbox. It must be reachable on another address.
- No migration, no API change.

## Out of Scope

- The Docker host itself and the rest of the local network. A tenant with an open egress grant can still reach them, because self-hosted systems live there. The report names this for the owner to decide.
- The policy that decides on egress grants.
