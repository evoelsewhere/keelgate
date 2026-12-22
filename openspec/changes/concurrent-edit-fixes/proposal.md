# Proposal

## Why

Editing a trigger or a webhook source reads the stored row, applies the request to it, and writes the whole row back. Nothing checks that the row is still the same. Both defects were proven with a test that fails today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | A replaced webhook secret can come back. | One person turns a source off while another rotates its secret. The first request wrote back the secret it had read. The old secret, which may be the leaked one, signs deliveries again, and the new one is refused. |
| 2 | An edit of a trigger can undo another. | One request renames a trigger while another adds a filter. Both answer 200, and the filter is gone. The trigger then starts runs for events it should leave out. The sender restriction, the prompt and the schedule are written the same way. |

Turning a trigger on or off and replacing its routing are already guarded.

The change touches **what can it access**: a filter, a sender restriction and a secret decide who can start an agent.

## What Changes

- A write lands only when the row is as the request read it. When it is not, the service reads the row again and applies the request to it, up to three times.
- After three failed attempts the answer is 409, and nothing is changed.

## Capabilities

### New Capabilities
- `trigger-edits`: how edits of triggers and webhook sources behave when they happen at the same time.

### Modified Capabilities

None.

## Impact

- `backend/internal/triggers`: the service, the repository and its test fake.
- `PATCH /api/v1/trigger-sources/{id}` can answer 409. `PATCH /api/v1/triggers/{id}` can do so today.
- No migration.

## Out of Scope

- Edits of agents, which `agent-grant-fixes` covers.
- A version in the API, so that a page can tell that its form is out of date.
