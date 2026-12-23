# Proposal

## Why

Two defects in the portal's API routes, both proven with tests.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A body that is no JSON object is answered with 500. | A broken or empty body throws in ten handlers of agents, environments, messages, triggers and trigger sources. The body `null` throws in ten, `policy/grants` and `policy/roles` among them. |
| 2 | A new trigger loses its idle timeout. | `POST /api/triggers` does not pass `idle_timeout_secs` on. `PATCH` does. |

The change does not touch identity, access or credentials.

## What Changes

- Every route that reads a JSON object answers 400 `bad_request` when the body is something else.
- `POST /api/triggers` passes `idle_timeout_secs` on.

## Capabilities

### New Capabilities
- `portal-request-bodies`: how the portal's API routes read a request body.

### Modified Capabilities

None.

## Impact

- `frontend/src/server/route-helpers.ts` and the routes under `frontend/src/app/api`.
