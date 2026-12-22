# Proposal

## Why

The identity service signs people in, renews their sessions and issues personal access tokens. A review found nine defects. All but the last were proven with tests that fail today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A revoked access token can keep working. | The service marks the token as revoked, then blocks it and deletes its grant. When the client hangs up after the first step, or Redis or the policy service fails, the answer is still a success. The token works until it expires, up to a year. A second try answers 404. |
| 2 | An access token keeps scopes that were taken away. | The old grant is deleted last, and a failure is only logged. The person sees fewer scopes, and the token has both sets. |
| 3 | Two scope edits at once leave an extra grant. | Both edits read the same old grant. The token ends with two grants, and nothing ever deletes the first. |
| 4 | A group name with a comma becomes several roles. | The provider sent one group named `book club,platform-admin`. The person got the role `platform-admin`. |
| 5 | One provider that is down stops sign-in for everyone. | The service does not start when the discovery of one tenant fails. ADR `2026-03-31-tenant-registration-and-oidc-provider-binding` says that this must affect only that tenant. |
| 6 | A tenant stays without sign-in after one failed discovery. | The provider failed once while the tenant file was read, and then recovered. Sign-in stays off until the file changes or the service restarts. |
| 7 | A new client secret can be replaced by the old one. | The tenant file and the secret file change together, and each starts its own reload. The slower reload had read the old secret and stored it last. |
| 8 | A failed renewal signs the person out. | The old refresh token is revoked before the new session is stored. One failed write ends the session. |
| 9 | Search and error details. | A search for `ann_lee` also finds `annXlee`. When Redis fails, a request for an authorization code answers 400 with the internal error text. The second was found by reading. |

The change touches **who is this agent**: identity must end when it is revoked, and a role must come from the provider as it was given.

## What Changes

- Revoking an access token closes access first and reports success only when that is done. A failed attempt can be repeated.
- A scope edit removes the old grant before it adds the new one, and leaves one grant.
- A role or group whose name has a comma is left out, with a warning.
- A tenant whose provider cannot be reached is off on its own, answers 503, and is tried again every 15 seconds.
- Only one reload runs at a time, and it reads both files when it starts.
- Renewal replaces the session in one transaction.
- People search takes `_` and `%` literally, and a failed code request answers 500 without details.

## Capabilities

### New Capabilities
- `identity-sessions`: how a session is renewed.
- `identity-access-tokens`: how access tokens lose access.
- `identity-tenant-sign-in`: how each tenant's provider is loaded, and which roles a person gets from it.

### Modified Capabilities

None. No spec covers this area yet.

## Impact

- `backend/internal/identity/`.
- `docs/adr/2026-03-31-tenant-registration-and-oidc-provider-binding.md`, `docs/adr/2026-04-02-personal-access-tokens.md` and `docs/adr/2026-04-19-pat-scope-assignment-via-explicit-grants.md` get an amendment.
- Revoking a token or editing its scopes can now answer 503. The token list shows the token until the revocation has succeeded.
- Sign-in answers 503 with the code `oidc_provider_unavailable` for a tenant whose provider is down.
- No migration.

## Out of Scope

- Scopes that a person loses after they made a token. ADR `2026-04-19-pat-scope-assignment-via-explicit-grants` decided that the token keeps them.
- The check of revoked tokens while Redis is down, which lets requests through by decision.
