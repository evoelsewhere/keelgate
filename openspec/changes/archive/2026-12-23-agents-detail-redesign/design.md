## Context

Follows `portal-page-patterns`. Uses `PageHeader`, `MetricStrip`, `FactList`.

## Decisions

### Layout, from 1280 px

```
(oo)  Code Reviewer  . Healthy                       [Configure] [Start run]
      code-reviewer (copy)  anthropic/claude-sonnet-4-6  Claude Code  Autonomous
Overview | Runs | Grades | Triggers
Last 7 days                                          [24h|7d|30d|90d]
| Runs 46      | Success 89%        | Median time 3m 52s | Tokens 7.2M | Spend $38.42 |
| 38 triggered | 41 done, 5 failed  | p95 11m 2s         | 80% cached  | up 19%       |
+ Recent runs                View all runs + + Access                      +
| five rows                               | | scopes by group              |
+-----------------------------------------+ + Spend   [Model|Trend|Budget] +
+ Instructions   [Rendered|Raw] copy edit + + Run duration (histogram)     +
| prose, max 72ch                         | + About: created, updated, ... +
```

- Right column 22rem from `xl`; below, one column in the order: strip, Recent runs, Access, Spend, Run duration, Instructions, About.
- Period row as on the Agents page. It shows on Overview only and no longer sits among the header's actions.
- Strip: Runs, Success ("–" when nothing finished), Median time, Tokens, Spend. On a phone, 2 columns; five figures leave one cell, so Spend spans two.
- Recent runs: `RunListRow`; the title clamps to two lines on phones and truncates with an ellipsis from `md`.
- Access: scopes grouped by their first segment (Models, MCP tools, Other) with a 13 px label per group and chips that wrap at ":" and ".". Empty: "This agent has no access yet" and, when the person can edit, "Add access" which opens Configure at Tools.
- Spend: as today without the "Versus previous" row, because the strip has the change. Spend trend gets the same flat fill as on the Agents page.
- Run duration: the existing histogram at 96 px with "p95" and "Longest" as facts. Hidden when nothing finished.
- About: Created, Last updated, Max concurrent runs, Repository when managed in git.
- Instructions: the card header puts title and word count on the first line; on a phone the controls form a second line, left aligned. Prose stops at 72 characters.

### Runs tab

Toolbar: search, then All / Active / Completed / Failed with counts (`SegmentedControl` in a `ScrollRow`), then a grade filter chip when set. Rows unchanged. On a phone the delete button moves into the row's end only when the person may delete, with a 40 px target.

### Grades tab

First line: "6 of 12 graders failing" as a 16 px heading, with "Last 30 graded runs of each" under it. Then search and the filter. Header row in sentence case; "Passed" and "Runs" right-aligned with tabular figures; the needed share is subtle. The Grader page keeps its content; the back link reads "All graders", and facts under the title use `FactList` instead of one line of joined text.

### Triggers tab

No repeated title. Toolbar: search, then the "New trigger" button as outline at the end, because this list is part of a page whose primary action is Start run. The period control sits in the row above the list as on the Overview.

### States

- Loading: header skeleton with the mark, tabs, strip skeleton, two card skeletons.
- Not found: "Agent not found" / "It may have been deleted, or you may not have access." / "Back to agents".
- No runs: Recent runs says "No runs yet" with "Start run" as outline when the person may.
- Period loading: figures dim to 60%, as now.

### Text

Sentence case: "Start run", "Recent runs", "Access", "Token" labels gone.

### Faults to fix on the way

The Grader page scrolls 54 px sideways at 375 px and shows 80 px of each run title. Its run list becomes stacked rows. Source chips on phones are 20 px high; the row is the target, so make the chips plain text there, not links. Load errors use `triangle-alert`, not a lock. Add stories: loading, load error, partial figures, Triggers tab empty and read-only.
