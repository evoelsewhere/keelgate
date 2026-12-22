# Proposal

## Why

Two defects after a turn was stopped, both proven with tests.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A stop by a person is recorded as a stop by the loop guard. | The guard decides to pause, but the turn has just ended. Nothing is stopped, yet the mark for the guard stays. The next stop by a person gets the reason `guardrail`. The error `loop_detected` is recorded although the run was not paused. |
| 2 | A run whose session cannot go on after a stop looks idle for a day. | When the harness exits on a stop and cannot be started again, or had no session yet, the session is removed and no end is reported. The next message is refused with 409 and only then the run ends, as completed. Without a message it stays idle for 24 h 30 min. |

The change does not touch identity, access or credentials.

## What Changes

- The guard marks and records a pause only when it stopped a turn.
- A session that cannot continue after a stop ends its run as failed, with the reason.

## Capabilities

### New Capabilities

None.

### Modified Capabilities
- `agent-sessions`: the reason of a stop, and the end of a session that cannot continue.

## Impact

- `backend/internal/agents/sessionmanager`, and the ADR of the run and session lifecycle.
