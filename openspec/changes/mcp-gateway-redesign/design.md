## Context

Follows `portal-page-patterns`.

## Decisions

### List (MCP servers tab)

```
[Search servers...] [All 7|Global 3|Tenant 4]      [Build client config] [list|cards]
Server                                        Health      Tools   Acts as
GitHub example-org                            . Healthy   24      Itself
GitHub repositories, issues, pull requests..    12m ago
```

- List first; cards stay as the second view with name, health, two-line description, tools and "Acts as". Whole card is the link. No scope string, letter tile or topic words; the integration's mark when there is one.
- The counts line goes. Unhealthy servers get a filter "Needs attention" when there are any.
- "Build client config" (outline) turns on checkboxes and a bar at the foot of the view: "2 servers chosen", Clear, Cancel, "Show config" (primary while the mode is on). The existing dialog shows the config.

### Server page, from 1280 px

- Header: mark, name, health; facts: Slug (copy), Type ("Tenant server"), Last sync, Integration (link). Description under it. Primary action: "Connect a client", which moves to the Connect section and focuses the client choice.
- Main column: Connect first when the server has 8 tools or fewer; else Tools first, with Connect in the right column of 26rem. One rule in code, no user setting.
- Tools: heading "Tools 51", search from 10 tools on; groups as rows with name and count, open by default when there are 3 groups or fewer. Tool row: name mono 13/500 (14rem), description. Opening a row shows the scope with copy. The group's scope and the whole server's scope sit in the group's header menu: "Copy scope for all actions".
- Connect: client choice, file path, code block with inner scroll and copy, one sentence: "The file holds no secret. The gateway adds the credential to each call."
- About this server: `FactList`: Acts as ("Itself, with its own credential" or "You, with your access"), Credential (link), Endpoint (mono, copy), Scope for all tools (mono, copy).

### Phone

Order: header, Connect, Tools, About. Tool rows: name, description below.

### States

Not found: "Server not found" / "It may have been removed, or you may not have access." / "All MCP servers". Error: "MCP servers did not load". Stale without tools: callout "Last sync failed 3 hours ago. Tools may be out of date."

A server that stops answering becomes stale, not healthy. Its row says since when.
