# Proposal

## Why

The chat page follows a run through `GET /api/v1/runs/{id}/events`. Eight defects make it show a wrong conversation or keep it open too long. Each was proven with a test that fails today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A slow browser never gets a recorded event. | The stream buffers 64 events and drops what does not fit. After 80 text pieces and one `message_complete`, the open stream never delivered the answer and stayed open, so the browser had no reason to ask for it. |
| 2 | A pushed event can forge other events. | `{"type":"x\nid: 999\nevent: run_state", ...}` was accepted with 204. The type is written into the stream as it is, so its line breaks start new fields. A session-manager could show a false run state, or move the browser's resume point past real events. |
| 3 | The stream outlives its token. | It was still open 950 ms after the token expired. |
| 4 | The stream outlives a revoked token. | It was still open one second after its token was put on the blocklist. A person whose access was removed keeps reading the conversation. |
| 5 | A paragraph shows twice after a reconnect. | The portal streamed "Let me look.", lost the connection, and got the recorded paragraph on the resume. It showed "Let me look." twice. |
| 6 | The end of an answer is lost after a reconnect. | The portal streamed "The answer", lost the connection, and got the recorded "The answer is 42.". It kept "The answer". |
| 7 | The stream of a quiet run breaks every five minutes. | The stream sends nothing while a run is idle. Node's `fetch`, which the portal's server uses, cut a silent response after 308 seconds with `UND_ERR_BODY_TIMEOUT`. |
| 8 | Two recorded events can arrive in the wrong order. | An event is stored and then sent, without a lock. With two pushes at once the stream got event 2 before event 1. A reader that lost its connection between the two resumed after 2 and never got 1. |

Defects 5 and 6 exist today for any dropped connection. The fixes of 1, 3 and 4 close streams on purpose, so they need the fix of 5 and 6 first.

The change touches **what can it access**: a stream ends with the access of the person who reads it. How the person is identified does not change.

## What Changes

- A stream that cannot take a recorded event is closed. The browser resumes after the last event it got.
- The recorded events of one run are stored and sent one at a time.
- A stream ends when its token expires or is revoked, and after an hour at most. A quiet stream sends a comment every 30 seconds.
- A pushed event with a type that is not a plain name is refused.
- A stream asks the browser to reconnect after one second.
- The recorded text of a paragraph is sent to live streams too, and it replaces the pieces streamed before it.

## Capabilities

### New Capabilities
- `run-event-stream`: what a reader of a run's live events receives, how it resumes, and when it ends.

### Modified Capabilities

None.

## Impact

- `backend/internal/agents`: `pubsub.go`, the event stream handler and the push handler.
- `frontend/src/app/api/agents/runs/[runId]/events/route.ts` uses the shared stream proxy.
- The chat page's `use-run.ts`, which the UI team changes in the same change.
- `docs/adr/2026-05-11-agent-event-streaming-protocol.md`: an amendment.

## Out of Scope

- More than one keelgate-agents replica. The hub is in memory, as the ADR decided.
- Text pieces that were lost with a connection. The recorded paragraph replaces them.
