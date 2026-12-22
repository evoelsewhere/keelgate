## Why

A person opens Triggers to see what starts work, notice what stopped working, and add or fix a trigger. Seen in `pages-triggers--default` on 2026-12-22:

- "Needs attention 3" is a plain figure. It does not lead to the three triggers. A failing trigger looks like the others except for a small chip under its name, so in the story every row reads "1 failed" at the same weight as the source.
- The toolbar takes two rows because five filters, the columns button, search and "New trigger" share it. "New trigger" is also absent from the empty table's message.
- The period control sits by the title, but changes the figures, one column and the other tab.
- At 375 px the first delivery starts about 690 px down: title, three-line sentence, period, four tiles, tabs, search and two selects.
- A trigger's dialog shows six bordered figures and wraps them 5 + 1, all in capitals. "Consecutive failures 0" takes the same room as "Failed 1".
- A delivery's status is written in lower case ("dispatched") and its trigger name is cut after 15 characters at 1280 px although "Detail" repeats the run id.

It touches "How does it connect?" only in showing endpoints. Secrets, sender rules and admission do not change.

## What Changes

- "New trigger" is the page's primary action, in the header, and in the empty state.
- One figure strip: Needs attention, Active, Deliveries, Success, Dispatch time. "Needs attention" filters the list.
- The kind filter fits the toolbar with search on one row. The period control sits over the figures.
- The list names a trigger's state in words, failing ones first by default.
- Deliveries: statuses in sentence case, full trigger names, and a wider detail.
- The trigger dialog uses one strip and facts instead of six boxes and capitals.
- The wizard follows the shared step pattern.

## Capabilities

### New Capabilities

- `triggers-page`: the trigger list, the deliveries list and the trigger dialog.

### Modified Capabilities

None.

## Impact

- Code: `frontend/src/app/(dashboard)/triggers/_components/**` and `loading.tsx`. The agent page's Triggers tab imports the same list, dialog and wizard, and changes with them. No API change.
- `StatCard` loses a user.

## Out of scope

- The wizard's questions and their order, and the trigger kinds.
