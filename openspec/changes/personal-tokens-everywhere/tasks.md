# Tasks

- [x] 1.1 Remove the prefix in the shared verifier and in the identity service, and drop the step of the model gateway. Verify with tests that fail today: the shared middleware, the token in a body, the model gateway through `x-api-key`, the subject token of a delegation
- [x] 1.2 Open the directory routes of the identity service, and keep the others closed. Verify every route of the service with a test
- [x] 1.3 Amend the ADR and the PRD, and describe the use of a token in the page on platform tokens
- [ ] 1.4 Tests of the touched packages with Postgres, `GOOS=linux` vet, lint and the docs check pass
