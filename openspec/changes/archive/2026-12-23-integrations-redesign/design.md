## Context

Follows `portal-page-patterns`. The page, its three tabs and their addresses stay.

## Decisions

### Integrations tab

```
Integrations (about)
GitHub, Slack and the other systems your agents work with.
Integrations | Connections | MCP servers
[Search...]  [All 3|Needs attention 1]
Integration              Status           Triggers  Agents  People linked
(slack) Support          . Needs setup    0         2       0 of 12
        Slack workspace    No signing secret
```

- The filter shows only when something needs attention. Search from 6 integrations on.
- About: "An integration brings events in as triggers, gives agents a connection to act with, and offers tools through an MCP server."
- Phone rows: name, status; reason; "5 triggers, 5 agents, 8 of 12 people".

### Integration page

- Header: mark, name, status, type; facts: Connection (link), MCP server (link), Triggers 5 (link), Agents 5 (names on hover or focus, link to the list when a filter exists).
- Needs attention: callout first: "Slack triggers cannot start agents yet" / "The secret slack-support has no key signingSecret. Add it where your secrets are managed, then this clears by itself." Take the names from the API text; if they cannot be read apart, show the API text as the second sentence.
- People table: Person, GitHub account, Linked; filter All, Linked, Not linked as a `SegmentedControl`; "8 of 12 linked" in the toolbar.
- No permission to see people: one line in place of the table: "You cannot see who is linked. Ask an admin for access."

### Connections tab

- Columns: Name (14/500 sans; the integration as a link under it), System 9rem ("GitHub App", "Google", "OAuth 2", "Kubernetes": map known adapters to names, else the raw value), Actions 8rem ("22 actions"), Used by `minmax(0,1fr)` (agent marks and names, "+n", "Not used").
- Filter by action stays in the columns header of Actions.
- Dialog 40rem: name, system; "Used by" first; then actions by resource in a two-column list: "contents: read, write". Search from 12 actions on.

### States

- Empty: "No integrations yet" / "An admin declares integrations in the configuration."; link to the docs when the page has one today.
- Error: "Integrations did not load", "Connections did not load".

### Tables below 1100 px

Connections switches to a table at 768 px, where names disappear behind the integration link. Use `useFitsTable` for all three lists: rows below 1100 px.
