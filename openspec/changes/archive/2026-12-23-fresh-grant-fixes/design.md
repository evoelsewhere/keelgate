# Design

## Decisions

### A refusal is checked against the current bundle

`engine.Check` in `platform/policy` and `TenantPolicies.Decide` in `egressgw` both evaluate a cached bundle. When the result is a refusal and the bundle was last confirmed more than a second ago, they refresh the bundle of this tenant and evaluate once more.

- Requests of one tenant that wait at the same time share one refresh.
- The refresh has its own limit of 2 seconds. It does not end when one of the waiting requests ends.
- A failed refresh counts as a try, so that an unreachable policy service is asked once per second and not by every request. The earlier refusal is returned, and the failure is logged.
- An allowed request pays nothing. A refused one pays one small request in the control network.

Find out which other entry points can hide a new grant: `tools/list` decides once per session, so a tool that is missing there is missing for the whole session. If it uses `Query` or `Scopes`, they need the same rule. A list that is legitimately filtered for most callers would then ask once per second and tenant, which is fine.

### The refresh asks with the revision it has

The policy service answers 304 for a known `ETag`, and the client of the proxy uses it. The engine sends none and downloads the whole bundle each time. It now sends it.

### The poll intervals stay

They decide how soon a removed grant stops counting, and this is documented. Revoked tokens are refused at once by the list of revoked tokens.

### Rejected

- Polling every few seconds everywhere. The first seconds of a new agent would still fail, and `tools/list` is read in the first of them.
- Letting the start of a run wait until all enforcement points have the grant. `keelgate-agents` does not know them.
- Pushing bundles. It needs a channel to every enforcement point, for the same result.
