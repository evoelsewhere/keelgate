## Why

A person opens a run to follow the work, answer the agent or find out why it stopped. The thread, the composer and the hand-over from chat work well and stay. Seen in `pages-agents-run--*` on 2026-12-22:

- At 375 px the header takes 330 of 812 px: sources, a 48 px mark beside a two-line title, a row with "Details" and "...", and the state line. With the composer (240 px) the thread keeps 240 px.
- Spend shows twice on wide screens (header and rail). "Elapsed" has the largest figure on the page after the title, although it rarely decides anything.
- The state, the thing a person looks for, is 12 px text under the actions.
- A run that waits for a reply looks like one that works: the same composer, and "Waiting for a reply" in grey 12 px.
- Long runs read "1662h 39m".
- "New run" on an ended run opens the agent page, not a new run.

It touches "Who is this agent?" in "acts for" and the people list, which stay.

## What Changes

- A compact header: title, then one line with the state, agent, time and spend. Figures leave the right side.
- The waiting state is stated above the composer, which takes focus when a person opens a waiting run on a wide screen.
- Spans of two days or more read in days.
- "New run" opens chat with the agent chosen.
- On phones the header folds to the title and the state line while the thread is scrolled.

## Capabilities

### New Capabilities

- `runs-detail`: the run page's header, state, composer hints and side panels.

### Modified Capabilities

None.

## Impact

- Code: `frontend/src/app/(chat)/agents/[slug]/runs/[runId]/_components` and `_lib/run-view.ts`. No API change.

## Out of scope

- The thread's entries and streaming.
