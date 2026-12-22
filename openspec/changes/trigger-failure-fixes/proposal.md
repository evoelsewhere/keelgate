# Proposal

## Why

A trigger's failures are shown on the Triggers page and in its delivery history. Two defects hide them. Both were proven with a test that fails today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A trigger with automatic pause turned off looks healthy however often it fails. | After three failed starts its `consecutive_failures` was 0. The portal reads that number to mark a trigger that needs attention. |
| 2 | A replay of a manual fire is accepted although it was not queued. | With the queue failing (`connection refused`), the replay answered 202. Nothing was queued and no run starts. A first manual fire answers 500 in the same case. |

Five statements in the trigger ADRs also differ from the code, which is right in each case.

The change touches **who is this agent** only through its record: what became of a fire must be visible.

## What Changes

- Failures are counted for every trigger. The setting decides only whether the trigger is paused.
- A replay of a manual fire that cannot be queued answers 500 and leaves no delivery that reads as accepted.
- The five ADR statements are corrected.

## Capabilities

### New Capabilities
- `trigger-failures`: how a trigger's failures are counted and when a replay is accepted.

### Modified Capabilities

None.

## Impact

- `backend/internal/triggers`: `service_dispatch.go`, `service_fire.go`.
- `docs/adr`: `2026-06-20-extended-trigger-types.md`, `2026-10-13-*`, `2026-10-19-*`.
- `consecutive_failures` of a trigger with automatic pause turned off can be above 0. The response has the same shape.

## Out of Scope

- A trigger that gets automatic pause turned on while its count is at the threshold. Its next failure pauses it, which is what the setting says.
- Two replays at the same moment, which can pass the limit of 10 by one or two.
