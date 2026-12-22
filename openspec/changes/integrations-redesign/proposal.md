## Why

An admin opens Integrations to see whether GitHub, Slack and the others work, and who is linked. Seen in `pages-integrations*` on 2026-12-22:

- An integration that needs setup shows its problem as a 13 px line in the place of its type, and "1 needs attention" leads nowhere.
- On the integration's page the problem reads "Trigger source slack-support is waiting for a signing secret: Secret slack-support has no key signingSecret." in a grey bar. It does not say who fixes it or where.
- The page is a list of people; the triggers, agents, connection and MCP server it feeds are four small links in a row without a label.
- Connections prints up to three action chips per row plus "+19 more", so rows are 40 to 60 px high and the adapter column shows internal names ("oauth2_generic").
- The connection dialog has three sections in capitals and lists 22 chips without order.

It touches "How does it connect?". Credentials stay out of the console.

## What Changes

- State in words in its own column, and problems first. The summary figure filters.
- The integration's page leads with its state and what to do, then what uses it, then people.
- Connections show what kind of system, how many actions and who uses them. The dialog groups actions by resource with read and write.

## Capabilities

### New Capabilities

- `integrations`: the integrations and connections lists and the integration page.

### Modified Capabilities

None.

## Impact

- Code: `integrations/**`, `connections/**`. No API change.

## Out of scope

- Adding an integration in the console. Today they are declared in configuration; connecting one here is planned as its own change. The page header keeps its place for that action free.
- MCP servers, which have their own change.
