# Proposal

## Why

Keelgate has its own MCP server, so that an agent or a person's assistant can manage agents, triggers and policy. Four defects were found. The first was proven with a test that fails today, and the others by reading the tools against the API.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | Taking all tools away from an agent does nothing. | `agents.update` says that an empty `mcp_tools` list clears all tool access. The field is dropped from the request when it is empty. The API answers 200, and the agent keeps every tool. `connectors` and `grant_scopes` behave the same. |
| 2 | A role loses its budget without a word. | `policy.roles.upsert` replaces the role. When `budget` is left out, the spending limit is removed. The tool does not say so. |
| 3 | Lists of grants and roles stop at 100. | The API returns 100 entries when no limit is given. `policy.grants.list` and `policy.roles.list` take no limit and no offset, so the rest cannot be read. An access review through these tools misses grants. |
| 4 | A new model answers nothing. | `models.virtual.create` makes a virtual model that is turned off, with routes that are turned off, unless `enabled` is set in both places. The tool does not say so. |

The change touches **what can it access**: an administrator must be able to take access away and to see all of it.

## What Changes

- An empty list in `agents.update` reaches the API, and an omitted one still changes nothing.
- `policy.roles.upsert` refuses to remove a budget by accident: leaving `budget` out keeps the stored one.
- `policy.grants.list` and `policy.roles.list` take `limit` and `offset`.
- The descriptions of the virtual model tools say that a model and its routes are off unless `enabled` is true.

## Capabilities

### New Capabilities
- `platform-tools`: how the tools of the platform's MCP server pass requests to the APIs.

### Modified Capabilities

None.

## Impact

- `backend/internal/keelgatemcp`.
- No API changes.

## Out of Scope

- New tools.
- The tools for runs and events, which were read and have no defect.
