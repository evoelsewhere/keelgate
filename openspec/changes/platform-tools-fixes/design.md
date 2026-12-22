# Design

## Decisions

### Empty lists

`omitempty` drops an empty slice. `omitzero` drops only a nil one, which is what an omitted argument decodes to. Every list in an update tool whose empty value means something uses `omitzero`. Check each `*Args` type that is sent as a body. `updateTriggerBody` builds its map by hand and is correct.

### The budget of a role

The tool reads the role first. When it exists, has a budget, and the call has none, the stored budget goes into the request. A new argument `remove_budget` takes it away. The two calls are not atomic: a budget that changes between them is replaced by the one that was read. This is accepted for a tool that one administrator uses.

Changing the API was rejected. `PUT` replaces the role by design, and the portal sends the budget.

### Pages

`limit` and `offset` go to the API as they are. `policy.grants.list` returns the total with the page. `policy.roles.list` has no total, so its description says to go on until a page is shorter than the limit. Reserved roles come with the first page on top of the limit.
