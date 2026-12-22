# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`.

## 1. Counters per tenant

- [x] 1.1 Add a test for each scenario, and one for the spend per role and grant. `zz_tenant_test.go.txt` in the team's `logic-tools` folder holds the proof. Verify that they fail today
- [x] 1.2 Put the tenant into the keys of a principal, a delegator and a category. A tenant id must not be able to form the key of another kind of counter
- [x] 1.3 Correct the key layout in the comment and in `docs/adr/2026-06-10-hierarchical-budget-enforcement.md`

## 2. Checks

- [x] 2.1 vet, lint, and the tests of `internal/inferencegw`, with Postgres, pass
