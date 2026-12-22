# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`.

## 1. The model of a run

- [ ] 1.1 Create the migration with `make migrate-create`: a nullable `model_id` on `runs`. Verify with `make migrate-lint`
- [ ] 1.2 Write the model in `InitRunAgentConfig` and `SetRunAgentConfig`, and carry it in `StartRecord`. Verify with a Postgres test, and with a test for a conflict that an earlier attempt won

## 2. The grant

- [ ] 2.1 Turn `zz_model_change_test.go.txt` from the team's `logic-tools` folder into a test, with the run's model recorded. Add tests for a run that ended, no open run, and named scopes. Verify that the first fails today
- [ ] 2.2 Add the query for the distinct models of the open runs, with a Postgres test, and add the scopes in `ensureAgentGrant`. Verify the tests

## 3. Docs and checks

- [ ] 3.1 Add the rule to the amendment of 2026-12-23 in `docs/adr/2026-05-11-agent-identity-and-policy-provisioning.md`, and one sentence to `docs/guides/create-an-agent.md` or the guide that describes editing an agent
- [ ] 3.2 vet, `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/agents/... ./cmd/keelgate-agents/...`, and the tests of `internal/agents`, with Postgres and with `-race`, pass
