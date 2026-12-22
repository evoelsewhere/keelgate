# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. Each group starts with tests that must fail before the fix. `zz_edit_test.go.txt` in the team's `logic-tools` folder holds the proofs.

## 1. Sources

- [ ] 1.1 Add a service test for a rotation during a toggle, and one for three conflicts in a row. Verify that the first fails today
- [ ] 1.2 Add a `TestPostgres_` test for a write with an old `updated_at`
- [ ] 1.3 Compare `updated_at` in the repository and in the test fake, and retry in the service. Map the conflict to 409

## 2. Triggers

- [ ] 2.1 Add the same tests for a filter during a rename, and one for a prompt edit during an automatic pause. Verify that the first fails today
- [ ] 2.2 Compare `updated_at` in `updateTrigger` and `UpdateDeclaredTrigger`, and retry in the service. An edit that replaces a grant answers 409 at once and leaves no new grant

## 3. Checks

- [ ] 3.1 vet, lint, and the tests of `internal/triggers`, with Postgres, pass
