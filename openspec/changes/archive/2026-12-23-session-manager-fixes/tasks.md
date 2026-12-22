# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. Each group starts with tests that must fail before the fix. `internal/agents/sessionmanager` builds on Linux only: run its tests in WSL, and more than once, since most of them are about order.

## 1. State reports on the server

- [x] 1.1 Add `internal/agents` tests: an end reported from `idle` on an `active` run, an end reported from `active` on an `idle` run, a repeated report, and a report on a terminated run. Verify that the first three fail today
- [x] 1.2 Extend `TransitionRunState` and verify that the tests of 1.1 pass, and that a repeated report records no second event

## 2. Repeated reports

- [x] 2.1 Add notifier tests against a test server for each row of the table in the design, for the order of two events across an outage, and for an outage that is longer than the limit. Use short waits. Verify that those that expect a repeat fail today
- [x] 2.2 Add the repeat to the notifier and verify that the tests of 2.1 pass
- [x] 2.3 Add a test that a close during an outage returns, and that the final report still goes out. Verify that it passes

## 3. Starts

- [x] 3.1 Add registry tests: a message during another session's start, a close during a start, two starts of one run where the first succeeds and where it fails, a drain during a start, and a start that never becomes ready. Verify that the first two fail today
- [x] 3.2 Move the start out of the lock, add its limit, and verify that the tests of 3.1 pass

## 4. Stop and close

- [x] 4.1 Add registry tests: `CloseAll` during a user stop, and `Close` between `beginResume` and the swap. Verify that both fail today
- [x] 4.2 Fix `beginResume` and the abandoned resume, and verify that the tests of 4.1 pass

## 5. Idle timer

- [x] 5.1 Add a test that takes a message while the drain waits in a report and the idle time ends, 50 times, and one with a rearm queued before a message. Verify that they fail today
- [x] 5.2 Separate the signals, decide the close under the lock, and verify that the tests of 5.1 pass

## 6. Docs and checks

- [x] 6.1 Amend `docs/adr/2026-05-11-run-and-session-lifecycle.md` and verify that its table of reports says what the code does
- [x] 6.2 `GOOS=linux go vet ./...` and `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/agents/... ./cmd/session-manager/...` report nothing
- [x] 6.3 In WSL, `go test -count=3 ./internal/agents/sessionmanager` and `go test ./internal/agents ./cmd/session-manager/...` pass
