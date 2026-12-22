# Proposal

## Why

A revoked token stays usable. It was proven on a running stack:

- After a sign-out revoked both tokens of a session, the access token still listed and changed agents, listed integrations and grants, and called models and MCP tools. This ends when the token expires, up to 15 minutes later. The identity and triggers services refused the same token at once.
- After a personal access token was revoked, the model gateway answered it for 30 more seconds, until the bundle without its grant arrived. The ADR and the PRD promise a refusal within one Redis round trip.

The identity service writes the token's ID to the shared list of revoked tokens. `mw.AuthMiddleware` does not read this list, and the agents, policy, model and tool services use it for their public routes. These services already hold the list, for delegations.

The change touches **who is this agent**: a signed-out person is no longer accepted anywhere. What a token may do is not affected.

## What Changes

- Every route that a person's token or a personal access token can reach refuses a revoked token.
- `AuthMiddleware` stays for routes that only platform components or agent containers call.

## Capabilities

### New Capabilities

None.

### Modified Capabilities
- `identity-access-tokens`: where a revoked token is refused.

## Impact

- `backend/internal/{agents,inferencegw,toolgateway,policyservice/api,policygw}` and their binaries.
- `docs/concepts/platform-tokens.md`, the ADR on personal access tokens.
