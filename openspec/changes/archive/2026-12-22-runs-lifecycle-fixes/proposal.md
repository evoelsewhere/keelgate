# Proposal

## Why

Six defects end healthy runs, leave runs stuck, or let a sandbox act as the platform. Each was proven on commit `be08c11` with a test that fails today. The tests ran against `internal/agents`; those marked Postgres ran against a real database.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A sandbox can call the platform's callbacks for any run of its agent. | A request with the identity of the sandbox of `run-2` pushed an event into `run-1` (204), read `run-1`'s sandbox endpoint and `exec_token` (200), and set `run-1` to `failed` (204). |
| 2 | A callback can set any state. | `active` to `pending`, `active` to `starting` and `active` to `bogus` all answered 204 in the unit test. On Postgres the last one is a 500 from the check constraint. |
| 3 | An idle run ends after 30 minutes, whatever idle timeout its agent has. | Postgres: a run idle for 1 hour, of an agent with `idle_timeout_secs` 7200, was set to `completed` by the reaper. |
| 4 | A run that waits for its agent's concurrency total fails after 30 minutes. | Postgres: a run queued for 1 hour behind an agent with `max_concurrent_runs` 1 was set to `failed`. |
| 5 | A message that does not reach the agent leaves the run `active` with no turn. | With a session-manager that refuses the message, `SendMessage` returns an error and the run stays `active`. The silence reaper fails it as `run_stalled` 15 minutes later. |
| 6 | Old runs that cannot start keep newer runs of other agents from being tried. | Postgres: with 4 free slots and 4 older runs that are released each round, a run of another agent was not claimed in 5 rounds. |

Defect 1 is a security hole. A sandbox runs untrusted code, and a delegated agent's runs belong to different people, so one person's sandbox could run commands in another person's sandbox.

Defects 3 and 4 contradict accepted decisions: "Why the reaper does not touch `idle`" in Run & Session Lifecycle (`docs/adr/2026-05-11-run-and-session-lifecycle.md`), and "stays `pending` with no time limit" in Demand-Driven Agent Scaling (`docs/adr/2026-11-09-demand-driven-agent-scaling.md`).

The change touches **who is this agent** and **what can it access**: a callback is accepted only from the agent's own instance. How an agent connects does not change.

## What Changes

- The run callbacks refuse every caller that is not an agent instance, a sandbox of the same run included.
- The state callback accepts only the transitions a session can make, and answers 400 to any other.
- The reaper leaves an idle run to its session. It ends one only when the run has been idle longer than the longest idle timeout an agent can set.
- The reaper leaves a queued run to the scheduler. It still fails a run that was recorded and never queued.
- A message the agent did not take returns the run to `idle`. When the session is gone, the run ends and the caller gets the same 409 as for any ended run.
- The scheduler tries runs in the order they became due, so a released run goes behind the runs that waited longer for their next try.

## Capabilities

### New Capabilities
- `run-lifecycle`: when a run is queued, tried, idle and ended by the platform.
- `run-callbacks`: which callers may report on a run, and what they may report.

### Modified Capabilities

None.

## Impact

- `backend/internal/agents`: callback authorization, the state callback, `ReapStaleRuns`, `ClaimPendingRuns`, `SendMessage`.
- `backend/cmd/keelgate-agents/migrations`: the index that serves the claim.
- `docs/adr/2026-05-11-run-and-session-lifecycle.md` and `docs/adr/2026-06-04-keelgate-agents-authorization-model.md`: an amendment each.
- No change to a request or response the portal reads. A run that used to end early now stays `idle` or `pending`.

## Out of Scope

- The run event stream (`GET /api/v1/runs/{id}/events`). `chat-event-stream-fixes` covers it.
- The agent harness inside the session-manager container shares that container's identity, so it can still call back for other runs of its own agent. Closing that needs an identity per run and an ADR.
- The start budget and the number of start attempts.
