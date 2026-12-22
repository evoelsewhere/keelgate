# Design

## Context

The proxy's dialers have a `Control` function that sees the address after name resolution. It refuses loopback, unspecified and link-local addresses. The proxy is attached to the control network, the egress network and, while it runs, to each tenant network.

## Decisions

### Refuse the subnets of the proxy's own interfaces

The guard reads the interface addresses when it dials and refuses a target inside any of their subnets.

- A configured list of subnets was considered. Compose picks the subnets, and tenant networks come and go, so a list would be wrong sooner or later.
- Refusing all private addresses was considered. ADR `2026-10-22-mcp-server-static-credentials` rejected that, because self-hosted systems have private addresses.
- Reading interfaces costs little next to a dial, so there is no cache that could miss a new network.
- When the interfaces cannot be read, the dial is refused.

The guard applies to targets that a client names: tunnels and intercepted requests. Calls that the proxy makes to platform services use their own clients and keep working. The implementer must confirm this for each user of `RefuseLocalTarget` and of the upstream transport.

Tests inject the list of subnets. Existing tests that dial a local test server need the same injection, because the guard must not have a switch in production code.

### Detect a change during a lookup

The cache keeps a counter that each `removed` and `bound` change raises. A lookup notes the counter before it starts and stores its answer only when the counter is the same. A change also forgets the lookup in flight, so the next request does not join it.

A counter for each address was considered. It must be kept after the entry is gone, so it would grow. One counter for the cache costs a repeated lookup now and then.

### Fetch tokens on a detached context

A fetch keeps the values of the request's context, drops its cancellation and has its own timeout. A client that leaves gets no answer, and the result still serves the others.

### Bound the delegation cache

Idle entries are removed the way instance tokens are today. A container may hold 64 delegation entries. At the limit, the entry that was used longest ago is dropped. Dropping one only costs a new fetch.

## Risks

- A sandbox that uses a service on a platform network stops working. Nothing in the bundle does this.
