## Why

Runs is the first page of the console (`/` opens it). A person comes to see what waits for them, what is running and what failed. The page does not answer that at a glance. Seen in `pages-runs--default` on 2026-12-22:

- No count anywhere on the page. "Waiting", "Active" and "Failed" are filters without numbers, so a person must open each one to learn whether it holds anything.
- The agent's name follows the title, so it starts at a different place on every row and cannot be scanned as a column. Only waiting and budget-stopped runs name their state; the others rely on a 16 px icon.
- "Mine" is one of the state filters, so "my failed runs" cannot be asked, although the API takes both parameters.
- At 375 px the filters, search and two selects take about 290 px before the first run.
- On a load error the message sits in a card inside the table's card and repeats its own title.

It touches "Who is this agent?" only in how a run shows its agent and starter. Which runs a person sees is still decided by the server.

## What Changes

- A figure strip replaces the state filters: Waiting, Running, Failed, All runs. Each figure is the number of runs its filter shows.
- "Mine" becomes its own filter, combined with any state. Old links with `quick=mine` keep working.
- The list is a table with columns on wide screens: status, run, agent, source, started by, started.
- Narrow screens show rows that lead with the title and name the state in words.
- Clear wording for the empty, filtered, error and reconnecting states.

## Capabilities

### New Capabilities

- `runs-list`: what the Runs page shows, how it filters, and its states.

### Modified Capabilities

None.

## Impact

- Code: `frontend/src/app/(dashboard)/runs/**`. It reads `GET /api/agents/runs/stats?period=24h`, which exists.
- No function is removed.

## Out of scope

- A separate home page. `/` still opens Runs.
- The order and paging of the feed, and the live stream.
