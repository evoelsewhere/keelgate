# Proposal

## Why

The session-manager runs the sessions of an agent's runs and reports to keelgate-agents. Six defects make one run hold up the others, or leave a run in a state its session never had. Each was proven with a test that fails today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | One session that starts slowly blocks every run of the instance. | A message to a running session waited for as long as another session took to start. The registry stays locked during the start. The start waits for the harness to connect its MCP servers and has no time limit after the first step, so a harness that hangs blocks the instance for good. |
| 2 | One lost report leaves an ended run open. | The report "idle" failed once. The session then ended and reported a change from `idle`, the platform still had `active`, and it answered 409. The run stayed `active` with no session until the reaper failed it. |
| 3 | A state report is sent once. | keelgate-agents answered 503 once, as it does while it restarts. The report that the run had completed was dropped. |
| 4 | A recorded event is sent once. | The same 503 dropped a `message_complete`. The transcript never gets the answer. |
| 5 | A run that a drain deadline cuts off during a user stop does not end. | The session went on to its resume: it reported `idle`, started a new harness on an instance that was shutting down, and never reported the end. The run read `idle` in place of `failed`. |
| 6 | A message is lost when it arrives as the idle time ends. | The session took the message and answered 202. In 10 of 20 tries it then closed as idle, because the timer and the message were both ready and one was picked at random. |

The ADR says that state writes "must not be silently dropped", which defects 2 and 3 do.

The change touches **who is this agent**: the state and the record of a run are what its session did.

## What Changes

- A session starts without holding up the others, and a start has a time limit.
- keelgate-agents accepts a repeated state report, and an end from either live state.
- The session-manager repeats a state report or a recorded event while keelgate-agents is away.
- A session closed during a user stop ends its run and is not resumed.
- A message always wins over the idle timer.

## Capabilities

### New Capabilities
- `agent-sessions`: how a session starts, ends, and reports its state and events.

### Modified Capabilities

None.

## Impact

- `backend/internal/agents/sessionmanager`: the registry, the drain loop, the notifier.
- `backend/internal/agents`: `TransitionRunState`.
- `docs/adr/2026-05-11-run-and-session-lifecycle.md`: an amendment.
- No configuration change. The callback route accepts more than before.

## Out of Scope

- Events that streamed pieces carry. They are replaced by the recorded text and may be dropped.
- keelgate-agents away for longer than the time limit. The report is then lost and logged, and the reaper ends the run.
- Files of ended runs in the workspace volume. They stay until the instance is removed, as the ADR says.
