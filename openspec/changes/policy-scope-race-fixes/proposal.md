# Proposal

## Why

A grant can keep a scope that no longer exists. It was proven with a Postgres test.

`CreateGrant` checks its scopes against the vocabulary and then writes the grant, in two steps. When a service removes the scope between them, the removal does not see the new grant. The next registration does not remove the scope either, because it is no longer in the vocabulary. When a later resource registers a scope of the same name, the principal holds it, although nobody granted it. A role written through the API or from a declared resource has the same gap.

The change touches **what can it access**: a scope that was removed is held by nobody.

## What Changes

- The check of the scopes and the write of a grant or a role exclude the removal of scopes, and the other way round.

## Capabilities

### New Capabilities

None.

### Modified Capabilities
- `policy-scope-removal`: a grant or role written during the removal of its scope.

## Impact

- `backend/internal/policyservice`: `api`, `vocabulary`.
