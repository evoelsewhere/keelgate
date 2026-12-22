# Design

## Context

All fixes are in `backend/internal/agents`. The ADRs that govern them are listed in the proposal.

## Decisions

### Callback authorization reads the instance kind

`RunService.AuthorizeAgentCallback` compares `token.ClaimInstanceKind` with `agentsclient.InstanceKindAgent`. The claim comes from the registry row behind the caller's address (`internal/identity/principal_extractor.go`), so a sandbox cannot choose it. The check is an allowlist: a missing or unknown kind is refused.

Only the session-manager's notifier calls `/internal/runs`. `keelgate-shell` and `keelgate-runtime-mcp` call the session-manager, so no sandbox client breaks.

The policy bundle also allows `/internal/runs/` for every instance. It stays as it is: the bundle cannot see which run a path names without parsing it, and the service must hold on its own.

### Allowed transitions are a table in the service

A small table next to `TransitionRunState` holds the pairs from the spec. A pair outside it returns a new sentinel, which the handler maps to 400. `Transition` itself stays open, because the scheduler and terminate use other pairs.

### The reaper tells queued from never queued by `not_before`

A run gets `not_before` when it is queued, and a worker never claims a run without one. So the reaper takes a `pending` run only when `not_before IS NULL`. A run held by a dead worker is released by `ReclaimStaleRunClaims`, not by the reaper.

An idle run is measured against `maxIdleTimeoutSecs` plus the stale window. The value is a parameter of `ReapStaleRuns`, so the SQL holds no number. The other option, reading each agent's timeout in SQL, was rejected: a trigger's timeout and the install default would have to be resolved in SQL as well, and the session already owns the timer.

### A failed message undoes only what it did

`SendMessage` sets `idle` to `active` before it forwards the message. That order stays, for the reason in Run Activity Events (`docs/adr/2026-09-29-run-activity-events.md`). When the forward fails and this call made the transition:

- `sessionmanager.ErrSessionNotFound`: transition `active` to `completed` and return `ErrRunNotAcceptingMessages`. The session that ended reports from `idle`, which no longer matches, so nobody else would end the run.
- any other error: transition `active` to `idle` and return the error.

Both use a context without the caller's cancellation. A conflict means the session reported first, and is not an error.

A request that timed out may still have been delivered. The run then reads `idle` during that turn. The turn's own end and the next message set it right, and the alternative is a healthy run that fails after 15 minutes.

### The claim orders by `not_before`

`ORDER BY q.not_before, q.created_at`. A released run gets a later `not_before`, so it moves behind the runs already due. The partial index on pending runs changes from `(created_at)` to `(not_before, created_at)` in a new migration.

## Risks

- Runs that ended after 30 idle minutes now live for their configured timeout, so an agent with a long timeout holds memory for longer. That is what the setting asks for.
- A run can wait for hours behind its agent's total. The run list shows it as pending, and terminate works on it.
