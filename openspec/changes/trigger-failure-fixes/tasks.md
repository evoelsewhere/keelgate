# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. Each group starts with tests that must fail before the fix. `zz_trig2_test.go.txt` in the team's `logic-tools` folder holds the proofs.

## 1. Failure count

- [ ] 1.1 Add tests for the three scenarios of the first requirement and verify that the first fails today
- [ ] 1.2 Count every failure in `countFailure` and check `AutopauseEnabled` only before the pause

## 2. Replay of a manual fire

- [ ] 2.1 Add a test for a replay with a failing queue and verify that it fails today
- [ ] 2.2 Store the delivery and its fire in one transaction in `redeliverManual`, as the webhook replay does, and return the error

## 3. Docs and checks

- [ ] 3.1 Correct the ADRs, each with a line that names the date. `2026-10-13` Decision 9: event triggers coalesce too. `2026-06-20`: `terminated` is a settled state, a deleted trigger's waiting fires are recorded as `cancelled`, and the retry window starts at the later of creation and last update. `2026-10-19`: the source's subject holds its id. Verify each against the code first
- [ ] 3.2 vet, lint, and the tests of `internal/triggers`, with Postgres, pass
