# Proposal

## Why

The tool gateway asks each MCP server for its tools, stores them in one catalog and serves calls to them. A review found five defects. The first four were proven with tests that fail today.

| # | Defect | Evidence |
| - | ------ | -------- |
| 1 | One tenant's bad tool stops the catalog of every tenant. | Tenant `evil` offered a tool with a NUL character in its description. The write failed as a whole, and tenant `acme` got none of its new tools. `\u0000` in an input schema and a repeated tool name have the same result. The NUL also reaches the scope registration, which covers all servers in one request. |
| 2 | A server that fails during a reload is never asked again. | With `reintrospectIntervalSeconds: 0`, a server that was reached once and then failed during a reload stays degraded until the next reload or restart. |
| 3 | A failing server is shown as healthy. | The publisher keeps the tools of a server that does not answer, and stamps them with the current time. The catalog then reports a fresh server. |
| 4 | A long description is cut inside a character. | The stored text ends in half a character at byte 140. |
| 5 | The size of a call to `/v1/mcp/{server}` has no limit. | The handler reads the whole body into memory. Found by reading: every other handler that reads a raw body has a limit. |

The change touches **what can it access**: the catalog names the tools that a policy can allow, so one tenant must not be able to freeze it for the others.

## What Changes

- A tool that cannot be stored is cleaned or left out, with a warning. Its server's other tools stay.
- Each server's tools are stored on their own. A failure keeps that server's earlier tools and affects no other server.
- A server whose last attempt failed is asked again on the short retry delay, whatever its interval.
- A server that does not answer keeps the time of its last answer, so it becomes stale.
- Descriptions are cut between characters.
- A call larger than 10 MiB answers 413.

## Capabilities

### New Capabilities
- `tool-gateway-catalog`: how the tools of MCP servers reach the catalog, what happens when a server or a tool is bad, and how large a call may be.

### Modified Capabilities

None. No spec covers this area yet.

## Impact

- `backend/internal/toolgateway/` and `backend/cmd/tool-gateway/`.
- `docs/adr/2026-06-29-mcp-server-registration-and-introspection.md` gets an amendment on retries and on storing each server alone.
- No response field changes. The portal shows a failing server as stale where it said healthy.
- No migration.

## Out of Scope

- A default body limit for every JSON handler of the platform.
- Scope checks for tool calls, which are unchanged.
