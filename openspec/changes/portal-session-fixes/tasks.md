# Tasks

Run the tests from `frontend/` with `pnpm vitest run --config vitest.config.integration.ts <file>`. `proof-portal-session.integration.test.ts.txt` in the team's `logic-tools` folder holds the proofs.

## 1. Session

- [ ] 1.1 Add a test for a name with accents in the session route. Verify that it fails today, then add the helper and use it in both places
- [ ] 1.2 Add proxy tests: two requests at once with an expired token, a request with the old cookie after the renewal, a refused renewal, and a renewal that fails once and then works. Verify that the first two fail today, then share the renewal
- [ ] 1.3 Add proxy tests for `/api/*` without a session and with an expired one, for a page, and for the callback of an integration link. Verify that the first two fail today, then answer 401

## 2. Ids

- [ ] 2.1 Move `segment` to a shared file. Add a test per client for an id with a slash, `..` and an empty id. Verify that they fail today where the id is not encoded, then use it in `agents-client.ts`, `environments-client.ts`, `triggers-client.ts` and the routes under `app/api/agents`

## 3. Checks

- [ ] 3.1 `pnpm lint`, `pnpm tsc --noEmit` and the unit and integration tests of the touched files pass
