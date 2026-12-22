## Why

An admin opens Budgets to see who is blocked or close to a limit, and to change a limit. Seen in `pages-models-budgets--default` on 2026-12-22:

- The table starts about 600 px down at 1280 px, under a title, tabs, a second title "Principals" with its own sentence, the tenant cap card, four tiles and a permanent explanation.
- "Near limit 2" and "Blocked 1" are figures that lead nowhere.
- The same limit is described four ways: "Effective limit", "Budget sources", "Utilisation" and "Status".
- Source chips read "grant:4d8e9d1b2c3d..." or a raw role id, cut in the middle.
- Roles and grants have their own tabs with the same card pattern and no link to the page where they are edited in full.

It touches "What can it access?": budgets decide when requests stop. How a limit is computed does not change.

## What Changes

- The tenant cap and the figures become one block; "Near limit" and "Blocked" filter the list.
- The table joins limit, spend and share in one column and sorts by share. Status words stay.
- The explanation moves to "About budgets".
- Sources show names; ids only as a tooltip.

## Capabilities

### New Capabilities

- `model-gateway-budgets`: the budgets page, its tabs and the budget dialog.

### Modified Capabilities

None.

## Impact

- Code: `model-gateway/budgets/**`. No API change. `StatCard` loses a user.

## Out of scope

- New kinds of limits.
