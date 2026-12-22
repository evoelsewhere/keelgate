# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. The Postgres tests run in WSL; the command is in the hand-over message.

## 1. Callbacks

- [x] 1.1 Add tests that call the event, state, summary, provision-sandbox, sandbox and environments callbacks as a sandbox of the same run, as a sandbox of another run (`sandboxAgentCtx`), and as an agent with no instance kind. Verify that they fail today with 200 or 204
- [x] 1.2 Refuse every instance kind but `agent` in `AuthorizeAgentCallback` and verify that the tests of 1.1 and `TestInternalCallbacks_RejectUnauthorizedAgents` pass
- [x] 1.3 Add a table test over the allowed and refused transitions of the state callback. Verify that `active` to `pending`, to `starting` and to an unknown state fail today with 204
- [x] 1.4 Refuse the other transitions with 400 and verify that the test of 1.3 passes, with the run's state unchanged after each refusal
- [x] 1.5 Add an amendment to `docs/adr/2026-06-04-keelgate-agents-authorization-model.md` that says which instance kind may call back and why, and verify that its links resolve

## 2. Reaper

- [x] 2.1 Add Postgres tests: an idle run of 1 hour stays, an idle run past 24 hours and 30 minutes completes, a queued run of 1 hour at its agent's total stays, a run with no `not_before` fails. Verify that the first and third fail today
- [x] 2.2 Change `ReapStaleRuns` and its callers and verify that the tests of 2.1 and every `TestPostgres_Reap*` pass
- [x] 2.3 Bring the mock repository in line, change `TestStartReaper_MarksStaleIdleRunCompleted` to the new limit, and add a service test for an idle run inside its limit. Verify that `go test ./internal/agents -run Reap` passes
- [x] 2.4 Correct the comment on `StaleRunTimeout` and add an amendment to `docs/adr/2026-05-11-run-and-session-lifecycle.md` for the idle and pending rules. Verify that both say what the code does

## 3. Queue order

- [x] 3.1 Add a Postgres test where older runs are released every round and a run of another agent becomes due. Verify that it fails today
- [x] 3.2 Order the claim by `not_before`, then `created_at`, and verify that the test of 3.1 and every `TestPostgres_Claim*` pass
- [x] 3.3 Generate a migration with `make migrate-create service=keelgate-agents name=run_queue_due_order` that replaces `idx_runs_pending` with an index on `(not_before, created_at)`. Verify with `make migrate-lint`, and with `migrate up` on the test database

## 4. Messages

- [x] 4.1 Add tests for `SendMessage` to an idle run: the instance returns an error, the instance has no session, the caller has gone away, the session reports first. Add one for an active run. Verify that the first two fail today
- [x] 4.2 Undo the transition as the design says and verify that the tests of 4.1 and every `TestSendMessage_*` pass
- [x] 4.3 Add a handler test that a missing session answers 409 and verify that it passes

## 5. Checks

- [x] 5.1 `go vet ./...` and `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/agents/... ./cmd/keelgate-agents/...` report nothing
- [x] 5.2 `go test ./internal/agents ./cmd/keelgate-agents/... ./cmd/migrate/...` passes, except `TestRenderCapabilitiesBrief_SandboxFolder` on Windows
- [x] 5.3 The Postgres tests of `internal/agents` pass
