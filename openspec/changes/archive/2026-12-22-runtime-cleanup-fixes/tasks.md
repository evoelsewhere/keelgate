# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`.

## 1. Sandboxes of ended runs

- [x] 1.1 Add service tests: a run that ends during the provisioning, and a removal that fails once. Verify that they fail today
- [x] 1.2 Add a Postgres test for the query: ended, deleted, idle and active runs, a `lost` row, and a run of another tenant. Verify that it lists the ended and deleted ones only
- [x] 1.3 Add the query and the sweep to the reaper, and verify that the tests of 1.1 and 1.2 pass
- [x] 1.4 Add driver tests: `DeleteSandbox` removes a row without a container and returns a failed removal. Verify that they fail today, then fix it and verify that they pass

## 2. Failed removals

- [x] 2.1 Add driver tests: a removal that fails once, a pool instance whose start and removal fail, and a drain in progress that a second pass leaves alone. Verify that the first two fail today
- [x] 2.2 Add the driver step and the ids of running removals, set `draining` in `removeNow`, and verify that the tests of 2.1 pass
- [x] 2.3 Call the step at the start of each scaler pass and verify it with a scaler test, one in which the step fails and the agents are still scaled

## 3. Control attachments

- [x] 3.1 Add driver tests: a proxy that lost its networks is attached to each at its address and aliases, an attached one causes no call, and a missing container does not stop the pass. Verify that the first fails today
- [x] 3.2 Add the check to the step of 2.2 and verify that the tests of 3.1 pass

## 4. Docs and checks

- [x] 4.1 Amend `docs/adr/2026-12-15-docker-runtime.md` and verify that it says what the code does
- [x] 4.2 `go vet ./...` and `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/agents/... ./cmd/keelgate-agents/...` report nothing
- [x] 4.3 `go test ./internal/agents ./internal/agents/dockerruntime ./cmd/keelgate-agents/...` passes, and so do the Postgres tests of `internal/agents`
