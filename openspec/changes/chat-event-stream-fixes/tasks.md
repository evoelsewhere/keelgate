# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`.

## 1. The hub

- [x] 1.1 Add `PubSub` tests: a full subscriber is closed for a recorded event, keeps running for a streamed one, a second subscriber gets everything, and `cancel` after the close does not panic. Verify that the first fails today
- [x] 1.2 Add a handler test with a slow writer: the stream ends, and a resume with the last id delivers the missing events once. Verify that it fails today
- [x] 1.3 Close the full subscriber as the design says and verify that the tests of 1.1 and 1.2 pass

## 2. Lifetime

- [x] 2.1 Add handler tests for the token expiry, the lifetime, the revocation, the heartbeat and the first comment, beside those of `run_stream_test.go`. Verify that they fail today
- [x] 2.2 Reuse `streamDeadline`, `runStreamHeartbeat` and `mw.RevokedSince` in `handleStreamEvents` and verify that the tests of 2.1 pass
- [x] 2.3 Use `openSse` and `proxySse` in `frontend/src/app/api/agents/runs/[runId]/events/route.ts`, and add a test that `Last-Event-ID` and an upstream 404 pass through. Verify with `pnpm vitest run --config vitest.config.integration.ts` on that file

## 3. Event types

- [x] 3.1 Add handler tests for a type with a line break, an empty one, one of 65 characters and `tool_progress`. Verify that the first three fail today
- [x] 3.2 Refuse a type that is not a plain name with 400 and verify that the tests of 3.1 pass

## 4. Recorded text on live streams

- [x] 4.1 The UI team makes `use-run.ts` replace streamed text with the recorded text, with tests for both reconnect cases and for a message sent in the middle of a paragraph. Verify that `ui-lead` reports it committed
- [ ] 4.2 After 4.1, and after `session-manager-fixes`, let the event loop of the session-manager send the `text_block` of a message in the middle of a paragraph. Verify with a test that it follows the queued pieces and precedes the message, and that a stuck push does not hold the request past its context
- [ ] 4.3 Send `text_block` to live streams, remove `replayOnlyEventTypes`, and correct the comments in `sessionmanager/events.go` and `pubsub.go`. Verify with a handler test that a live stream receives it with its id

## 5. Order and reconnect

- [x] 5.1 Add a test for two recorded events at once. `zz_order_test.go.txt` in the team's `logic-tools` folder holds the proof. Verify that it fails today
- [x] 5.2 Hold a lock per run around storing and sending, in every place that does both. Verify that the test of 5.1 passes and that no lock stays behind
- [x] 5.3 Start the stream with `retry: 1000` and verify it in the handler test of the first comment

## 6. Docs and checks

- [ ] 6.1 Amend `docs/adr/2026-05-11-agent-event-streaming-protocol.md` (backpressure, `text_block`, lifetime, types) and verify that it says what the code does
- [ ] 6.2 `go vet ./...`, `GOOS=linux go vet ./internal/agents/...` and `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/agents/...` report nothing
- [ ] 6.3 `go test ./internal/agents` passes, and `pnpm tsc --noEmit` reports nothing
