# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. Each group starts with tests that must fail before the fix.

## 1. Targets

- [ ] 1.1 Add tests for a tunnel and an intercepted request to an address in an own subnet, to a host name that resolves there, to a private address outside, and for interfaces that cannot be read. Verify that the refusals fail today
- [ ] 1.2 Extend the guard as the design says, use it in both dialers, and verify the tests. List in the task report each caller that dials a platform service and why it is not affected
- [ ] 1.3 Verify that a subnet attached after the start is refused without a restart

## 2. Identity

- [ ] 2.1 Add a cache test where `removed` and `bound` arrive during a lookup. Verify that it fails today, then add the counter
- [ ] 2.2 Add tests where the first client leaves during a token fetch and during a delegation fetch. Verify that they fail today, then detach both fetches with their own timeout
- [ ] 2.3 Add tests for idle delegation entries and for the limit of 64. Verify that they fail today, then evict

## 3. Traffic

- [ ] 3.1 Add a relay test with traffic in one direction for longer than the idle time, and one with none. Verify that the first fails today, then share the activity of both directions
- [ ] 3.2 Add response tests for `HEAD`, 204, 304 and a normal body. Verify that the first three fail today, then fix the framing
- [ ] 3.3 Add a transport cache test for a request that spans a reload. Verify that it fails today, then add the authority to the key
- [ ] 3.4 Add adapter tests for a token with a line break and for an empty one. Verify that they fail today, then trim and refuse

## 4. Docs and checks

- [ ] 4.1 Amend the two ADRs named in the proposal and verify that they say what the code does
- [ ] 4.2 `go vet ./...` and `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/egressgw/... ./internal/identityproxy/... ./internal/credentials/... ./cmd/egress-gateway/...` report nothing
- [ ] 4.3 `go test` passes for these packages and for `./tests/architecture/...`
