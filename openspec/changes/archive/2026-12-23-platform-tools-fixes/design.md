# Design

## Decisions

### Empty lists

`omitempty` drops an empty slice. `omitzero` drops only a nil one, which is what an omitted argument decodes to. Every list in an update tool whose empty value means something uses `omitzero`. Check each `*Args` type that is sent as a body. `updateTriggerBody` builds its map by hand and is correct.

### The budget of a role

The policy API keeps the stored budget when `PUT /roles` names none (commit `7573172`), so the tool does not read the role first. Its description says that leaving `budget` out keeps it.

A new argument `remove_budget` takes the budget away: the tool sends `PATCH /roles/{role}/budget` with `{"budget": null}`, then the `PUT`. A call with both `budget` and `remove_budget` is refused.

The `PATCH` goes first because it is the call that is likely to fail: it needs `platform:budgets:write`. A failed `PATCH` stops the `PUT`, so nothing is saved. When the `PUT` fails after the `PATCH`, the tool's error says that the budget is already removed.

### Pages

`limit` and `offset` go to the API as they are. `policy.grants.list` returns the total with the page. `policy.roles.list` has no total, so its description says to go on until a page is shorter than the limit. Reserved roles come with the first page on top of the limit.
