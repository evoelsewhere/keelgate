# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`.

- [ ] 1.1 Remove leftover volumes in the repair pass as in the design, with a clock the tests set. Verify the four scenarios, the first two with tests that fail today
- [ ] 1.2 Check that a removal still running and a stopped sandbox keep their volumes, and that the pass does not hold a lock while the engine works
- [ ] 1.3 vet, `GOOS=linux golangci-lint run --allow-parallel-runners`, and the tests of `internal/agents/dockerruntime` with `-race` pass
