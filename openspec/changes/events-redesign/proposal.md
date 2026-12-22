## Why

People open Events to answer "who did what, when, and what caused it". Seen in `pages-events--*` on 2026-12-22:

- Each row has two or three lines: the title, the technical type (`agents.run.completed.v1`) and "Chain depth 1, caused by Run fail...". Eight events fill a screen.
- "Principal type" and "Agent" are columns of their own beside Principal, and Resource shows a bare id ("7c1d9e40") over its kind.
- The filter control offers ten areas and overflows at 1280 px.
- Live state and Pause sit alone in a row under the header.
- The event dialog begins with ids; what changed comes after seven facts, as raw JSON for a budget.
- At 375 px four lines of description and three control rows come before the first event.

It touches "Who is this agent?": principal and cause stay on every event.

## What Changes

- One line per event from 1100 px: time, what happened, who, on what, cause as a small link.
- The technical type moves to the dialog and the columns menu. It stays searchable.
- Areas become a select with several choices; the most used stay visible.
- Live and Pause join the toolbar.
- The dialog leads with a sentence and the changed values as before and after.

## Capabilities

### New Capabilities

- `events`: the event list, its filters and the event dialog.

### Modified Capabilities

None.

## Impact

- Code: `events/_components/**`. No API change.

## Out of scope

- Export, and which events exist.
