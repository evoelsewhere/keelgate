# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. The Postgres tests run in WSL; the command is in the hand-over message.

## 1. Webhook deliveries

- [x] 1.1 Add service tests for a failing trigger list and a failing transaction: `Ingest` returns an error, and a retry queues one fire for a trigger with dedupe on. Verify that they fail today
- [x] 1.2 Add Postgres tests: a failure in the fan-out leaves no delivery, and one refused fire leaves the delivery, the other fire and a `dropped` outcome. Verify that the first fails today
- [x] 1.3 Split the fan-out into prepare and store as the design says and use it for ingest, the repeat path and the webhook replay. Verify that the tests of 1.1 and 1.2 and every `TestIngest_*` and `TestRedeliver*` pass
- [x] 1.4 Order both trigger list queries by id and verify it with a Postgres test
- [x] 1.5 Add a handler test that a storage failure answers 500 and a repeat answers 200, and verify that it passes
- [x] 1.6 Run the replay of an event through the same transaction shape as `HandleEvent` and verify it with a Postgres test in which the fan-out fails

## 2. Waiting fires

- [x] 2.1 Add worker tests: a fire whose trigger cannot be read stays claimed with no outcome, and one whose trigger does not exist is dropped. Verify that the first fails today
- [x] 2.2 Drop only for `ErrTriggerNotFound` and verify that the tests of 2.1 pass
- [x] 2.3 Add a Postgres test that queues fields with a NUL character, and tests for a coalescing key and a join key that hold one. Verify that they fail today
- [x] 2.4 Clean the fields in `Admit` and verify that the tests of 2.3 pass

## 3. Schedules

- [x] 3.1 Add tests for a new schedule, a changed one and one that was enabled again, each with and without `catch_up`. Verify that they fail today
- [x] 3.2 Bound the search for missed minutes by the last change and verify that the tests of 3.1 pass
- [x] 3.3 Add a scheduler test for an every-minute schedule after downtime, with the order of the fires when it catches up. Verify that it fails today
- [x] 3.4 Reconcile on every pass, before the current minute, and verify that the test of 3.3 and every `TestScheduler_*` pass
- [x] 3.5 Add a test in which admission fails for a tick and the next pass finds the minute missed. Verify that it fails today, then store the tick in one transaction and verify that it passes

## 4. Replay limit

- [x] 4.1 Change `TestPostgres_CountRedeliveries` to hold sender repeats and replays, and verify that it fails today
- [x] 4.2 Count only rows with `fired_by` and verify that the test passes

## 5. Docs and checks

- [x] 5.1 Correct the comments that describe the old order in `service_ingest.go`, and add an amendment to `docs/adr/2026-06-20-extended-trigger-types.md`. Verify that both say what the code does
- [x] 5.2 `go vet ./...` and `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/triggers/... ./cmd/keelgate-triggers/...` report nothing
- [x] 5.3 `go test ./internal/triggers ./cmd/keelgate-triggers/...` passes, and so do the Postgres tests of `internal/triggers`
