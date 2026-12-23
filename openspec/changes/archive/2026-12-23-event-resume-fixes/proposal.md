# Proposal

## Why

Two streams lose events without a sign, both proven with tests.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | The run feed of `keelgate-agents` skips events. | Until it has seen its first run event, a dropped feed opens again at the current end of the log. Run changes during the gap reach no open page. A restart of `keelgate-events` or the end of the feed's token on a quiet install is enough. |
| 2 | A reader of `/v1/events/stream` or `/api/v1/runs/stream` that drops before its first event cannot resume. | No id was sent yet, so it opens again at the current end. Event 2 of 3 was lost in the test. |

The change does not touch identity, access or credentials.

## What Changes

- A stream that starts at the current end of the log first sends its position as an id.
- The run feed keeps this position and always opens again from it.

## Capabilities

### New Capabilities
- `event-stream-resume`: where a dropped event stream continues.

### Modified Capabilities

None.

## Impact

- `backend/internal/keelgateevents`, `backend/internal/platform/clients/events`, `backend/internal/agents` (`run_stream.go`).
- The ADRs of the event spine and of the run list stream, and `docs/architecture/event-spine.md`.
