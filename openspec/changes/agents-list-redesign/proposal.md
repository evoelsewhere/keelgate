## Why

A person opens Agents to find an agent, check its health and start it. In `pages-agents--default` on 2026-12-22 the first agent is more than 900 px down at 1280 px, and about 2,000 px down at 375 px:

- Above the list are four stat tiles, a spend ring with four views, and a list of running runs that the Runs page already shows.
- The list opens as cards. Six agents take two rows of 250 px cards, and with 150 agents (`pages-agents--hundred-fifty-agents`) the page has no search in that view.
- Each card carries a solid blue "Run" button, so eight primary buttons show at once.
- The table view leaves out spend, the figure people compare agents by, and gives "Created" a column.
- An empty tenant still sees the tiles and a spend ring of "Deleted agents" above "No agents yet".

It touches "Who is this agent?": identity (name, avatar, autonomous or delegated, managed in git) stays on every row.

## What Changes

- The list comes first, under one strip: Agents, Running now, Finished runs, Spend.
- The table is the default view and gains running runs, spend and share of spend. Search and filters work in both views.
- Narrow screens always show the row list, so the view switch is not offered there.
- "Running now" is removed from this page. Its figure opens Runs with the running filter, which shows the same runs.
- The token tile is removed. The token total becomes the hint of Spend; the split into cached, input and output stays on Usage.
- The spend breakdown (agent, model, trend, budgets) moves below the list.
- Card buttons are outline.

## Capabilities

### New Capabilities

- `agents-list`: what the Agents page shows first, its views, filters and states.

### Modified Capabilities

None.

## Impact

- Code: `frontend/src/app/(dashboard)/agents/_components` and `loading.tsx`. No API change.
- `StatTile` loses one of its three users.

## Out of scope

- The agent builder and the agent page. They have their own changes.
