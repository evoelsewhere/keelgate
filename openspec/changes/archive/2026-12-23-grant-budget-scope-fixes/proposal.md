# Proposal

## Why

A person who may write grants but not budgets can set a budget by creating a grant that carries one. Changing the budget of a grant, and setting one on a role, both need `platform:budgets:write`. The PRD on model costs asks for the same scope on every budget write.

This touches the question "What can it access?".

## What Changes

- `POST /policy/grants` with a budget needs `platform:budgets:write` as well as `platform:grants:write`.
- A grant without a budget needs only `platform:grants:write`, as before.
- The platform's own SYSTEM callers are not asked, as for roles. They write the grants of agents and Graders, with their budgets.

## Capabilities

### New Capabilities
- `policy-grant-writes`: what a person needs to create a grant with a budget.

### Modified Capabilities

None.

## Impact

- `backend/internal/policyservice/api`, the guide on policy and roles, and the text of the `policy.grants.create` tool.
- The built-in role `platform-admin` holds both scopes. A custom role with only `platform:grants:write` can no longer set a budget.
- The portal's grant wizard has to turn its budget step off without the scope. The UI team changes it.
