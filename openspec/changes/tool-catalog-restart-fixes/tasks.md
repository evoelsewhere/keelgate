# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`.

- [ ] 1.1 Add tests for the four scenarios, with Postgres where rows are deleted. Verify that the first fails today, and find out whether the fourth does
- [ ] 1.2 Keep the rows of unreached servers, and skip the rebuild without a server list. Verify the tests
- [ ] 1.3 vet, `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/toolgateway/... ./cmd/tool-gateway/...`, and the tests of both, with Postgres, pass
