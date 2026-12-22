# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. Each group starts with tests that must fail before the fix.

## 1. Bad tools

- [x] 1.1 Add introspection tests for a NUL in a description, `\u0000` in an input schema, a repeated tool name, and a long description with multi-byte text. Verify that they fail today
- [x] 1.2 Clean each tool where it is read, leave out a tool that still cannot be stored, and log it with its server. Verify the tests of 1.1
- [x] 1.3 Add a Postgres test with two tenants, where the rows of one cannot be stored. Verify that it fails today, then store each server in its own savepoint and verify that the other tenant gets its tools and the failing server keeps its earlier ones

## 2. Failing servers

- [x] 2.1 Add a test for a server with interval 0 that fails during a reload. Verify that it fails today, then make a failed server due on the retry delay
- [x] 2.2 Add a Postgres test for the time of retained tools. Verify that it fails today, then keep the earlier `discovered_at` when the last attempt failed. A scope conflict is not a failed attempt

## 3. Body limit

- [x] 3.1 Add a controller test with a body above 10 MiB. Verify that it does not answer 413 today, then limit the body with `http.MaxBytesReader`

## 4. Docs and checks

- [x] 4.1 Amend the ADR named in the proposal and verify that it says what the code does
- [x] 4.2 `go vet ./...` and `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/toolgateway/... ./cmd/tool-gateway/...` report nothing
- [x] 4.3 `go test ./internal/toolgateway/... ./cmd/tool-gateway/... ./tests/architecture/...` passes, and so do the Postgres tests of `internal/toolgateway`
