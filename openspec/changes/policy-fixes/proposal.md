# Proposal

## Why

The policy service stores grants, roles and the list of known scopes, and builds the bundles that every decision uses. A review found two defects. Both were proven with tests that fail today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A removed scope can stay in grants and roles for good. | A service stops declaring a scope. The policy service deletes it from the scope list first, then takes it out of grants and roles. One failed write in the second step is only logged. The next registration finds nothing to delete, so the step is never repeated. If a service declares the same name again, for example a new model with an old name, every old holder has access to it. |
| 2 | An edit of a role's scopes trips over its budget. | A role has a budget of 50 dollars. A person with only `platform:roles:write` saves new scopes without naming the budget and gets 403. A person who may change budgets gets 200 with a role that has no budget, although the stored one stays. ADR `2026-06-10-budget-model-redesign` says that such an edit keeps the budget. |

The change touches **what can it access**: access must end when the scope ends.

## What Changes

- A scope and every reference to it are removed together or not at all. A failure is reported to the service, which registers again on its timer.
- `PUT /policy/roles` without a budget keeps the stored one, needs no budget permission and answers with the stored budget. `PATCH /policy/roles/{role}/budget` with `null` stays the way to clear it.

## Capabilities

### New Capabilities
- `policy-scope-removal`: what happens to grants and roles when a scope is no longer declared.
- `policy-role-writes`: what a role write does with the role's budget.

### Modified Capabilities

None. No spec covers this area yet.

## Impact

- `backend/internal/policyservice/api/` and `backend/internal/policyservice/vocabulary/`.
- The answer of `PUT /policy/roles` holds the stored budget. The portal needs no change.
- No migration.

## Out of Scope

- Which services may leave out the removal while their own list is incomplete. That option is unchanged.
