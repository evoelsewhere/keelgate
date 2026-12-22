## Context

Follows `portal-page-patterns`. Files: `runs/_components/runs-page.tsx`, `runs/_types`, `runs/_hooks`.

## Decisions

### Layout, from 1100 px

```
Runs                                                     [Start work]
Work your agents are doing, newest first.

| Waiting        | Running        | Failed           | All runs       |
| 3              | 4              | 11               | 148            |
| need a reply   | longest 29m    | 2 in 24 hours    |                |

[Search runs........] [Everyone|Mine] [All agents v] [All sources v]
Status            Run                              Agent         Source   By  Started
(ii) Waiting      Implementing KEEL-318: ...       (o) Coder              DO  2m
(x)  Failed       Migrating the rate limiter ...   (o) Coder     PR #407  z   7h
```

- Strip: `MetricStrip`, `aria-label="Runs by state"`. Values from `current.by_state`: Waiting = `idle`; Running = `live`; Failed = `failed + budget_exhausted`; All runs = `total`. Hints: "need a reply"; "longest 29m" or "nothing running"; "<n> in 24 hours" from the 24 h window's `failed`; none.
- Hook `use-run-counts` in `runs/_hooks`: reads once the session is known, again every 30 s while the tab is visible, and 2 s after the feed reports a new run or a changed state (debounced). It does not touch the sidebar's badge provider.
- `RunFilters` gains `mine: boolean`; `quick` loses `mine`. URL key `mine=true`; `quick=mine` is read as `mine`. Check every link in `src` that writes `quick=mine` and update it.
- Columns: status 9.5rem (icon and label: Waiting, Queued, Starting, Running, Completed, Failed, Stopped at budget), run `minmax(0,1fr)` min 16rem, agent 11rem, source 9rem (one chip and "+n"), started by 3rem (`StarterMark`, header "By"), started 4rem right-aligned with the full time as title. State text is `foreground`; only the icon has the status color.
- "New" on a fresh run stays, after the title.
- The "3 new runs" button sits centered above the first row, outline style, inside the table card's top edge.
- Pager: "Newer" and "Older" on the right below the card, as now.

### 768 to 1099 px, and phones

`DataTable` with its one stacked column stays (paging and live rows depend on it):

```
(ii) Implementing KEEL-318: paginate the audit log      2m
     Waiting   (o) Coder   [PR #412]                    DO
```

- Phone: title clamps at two lines; the second line wraps. Strip is 2 x 2. Toolbar: search on its own row; under it one scrolling row with Everyone/Mine and the two selects at their natural width.
- First run starts within 420 px of the page top at 375 px. The strip replaces the filter row, so this page may exceed the 360 px rule.

### Text

- Empty: "No runs yet" / "Start work with an agent, or let a trigger start it." / Start work.
- Error: "Runs did not load" / the server's message / Try again.
- Filtered: "No runs match these filters" / "New runs that match appear here." / Clear filters.
- Reconnecting: "Live updates stopped. Reconnecting." as a one-line callout.

### Loading

Strip with skeleton values, real toolbar, eight skeleton rows of 44 px.

### Keyboard and assistive technology

The strip is a group of toggle buttons. Rows keep Enter and Space. The state label is text, so the icon is decorative (`label=""`).

## Alternatives considered

- Group rows by state with "Needs you" first. The feed is paged by time on the server, so a group could never be complete.
