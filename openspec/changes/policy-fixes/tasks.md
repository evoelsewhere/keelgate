# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. Each group starts with tests that must fail before the fix.

## 1. Scope removal

- [ ] 1.1 Add a service test where the first purge fails and the registration is repeated, and a Postgres test where a failed purge leaves the scope, the grants and the roles as they were. Verify that they fail today
- [ ] 1.2 Remove the scope and its references in one transaction, return the error, and verify the tests. The vocabulary repository must join the transaction of its context
- [ ] 1.3 Verify that a failed removal stores no route registration and asks for no rebuild, and that the next registration completes it

## 2. Role writes

- [ ] 2.1 Add handler tests for a write without a budget: by a person without the budget permission, and the body of the answer. Verify that they fail today
- [ ] 2.2 Treat a missing budget as kept in the permission check and in the answer. Verify that a changed budget still needs the permission

## 3. Docs and checks

- [ ] 3.1 Correct the comments that say a missing budget clears it, and verify that the API docs agree with the code
- [ ] 3.2 `go vet ./...` and `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/policyservice/... ./cmd/policy-service/...` report nothing
- [ ] 3.3 `go test ./internal/policyservice/... ./cmd/policy-service/... ./tests/architecture/...` passes, and so do the Postgres tests of `internal/policyservice`
