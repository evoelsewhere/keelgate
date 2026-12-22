# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`.

- [x] 1.1 Add Postgres tests for both orders, for a grant, a role of the API and a declared role. Verify that the case that leaves the scope behind fails today for each of them
- [x] 1.2 Take the shared lock around check and write in the three places, and the exclusive one in `DeleteOrphans`. Verify the tests, and that two grants are still written at the same time
- [x] 1.3 vet, `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/policyservice/...`, and the tests of `internal/policyservice/...`, with Postgres and `-p 1`, pass
