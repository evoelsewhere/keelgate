# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. Each group starts with tests that must fail before the fix.

## 1. Accounting

- [x] 1.1 Add service tests for the scenarios of the first two accounting requirements, for the three stream APIs and for chat, messages, responses, embeddings and systemone calls. Verify that they fail today
- [x] 1.2 Write all usage and counter writes on a detached context, and verify the tests of the first requirement
- [x] 1.3 Add the estimate and charge unfinished streams, and verify the tests of the second. Include a request with an image, whose data does not count
- [x] 1.4 Add counter tests: a lost key, an outage, a late budget, a key past its ten minutes, thresholds after a fill. Verify that they fail today, then fix the counter and verify that they pass
- [x] 1.5 Run the Lua script against a real Redis once and verify the result of an existing and a missing key
- [x] 1.6 Cut the provider message between characters, drop NUL, and verify it with a test

## 2. Routing

- [x] 2.1 Add tests for stream fallback on the three stream APIs, and for a client that leaves while the first event is awaited. Verify that the first ones fail today, then add the helper and verify that they pass
- [x] 2.2 Add a test for a client that leaves during a retry. Verify that it fails today, then make the wait and the loop follow the context, with no wait after the last attempt
- [x] 2.3 Add tests for `lowest_cost` with the pricing cache. Verify that they fail today, then add the price lookup and remove the unused cost fields
- [x] 2.4 Add a test for the status of a disabled model and of one without enabled routes. Verify that it fails today, then fix the mapping

## 3. Providers and catalog

- [x] 3.1 Add registry tests: a failed poll and a failed first load. Verify that they fail today, then fix `Load` and `Run`
- [x] 3.2 Add catalog store tests: overlapping writes, a client that left, a refresh that fails. Verify that they fail today, then fix the store

## 4. Chat format

- [x] 4.1 Add conversion tests for each field. Verify that they fail today, then fix the conversion
- [x] 4.2 Add handler tests for usage requested and not requested, refusal, reasoning and log probabilities. Verify that they fail today, then fix the stream

## 5. Docs and checks

- [x] 5.1 Amend the four ADRs named in the proposal and verify that they say what the code does
- [x] 5.2 `go vet ./...` and `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/inferencegw/... ./cmd/inference-gateway/...` report nothing
- [x] 5.3 `go test ./internal/inferencegw/... ./cmd/inference-gateway/... ./tests/architecture/...` passes, and so do the Postgres tests of `internal/inferencegw`
