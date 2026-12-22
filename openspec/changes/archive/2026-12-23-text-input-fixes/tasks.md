# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. Each group starts with tests that must fail before the fix. `zz_nul_test.go.txt` and `zz_nulq_test.go.txt` in the team's `logic-tools` folder hold the proofs.

## 1. Bodies

- [x] 1.1 Add tests for `DecodeJSON`: a NUL in a field, in a nested raw part and in a key, an escaped backslash before `u0000`, a body over its limit, and a body that is not JSON. Verify that the first three fail today
- [x] 1.2 Remove the escapes in `DecodeJSON` and in the preferences handler, and verify the tests
- [x] 1.3 Add a handler test for the run event callback with a NUL, and a Postgres test that records the decoded event
- [x] 1.4 Add a test that the model gateway forwards such a prompt unchanged

## 2. URLs

- [x] 2.1 Add tests for the middleware: `%00` and `%ff` in a query value, in a key and in the path, text with accents and emoji, and a query that cannot be parsed, which must behave as today. Then add the middleware
- [x] 2.2 Add it to the chain of each service the design names, and test the run list with `q=a%00b` through the server of keelgate-agents

## 3. Checks

- [x] 3.1 `GOOS=linux go vet ./...`, `GOOS=linux golangci-lint run --allow-parallel-runners ./...`, the architecture tests, and the tests of the touched packages pass

## 4. Broken characters

- [x] 4.1 Add tests for half a surrogate pair and for bytes that are not UTF-8, in a field and in a raw part, with a valid pair and an escaped backslash that stay, and a Postgres test that records such an event. Verify that they fail today, then replace them in `StorableJSON`, the former `StripNULEscapes`
