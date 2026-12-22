# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`.

- [ ] 1.1 Send the revision with each poll of the engine, and keep the bundle on 304. Verify with a test that counts downloads and compiles
- [ ] 1.2 Refresh before a refusal in the engine, shared and at most once per second. Verify the scenarios with tests that fail today, including the unreachable service and 100 refusals at once, with `-race`
- [ ] 1.3 Do the same in `TenantPolicies`. Verify with the same scenarios
- [ ] 1.4 Check `tools/list` of the tool gateway and the model list of the model gateway for a grant written a moment ago. Verify with a test each
- [ ] 1.5 Write the ADR and its entry in the index, and correct "Propagation Timing" in `docs/guides/policy-and-roles.md` and the comments next to `bundlePollIntervalSecs` that no longer hold
- [ ] 1.6 vet, `GOOS=linux golangci-lint run --allow-parallel-runners` on the touched packages, and their tests, pass
