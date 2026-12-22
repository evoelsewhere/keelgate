# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. Each group starts with tests that must fail before the fix. `zz_grant_test.go.txt` in the team's `logic-tools` folder holds the proofs.

## 1. The lock and the edit

- [ ] 1.1 Add tests: two edits at once, an edit with the policy service away, two edits in a row, an edit of an agent in `deleting`, and a rename with the policy service away. Verify that all but the last fail today
- [ ] 1.2 Add `WithGrantLock` with a Postgres test that a second caller waits and that it does not wait for the agent lock
- [ ] 1.3 Move the edit into the lock and write the grant before the row. Remove `reconcileGrantIfNeeded`. Answer 503 with its own code for the grant, and 409 for a deletion. Verify the tests of 1.1

## 2. The grant write

- [ ] 2.1 Add a test for a failing delete of the old grant. Verify that it fails today, then return the errors
- [ ] 2.2 Add `syncGrant` and use it for environment edits, the startup pass and `ProvisionMissing`. Test that it reads the agent again and skips a deleted one
- [ ] 2.3 Take the lock in the deletion and in the end of the provisioning. Test both orders of a creation and a deletion that overlap

## 3. The pass

- [ ] 3.1 Add tests: an environment edit whose write failed, a connection that is registered later, an agent that fails while the others are synced, and no write when nothing differs. Verify that the first two fail today, then add the loop and start it in `cmd/keelgate-agents`
- [ ] 3.2 Add tests for an agent in `provisioning` from before the start: it becomes active, and it stays when the policy service is away. An agent whose creation runs now is left alone. Verify that the first fails today, then add it to the pass

## 4. Docs and checks

- [ ] 4.1 Amend `docs/adr/2026-05-11-agent-identity-and-policy-provisioning.md` and mark it in `docs/adr/README.md`. Search the docs for a grant that is written in the background, and correct it
- [ ] 4.2 `GOOS=linux go vet ./...`, `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/agents/... ./cmd/keelgate-agents/...`, and the unit and Postgres tests of `internal/agents` pass
