## Context

Follows `portal-page-patterns` and `DESIGN.md` "Data Visualisation". Uses `MetricStrip`, `SegmentedControl`, `FactList`.

## Decisions

### Period row

Left: "Dec 15 to Dec 22" (14 px, 500). Right: `7d | 30d | 90d`, then `Daily | Weekly | Monthly` when days is 30 or more; Monthly only for 90. Changing to a period that does not offer the chosen granularity selects Daily. Filters (model, API key) sit left of the period control from `md`. On a phone: filter on its own row, both controls in one `ScrollRow`.

### Overview

```
Overview  . Operational
Health, traffic and spend of the model gateway in the last 7 days.
| Requests 81.1K | Error rate 1.4% | Latency 1.1s | Spend $762 | Tokens 214M  |
| down 0.4%      | down 0.9%       | average      | down 0.4%  | 58% from cache|
+ Requests per day, last 14 days ----------+ + Errors per day ---------------+
| line, one axis, 200 px                   | | columns, one axis, 200 px     |
+ Models by spend, last 30 days -----------+ + Recent requests --------------+
| bars, View analytics                     | | rows, View logs               |
+ Models: 20 of 22 available, View models -+
```

- Two charts at 3:2 from `lg`, stacked below. Same x axis and height so a dip lines up. Errors use the neutral `--block-viz-2` as columns, not red.
- Status label stays: "Operational" or "Degraded", and when degraded the reason: "12% of requests failed".
- "Models" becomes one row: the count, the unavailable ones by name (first three), link. The provider list goes; the Models page filters by provider.
- Recent requests rows link to the log entry when the row has one.
- Bars: 6 px, label above, value right, percent of the largest.

### Analytics, Overview tab

Order: period row; strip (Spend, Requests, Failed, Tokens, Latency); Spend over time full width 240 px; then in two columns Spend by model (bars) and Tokens by model; Tokens over time with facts beside it (Input, Output, Cache read, Cache write); Requests; Failed requests; Latency (p50, p95, p99) with p95 and p99 as facts.
- Requests: one series. Failed: one series in its own chart, half width each from `lg`.
- Titles say the question in plain words: "Spend per day" (or week, month), "Tokens per day", "Requests per day", "Failed requests per day", "Response time". No descriptions such as "Estimated USD cost per period bucket".
- Line interpolation is linear between points (`monotone` rounds a drop that is not in the data); point markers only when there are 14 points or fewer.

### Analytics, Callers and Started by

Toolbar order from the shared table. Columns that fit at 1280: name (with type badge and id under it), Requests, Tokens (total; the split on the principal page), Spend with share, Errors as percent, Latency, Last active. Input, output and cache columns stay available in the columns menu, hidden by default. Sorted by spend.

### Principal page

`PageHeader` with back link "Callers", name, type badge, id with copy; then the Analytics layout for that principal.

### My usage

```
My usage
What you and the agents you start use, and how much of your budget is left.
[!] Requests are blocked until 1 January. The team pool (engineering) is used up.
+ Budget ------------------------------------------------------------------+
| Monthly budget      ========------  $286.40 of $400.00   resets 1 January |
| Team pool, weekly   =========-----  $2,140.25 of $2,500  Near the limit   |
[All API keys v]                         [7d|30d|90d] [Daily|Weekly]
| Spend | Requests | Failed | Tokens | Runs you started 12 (Open runs) |
charts as in Analytics
```

Reset time only when the API returns it; otherwise "monthly" or "weekly". Title "My usage" matches the item in the navigation by word order; the sidebar does not change.

### States

- Loading: header, period row, strip and one chart skeleton of the final sizes.
- Reloading: figures dim to 60%, controls stay usable.
- Error: "Usage did not load" / message / Try again.
- Empty: "No requests in the last 7 days" / "Requests appear here once an agent or a person calls the gateway." / "Show 90 days" when the period is shorter.

### Route

`usage/page.tsx` calls `redirect` to Analytics. Delete `usage/_components`, `usage-page.stories.tsx`, `_data/mock.ts` and the types only it used.

### Tables below 1100 px

Callers and Started by switch to a table at 768 px and cut every number. Use `useFitsTable`: rows below 1100 px. Principal detail has no story: add default, loading, empty and error. Mock data uses `AGENT`, as the backend sends, so names show.
