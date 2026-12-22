# Proposal

## Why

The first run of a new agent fails. It was proven on a running stack, three times out of three: a run started right after its agent was created gets no MCP tools, and its model call is refused with `deny:no_matching_grant`. The same happened after `keelgate apply` changed an agent's model. The run page then shows a policy error or an answer without tools for an agent whose settings are right.

Each enforcement point decides on its own copy of the policy bundle. The model gateway, the tool gateway and the egress gateway load it every 30 seconds, the enforcement proxy every 30 to 60. A grant written in between does not exist for them. A new personal access token is refused for the same time.

The change touches **what can it access**. Nothing is allowed that the current grants do not allow.

## What Changes

- Before an enforcement point refuses a request because no grant matches, it asks the policy service whether its copy is still current. If it is not, it loads the new one and decides again.
- It asks at most once per second and tenant. When the policy service does not answer in time, the refusal stands.
- A poll that finds nothing new no longer downloads the bundle.

## Capabilities

### New Capabilities
- `policy-freshness`: how soon a new grant counts.

### Modified Capabilities

None.

## Impact

- `backend/internal/platform/policy`, `backend/internal/egressgw`, `backend/internal/toolgateway`.
- `docs/guides/policy-and-roles.md`, a new ADR.
