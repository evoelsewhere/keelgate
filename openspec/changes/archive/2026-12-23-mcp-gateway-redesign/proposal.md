## Why

People open MCP servers to find a server, see its tools, and connect a client. Seen in `pages-mcp-servers-*` on 2026-12-22:

- The list has a line of counts, search, filter and view switch on three rows, then cards of 170 px, each with a scope string, two outlined badges, three to five plain words and a checkbox whose purpose is not said. The checkbox builds a client configuration.
- Health is a dot without a word on the cards.
- On a server's page the tool table gives the name and its scope 60% of 480 px, so every scope wraps in two or three lines, while the description repeats beside it.
- The scope of a tool can be worked out from its name in most rows, yet takes the most room.
- "Connect" shows a code block cut on the right at 1280 px.
- "Trust & connection" explains the identity in a paragraph and lists credential, endpoint and scope in three styles.

It touches "What can it access?" (scopes) and "How does it connect?" (endpoint, identity). Both stay on the page.

## What Changes

- The list is rows by default, with health in words. Choosing servers for a client starts with a named action, "Build client config".
- A tool row shows name and description; its scope opens with the row and can be copied.
- Connect is a full-width section with the client choice and a code block that fits.
- Identity and endpoint are facts.

## Capabilities

### New Capabilities

- `mcp-gateway`: the MCP server list, the server page and the client configuration.

### Modified Capabilities

None.

## Impact

- Code: `mcp-gateway/**` and the MCP tab of `integrations`. No API change.

## Out of scope

- Adding servers in the console.
