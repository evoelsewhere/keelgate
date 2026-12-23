# Proposal

## Why

A personal access token works for models only when it is used as it was issued. The other services answer 401 to its `keelgate_` prefix. Without the prefix they accept the same token, bounded by its scopes. So the design, which says that they refuse it, does not hold, and a person who follows the design cannot use a scope that the console let them choose.

The product owner decided on 2026-12-23: a personal access token works on every service, within its scopes.

This touches the questions "Who is this agent?" and "What can it access?". The token keeps its own identity and its own grant.

## What Changes

- Every service accepts a personal access token with or without the prefix.
- The tenant directory of the identity service opens to a personal access token that holds `identity:users:read`.
- Creating, changing and revoking tokens, preferences, account links and MCP sign-in stay closed to it. No scope limits these routes, and a leaked token must not be able to create its successor.

## Capabilities

### New Capabilities

None.

### Modified Capabilities
- `identity-access-tokens`: where a personal access token works.

## Impact

- `backend/internal/platform/token`, `backend/internal/identity`, `backend/internal/inferencegw`.
- The ADR and the PRD of personal access tokens, and the page on platform tokens.
- No change to the console, which uses session tokens.
