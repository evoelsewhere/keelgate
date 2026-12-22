# Proposal

## Why

After a restart of the tool gateway, agents lose the tools of every MCP server that does not answer at that moment. It was proven with a Postgres test.

The introspector keeps the last answers in memory. After a restart it knows nothing of a server that is down, and `PostgresCatalog.Replace` deletes the rows of every server it was given no tools for. `tools/list` is answered from these rows. A session that starts in this time does not see the tools, also after the server is back. Without a restart, the same outage keeps them.

The change touches **how does it connect**. Grants and scopes are not affected.

## What Changes

- The rebuild deletes the rows of servers that are no longer listed, or that answered with no tools. It keeps those of a listed server that has not answered since the start.
- Nothing is deleted before the list of servers was read once.

## Capabilities

### New Capabilities

None.

### Modified Capabilities
- `tool-gateway-catalog`: the catalog after a restart.

## Impact

- `backend/internal/toolgateway`, `backend/cmd/tool-gateway`.
