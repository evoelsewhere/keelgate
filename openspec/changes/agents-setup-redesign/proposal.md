## Why

People create an agent in a six-step dialog and change it in a seven-section one. Seen in `pages-agents--builder-*` and `pages-agents-detail--configure-*` on 2026-12-22:

- The Configure rail draws a line between sections, as if they were steps in an order. The builder's rail uses the same look for real steps, so the two cannot be told apart.
- Configure has "Discard", "Save changes" and "Close" in the footer plus a close button at the top. "Close" with unsaved changes does the same as "Discard".
- Read-only values (slug, identity mode) are drawn as disabled inputs with a badge and a sentence each.
- "Planned: on the roadmap, not yet enforced" lists guardrails that do not exist, inside the form that sets real limits.
- Selecting a framework, a model, a server or a bundle fills the whole option in blue, and a mark, a dot and a checkbox say the same thing.
- The header of the builder shows a draft id ("drf_skills") that nobody can use.
- At 375 px the builder's title wraps under its own progress line, and the step names overflow.

It touches all three questions: this is where identity, access and connections are set. No field, rule or default changes.

## What Changes

- The Configure rail is a plain section list without lines and numbers. Only the builder shows steps.
- Configure's footer appears when there are changes: what changed, Discard, Save changes. Closing with changes asks.
- Read-only values are facts.
- Planned guardrails are removed from the form.
- One selected look for option rows: neutral, with the radio or checkbox as the only blue.
- The builder's review lists what the agent will be able to do, grouped by the three questions.

## Capabilities

### New Capabilities

- `agents-setup`: creating and configuring an agent.

### Modified Capabilities

None.

## Impact

- Code: `agents/_components/builder/**`, `agents/[slug]/_components/{agent-configure-modal,configuration-rail}.tsx` and the shared step forms. No API change.

## Out of scope

- The order and content of the steps, drafts, and validation rules.
