## Context

Follows `portal-page-patterns`.

## Decisions

### Layout

```
Budgets (about)                                         [Edit tenant cap]
What the tenant and each principal may spend, and what they have spent.
Tenant cap, December   =========-------  $3,287.90 of $5,000.00   66%
| Blocked 1 | Near limit 2 | With a budget 5 | Spend this month $3,139 |
Principals | Roles | Grants
[Search principals...] [All 6|People 3|Agents 3]
Principal                 Spend and limit                 Comes from        Status    Last active
coder  agent              $802.50 of $800.00 a month      Role: Engineering . Blocked  Today
                          ==========================100%
```

- The cap row is part of the strip's card, above the figures. No cap: "No tenant cap" with "Set a tenant cap" as outline. Reached: error callout above the block.
- "Edit tenant cap" is a secondary header action; the page has no primary button because its main job is reading.
- Figures: `onSelect` filters the Principals tab and switches to it.
- About budgets: "For each period, a caller's limit is the highest limit among their roles and grants. Shared team budgets and the tenant cap are limits of their own: requests stop when any one of them is reached." Checked against `budget.rego`.
- Spend and limit: 15rem, text over a 4 px bar with the share right-aligned. Bar is accent under 80%, amber dot in Status from 80%, red dot when blocked; the bar itself keeps the accent.
- "Comes from": "Role: Engineering", "Grant to coder". An id only when no name is known, shortened with the full id as tooltip.
- Status: Blocked, Near limit, OK reads "Within limit", "No limit".
- Default sort: share used, blocked first.

### Roles and Grants tabs

Name, Budget ("$1,500 a month", "No budget"), People and agents it applies to when known, Edit. Row click opens the budget dialog; a link "Open in Policy" is in the dialog.

### Phone

Rows: name and status; spend of limit; bar. Three figures in the strip: Blocked, Near limit, Spend.

### States

- Empty: "No spend this month" / "Principals appear here after their first request."
- Roles and grants unavailable: "Budgets of roles and grants did not load" / Try again. The Principals tab still works.
- Loading: cap row, strip, six rows.
