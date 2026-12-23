## Why

People open these pages to answer: is the gateway healthy, what does it cost, who and what causes it, and how much of my budget is left. Seen on 2026-12-22:

- **Overview** draws requests and errors on two y axes. Both lines overlap, so 240 errors look like 16,000 requests. Six tiles say "vs prior 7 days" four times, while "Top models" beside them covers 30 days.
- **Analytics** and **My usage** open with four icon cards of up to four rows each; the first chart starts 600 px down at 1280 px and 1,750 px down at 375 px. Error rate sits in the Cost card.
- "Requests over time" draws Total, Successful and Failed. Total and Successful overlap; Failed is flat on zero.
- The period is eight outlined boxes in two groups. They take three rows on a phone.
- **`/model-gateway/usage`** shows invented figures from `_data/mock.ts` ("$207.90 this month") as if they were the tenant's. The ADR on inference analytics (2026-04-27) renamed that route to Analytics. Nothing links to it.
- **My usage** puts the runs the person started in a full-width card between budget and usage.

It touches "What can it access?" only where a budget blocks requests. Enforcement does not change.

## What Changes

- One figure strip per page, with the change to the period before as the hint.
- Requests and errors become two charts with one axis each. Failed requests get their own small chart in Analytics too.
- Period and granularity use the shared control, on one row. Granularity shows from 30 days on, because weekly points over 7 days are one point.
- The figure details of the old cards (input, output, cache read and write, p95, p99) move beside the chart they explain.
- `/model-gateway/usage` redirects to Analytics. Its page, charts and mock data are removed.
- My usage leads with the budget as one row per limit, and the started runs become a figure in the strip.

## Capabilities

### New Capabilities

- `model-gateway-usage`: the Overview, Analytics, principal and My usage pages.

### Modified Capabilities

None.

## Impact

- Code: `frontend/src/app/(dashboard)/model-gateway/{overview,analytics,my-usage,usage}` and `_components`. No API change.
- `GatewayStatTile`, `KpiCard` and `usage/_components` are deleted.

## Out of scope

- New figures or periods the API does not return.
