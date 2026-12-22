# Tasks

Run the portal's tests from `frontend/`.

- [ ] 1.1 Add one table test over all routes that read an object, with a broken body, an empty one, `null` and an array. Verify that it fails today
- [ ] 1.2 Add `readJsonObject` and use it in these routes. Verify the test, and that a route with an optional body still takes an empty one
- [ ] 1.3 Pass `idle_timeout_secs` on in `POST /api/triggers`, with a test
- [ ] 1.4 The unit and integration tests, `pnpm tsc --noEmit` and eslint report nothing for the touched files
