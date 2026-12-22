## Why

A person opens an agent to see what it is doing now, whether it does it well, what it may access, and to change or start it. Seen in `pages-agents-detail--overview` on 2026-12-22:

- Recent runs start 460 px down at 1280 px and about 1,250 px down at 375 px, under five tiles that each hold a figure, a bar, a legend and a footer.
- Spend shows twice (tile and ring), and so does the token split (tile and ring).
- Model and identity mode show in the header and again under "Metadata".
- At 375 px the "Instructions" title runs under the "Rendered / Raw" switch, run titles are cut without an ellipsis, and "Start Run" wraps to a second row alone.
- What the agent may access sits below two rings, although it is one of the three questions the product answers.
- The Triggers tab repeats a "Triggers" title and sentence under the tab of that name, and holds a second blue button beside "Start Run".

It touches "Who is this agent?" (header) and "What can it access?" (the Access card moves up). Neither changes what is enforced.

## What Changes

- The header uses `PageHeader` with the agent's mark, status, slug, model, runtime and identity mode, once.
- The Overview shows one figure strip, then recent runs beside Access and Spend.
- The token ring is removed: the token total and its cached share are in the strip. The duration chart keeps its own card. Metadata keeps only what the header does not show.
- Runs, Grades and Triggers tabs use the shared toolbar order. The Triggers tab loses its repeated title.
- Fixes for the phone faults above.

## Capabilities

### New Capabilities

- `agents-detail`: what an agent's page shows, per tab and state.

### Modified Capabilities

None.

## Impact

- Code: `frontend/src/app/(dashboard)/agents/[slug]/**`, `agents/_components/run-row.tsx`. No API change.
- `StatTile` and the shared `Breakdown` ring lose a user each. `StatTile` is deleted with its last user, in `model-gateway-models-redesign`.

## Out of scope

- The sections and fields of the Configure dialog, and the agent builder. They get their own change.
