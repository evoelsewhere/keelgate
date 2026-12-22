# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`.

- [x] 1.1 Remove leftover volumes in the repair pass as in the design, with a clock the tests set. Verify the four scenarios, the first two with tests that fail today
- [x] 1.2 Check that a removal still running and a stopped sandbox keep their volumes, and that the pass runs only while no launch does, within a time limit
- [x] 1.3 vet, `GOOS=linux golangci-lint run --allow-parallel-runners`, and the tests of `internal/agents/dockerruntime` with `-race` pass
