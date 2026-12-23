# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`.

- [x] 1.1 Add a test per controller that a revoked token gets 401 on a public route, and one that a failed lookup lets a valid token pass. Verify that the first kind fails today
- [x] 1.2 Use the revocation check on every public chain named in the design. Verify the tests
- [x] 1.3 Add the guard for the plain `AuthMiddleware`. Verify that it fails for a public controller that uses it
- [x] 1.4 Say in `docs/concepts/platform-tokens.md` what revoking does and how fast, correct the comments of `AuthMiddleware`, and add an amendment to `docs/adr/2026-04-02-personal-access-tokens.md`: which check refuses a revoked token, in which services
- [x] 1.5 vet, `GOOS=linux golangci-lint run --allow-parallel-runners` on the touched packages, and their tests, pass
