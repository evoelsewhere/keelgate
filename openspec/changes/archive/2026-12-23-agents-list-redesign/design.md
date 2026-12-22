## Context

Follows `portal-page-patterns`. Files: `agents-page.tsx`, `agent-stat-tiles.tsx` (delete), `running-now-card.tsx` (delete with its test), `agent-card.tsx`, `agent-record-card.tsx`, `agents-spend-card.tsx`, `drafts-section.tsx`, `agents/loading.tsx`.

## Decisions

### Layout, from 1100 px

```
Agents                               [Drafts 1] [New run] [New agent]
Who works for you, how they are doing and what they cost.

Last 7 days                                       [24h|7d|30d|90d]
| Agents 6             | Running now 5 | Finished runs 12 | Spend $183.88            |
| 5 healthy, 1 starting| longest 29m   | 75% completed    | up 18%, 30.0M tokens     |

[Search agents.....] [All 6|Autonomous 4|Delegated 2]      [table|cards]
Agent                         Status        Running  Spend, 7d
(o) Code Reviewer             . Healthy     2        $38.42  ====        [>] [...]
    code-reviewer
...
Spend, last 7 days                         [Agent|Model|Trend|Budgets]
```

- Primary: New agent. Secondary: New run, Drafts (only when drafts exist).
- The period control belongs to the strip: one row above it, "Last 7 days" (14 px, 500) on the left and the control on the right. It also drives the spend column and the spend section.
- Strip hints: Agents "5 healthy, 1 starting"; Running now is an `AppLink` hint "Open runs" when above 0, else "nothing running", with "longest 29m" before the link when it fits; Finished runs "75% completed"; Spend "up 18%, 30.0M tokens" with the change first.
- Columns: Agent (avatar 32, name 14/500, slug mono 13; the description is the tooltip) `minmax(0,2fr)` min 14rem; Status 9rem ("Delegated" as a neutral badge under it, and the git badge); Runtime 8rem as plain text; Running 5.5rem, right, "–" when unknown and blank-looking "0" in `subtle`; Spend 10rem: amount, right, over a 3 px share bar in the accent; actions 6rem.
- "Created" leaves the table by default (`defaultVisible: false`). Use `SmartTable` with `tableId="agents"` so the Columns menu can bring it back.
- Row actions: a "Start run" icon button and a "..." menu with "Open" and "Start run". The gear goes, because the row opens the agent.
- Row click opens the agent. Default sort: name.
- View: remember nothing new; the table is the default each visit.

### Card view

Cards keep avatar 40, name, slug, status, two-line description. The footer has one line: runtime, running, spend, and an outline "Run". No share bar, no gear. Search and the filter sit in the same toolbar row above the grid, drawn by the page, not by the table: share `searchQuery` with `DataTable`.

### Below 1100 px

`RecordList`: avatar 32, name, slug; status at the top right; line "Running 2, Spend $38.42, Claude Code"; the outline "Run" button in the footer row from 768 px, and only an icon button at the right on a phone. On a phone the header actions are New agent (grows), New run, and Drafts.

### Spend section

`AgentsSpendCard` full width below the list. From `lg` the ring and its legend use at most 40rem. The gradient under the trend line goes (`DESIGN.md`: no gradients); a flat 8% accent fill replaces it.

### States

- Loading: header, strip skeleton, toolbar, six skeleton rows of 56 px. `loading.tsx` matches.
- Empty: "No agents yet" / "An agent has its own identity, access and budget. Create one to give it work." / New agent. No header primary button in this state, so the action shows once.
- Shared none: "No agents are shared with you yet" / "Ask an admin for access."
- Error: "Agents did not load" / message / Try again; icon `triangle-alert`, not a lock.
- Locked tenant: `ManagedInGitCallout` as now.

### Buttons say

"New agent", "New run", "Start run". Sentence case everywhere.
