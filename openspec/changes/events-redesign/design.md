## Context

Follows `portal-page-patterns`.

## Decisions

### List, from 1100 px

```
Events (about)
What happened, who did it and what caused it.
[Search events...] [All|Runs|Triggers|Policy|Identity|More v]        . Live [Pause] [cols]
Time      Event                              By                    On
1m ago    . Run completed   (cause)          (o) incident-notifier  Run 7c1d9e40
3m ago    . Grant updated                    DO  Dev Operator       Grant grt_7f3a91c4
```

- Rows 44 px. Columns: Time 5.5rem (full time as tooltip), Event `minmax(0,1.4fr)` (dot, title, "Caused by Run failed" as 13 px subtle link when there is room, else an icon with that label), By `minmax(0,1fr)` (mark for agents, initials for people, icon for triggers and systems; the type as its accessible name), On `minmax(0,1fr)` (kind, then id in mono).
- Hidden by default, in the columns menu: Type, Principal type, Agent, Trace.
- Areas: `SegmentedControl` with All and the four most used, and "More" as a menu for the other areas; a chosen area from the menu takes the place of "More". One area at a time, as the API filter works today; do not add multi-select if the request takes one value.
- Column filters stay.
- "3 new events" button centered above the first row, as on Runs.

### Dialog, 40rem

Title "Grant updated". First line: "Dev Operator updated grant grt_7f3a91c4, 3 minutes ago". Then "What changed": field, new value (scopes as list, budgets in words, booleans as On and Off). Then `FactList`: Time (UTC and local), By, Resource, Caused by (link), Trace (link), Source, Type (mono, copy), Event id (mono, copy). Then "Raw event", closed by default, with copy.
Previous and next buttons keep working with the arrow keys.

### Phone

Row: title and time on the first line; by and on, on the second. Header one sentence. Toolbar: search with the filter button beside it; areas scroll below; Live and Pause in the same row as the count.

### States

- Loading: ten rows. Empty: "No events yet" / "Runs, triggers and changes to agents or policy appear here." Filtered: Clear filters. End of history: "That is everything we keep." only if the retention is known; else "No older events."
- Error: "Events did not load" / Try again.

### Targets

The column filter button is 18 x 18 px. Its target is at least 24 px, and 40 px on touch (`DataTable` header filter; ask ui-lead before changing Hades). The area control may not need more than one screen of scrolling at 375 px: the four areas and "More" fit.
