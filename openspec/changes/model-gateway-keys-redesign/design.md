## Context

Follows `portal-page-patterns`.

## Decisions

### API keys

```
API keys                                                        [Create key]
Keys let tools and scripts call the gateway as you.
[Search keys...] [All 6|Active 4|Expired 1|Revoked 1]
Name                 Status              Permissions        Requests  Last used   Expires
code-reviewer-ci     . Active            chat, embeddings+1  48.2K    Today       9 Feb 2027  [...]
```

- Search and filter only from 6 keys on.
- Menu: "View logs", "Edit permissions", "Revoke key" (danger, last, after a separator). An expired or revoked key has only "View logs".
- Status: Active, "Expires in n days" (amber dot, 14 days or less), Expired, Revoked. Filters shown only for states that exist.
- Permissions: short names as text, the full scopes in a tooltip and on a row's expansion on phones.
- Phone row: name, status; second line "48.2K requests, last used today"; menu at the right.
- Empty: "No API keys yet" / "Create one to connect a coding tool or a script." / Create key; link "How to set up a tool".

### Logs

- Default columns: Time 6.5rem ("09:54:47" with the date under it when not today), Result 9rem ("Succeeded", "Provider error", "Denied by policy", ...; error code in the tooltip and dialog), Model `minmax(0,1.5fr)` min 13rem (id; provider subtle under it), Key 11rem, Tokens 7rem ("19,320", split in the tooltip), Latency 5rem ("2.1s"), Cost 5rem.
- Hidden by default: Request id, Provider model, Key status, Input, Output, Cache. The request id stays searchable.
- Rows 48 px. Failed rows keep normal ink; the dot and the word carry the state.
- Toolbar: search, All/Succeeded/Failed with counts, key select. Refresh is an icon button with a label in the header, not a large button on phones.
- When filtered to a key: the select shows it and "Clear filters" is offered.

### Request dialog

40rem. Title: model id. Under it: result, time. Failed: callout with code and message first. Then three `FactList` groups with sentence-case titles: Request (id copy, API format, retries, latency), Cost and tokens (input, output, cache read, cache write, cost), Who and how (principal, key, agent, provider, provider model, routing). Copy buttons only on ids.

### Setup

```
Set up a tool
Point your coding tool at the gateway in three steps.
1  Create an API key          [Create key]  export KEELGATE_API_KEY=...
2  Configure your tool        [Claude Code|Codex CLI|OpenCode|VS Code]
   code blocks
3  Check that it works        Send a prompt, then look for it in Logs. [Open logs]
```

- Setup is planned to be rebuilt around a one-time install command. Fix what is broken with the parts there are, and build no component for it.
- One column, max 48rem, no card inside a card; step numbers in neutral circles.
- "Create key" opens the same wizard as the keys page. It is the page's primary action.
- The chosen tool stays in the address (`?tool=codex`).
- Notes such as "base_url must include /v1" stay beside the block they explain, as one-sentence callouts.
- The variable names in the code blocks do not change.

### States

Loading files match the new tables. Errors: "Keys did not load", "Logs did not load".

### Code blocks and the collapse bar

At 375 and 768 px the copy button covers the code. Give the block a header row with file name and copy, or right padding of the button's width. The blue bar is `Card toggleable` in Hades. Setup is its only user: once it is gone, delete `toggleable` and `CardCollapseBar` with their tests and story. The request dialog story must open at every width.
