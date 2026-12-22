# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. Each group starts with tests that must fail before the fix.

## 1. Removed tenants

- [ ] 1.1 Add tests for a service that is away, a refused delete, a run without prune and a tenant that comes back. Verify that the first three fail today
- [ ] 1.2 Keep the tenants to clean up in `removed-tenants.json`, written before the registry, and drop an id only when nothing of it is left. Verify the tests
- [ ] 1.3 Delete a tenant's network only when its last item is gone. Verify with a test that the network stays after a failed list and after a failed delete

## 2. Client secrets

- [ ] 2.1 Add tests for a missing Secret, a missing key, a changed issuer, a changed client id and a trailing line break. Verify that the missing Secret and the line break fail today
- [ ] 2.2 Keep the last secret under the rule of the design and trim one line break. Verify the tests

## 3. Integrations, roles and links

- [ ] 3.1 Keep the webhook address of the last entry when the service gives no id. Verify with a test that fails today, and with one where the source is gone
- [ ] 3.2 Refuse a role for an undeclared tenant at load, and accept one for a suspended tenant. Verify with a loader test that fails today
- [ ] 3.3 Report a failed removal of account links. Verify with a test that fails today

## 4. Docs and checks

- [ ] 4.1 Amend the ADR of the account links and mark it in both places of `docs/adr/README.md`. Update both guides: a missing client secret, an unfinished clean-up and a role for an unknown tenant. Verify with `bash scripts/docs/check-docs.sh`
- [ ] 4.2 `go vet` and `GOOS=linux golangci-lint run --allow-parallel-runners ./internal/platform/declarative/... ./cmd/keelgate-config/...` report nothing
- [ ] 4.3 `go test ./internal/platform/declarative/... ./cmd/keelgate-config/... ./tests/architecture/...` passes
