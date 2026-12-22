# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. Each group starts with tests that must fail before the fix.

## 1. Access tokens

- [x] 1.1 Add tests for revoking: a client that leaves, a failing blocklist, a failing policy service, a repeated attempt after each, and a delegation that was revoked and not blocked. Verify that they fail today
- [x] 1.2 Reorder the steps as the design says, map a failure to 503, and verify the tests
- [x] 1.3 Add tests for scope edits: a failing delete, a failing create, and two edits at once. Verify that they fail today, then change the order and return the replaced grant from the locked row. Cover the locked row with a Postgres test

## 2. Sessions

- [x] 2.1 Add a service test for a renewal whose write fails and is repeated, and Postgres tests for the rollback and for two renewals at once. Verify that the first fails today
- [x] 2.2 Replace the session in one transaction and verify the tests. A renewal must still record no sign-in event

## 3. Tenants and roles

- [x] 3.1 Add tests for a start with one provider down, for recovery without a file change, for an issuer that changed to one that is down, and for the 503. Verify that they fail today, then load each tenant on its own and retry
- [x] 3.2 Add a test for the two reloads that overlap. Verify that it fails today, then let one reload run at a time
- [x] 3.3 Add tests for a group and a role with a comma, next to normal ones. Verify that they fail today, then leave them out and log a warning without the person's name or email

## 4. Search and errors

- [x] 4.1 Add Postgres tests for `_` and `%` in both people searches. Verify that they fail today, then escape them as the run search does
- [x] 4.2 Add a handler test for a failed code store. Verify that it answers 400 today, then answer 500 without the cause

## 5. Docs and checks

- [x] 5.1 Amend the three ADRs named in the proposal and verify that they say what the code does
- [x] 5.2 `go vet ./...` and `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/identity/... ./cmd/identity/...` report nothing
- [x] 5.3 `go test ./internal/identity/... ./cmd/identity/... ./tests/architecture/...` passes, and so do the Postgres tests of `internal/identity`
