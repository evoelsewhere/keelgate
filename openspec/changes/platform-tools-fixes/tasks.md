# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. Each group starts with tests that must fail before the fix. `zz_mcp_test.go.txt` in the team's `logic-tools` folder holds the first proof.

## 1. Agents

- [x] 1.1 Add tests for empty and omitted lists in `agents.update`. Verify that the empty ones fail today
- [x] 1.2 Use `omitzero` where an empty list has a meaning, in every update tool

## 2. Policy

- [ ] 2.1 Add tests for `policy.roles.upsert`: a role with a budget and none in the call, `remove_budget`, a new role, and a failed read, which must stop the write. Then keep the budget
- [x] 2.2 Add `limit` and `offset` to the two lists, with a test

## 3. Models

- [x] 3.1 State the default of `enabled` in the argument descriptions. `sizebudget_test.go` limits the size of the tool list

## 4. Checks

- [ ] 4.1 vet, lint, and the tests of `internal/keelgatemcp` pass
