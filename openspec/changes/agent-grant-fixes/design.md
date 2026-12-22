# Design

## Context

`UpdateAgentType` writes the grant in the background for an API edit and before the row for a declared one. `ApplyAll` writes the grants of active agents once, at startup. `provision` in `runtime.go` writes a grant from the copy its caller holds.

## Decisions

### One lock per agent for its configuration and its grant

`WithGrantLock(ctx, agentID, fn)` in the repository takes a transaction-scoped advisory lock with its own key, `agent-grant/<id>`, and waits for it. It is not the agent lock. The scaler and the scheduler take that one to bind instances and must not wait for the policy service.

Every write of a grant runs under it, and reads the agent inside it. The lock order is agent lock, then grant lock.

A version check on the row was rejected. It answers an extra 409 to a person whose edit does not conflict with the other, and it does not order the grant writes.

### An edit writes the grant first, then the row

This is what a declared edit does today, now for both. Under the lock: read the agent, check and apply the request, write the grant when `grantAffected`, save the row. A failed grant write fails the edit with an error that wraps a new sentinel, and the handler answers 503 with a code of its own. The comment in the code gives the latency as the reason for the background write. The policy service is on the same host, so an edit waits for a few milliseconds.

When the save fails after the grant was written, the grant is ahead of the row. The pass below corrects it.

All reads and checks of the edit move into the lock. An agent in state `deleting` is refused with `ErrConflict`.

### The grant is synced from the row

`syncGrant(ctx, agentID)` takes the lock, reads the agent, returns when it is deleting or deleted, and calls `EnsureAgentGrant`. These callers use it in place of their own copy: the environment edit, the startup pass, the run scheduler's `ProvisionMissing`, and the pass. Environment edits stay in the background, because one environment can have many agents.

`DeleteAgentType` holds the lock while it removes the grant. A sync that was first has its grant removed. A sync that comes later reads `deleting`.

### A pass each minute

A loop lists the active agents, syncs each, logs a failure and goes on. It reads the connection registry fresh, so it also covers defect 5, a policy service that lost a grant, and a crash between the grant and the row. `ensureAgentGrant` makes no write when nothing differs. Its "up to date" log line becomes debug.

A watch on `connections.json` was rejected. It covers one cause of seven.

### A failed delete is an error

`deleteStaleGrants` tries every grant and returns the joined errors. The new grant exists by then, so the agent keeps working.

### Interrupted creations

The pass also takes agents that are in `provisioning` since before this process started. It provisions each and moves it to `active` under the grant lock. A failure leaves the agent as it is for the next pass. It is not deleted, as a failure right after the creation is, because the policy service may still be starting.

`provisionAgentTypeAsync` takes the lock for its grant and its state change, and stops when the agent is no longer in `provisioning`.

## Risks

- The lock holds one database connection during a call to the policy service. The client's timeout bounds it, and only edits of the same agent wait.
