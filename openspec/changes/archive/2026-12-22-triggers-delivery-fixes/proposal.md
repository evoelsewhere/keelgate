# Proposal

## Why

Triggers promise that an acknowledged fire always starts and that a missed schedule leaves a record (`docs/adr/2026-06-20-extended-trigger-types.md`, Decisions 2 and 5). Seven defects break these promises. Each was proven on commit `be08c11` with a test that fails today; those marked Postgres ran against a real database.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A webhook is acknowledged although its fire was not queued. | With the trigger list failing (`connection refused`), `Ingest` returned `accepted` and queued nothing. The delivery and the queue rows are also written in separate transactions, so a crash between them has the same result. The sender's retry is then a duplicate, which starts nothing for a trigger with dedupe on. |
| 2 | A scheduled tick is lost when the database fails after its delivery is recorded. | With admission failing once, the tick's second attempt queued 0 fires, because the minute was already taken. |
| 3 | A queued fire is dropped when its trigger cannot be read for a moment. | A claimed fire, with one failed `GetTrigger`, left the queue with the outcome `dropped` and the reason "trigger no longer available". |
| 4 | A new schedule gets missed fires from before it existed. | A `*/5` schedule created now got 12 `missed` deliveries for the hour before. With `catch_up` on it queued 12 runs at once. |
| 5 | An every-minute schedule never records a missed fire. | After an hour of downtime, one tick of a `* * * * *` trigger recorded 1 delivery, for the current minute. The scheduler looks for missed minutes only when the trigger is not due, and this one is always due. |
| 6 | A payload with a NUL character cannot be queued. | Postgres: `unsupported Unicode escape sequence (SQLSTATE 22P05)`. JSON allows `\u0000`, so such a delivery is acknowledged and its fire is dropped. |
| 7 | A sender's own retries use up the replay limit. | Postgres: 10 provider retries and no replay counted as 10 replays, which is the limit, so an operator could not replay the delivery once. |

The change does not touch how a trigger's runs are identified or what they may access. It keeps the audit record complete, which **who is this agent** depends on: every fire is recorded with what became of it.

## What Changes

- A webhook delivery, its outcomes and its queued fires commit together. When they cannot be stored, the sender gets a 500 and its retry is handled as a first arrival.
- The same holds for a scheduled tick, a repeated webhook and a replay.
- A fire whose trigger cannot be read stays in the queue. It is dropped only when the trigger does not exist.
- The scheduler looks for missed minutes on every pass, and only from the last change of the trigger on.
- NUL characters are removed from the values a fire stores, as they already are from stored text.
- Only replays that a person asked for count toward the replay limit.

## Capabilities

### New Capabilities
- `trigger-deliveries`: when a delivery is acknowledged, what is stored with it, and how it is replayed.
- `trigger-schedules`: which minutes of a schedule fire or are recorded as missed.

### Modified Capabilities

None.

## Impact

- `backend/internal/triggers`: ingest, fan-out, replay, the scheduler, the worker's dispatch and two queries.
- `docs/adr/2026-06-20-extended-trigger-types.md`: an amendment.
- A webhook sender can now get a 500 where it got a 202. No request or response the portal reads changes.

## Out of Scope

- What happens to a fire when keelgate-agents refuses the run or is down. The delivery shows it as failed, as the ADR decided.
- Two replays at the same moment can pass the limit of 10 by one or two.
- A manual fire. It already returns 500 when it could not be queued.
