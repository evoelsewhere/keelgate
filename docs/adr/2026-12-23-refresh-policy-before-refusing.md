# Refresh the Policy Bundle Before Refusing

**Status:** Accepted
**Date:** 2026-12-23
**Deciders:** Keelgate maintainers
**Technical Story:** OpenSpec change `fresh-grant-fixes`

## Context

Each enforcement point decides on the policy bundle it has cached: the in-process evaluator of a service, and the egress gateway's evaluator. Both poll the policy service, every 3 to 60 seconds depending on the service. A grant written between two polls does not exist for that enforcement point. An agent's first run is the plain case: its grants are written moments before its first `tools/list` and model call, so it sees no MCP tools and the model call is refused with `deny:no_matching_grant`. A new personal access token is refused the same way.

The policy service rebuilds its bundles as soon as a grant or role is written. Only the enforcement point's copy is old.

## Options

1. **Poll faster.** Shortens the window and does not close it, and multiplies the polls of every service for every tenant.
2. **Delay the run start** until the gateways have polled. Slows every run, and helps only runs.
3. **Push bundles** from the policy service to the enforcement points. A new channel to authenticate, deliver on and monitor.
4. **Ask before refusing.** An enforcement point that is about to refuse first has the policy service confirm that its copy is current.

## Decision

Option 4.

- A refusal is not made on a bundle the policy service last confirmed more than one second ago. The enforcement point asks for the bundle, and decides again if it changed.
- Requests of one tenant that wait at the same time share one request to the policy service. One tenant is asked at most once a second because of refusals, and a failed try counts.
- The request has 2 seconds and does not end when the request that started it ends. When it fails, the earlier refusal stands and the failure is logged.
- Every poll sends the revision it holds as `If-None-Match`. The policy service answers `304` for an unchanged bundle, which confirms the copy without a download or a compile.
- An allowed request asks nothing.

The rule is `policy.RefusalRefresh`. `engine.Check`, `engine.Query` when it leaves a candidate out, and the egress gateway's `TenantPolicies.Decide` apply it. `engine.Scopes` applies it when the caller sets `ScopesInput.Current`, which the egress gateway does before it refuses a host with several connections.

## Consequences

- A grant is in force on the first request that needs it. The poll intervals stay.
- Removal is unchanged: a removed grant or role takes effect at the next poll, or earlier if a refusal refreshes the bundle.
- A tenant whose callers are often refused costs one conditional request a second per enforcement point.
- A refusal takes up to 2 seconds longer while the policy service does not answer.
- The policy service rebuilds after the write returns. A request that arrives before the rebuild ends is refused, and the next one a second later asks again.
- With more than one policy-service replica, only the replica that took the write rebuilds at once. A refresh that reaches another one sees the grant after that replica's next rebuild, within `bundle.rebuildIntervalSecs` (5 seconds).
- Creating a personal access token checks its scopes through `engine.Scopes` without `Current`, so a scope granted within the identity service's poll interval is still refused there.
