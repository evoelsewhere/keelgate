# Proposal

## Why

A person can belong to two tenants and has the same id in both. The budget counter of a person has no tenant in its key, while the usage log and the budgets do. The defect was proven with a test that fails today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | What a person spends in one tenant counts against their budget in the other. | After 500 USD in `acme`, the person's spend in `globex` read 500 instead of 0. With a budget of 100 there, `globex` refuses every call. It works the other way too: a counter filled from `globex` lets the person pass their budget in `acme` until it is filled again. |

The change touches **what can it access**: a budget belongs to the tenant that set it.

## What Changes

- The counters of a person or an agent are held per tenant.
- Counters with the old key are no longer read. They expire by themselves. The new budget counters are filled from the usage log. The spend shown per role and grant is not in the log, so it starts from zero for the current period.

## Capabilities

### New Capabilities
- `tenant-budgets`: how the spend of one person in several tenants is kept apart.

### Modified Capabilities

None.

## Impact

- `backend/internal/inferencegw/budget_counter.go` and its tests.
- `docs/adr/2026-06-10-hierarchical-budget-enforcement.md`: the key layout.

## Out of Scope

- A budget for a person over all tenants.
